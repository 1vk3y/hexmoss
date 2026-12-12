import Darwin
import Foundation

@MainActor
final class StateWatcher {
    let stateURL: URL
    let sessionsDirURL: URL
    let profileURL: URL
    private let legacySessionsDirURL: URL
    private let legacyStateURL: URL

    private let decoder = JSONDecoder.hexmossEventDecoder()
    private var rootSource: DispatchSourceFileSystemObject?
    private var sessionsSource: DispatchSourceFileSystemObject?
    private var pollTimer: Timer?

    private var fileModCache: [String: Date] = [:]
    private var parsedFiles: [String: StateEvent] = [:]
    private var lastProfileData: Data?
    private var lastSnapshotSignature: String = ""

    private(set) var liveSessions: [StateEvent] = []
    private(set) var fallbackEvent: StateEvent?
    private(set) var profile: GrowthProfile?

    var onUpdate: (([StateEvent], StateEvent?) -> Void)?
    var onProfileUpdate: ((GrowthProfile) -> Void)?
    var onProfilePatchError: ((String) -> Void)?

    private let profileWriteQueue = DispatchQueue(label: "dev.hexmoss.profile-writer", qos: .userInitiated)

    init(stateURL: URL = StateWatcher.defaultStateURL()) {
        self.stateURL = stateURL
        let baseDir = stateURL.deletingLastPathComponent()
        self.sessionsDirURL = baseDir.appendingPathComponent("sessions", isDirectory: true)
        self.profileURL = StateWatcher.defaultProfileURL(baseDir: baseDir)
        let legacyBase = FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent(".cache/nyxo", isDirectory: true)
        self.legacySessionsDirURL = legacyBase.appendingPathComponent("sessions", isDirectory: true)
        self.legacyStateURL = legacyBase.appendingPathComponent("state.json")
    }

    nonisolated static func defaultStateURL() -> URL {
        let env = ProcessInfo.processInfo.environment
        if let explicit = env["HEXMOSS_STATE"]?.trimmingCharacters(in: .whitespacesAndNewlines), !explicit.isEmpty {
            return URL(fileURLWithPath: explicit)
        }
        if let xdg = env["XDG_CACHE_HOME"]?.trimmingCharacters(in: .whitespacesAndNewlines), !xdg.isEmpty {
            return URL(fileURLWithPath: xdg)
                .appendingPathComponent("hexmoss", isDirectory: true)
                .appendingPathComponent("state.json")
        }
        return FileManager.default.homeDirectoryForCurrentUser
            .appendingPathComponent(".cache/hexmoss/state.json")
    }

    nonisolated static func defaultProfileURL(baseDir: URL) -> URL {
        let env = ProcessInfo.processInfo.environment
        if let explicit = env["HEXMOSS_PROFILE"]?.trimmingCharacters(in: .whitespacesAndNewlines), !explicit.isEmpty {
            return URL(fileURLWithPath: explicit)
        }
        return baseDir.appendingPathComponent("profile.json")
    }

    func start() {
        ensureDirectories()
        rootSource = attachDirSource(for: stateURL.deletingLastPathComponent())
        sessionsSource = attachDirSource(for: sessionsDirURL)
        scan(forceEmit: true)

        pollTimer?.invalidate()
        let timer = Timer(timeInterval: 0.5, repeats: true) { [weak self] _ in
            Task { @MainActor in
                self?.scan(forceEmit: false)
            }
        }
        RunLoop.main.add(timer, forMode: .common)
        pollTimer = timer
    }

    func stop() {
        pollTimer?.invalidate()
        pollTimer = nil
        rootSource?.cancel()
        rootSource = nil
        sessionsSource?.cancel()
        sessionsSource = nil
    }

    nonisolated private static let maxProfileBytes = 128 * 1024
    nonisolated private static let maxEventBytes = 64 * 1024

    /// Acquires the same cross-process lockfile (.<profile>.lock) used by the Go CLI
    /// off the main thread so desktop preference patches and CLI hooks/trades never
    /// clobber each other or block the UI.
    nonisolated private static func acquireProfileLock(for profileURL: URL, timeoutSeconds: TimeInterval = 2.5) -> String? {
        let lockPath = profileURL.deletingLastPathComponent()
            .appendingPathComponent(".\(profileURL.lastPathComponent).lock").path
        let deadline = Date().addingTimeInterval(timeoutSeconds)
        while true {
            let fd = open(lockPath, O_CREAT | O_EXCL | O_WRONLY, 0o600)
            if fd >= 0 {
                let info = "pid=\(getpid()) ts=\(Int(Date().timeIntervalSince1970))\n"
                _ = info.withCString { ptr in write(fd, ptr, strlen(ptr)) }
                close(fd)
                return lockPath
            }
            if errno != EEXIST {
                return nil
            }
            var st = stat()
            if lstat(lockPath, &st) == 0 {
                let mtime = Date(timeIntervalSince1970: TimeInterval(st.st_mtimespec.tv_sec))
                if Date().timeIntervalSince(mtime) > 30.0 {
                    unlink(lockPath)
                    continue
                }
            }
            if Date() >= deadline {
                return nil
            }
            Thread.sleep(forTimeInterval: 0.015)
        }
    }

    /// Safely mutates selected trainer preference fields inside profile.json on a
    /// dedicated background serial queue (never blocking @MainActor), acquiring the
    /// shared cross-process profile lock and NEVER overwriting an existing unreadable
    /// or corrupt profile.json. Reports outcome back on @MainActor.
    func patchProfilePreferences(
        activeSpecies: String? = nil,
        speciesKey: String? = nil,
        locked: Bool? = nil,
        displayStageOverride: Int? = nil,
        nickname: String?? = nil,
        personality: String? = nil,
        completion: (@MainActor (Bool, String?) -> Void)? = nil
    ) {
        let targetProfileURL = profileURL
        let targetStateDir = stateURL.deletingLastPathComponent()
        let targetSessionsDir = sessionsDirURL

        profileWriteQueue.async { [weak self] in
            let fm = FileManager.default
            try? fm.createDirectory(at: targetStateDir, withIntermediateDirectories: true)
            try? fm.createDirectory(at: targetSessionsDir, withIntermediateDirectories: true)

            let finishOnMain: (Bool, String?) -> Void = { ok, errMsg in
                Task { @MainActor [weak self] in
                    if ok {
                        self?.lastProfileData = nil
                        self?.scanProfile(forceEmit: true)
                    } else if let msg = errMsg {
                        self?.onProfilePatchError?(msg)
                    }
                    completion?(ok, errMsg)
                }
            }

            guard let lockPath = Self.acquireProfileLock(for: targetProfileURL) else {
                finishOnMain(false, "存档正忙（加锁超时），偏好未保存")
                return
            }
            defer { unlink(lockPath) }

            var root: [String: Any] = [:]
            var st = stat()
            if lstat(targetProfileURL.path, &st) == 0 {
                // File exists: MUST be a readable regular file within size limits and valid JSON.
                // Any read/parse error preserves the original file untouched!
                guard (st.st_mode & S_IFMT) == S_IFREG,
                      st.st_size >= 0,
                      st.st_size <= Int64(Self.maxProfileBytes) else {
                    finishOnMain(false, "现有存档异常或过大，已保留原文件未覆盖")
                    return
                }
                let fd = open(targetProfileURL.path, O_RDONLY | O_NOFOLLOW | O_NONBLOCK)
                guard fd >= 0 else {
                    finishOnMain(false, "无法读取现有存档，已保留原文件")
                    return
                }
                defer { close(fd) }
                var fst = stat()
                guard fstat(fd, &fst) == 0, (fst.st_mode & S_IFMT) == S_IFREG else {
                    finishOnMain(false, "存档路径不是普通文件，已跳过写入")
                    return
                }
                let fh = FileHandle(fileDescriptor: fd, closeOnDealloc: false)
                guard let data = try? fh.read(upToCount: Self.maxProfileBytes + 1),
                      data.count <= Self.maxProfileBytes,
                      let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else {
                    finishOnMain(false, "现有存档 JSON 损坏，已保留原文件未覆盖")
                    return
                }
                root = obj
            } else if errno == ENOENT {
                root["version"] = 1
                root["active_species"] = activeSpecies ?? "astra"
                root["species"] = [String: Any]()
                root["achievements"] = [String: Any]()
                root["cli_counts"] = [String: Any]()
            } else {
                finishOnMain(false, "无法访问存档路径，已保留原文件")
                return
            }

            if let active = activeSpecies, !active.isEmpty {
                root["active_species"] = active.lowercased()
            }
            if let spKey = speciesKey?.lowercased(), !spKey.isEmpty {
                var spMap = (root["species"] as? [String: Any]) ?? [:]
                var entry = (spMap[spKey] as? [String: Any]) ?? [
                    "species": spKey,
                    "level": 1,
                    "xp": 0,
                    "total_xp": 0,
                    "stage": 1,
                    "unlocked_stages": [1],
                ]
                if let lk = locked {
                    entry["locked"] = lk
                }
                if let ov = displayStageOverride {
                    if ov <= 0 {
                        entry.removeValue(forKey: "display_stage_override")
                    } else {
                        entry["display_stage_override"] = ov
                    }
                }
                if let nickOpt = nickname {
                    if let nick = nickOpt, case .valid(let clean) = NicknameValidator.validate(nick), !clean.isEmpty {
                        entry["nickname"] = clean
                    } else {
                        entry.removeValue(forKey: "nickname")
                    }
                }
                if let pers = personality?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased(),
                   PersonalityKind(rawValue: pers) != nil {
                    entry["personality"] = pers
                }
                spMap[spKey] = entry
                root["species"] = spMap
            }

            guard let outData = try? JSONSerialization.data(withJSONObject: root, options: [.prettyPrinted, .sortedKeys]),
                  outData.count <= Self.maxProfileBytes else {
                finishOnMain(false, "存档体积超出 128 KiB 上限，未写入")
                return
            }
            let tmpURL = targetProfileURL.deletingLastPathComponent().appendingPathComponent(".profile-mac-\(UUID().uuidString).tmp")
            do {
                try outData.write(to: tmpURL, options: [.atomic])
                try fm.setAttributes([.posixPermissions: 0o600], ofItemAtPath: tmpURL.path)
                if rename(tmpURL.path, targetProfileURL.path) != 0 {
                    _ = try fm.replaceItemAt(targetProfileURL, withItemAt: tmpURL)
                }
                finishOnMain(true, nil)
            } catch {
                try? fm.removeItem(at: tmpURL)
                finishOnMain(false, "保存存档失败：\(error.localizedDescription)")
            }
        }
    }

    /// Runs the companion `hexmoss` CLI asynchronously off the main thread (single
    /// source of truth for egg adoption & hatching) and triggers immediate profile reload.
    func runHexmossCLI(arguments: [String], onComplete: (@MainActor (Bool) -> Void)? = nil) {
        let home = FileManager.default.homeDirectoryForCurrentUser.path
        var candidates: [String] = []
        // Prefer the signed bundled CLI inside Hexmoss.app first so DMG-only installs
        // work out of the box and never invoke an untrusted local binary first.
        if let bundled = Bundle.main.resourceURL?.appendingPathComponent("bin/hexmoss").path {
            candidates.append(bundled)
        }
        candidates.append(contentsOf: [
            "\(home)/.local/bin/hexmoss",
            "/opt/homebrew/bin/hexmoss",
            "/usr/local/bin/hexmoss",
        ])
        guard let binPath = candidates.first(where: { FileManager.default.isExecutableFile(atPath: $0) }) else {
            onComplete?(false)
            return
        }
        DispatchQueue.global(qos: .userInitiated).async { [weak self] in
            let proc = Process()
            proc.executableURL = URL(fileURLWithPath: binPath)
            proc.arguments = arguments
            proc.standardOutput = FileHandle.nullDevice
            proc.standardError = FileHandle.nullDevice
            var ok = false
            do {
                try proc.run()
                proc.waitUntilExit()
                ok = (proc.terminationStatus == 0)
            } catch {
                ok = false
            }
            Task { @MainActor in
                self?.lastProfileData = nil
                self?.scanProfile(forceEmit: true)
                onComplete?(ok)
            }
        }
    }

    private func ensureDirectories() {
        let fm = FileManager.default
        try? fm.createDirectory(at: stateURL.deletingLastPathComponent(), withIntermediateDirectories: true)
        try? fm.createDirectory(at: sessionsDirURL, withIntermediateDirectories: true)
    }

    private func attachDirSource(for dir: URL) -> DispatchSourceFileSystemObject? {
        let fd = open(dir.path, O_EVTONLY)
        guard fd >= 0 else { return nil }
        let src = DispatchSource.makeFileSystemObjectSource(
            fileDescriptor: fd,
            eventMask: [.write, .rename, .delete, .attrib],
            queue: .main
        )
        src.setEventHandler { [weak self] in
            Task { @MainActor in
                self?.scan(forceEmit: false)
            }
        }
        src.setCancelHandler { [fd] in
            close(fd)
        }
        src.resume()
        return src
    }

    private func readCachedEvent(at url: URL) -> StateEvent? {
        let key = url.path
        var lst = stat()
        guard lstat(key, &lst) == 0 else {
            fileModCache.removeValue(forKey: key)
            parsedFiles.removeValue(forKey: key)
            return nil
        }
        guard (lst.st_mode & S_IFMT) == S_IFREG,
              lst.st_size >= 0,
              lst.st_size <= Int64(Self.maxEventBytes) else {
            return nil
        }
        let modDate = Date(timeIntervalSince1970: TimeInterval(lst.st_mtimespec.tv_sec) + TimeInterval(lst.st_mtimespec.tv_nsec) / 1_000_000_000.0)
        if fileModCache[key] == modDate, let cached = parsedFiles[key] {
            return cached
        }
        let fd = open(key, O_RDONLY | O_NOFOLLOW | O_NONBLOCK)
        guard fd >= 0 else { return nil }
        defer { close(fd) }
        var fst = stat()
        guard fstat(fd, &fst) == 0, (fst.st_mode & S_IFMT) == S_IFREG else { return nil }
        let fh = FileHandle(fileDescriptor: fd, closeOnDealloc: false)
        guard let data = try? fh.read(upToCount: Self.maxEventBytes + 1),
              data.count <= Self.maxEventBytes,
              let ev = try? decoder.decode(StateEvent.self, from: data) else {
            return nil
        }
        fileModCache[key] = modDate
        parsedFiles[key] = ev
        return ev
    }

    private func scanProfile(forceEmit: Bool) {
        guard let attrs = try? FileManager.default.attributesOfItem(atPath: profileURL.path) else {
            return
        }
        let size = (attrs[.size] as? NSNumber)?.intValue ?? 0
        guard size > 0, size <= 128 * 1024 else { return }

        guard let data = try? Data(contentsOf: profileURL) else { return }
        if !forceEmit, lastProfileData == data { return }
        lastProfileData = data

        guard let decoded = try? decoder.decode(GrowthProfile.self, from: data) else {
            return
        }
        if forceEmit || decoded != profile {
            profile = decoded
            onProfileUpdate?(decoded)
        }
    }

    private func scan(forceEmit: Bool) {
        scanProfile(forceEmit: forceEmit)

        let fm = FileManager.default
        var currentPaths = Set<String>()
        var alive: [StateEvent] = []
        var seenKeys = Set<String>()

        func sessionIdentity(_ ev: StateEvent) -> String? {
            if let sid = ev.terminalSessionID, !sid.isEmpty { return "sid:\(sid.lowercased())" }
            if let pid = ev.hostPID, pid > 0 { return "pid:\(pid)" }
            return nil
        }

        if let files = try? fm.contentsOfDirectory(at: sessionsDirURL, includingPropertiesForKeys: nil, options: [.skipsHiddenFiles]) {
            for file in files where file.pathExtension.lowercased() == "json" {
                currentPaths.insert(file.path)
                if let ev = readCachedEvent(at: file), ev.isHostAlive {
                    alive.append(ev)
                    if let key = sessionIdentity(ev) { seenKeys.insert(key) }
                }
            }
        }

        // Read-only fallback for pre-migration sessions still running without restart.
        if let legacyFiles = try? fm.contentsOfDirectory(at: legacySessionsDirURL, includingPropertiesForKeys: nil, options: [.skipsHiddenFiles]) {
            for file in legacyFiles where file.pathExtension.lowercased() == "json" {
                currentPaths.insert(file.path)
                if let ev = readCachedEvent(at: file), ev.isHostAlive {
                    if let key = sessionIdentity(ev), seenKeys.contains(key) { continue }
                    alive.append(ev)
                    if let key = sessionIdentity(ev) { seenKeys.insert(key) }
                }
            }
        }

        currentPaths.insert(stateURL.path)
        let fb = readCachedEvent(at: stateURL)
        var aliveFallback: StateEvent? = (fb?.isHostAlive == true) ? fb : nil
        if aliveFallback == nil {
            currentPaths.insert(legacyStateURL.path)
            if let lfb = readCachedEvent(at: legacyStateURL), lfb.isHostAlive {
                aliveFallback = lfb
            }
        }

        for key in Array(fileModCache.keys) where !currentPaths.contains(key) {
            fileModCache.removeValue(forKey: key)
            parsedFiles.removeValue(forKey: key)
        }

        alive.sort { ($0.updatedAt ?? .distantPast) > ($1.updatedAt ?? .distantPast) }

        let now = Date()
        var sigParts: [String] = []
        sigParts.reserveCapacity(alive.count + 1)
        for ev in alive {
            let (eff, stale) = ev.effectiveState(now: now)
            sigParts.append("\(ev.terminalSessionID ?? "")|\(ev.terminalTTY ?? "")|\(ev.hostPID ?? 0)|\(eff.rawValue)|\(stale)|\(ev.label ?? "")|\(ev.subagentCount ?? 0)")
        }
        if let af = aliveFallback {
            let (eff, stale) = af.effectiveState(now: now)
            sigParts.append("FB:\(af.terminalSessionID ?? "")|\(af.hostPID ?? 0)|\(eff.rawValue)|\(stale)|\(af.label ?? "")")
        }
        let signature = sigParts.joined(separator: ";")

        liveSessions = alive
        fallbackEvent = aliveFallback

        if forceEmit || signature != lastSnapshotSignature {
            lastSnapshotSignature = signature
            onUpdate?(alive, aliveFallback)
        }
    }
}
