import Darwin
import Foundation

private struct StateScanSnapshot: Sendable {
    let aliveSessions: [StateEvent]
    let fallbackEvent: StateEvent?
    let signature: String
    let modelDidChange: Bool
    let forceEmit: Bool
    let profile: GrowthProfile?
    let profileDidChange: Bool
}

/// Owns all filesystem scanning, bounded POSIX reads, and JSON decoding
/// exclusively on a dedicated background serial queue (`scanQueue`) so
/// `@MainActor` never performs synchronous directory enumeration or disk I/O.
private final class StateScannerEngine: @unchecked Sendable {
    private let stateURL: URL
    private let sessionsDirURL: URL
    private let profileURL: URL
    private let legacySessionsDirURL: URL
    private let legacyStateURL: URL

    let scanQueue = DispatchQueue(label: "dev.hexmoss.state-scanner", qos: .utility)

    private let decoder = JSONDecoder.hexmossEventDecoder()
    private var fileModCache: [String: Date] = [:]
    private var parsedFiles: [String: StateEvent] = [:]
    private var lastAliveSessions: [StateEvent] = []
    private var lastFallbackEvent: StateEvent?
    private var lastProfileData: Data?
    private var lastDecodedProfile: GrowthProfile?

    private var scanQueued = false
    private var pendingForceEmit = false
    private var pendingInvalidateProfile = false

    static let maxProfileBytes = 128 * 1024
    static let maxEventBytes = 64 * 1024
    static let maxDirEntriesInspected = 512
    static let maxSessionFilesPerDir = 256

    init(
        stateURL: URL,
        sessionsDirURL: URL,
        profileURL: URL,
        legacySessionsDirURL: URL,
        legacyStateURL: URL
    ) {
        self.stateURL = stateURL
        self.sessionsDirURL = sessionsDirURL
        self.profileURL = profileURL
        self.legacySessionsDirURL = legacySessionsDirURL
        self.legacyStateURL = legacyStateURL
    }

    /// Coalesces rapid filesystem events and timer ticks onto `scanQueue`.
    func scheduleScan(
        forceEmit: Bool,
        invalidateProfileCache: Bool = false,
        onSnapshot: @escaping @Sendable (StateScanSnapshot) -> Void
    ) {
        scanQueue.async { [weak self] in
            guard let self else { return }
            self.pendingForceEmit = self.pendingForceEmit || forceEmit
            self.pendingInvalidateProfile = self.pendingInvalidateProfile || invalidateProfileCache
            if self.scanQueued {
                return
            }
            self.scanQueued = true

            // Coalesce bursts arriving within the same scheduling turn before running.
            self.scanQueue.async { [weak self] in
                guard let self else { return }
                let runForce = self.pendingForceEmit
                let runInvalidate = self.pendingInvalidateProfile
                self.scanQueued = false
                self.pendingForceEmit = false
                self.pendingInvalidateProfile = false

                let snap = self.performScan(forceEmit: runForce, invalidateProfileCache: runInvalidate)
                onSnapshot(snap)
            }
        }
    }

    private func readBoundedRegularFile(atPath path: String, maxBytes: Int) -> (data: Data, modDate: Date)? {
        var lst = stat()
        guard lstat(path, &lst) == 0 else { return nil }
        guard (lst.st_mode & S_IFMT) == S_IFREG,
              lst.st_size >= 0,
              lst.st_size <= Int64(maxBytes) else {
            return nil
        }
        let modDate = Date(
            timeIntervalSince1970: TimeInterval(lst.st_mtimespec.tv_sec)
                + TimeInterval(lst.st_mtimespec.tv_nsec) / 1_000_000_000.0
        )
        let fd = open(path, O_RDONLY | O_NOFOLLOW | O_NONBLOCK)
        guard fd >= 0 else { return nil }
        defer { close(fd) }

        var fst = stat()
        guard fstat(fd, &fst) == 0,
              (fst.st_mode & S_IFMT) == S_IFREG,
              fst.st_ino == lst.st_ino,
              fst.st_dev == lst.st_dev else {
            return nil
        }
        let fh = FileHandle(fileDescriptor: fd, closeOnDealloc: false)
        guard let data = try? fh.read(upToCount: maxBytes + 1),
              data.count <= maxBytes else {
            return nil
        }
        return (data, modDate)
    }

    private func readCachedEvent(atPath path: String) -> StateEvent? {
        var lst = stat()
        guard lstat(path, &lst) == 0 else {
            fileModCache.removeValue(forKey: path)
            parsedFiles.removeValue(forKey: path)
            return nil
        }
        guard (lst.st_mode & S_IFMT) == S_IFREG,
              lst.st_size >= 0,
              lst.st_size <= Int64(Self.maxEventBytes) else {
            return nil
        }
        let modDate = Date(
            timeIntervalSince1970: TimeInterval(lst.st_mtimespec.tv_sec)
                + TimeInterval(lst.st_mtimespec.tv_nsec) / 1_000_000_000.0
        )
        if fileModCache[path] == modDate, let cached = parsedFiles[path] {
            return cached
        }
        guard let result = readBoundedRegularFile(atPath: path, maxBytes: Self.maxEventBytes),
              let ev = try? decoder.decode(StateEvent.self, from: result.data) else {
            return nil
        }
        fileModCache[path] = result.modDate
        parsedFiles[path] = ev
        return ev
    }

    /// Enumerates up to `maxSessionFilesPerDir` non-hidden `.json` paths in `dir`,
    /// stopping after `maxDirEntriesInspected` entries so pathological directories
    /// can never cause unbounded CPU or memory spikes.
    private func listJSONPathsBounded(in dir: URL) -> [String] {
        var dst = stat()
        guard lstat(dir.path, &dst) == 0, (dst.st_mode & S_IFMT) == S_IFDIR else {
            return []
        }
        guard let dirPtr = opendir(dir.path) else { return [] }
        defer { closedir(dirPtr) }

        var results: [String] = []
        results.reserveCapacity(32)
        var inspected = 0
        let base = dir.path.hasSuffix("/") ? String(dir.path.dropLast()) : dir.path

        while inspected < Self.maxDirEntriesInspected && results.count < Self.maxSessionFilesPerDir {
            guard let entPtr = readdir(dirPtr) else { break }
            inspected += 1
            let name: String = withUnsafePointer(to: entPtr.pointee.d_name) { ptr in
                ptr.withMemoryRebound(to: CChar.self, capacity: Int(MAXNAMLEN) + 1) { cstr in
                    String(cString: cstr)
                }
            }
            if name.isEmpty || name.hasPrefix(".") { continue }
            if !name.lowercased().hasSuffix(".json") { continue }
            results.append("\(base)/\(name)")
        }
        return results
    }

    private func scanProfileBounded(forceEmit: Bool, invalidateCache: Bool) -> (profile: GrowthProfile?, didChange: Bool) {
        if invalidateCache {
            lastProfileData = nil
        }
        guard let result = readBoundedRegularFile(atPath: profileURL.path, maxBytes: Self.maxProfileBytes),
              !result.data.isEmpty else {
            return (lastDecodedProfile, false)
        }
        if !forceEmit, lastProfileData == result.data {
            return (lastDecodedProfile, false)
        }
        lastProfileData = result.data
        guard let decoded = try? decoder.decode(GrowthProfile.self, from: result.data) else {
            return (lastDecodedProfile, false)
        }
        let changed = forceEmit || decoded != lastDecodedProfile
        lastDecodedProfile = decoded
        return (decoded, changed)
    }

    private static func validityBucket(for ev: StateEvent, effectiveState: BuddyState) -> Int {
        guard let updated = ev.updatedAt else { return 0 }
        let sec = updated.timeIntervalSince1970
        switch effectiveState {
        case .waitingApproval, .error:
            // Discrete urgent prompts: 1s resolution ensures refreshed approval
            // timestamps immediately extend visibility without heartbeat churn.
            return Int(floor(sec))
        case .working, .thinking, .subagentsRunning, .hatching:
            // Active heartbeats: coarse 15s bucket avoids redundant redraws while
            // refreshing well before defaultIdleAfter (45s).
            return Int(floor(sec / 15.0))
        case .idle:
            // Idle heartbeats: coarse 30s bucket avoids redraw churn while
            // refreshing well before sleepAfter (300s).
            return Int(floor(sec / 30.0))
        case .sleeping:
            return 0
        }
    }

    private static func eventSignaturePart(_ ev: StateEvent, prefix: String, now: Date) -> String {
        let (eff, stale) = ev.effectiveState(now: now)
        let bucket = validityBucket(for: ev, effectiveState: eff)
        return "\(prefix)\(ev.normalizedSourceKey)|\(ev.logicalSessionIdentity ?? "")|\(ev.sessionID ?? "")|\(ev.terminalProgram ?? "")|\(ev.terminalSessionID ?? "")|\(ev.terminalSessionIDInvalid == true)|\(ev.terminalTTY ?? "")|\(ev.terminalTTYInvalid == true)|\(ev.hostPID ?? 0)|\(ev.workspace ?? "")|\(eff.rawValue)|\(stale)|\(ev.label ?? "")|\(ev.subagentCount ?? 0)|\(bucket)"
    }

    private func performScan(forceEmit: Bool, invalidateProfileCache: Bool) -> StateScanSnapshot {
        let (decodedProfile, profileChanged) = scanProfileBounded(forceEmit: forceEmit, invalidateCache: invalidateProfileCache)

        var currentPaths = Set<String>()
        var candidates: [StateEvent] = []

        for path in listJSONPathsBounded(in: sessionsDirURL) {
            currentPaths.insert(path)
            if let ev = readCachedEvent(atPath: path), ev.isHostAlive {
                candidates.append(ev)
            }
        }

        // Read-only bounded fallback for pre-migration sessions still running without restart.
        for path in listJSONPathsBounded(in: legacySessionsDirURL) {
            currentPaths.insert(path)
            if let ev = readCachedEvent(atPath: path), ev.isHostAlive {
                candidates.append(ev)
            }
        }

        currentPaths.insert(stateURL.path)
        let primaryFB = readCachedEvent(atPath: stateURL.path).flatMap { $0.isHostAlive ? $0 : nil }
        currentPaths.insert(legacyStateURL.path)
        let legacyFB = readCachedEvent(atPath: legacyStateURL.path).flatMap { $0.isHostAlive ? $0 : nil }
        if let pfb = primaryFB { candidates.append(pfb) }
        if let lfb = legacyFB { candidates.append(lfb) }

        // Reconcile primary state, legacy fallback state, and session mirrors
        // uniformly by logical session identity and precedence BEFORE any
        // caller filters by state (such as waiting_approval). Strictly newer
        // updatedAt wins; on exact timestamp ties, canonical schema
        // (`session_key`) supersedes legacy records.
        let alive = StateEvent.mergeCanonicalSessions(candidates)

        let rawFallback: StateEvent?
        switch (primaryFB, legacyFB) {
        case let (p?, l?):
            rawFallback = StateEvent.isHigherPrecedence(l, than: p) ? l : p
        case let (p?, nil):
            rawFallback = p
        case let (nil, l?):
            rawFallback = l
        case (nil, nil):
            rawFallback = nil
        }
        // Resolve fallback against the reconciled session winner so fallbackEvent
        // never preserves an obsolete approval superseded by a newer or
        // same-timestamp canonical Stop/idle record.
        let aliveFallback: StateEvent? = rawFallback.map { fb in
            let fbKey = fb.sessionIdentityKey
            return alive.first(where: { $0.sessionIdentityKey == fbKey }) ?? fb
        }

        for key in Array(fileModCache.keys) where !currentPaths.contains(key) {
            fileModCache.removeValue(forKey: key)
            parsedFiles.removeValue(forKey: key)
        }

        let now = Date()
        var sigParts: [String] = []
        sigParts.reserveCapacity(alive.count + 1)
        for ev in alive {
            sigParts.append(Self.eventSignaturePart(ev, prefix: "", now: now))
        }
        if let af = aliveFallback {
            sigParts.append(Self.eventSignaturePart(af, prefix: "FB:", now: now))
        }
        let signature = sigParts.joined(separator: ";")
        let modelChanged = (alive != lastAliveSessions) || (aliveFallback != lastFallbackEvent)
        if modelChanged {
            lastAliveSessions = alive
            lastFallbackEvent = aliveFallback
        }

        return StateScanSnapshot(
            aliveSessions: alive,
            fallbackEvent: aliveFallback,
            signature: signature,
            modelDidChange: modelChanged,
            forceEmit: forceEmit,
            profile: decodedProfile,
            profileDidChange: profileChanged
        )
    }
}

@MainActor
final class StateWatcher {
    let stateURL: URL
    let sessionsDirURL: URL
    let profileURL: URL

    private let scanner: StateScannerEngine
    private var rootSource: DispatchSourceFileSystemObject?
    private var sessionsSource: DispatchSourceFileSystemObject?
    private var pollTimer: Timer?
    private var lastSnapshotSignature: String = ""

    private(set) var liveSessions: [StateEvent] = []
    private(set) var fallbackEvent: StateEvent?
    private(set) var profile: GrowthProfile?

    var onUpdate: (([StateEvent], StateEvent?) -> Void)?
    /// Fires when event data (e.g. heartbeat timestamp) changed without requiring a
    /// full UI redraw, keeping in-memory session models fresh.
    var onModelSync: (([StateEvent], StateEvent?) -> Void)?
    var onProfileUpdate: ((GrowthProfile) -> Void)?
    var onProfilePatchError: ((String) -> Void)?

    private let profileWriteQueue = DispatchQueue(label: "dev.hexmoss.profile-writer", qos: .userInitiated)

    init(stateURL: URL = StateWatcher.defaultStateURL()) {
        self.stateURL = stateURL
        let baseDir = stateURL.deletingLastPathComponent()
        self.sessionsDirURL = baseDir.appendingPathComponent("sessions", isDirectory: true)
        self.profileURL = StateWatcher.defaultProfileURL(baseDir: baseDir)
        let legacyBase = FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent(".cache/nyxo", isDirectory: true)
        self.scanner = StateScannerEngine(
            stateURL: stateURL,
            sessionsDirURL: sessionsDirURL,
            profileURL: profileURL,
            legacySessionsDirURL: legacyBase.appendingPathComponent("sessions", isDirectory: true),
            legacyStateURL: legacyBase.appendingPathComponent("state.json")
        )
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
        scheduleScan(forceEmit: true)

        pollTimer?.invalidate()
        let timer = Timer(timeInterval: 0.5, repeats: true) { [weak self] _ in
            Task { @MainActor in
                self?.scheduleScan(forceEmit: false)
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

    nonisolated private static let maxProfileBytes = StateScannerEngine.maxProfileBytes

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
                        self?.scheduleScan(forceEmit: true, invalidateProfileCache: true)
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
                self?.scheduleScan(forceEmit: true, invalidateProfileCache: true)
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
            queue: scanner.scanQueue
        )
        src.setEventHandler { [weak self] in
            self?.scheduleScanFromAnyQueue(forceEmit: false, invalidateProfileCache: false)
        }
        src.setCancelHandler { [fd] in
            close(fd)
        }
        src.resume()
        return src
    }

    private func scheduleScan(forceEmit: Bool, invalidateProfileCache: Bool = false) {
        scheduleScanFromAnyQueue(forceEmit: forceEmit, invalidateProfileCache: invalidateProfileCache)
    }

    nonisolated private func scheduleScanFromAnyQueue(forceEmit: Bool, invalidateProfileCache: Bool) {
        scanner.scheduleScan(forceEmit: forceEmit, invalidateProfileCache: invalidateProfileCache) { [weak self] snap in
            Task { @MainActor [weak self] in
                self?.applySnapshot(snap)
            }
        }
    }

    private func applySnapshot(_ snap: StateScanSnapshot) {
        if let decoded = snap.profile, snap.profileDidChange || snap.forceEmit || decoded != profile {
            profile = decoded
            onProfileUpdate?(decoded)
        }
        liveSessions = snap.aliveSessions
        fallbackEvent = snap.fallbackEvent
        if snap.forceEmit || snap.signature != lastSnapshotSignature {
            lastSnapshotSignature = snap.signature
            onUpdate?(snap.aliveSessions, snap.fallbackEvent)
        } else if snap.modelDidChange {
            onModelSync?(snap.aliveSessions, snap.fallbackEvent)
        }
    }
}
