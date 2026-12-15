import AppKit
import CoreGraphics
import Foundation

struct ITermVisibleSession: Equatable, Sendable {
    let uuid: String
    let tty: String
    let cols: Int
    let rows: Int
}

struct ITermVisibleTab: Equatable, Sendable {
    let windowID: CGWindowID
    let activeSessionID: String
    let sessions: [ITermVisibleSession]
}

struct TextAvoidanceResult: Equatable, Sendable {
    let slotIndex: Int         // 0 = resting position, >0 = dodged slot
    let insetRight: CGFloat    // computed AppKit right inset inside pane frame
    let insetBottom: CGFloat   // computed AppKit bottom inset inside pane frame
    let slidHorizontally: Bool // true when glided right out of a dense paragraph into clear right margin
    let ghostFade: Bool        // true only when both current column AND right margin are full of text
}

struct AnchorTarget: Equatable {
    let windowID: CGWindowID
    let ownerName: String
    let ownerPID: pid_t
    let windowFrame: NSRect
    let anchorFrame: NSRect // exact Pane rect for iTerm2 splits, or windowFrame otherwise
    let matchedSession: StateEvent?
    let matchedITermUUID: String?
    let isITerm: Bool
    let isOccludedAtDefaultCorner: Bool
    let needsZOrderSync: Bool
}

enum ITermBridgeStatus: Equatable {
    case idle
    case connected
    case denied
    case unavailable
}

/// Runs an AppleScript inside a short-lived `/usr/bin/osascript` child process
/// (whose own main thread executes AppleScript, avoiding Apple's main-thread-only
/// `NSAppleScript` constraint inside Hexmoss.app while keeping UI 100% non-blocking).
private func runIsolatedOSAScript(_ source: String, timeoutSeconds: Double = 2.5) -> (stdout: String?, stderr: String, exitCode: Int32, timedOut: Bool) {
    let proc = Process()
    proc.executableURL = URL(fileURLWithPath: "/usr/bin/osascript")
    proc.arguments = ["-"]

    let inPipe = Pipe()
    let outPipe = Pipe()
    let errPipe = Pipe()
    proc.standardInput = inPipe
    proc.standardOutput = outPipe
    proc.standardError = errPipe

    let doneSem = DispatchSemaphore(value: 0)
    proc.terminationHandler = { _ in
        doneSem.signal()
    }

    do {
        try proc.run()
    } catch {
        return (nil, error.localizedDescription, -1, false)
    }

    if let data = source.data(using: .utf8) {
        try? inPipe.fileHandleForWriting.write(contentsOf: data)
    }
    try? inPipe.fileHandleForWriting.close()

    final class PipeCaptureBox: @unchecked Sendable {
        private let lock = NSLock()
        private var outData = Data()
        private var errData = Data()

        func setOut(_ data: Data) {
            lock.lock()
            outData = data
            lock.unlock()
        }

        func setErr(_ data: Data) {
            lock.lock()
            errData = data
            lock.unlock()
        }

        func snapshot() -> (Data, Data) {
            lock.lock()
            defer { lock.unlock() }
            return (outData, errData)
        }
    }

    let box = PipeCaptureBox()
    let readGroup = DispatchGroup()
    readGroup.enter()
    DispatchQueue.global(qos: .utility).async {
        box.setOut(outPipe.fileHandleForReading.readDataToEndOfFile())
        readGroup.leave()
    }
    readGroup.enter()
    DispatchQueue.global(qos: .utility).async {
        box.setErr(errPipe.fileHandleForReading.readDataToEndOfFile())
        readGroup.leave()
    }

    let waitResult = doneSem.wait(timeout: .now() + timeoutSeconds)
    if waitResult == .timedOut {
        if proc.isRunning {
            proc.terminate()
        }
        _ = doneSem.wait(timeout: .now() + 0.5)
        try? outPipe.fileHandleForReading.close()
        try? errPipe.fileHandleForReading.close()
        _ = readGroup.wait(timeout: .now() + 0.3)
        return (nil, "osascript timeout", -1, true)
    }

    let pipeWait = readGroup.wait(timeout: .now() + 1.0)
    guard pipeWait == .success else {
        try? outPipe.fileHandleForReading.close()
        try? errPipe.fileHandleForReading.close()
        return (nil, "osascript pipe read timeout", -1, true)
    }
    let (outData, errData) = box.snapshot()
    let outStr = String(data: outData, encoding: .utf8)
    let errStr = String(data: errData, encoding: .utf8) ?? ""
    return (outStr, errStr, proc.terminationStatus, false)
}

/// Single synchronized source of truth for iTerm2 Automation authorization &
/// generation across ALL background AppleScript queues (`query`, `selectSession`,
/// and `ITermTextDodgeScanner.scan`). A `-1743` denial or opt-in toggle from ANY
/// queue immediately blocks new executions and invalidates queued tasks everywhere.
private final class ITermAuthorizationGate: @unchecked Sendable {
    private let lock = NSLock()
    private var enabled = false
    private var denied = false
    private var generation: UInt64 = 0

    func setEnabled(_ value: Bool) {
        lock.lock()
        enabled = value
        generation &+= 1
        if value {
            denied = false
        }
        lock.unlock()
    }

    func resetDenied() {
        lock.lock()
        denied = false
        generation &+= 1
        lock.unlock()
    }

    func acquireTicket() -> (allowed: Bool, denied: Bool, generation: UInt64) {
        lock.lock()
        defer { lock.unlock() }
        return (enabled && !denied, denied, generation)
    }

    func isValid(generation gen: UInt64) -> (valid: Bool, enabled: Bool, denied: Bool, currentGeneration: UInt64) {
        lock.lock()
        defer { lock.unlock() }
        return (enabled && !denied && generation == gen, enabled, denied, generation)
    }

    /// Re-verifies on `@MainActor` right before applying a successful result that
    /// `gen` is STILL the active, enabled, non-denied generation.
    func isActiveSuccess(generation gen: UInt64) -> Bool {
        lock.lock()
        defer { lock.unlock() }
        return enabled && !denied && generation == gen
    }

    /// Re-verifies on `@MainActor` right before applying `.denied` UI state that
    /// `deniedGen` is STILL the active, enabled, denied generation (not superseded
    /// by a subsequent toggle off/on or explicit user retry).
    func isActiveDenial(deniedGeneration deniedGen: UInt64) -> Bool {
        lock.lock()
        defer { lock.unlock() }
        return enabled && denied && generation == deniedGen
    }

    /// Records a `-1743` denial from any queue, bumping `generation` so all queued
    /// tasks across every queue are invalidated immediately. Returns the resulting
    /// denied generation token iff this denial belonged to the active generation.
    func recordDenied(forGeneration gen: UInt64) -> UInt64? {
        lock.lock()
        defer { lock.unlock() }
        guard enabled, generation == gen else {
            return nil
        }
        denied = true
        generation &+= 1
        return generation
    }

    static func isAuthorizationDeniedStderr(_ stderr: String) -> Bool {
        stderr.contains("-1743") || stderr.localizedCaseInsensitiveContains("not authorized to send Apple events")
    }
}

/// Queries active iTerm2 windows and visible tab/pane layout off the main thread
/// using isolated `/usr/bin/osascript` with pre-enqueue coalescing, shared
/// authorization/generation guards, and strict ASCII identifier validation.
private final class ITermScriptRunner: @unchecked Sendable {
    enum ValidatedIdentifier: Equatable, Sendable {
        case absent
        case valid(String)
        case invalid
    }

    enum SelectSessionResult: Equatable, Sendable {
        case focused
        case notFound
        case denied
        case cancelled
    }

    private let authGate: ITermAuthorizationGate
    private let queue = DispatchQueue(label: "dev.hexmoss.iterm-bridge", qos: .utility)
    private let inFlightLock = NSLock()
    private var inFlight = false

    init(authGate: ITermAuthorizationGate) {
        self.authGate = authGate
    }

    private static let scriptSource = """
    tell application "iTerm2"
      set out to ""
      repeat with w in windows
        set wid to id of w
        set ct to current tab of w
        set cs to unique ID of current session of ct
        set sids to ""
        repeat with s in sessions of ct
          set sids to sids & (unique ID of s) & "|" & (tty of s) & "|" & (columns of s as text) & "|" & (rows of s as text) & ","
        end repeat
        set out to out & wid & "\t" & cs & "\t" & sids & linefeed
      end repeat
      return out
    end tell
    """

    private static func isASCIIAlphaNum(_ scalar: UnicodeScalar) -> Bool {
        let v = scalar.value
        return (v >= 0x30 && v <= 0x39) || (v >= 0x41 && v <= 0x5A) || (v >= 0x61 && v <= 0x7A)
    }

    /// Strict whole-string ASCII validation for iTerm2 session unique IDs.
    /// Rejects malformed non-empty strings rather than stripping characters.
    static func validateSessionUUID(_ raw: String?) -> ValidatedIdentifier {
        guard let raw, !raw.isEmpty else { return .absent }
        let scalars = Array(raw.unicodeScalars)
        guard scalars.count <= 96, let first = scalars.first, isASCIIAlphaNum(first) else {
            return .invalid
        }
        for s in scalars {
            let v = s.value
            let ok = isASCIIAlphaNum(s) || v == 0x2D || v == 0x5F || v == 0x2E || v == 0x3A // - _ . :
            if !ok { return .invalid }
        }
        return .valid(raw)
    }

    /// Strict whole-string ASCII validation for macOS `/dev/tty*` device paths.
    /// Rejects whitespace, relative segments, non-ASCII, or bare non-device strings.
    static func validateSessionTTY(_ raw: String?) -> ValidatedIdentifier {
        guard let raw, !raw.isEmpty else { return .absent }
        guard raw.hasPrefix("/dev/tty"), !raw.contains("..") else { return .invalid }
        let suffix = raw.dropFirst("/dev/tty".count)
        let scalars = Array(suffix.unicodeScalars)
        guard !scalars.isEmpty, scalars.count <= 32 else { return .invalid }
        for s in scalars {
            let v = s.value
            let ok = isASCIIAlphaNum(s) || v == 0x2D || v == 0x5F || v == 0x2E // - _ .
            if !ok { return .invalid }
        }
        return .valid(raw)
    }

    func query(completion: @escaping @Sendable ([CGWindowID: ITermVisibleTab], ITermBridgeStatus, UInt64) -> Void) {
        let ticket = authGate.acquireTicket()
        guard ticket.allowed else {
            completion([:], ticket.denied ? .denied : .idle, ticket.generation)
            return
        }
        inFlightLock.lock()
        if inFlight {
            inFlightLock.unlock()
            return
        }
        inFlight = true
        inFlightLock.unlock()
        let gen = ticket.generation

        queue.async {
            defer {
                self.inFlightLock.lock()
                self.inFlight = false
                self.inFlightLock.unlock()
            }

            let pre = self.authGate.isValid(generation: gen)
            guard pre.valid else {
                if pre.enabled && pre.denied {
                    completion([:], .denied, pre.currentGeneration)
                }
                return
            }

            let res = runIsolatedOSAScript(Self.scriptSource, timeoutSeconds: 2.5)
            guard !res.timedOut, res.exitCode == 0, let raw = res.stdout else {
                if ITermAuthorizationGate.isAuthorizationDeniedStderr(res.stderr) {
                    if let deniedGen = self.authGate.recordDenied(forGeneration: gen) {
                        completion([:], .denied, deniedGen)
                    }
                } else if self.authGate.isValid(generation: gen).valid {
                    completion([:], .unavailable, gen)
                }
                return
            }

            guard self.authGate.isValid(generation: gen).valid else { return }

            var result: [CGWindowID: ITermVisibleTab] = [:]
            for line in raw.split(separator: "\n") {
                let cols = line.split(separator: "\t", omittingEmptySubsequences: false)
                guard cols.count >= 3, let widInt = UInt32(cols[0]) else { continue }
                let wid = CGWindowID(widInt)
                let activeUUID = String(cols[1]).trimmingCharacters(in: .whitespacesAndNewlines)
                var sessions: [ITermVisibleSession] = []
                for token in cols[2].split(separator: ",") {
                    let parts = token.split(separator: "|", omittingEmptySubsequences: false)
                    let uuid = parts.count > 0 ? String(parts[0]).trimmingCharacters(in: .whitespacesAndNewlines) : ""
                    let tty = parts.count > 1 ? String(parts[1]).trimmingCharacters(in: .whitespacesAndNewlines) : ""
                    let sc = parts.count > 2 ? (Int(parts[2]) ?? 0) : 0
                    let sr = parts.count > 3 ? (Int(parts[3]) ?? 0) : 0
                    if !uuid.isEmpty || !tty.isEmpty {
                        sessions.append(ITermVisibleSession(uuid: uuid, tty: tty, cols: sc, rows: sr))
                    }
                }
                result[wid] = ITermVisibleTab(windowID: wid, activeSessionID: activeUUID, sessions: sessions)
            }
            completion(result, .connected, gen)
        }
    }

    /// Selects a specific iTerm2 window/tab/pane off the main thread using isolated
    /// `/usr/bin/osascript`. Validates every non-empty identifier as a whole ASCII
    /// string, enforces strict UUID-only precedence when a UUID is provided (never
    /// allowing a reused TTY to hijack focus), and re-checks synchronized enabled,
    /// denied, and generation state immediately before, after, and on `@MainActor`.
    func selectSession(uuid: String?, tty: String?, completion: @escaping @Sendable (SelectSessionResult, UInt64) -> Void) {
        let parsedUUID = Self.validateSessionUUID(uuid)
        let parsedTTY = Self.validateSessionTTY(tty)
        guard parsedUUID != .invalid, parsedTTY != .invalid else {
            completion(.cancelled, 0)
            return
        }

        let script: String
        switch (parsedUUID, parsedTTY) {
        case (.valid(let safeUUID), _):
            script = """
            tell application "iTerm2"
              repeat with w in windows
                repeat with t in tabs of w
                  repeat with s in sessions of t
                    if (unique ID of s) is "\(safeUUID)" then
                      select t
                      select s
                      select w
                      activate
                      return "OK"
                    end if
                  end repeat
                end repeat
              end repeat
              return "NOT_FOUND"
            end tell
            """
        case (.absent, .valid(let safeTTY)):
            script = """
            tell application "iTerm2"
              repeat with w in windows
                repeat with t in tabs of w
                  repeat with s in sessions of t
                    if (tty of s) is "\(safeTTY)" then
                      select t
                      select s
                      select w
                      activate
                      return "OK"
                    end if
                  end repeat
                end repeat
              end repeat
              return "NOT_FOUND"
            end tell
            """
        default:
            completion(.cancelled, 0)
            return
        }

        let ticket = authGate.acquireTicket()
        guard ticket.allowed else {
            completion(ticket.denied ? .denied : .cancelled, ticket.generation)
            return
        }
        let gen = ticket.generation

        queue.async {
            let pre = self.authGate.isValid(generation: gen)
            guard pre.valid else {
                completion(pre.denied ? .denied : .cancelled, pre.currentGeneration)
                return
            }

            let res = runIsolatedOSAScript(script, timeoutSeconds: 2.0)
            guard !res.timedOut, res.exitCode == 0,
                  let out = res.stdout?.trimmingCharacters(in: .whitespacesAndNewlines),
                  out == "OK" else {
                if ITermAuthorizationGate.isAuthorizationDeniedStderr(res.stderr) {
                    if let deniedGen = self.authGate.recordDenied(forGeneration: gen) {
                        completion(.denied, deniedGen)
                    } else {
                        completion(.cancelled, gen)
                    }
                    return
                }
                completion(self.authGate.isValid(generation: gen).valid ? .notFound : .cancelled, gen)
                return
            }

            completion(self.authGate.isValid(generation: gen).valid ? .focused : .cancelled, gen)
        }
    }
}

/// Low-frequency background scanner that inspects visible iTerm2 screen lines
/// in-memory (zero Screen Recording permission, never logs or stores text) and
/// picks a clear right-margin slot—or triggers ghost-fade when full-width code
/// fills the entire right edge.
private final class ITermTextDodgeScanner: @unchecked Sendable {
    private let authGate: ITermAuthorizationGate
    private let queue = DispatchQueue(label: "dev.hexmoss.text-dodge", qos: .utility)
    private let stateLock = NSLock()
    private var inFlight = false
    private var lastSlot: Int = 0
    private var lastSlotSwitchAt: Date = .distantPast
    private var nextAllowedScanAt: Date = .distantPast

    init(authGate: ITermAuthorizationGate) {
        self.authGate = authGate
    }

    private func buildScriptSource(targetSID: String?) -> String? {
        switch ITermScriptRunner.validateSessionUUID(targetSID) {
        case .invalid:
            return nil
        case .absent:
            return """
            tell application "iTerm2"
              if (count of windows) is 0 then return ""
              set s to current session of current tab of front window
              set c to columns of s
              set r to rows of s
              set sid to unique ID of s
              set txt to text of s
              return sid & "\t" & (c as text) & "\t" & (r as text) & linefeed & txt
            end tell
            """
        case .valid(let escaped):
            return """
            tell application "iTerm2"
              if (count of windows) is 0 then return ""
              set ct to current tab of front window
              set picked to missing value
              repeat with s in sessions of ct
                if (unique ID of s) is "\(escaped)" then
                  set picked to s
                  exit repeat
                end if
              end repeat
              if picked is missing value then return ""
              set c to columns of picked
              set r to rows of picked
              set sid to unique ID of picked
              set txt to text of picked
              return sid & "\t" & (c as text) & "\t" & (r as text) & linefeed & txt
            end tell
            """
        }
    }

    func reset() {
        stateLock.lock()
        nextAllowedScanAt = .distantPast
        stateLock.unlock()
        queue.async {
            self.lastSlot = 0
            self.lastSlotSwitchAt = .distantPast
        }
    }

    func scan(
        expectedSessionUUID: String?,
        paneSize: CGSize,
        petSize: CGSize,
        preferredRightInset: CGFloat,
        preferredBottomInset: CGFloat,
        forceNow: Bool = false,
        completion: @escaping @Sendable (TextAvoidanceResult?, TextTerrainMap?, Bool, UInt64) -> Void
    ) {
        guard let scriptSrc = buildScriptSource(targetSID: expectedSessionUUID) else {
            return
        }
        let ticket = authGate.acquireTicket()
        guard ticket.allowed else {
            if ticket.denied {
                completion(nil, nil, true, ticket.generation)
            }
            return
        }
        let now = Date()
        stateLock.lock()
        if inFlight || (!forceNow && now < nextAllowedScanAt) {
            stateLock.unlock()
            return
        }
        inFlight = true
        stateLock.unlock()
        let gen = ticket.generation

        queue.async {
            defer {
                self.stateLock.lock()
                self.inFlight = false
                self.stateLock.unlock()
            }

            let pre = self.authGate.isValid(generation: gen)
            guard pre.valid else {
                if pre.enabled && pre.denied {
                    completion(nil, nil, true, pre.currentGeneration)
                }
                return
            }

            let t0 = CFAbsoluteTimeGetCurrent()
            let res = runIsolatedOSAScript(scriptSrc, timeoutSeconds: 2.5)
            let elapsedMs = (CFAbsoluteTimeGetCurrent() - t0) * 1000.0
            let nextAt: Date
            if res.timedOut || elapsedMs > 2500 {
                nextAt = Date().addingTimeInterval(3.0)
            } else if elapsedMs > 1000 {
                nextAt = Date().addingTimeInterval(1.6)
            } else {
                nextAt = Date().addingTimeInterval(0.85)
            }
            self.stateLock.lock()
            self.nextAllowedScanAt = nextAt
            self.stateLock.unlock()

            if ITermAuthorizationGate.isAuthorizationDeniedStderr(res.stderr) {
                if let deniedGen = self.authGate.recordDenied(forGeneration: gen) {
                    completion(nil, nil, true, deniedGen)
                }
                return
            }

            guard self.authGate.isValid(generation: gen).valid else { return }

            let finish: (TextAvoidanceResult?, TextTerrainMap?) -> Void = { dec, ter in
                completion(dec, ter, false, gen)
            }

            guard !res.timedOut, res.exitCode == 0, let raw = res.stdout, !raw.isEmpty else {
                finish(nil, nil)
                return
            }

            guard let nl = raw.firstIndex(of: "\n") else {
                finish(nil, nil)
                return
            }
            let header = raw[..<nl].split(separator: "\t")
            guard header.count >= 3,
                  let cols = Int(header[1]), cols >= 30,
                  let rows = Int(header[2]), rows >= 10 else {
                finish(nil, nil)
                return
            }
            let sid = String(header[0])
            if let exp = expectedSessionUUID, !exp.isEmpty, sid.caseInsensitiveCompare(exp) != .orderedSame {
                finish(nil, nil)
                return
            }

            let body = raw[raw.index(after: nl)...]
            let allLines = body.split(separator: "\n", omittingEmptySubsequences: false)
            let startIdx = max(0, allLines.count - rows)
            let visibleLines = Array(allLines[startIdx...])
            let terrainMap = TextTerrainMap.parse(
                visibleLines: visibleLines,
                cols: cols,
                rows: rows,
                paneSize: paneSize,
                petSize: petSize,
                preferredRightInset: preferredRightInset,
                preferredBottomInset: preferredBottomInset
            )
            let widths = terrainMap.lineWidths

            let usableTopChrome: CGFloat = 46
            let innerH = max(120, paneSize.height - usableTopChrome)
            let charW = max(5.0, paneSize.width / CGFloat(cols))
            let charH = max(10.0, innerH / CGFloat(rows))
            let petRows = max(3, Int(ceil(petSize.height / charH)))

            // Full-pane vertical candidate insets: slot 0 is the user's resting bottom inset,
            // slots 1..6 cover the entire vertical span (both below and above resting inset).
            let minInsetBottom: CGFloat = 78
            let maxInsetBottom = max(minInsetBottom, paneSize.height - petSize.height - 44)
            let fullSpan = max(0, maxInsetBottom - minInsetBottom)
            let slotInsets: [CGFloat] = [
                min(max(preferredBottomInset, minInsetBottom), maxInsetBottom),
                minInsetBottom,
                minInsetBottom + fullSpan * 0.22,
                minInsetBottom + fullSpan * 0.44,
                minInsetBottom + fullSpan * 0.66,
                minInsetBottom + fullSpan * 0.84,
                maxInsetBottom,
            ]

            func rectIsClear(rightInset: CGFloat, bottomInset: CGFloat) -> Bool {
                let petRightPx = max(petSize.width, paneSize.width - rightInset)
                let petLeftPx = max(0, petRightPx - petSize.width)
                let safeColThreshold = max(4, Int(floor(petLeftPx / charW)) - 1)

                let rowsFromBottom = Int(floor(bottomInset / charH))
                let endRow = max(1, min(widths.count, rows - rowsFromBottom))
                let startRow = max(0, endRow - petRows)
                guard startRow < endRow else { return true }
                for r in startRow..<endRow {
                    if widths[r] > safeColThreshold {
                        return false
                    }
                }
                return true
            }

            // 1. Check resting slot (preferredRightInset, preferredBottomInset).
            let clearCurrentCol = slotInsets.map { rectIsClear(rightInset: preferredRightInset, bottomInset: $0) }
            let cur = min(max(0, self.lastSlot), slotInsets.count - 1)

            if clearCurrentCol[0] && (cur == 0 || forceNow || now.timeIntervalSince(self.lastSlotSwitchAt) >= 1.4) {
                if cur != 0 {
                    self.lastSlot = 0
                    self.lastSlotSwitchAt = now
                }
                finish(TextAvoidanceResult(
                    slotIndex: 0,
                    insetRight: floor(preferredRightInset),
                    insetBottom: floor(slotInsets[0]),
                    slidHorizontally: false,
                    ghostFade: false
                ), terrainMap)
                return
            }

            // 2. Stay put if currently holding a clear vertical slot at user's column.
            if clearCurrentCol[cur] {
                finish(TextAvoidanceResult(
                    slotIndex: cur,
                    insetRight: floor(preferredRightInset),
                    insetBottom: floor(slotInsets[cur]),
                    slidHorizontally: false,
                    ghostFade: false
                ), terrainMap)
                return
            }

            // 3. Vertical glide: pick nearest clear vertical pocket at current column (minimizes vertical travel).
            let verticalCandidates = (0..<slotInsets.count).filter { clearCurrentCol[$0] }
            if let best = verticalCandidates.min(by: { abs(slotInsets[$0] - slotInsets[cur]) < abs(slotInsets[$1] - slotInsets[cur]) }) {
                if forceNow || now.timeIntervalSince(self.lastSlotSwitchAt) >= 0.8 {
                    self.lastSlot = best
                    self.lastSlotSwitchAt = now
                    finish(TextAvoidanceResult(
                        slotIndex: best,
                        insetRight: floor(preferredRightInset),
                        insetBottom: floor(slotInsets[best]),
                        slidHorizontally: false,
                        ghostFade: false
                    ), terrainMap)
                } else {
                    finish(TextAvoidanceResult(
                        slotIndex: cur,
                        insetRight: floor(preferredRightInset),
                        insetBottom: floor(slotInsets[cur]),
                        slidHorizontally: false,
                        ghostFade: false
                    ), terrainMap)
                }
                return
            }

            // 4. Horizontal glide: if current column is completely filled with text (e.g. dragged onto
            // a paragraph), check the clean right-hand margin (rightInset = 24pt) before giving up to ghost fade!
            let safeRightMargin: CGFloat = 24
            if preferredRightInset > safeRightMargin + 16 {
                let clearRightCol = slotInsets.map { rectIsClear(rightInset: safeRightMargin, bottomInset: $0) }
                // Prefer gliding straight right at the exact same height first; otherwise nearest clear pocket on right.
                if clearRightCol[0] {
                    self.lastSlot = 0
                    self.lastSlotSwitchAt = now
                    finish(TextAvoidanceResult(
                        slotIndex: 1,
                        insetRight: safeRightMargin,
                        insetBottom: floor(slotInsets[0]),
                        slidHorizontally: true,
                        ghostFade: false
                    ), terrainMap)
                    return
                }
                let rightCandidates = (0..<slotInsets.count).filter { clearRightCol[$0] }
                if let bestR = rightCandidates.min(by: { abs(slotInsets[$0] - slotInsets[0]) < abs(slotInsets[$1] - slotInsets[0]) }) {
                    self.lastSlot = bestR
                    self.lastSlotSwitchAt = now
                    finish(TextAvoidanceResult(
                        slotIndex: max(1, bestR),
                        insetRight: safeRightMargin,
                        insetBottom: floor(slotInsets[bestR]),
                        slidHorizontally: true,
                        ghostFade: false
                    ), terrainMap)
                    return
                }
            }

            // 5. Full-width screen saturation: every pocket in both columns collides -> ghost fade 18% + click-through!
            finish(TextAvoidanceResult(
                slotIndex: cur,
                insetRight: floor(preferredRightInset),
                insetBottom: floor(slotInsets[cur]),
                slidHorizontally: false,
                ghostFade: true
            ), terrainMap)
        }
    }

    private static func displayWidth(of line: Substring) -> Int {
        // Trim trailing whitespace so blank padding never registers as text.
        var end = line.endIndex
        while end > line.startIndex {
            let prev = line.index(before: end)
            let ch = line[prev]
            if ch == " " || ch == "\t" || ch == "\r" {
                end = prev
            } else {
                break
            }
        }
        var width = 0
        for scalar in line[..<end].unicodeScalars {
            let v = scalar.value
            if v < 0x20 || v == 0x7F { continue }
            if (v >= 0x1100 && v <= 0x115F) ||
                (v >= 0x2E80 && v <= 0xA4CF) ||
                (v >= 0xAC00 && v <= 0xD7A3) ||
                (v >= 0xF900 && v <= 0xFAFF) ||
                (v >= 0xFE10 && v <= 0xFE6F) ||
                (v >= 0xFF00 && v <= 0xFF60) ||
                (v >= 0x1F300 && v <= 0x1FAFF) {
                width += 2
            } else {
                width += 1
            }
        }
        return width
    }
}

@MainActor
final class WindowTracker {
    private static let agyTitlePrefixes = ["· agy", "✦ agy", "⚡ agy", "◈ agy", "✕ agy"]

    private let authGate: ITermAuthorizationGate
    private let itermRunner: ITermScriptRunner
    private let textScanner: ITermTextDodgeScanner
    private var itermTabs: [CGWindowID: ITermVisibleTab] = [:]
    private(set) var itermStatus: ITermBridgeStatus = .idle

    init() {
        let gate = ITermAuthorizationGate()
        self.authGate = gate
        self.itermRunner = ITermScriptRunner(authGate: gate)
        self.textScanner = ITermTextDodgeScanner(authGate: gate)
    }

    private var geomTimer: Timer?
    private var itermTimer: Timer?
    private var textTimer: Timer?
    private var isStarted: Bool = false
    private var currentInterval: TimeInterval = 0.25
    private var boostUntil: Date = .distantPast
    private var lastTrackedRect: NSRect = .zero
    private var lastTrackedWID: CGWindowID = 0

    var sessionsProvider: (() -> ([StateEvent], StateEvent?))?
    var petSizeProvider: (() -> CGSize)?
    var preferredRightInsetProvider: (() -> CGFloat)?
    var preferredBottomInsetProvider: (() -> CGFloat)?
    var allowPreviewAnchor: Bool = false
    var occlusionSyncEnabled: Bool = true
    var isAttachedMode: Bool = true {
        didSet {
            if !isAttachedMode {
                clearTextScanState()
            }
        }
    }
    var itermAutomationEnabled: Bool = false {
        didSet {
            guard itermAutomationEnabled != oldValue else { return }
            authGate.setEnabled(itermAutomationEnabled)
            if !itermAutomationEnabled {
                stopITermAutomationTimers()
                let hadStatus = (itermStatus != .idle)
                itermStatus = .idle
                itermTabs = [:]
                clearTextScanState()
                if hadStatus {
                    onStatusChanged?(.idle)
                }
                if isStarted {
                    tickGeometry(forceEmit: true)
                }
            } else {
                itermStatus = .idle
                if isStarted {
                    startITermAutomationTimers()
                    refreshITermTabsIfRunning()
                    tickGeometry(forceEmit: true)
                }
            }
        }
    }
    var textAvoidanceEnabled: Bool = true {
        didSet {
            if !textAvoidanceEnabled {
                clearTextScanState()
            } else if itermAutomationEnabled {
                triggerImmediateTextScan()
            }
        }
    }

    var onTargetChanged: ((AnchorTarget?) -> Void)?
    var onStatusChanged: ((ITermBridgeStatus) -> Void)?
    var onTextAvoidanceChanged: ((TextAvoidanceResult?) -> Void)?
    var onTerrainUpdated: ((TextTerrainMap?) -> Void)?

    private var lastEmittedTarget: AnchorTarget?
    private var lastTextDecision: TextAvoidanceResult?
    private var lastTerrainMap: TextTerrainMap?
    private var textScanEpoch: UInt64 = 0

    func start() {
        isStarted = true
        scheduleGeomTimer(interval: 0.25)

        if itermAutomationEnabled {
            startITermAutomationTimers()
            refreshITermTabsIfRunning()
        } else {
            stopITermAutomationTimers()
        }
        tickGeometry(forceEmit: true)
    }

    func stop() {
        isStarted = false
        geomTimer?.invalidate()
        geomTimer = nil
        stopITermAutomationTimers()
    }

    private func startITermAutomationTimers() {
        itermTimer?.invalidate()
        let it = Timer(timeInterval: 0.85, repeats: true) { [weak self] _ in
            Task { @MainActor in
                self?.refreshITermTabsIfRunning()
            }
        }
        RunLoop.main.add(it, forMode: .common)
        itermTimer = it

        textTimer?.invalidate()
        let tt = Timer(timeInterval: 1.0, repeats: true) { [weak self] _ in
            Task { @MainActor in
                self?.runTextAvoidanceScanIfEligible(forceNow: false)
            }
        }
        RunLoop.main.add(tt, forMode: .common)
        textTimer = tt
    }

    private func stopITermAutomationTimers() {
        itermTimer?.invalidate()
        itermTimer = nil
        textTimer?.invalidate()
        textTimer = nil
    }

    private func clearTextScanState() {
        textScanEpoch &+= 1
        textScanner.reset()
        if lastTextDecision != nil {
            lastTextDecision = nil
            onTextAvoidanceChanged?(nil)
        }
        if lastTerrainMap != nil {
            lastTerrainMap = nil
            onTerrainUpdated?(nil)
        }
    }

    func triggerImmediateRefresh() {
        if itermAutomationEnabled {
            refreshITermTabsIfRunning()
        }
        tickGeometry(forceEmit: true)
    }

    func triggerImmediateTextScan() {
        guard itermAutomationEnabled else { return }
        runTextAvoidanceScanIfEligible(forceNow: true)
    }

    func retryITermAutomation() {
        guard itermAutomationEnabled else { return }
        authGate.resetDenied()
        itermStatus = .idle
        refreshITermTabsIfRunning()
    }

    private func handleAutomationDenied() {
        guard itermAutomationEnabled else { return }
        let changed = (itermStatus != .denied)
        itermStatus = .denied
        itermTabs = [:]
        clearTextScanState()
        if changed {
            onStatusChanged?(.denied)
        }
    }

    func resetTextDodgeSlot() {
        textScanner.reset()
        lastTextDecision = nil
        onTextAvoidanceChanged?(nil)
    }

    private func scheduleGeomTimer(interval: TimeInterval) {
        if geomTimer != nil && abs(currentInterval - interval) < 0.005 {
            return
        }
        currentInterval = interval
        geomTimer?.invalidate()
        let timer = Timer(timeInterval: interval, repeats: true) { [weak self] _ in
            Task { @MainActor in
                self?.tickGeometry(forceEmit: false)
            }
        }
        RunLoop.main.add(timer, forMode: .common)
        geomTimer = timer
    }

    private func isITermRunning() -> Bool {
        !NSRunningApplication.runningApplications(withBundleIdentifier: "com.googlecode.iterm2").isEmpty
    }

    /// Best-effort jump to an exact iTerm2 window/tab/pane ONLY when the user has
    /// explicitly enabled `itermAutomationEnabled` and Automation is not denied.
    func focusITermSession(for ev: StateEvent, completion: @escaping @MainActor (Bool) -> Void) {
        guard ev.terminalSessionIDInvalid != true, ev.terminalTTYInvalid != true else {
            completion(false)
            return
        }
        focusITermSession(uuid: ev.terminalSessionID, tty: ev.terminalTTY, completion: completion)
    }

    func focusITermSession(uuid: String?, tty: String?, completion: @escaping @MainActor (Bool) -> Void) {
        guard itermAutomationEnabled, itermStatus != .denied, isITermRunning() else {
            completion(false)
            return
        }
        itermRunner.selectSession(uuid: uuid, tty: tty) { [weak self] result, resultGen in
            Task { @MainActor [weak self] in
                guard let self else {
                    completion(false)
                    return
                }
                switch result {
                case .denied:
                    if self.authGate.isActiveDenial(deniedGeneration: resultGen) {
                        self.handleAutomationDenied()
                    }
                    completion(false)
                case .focused:
                    let ok = self.itermAutomationEnabled
                        && self.itermStatus != .denied
                        && self.authGate.isActiveSuccess(generation: resultGen)
                    completion(ok)
                case .notFound, .cancelled:
                    completion(false)
                }
            }
        }
    }

    private func isITermFrontmost() -> Bool {
        NSWorkspace.shared.frontmostApplication?.bundleIdentifier == "com.googlecode.iterm2"
    }

    private func hasRelevantITermWork() -> Bool {
        if allowPreviewAnchor { return true }
        if lastEmittedTarget?.isITerm == true, lastEmittedTarget?.matchedSession?.rawEvent == "window_title" {
            return true
        }
        let (sessions, fallback) = sessionsProvider?() ?? ([], nil)
        var all = sessions
        if let fb = fallback { all.append(fb) }
        return all.contains { ev in
            guard let prog = ev.terminalProgram?.trimmingCharacters(in: .whitespacesAndNewlines), !prog.isEmpty else {
                return true
            }
            return prog.lowercased().contains("iterm")
        }
    }

    private func refreshITermTabsIfRunning() {
        guard itermAutomationEnabled, isAttachedMode, itermStatus != .denied else { return }
        guard isITermRunning() else {
            if !itermTabs.isEmpty {
                itermTabs = [:]
                tickGeometry(forceEmit: false)
            }
            return
        }
        guard hasRelevantITermWork() else {
            if !itermTabs.isEmpty {
                itermTabs = [:]
                tickGeometry(forceEmit: false)
            }
            return
        }
        // Never invoke osascript when iTerm2 is in the background; keep cached tabs
        // until the user switches back to iTerm2 (didActivate triggers immediate refresh).
        guard isITermFrontmost() else { return }

        itermRunner.query { [weak self] tabs, status, resultGen in
            Task { @MainActor in
                guard let self = self, self.itermAutomationEnabled else { return }
                if status == .denied {
                    guard self.authGate.isActiveDenial(deniedGeneration: resultGen) else { return }
                    self.handleAutomationDenied()
                    return
                }
                guard self.authGate.isActiveSuccess(generation: resultGen) else { return }
                let statusChanged = (self.itermStatus != status)
                let tabsChanged = (self.itermTabs != tabs)
                self.itermStatus = status
                self.itermTabs = tabs
                if statusChanged {
                    self.onStatusChanged?(status)
                }
                if tabsChanged {
                    self.tickGeometry(forceEmit: false)
                }
            }
        }
    }

    private func runTextAvoidanceScanIfEligible(forceNow: Bool = false) {
        guard itermAutomationEnabled,
              isAttachedMode,
              textAvoidanceEnabled,
              itermStatus == .connected,
              let target = lastEmittedTarget,
              target.isITerm,
              (!occlusionSyncEnabled || !target.isOccludedAtDefaultCorner) else {
            return
        }
        // Only scan when iTerm2 is frontmost (so `front window` matches target reliably).
        guard isITermFrontmost() else { return }
        let frontPID = NSWorkspace.shared.frontmostApplication?.processIdentifier
        guard frontPID == target.ownerPID else { return }
        if !allowPreviewAnchor, let matched = target.matchedSession {
            let (eff, _) = matched.effectiveState(now: Date())
            if eff == .sleeping {
                return
            }
        }

        let petSize = petSizeProvider?() ?? CGSize(width: 148, height: 122)
        let prefRight = preferredRightInsetProvider?() ?? 24
        let prefBottom = preferredBottomInsetProvider?() ?? 78
        let scanEpoch = textScanEpoch
        textScanner.scan(
            expectedSessionUUID: target.matchedITermUUID,
            paneSize: target.anchorFrame.size,
            petSize: petSize,
            preferredRightInset: prefRight,
            preferredBottomInset: prefBottom,
            forceNow: forceNow
        ) { [weak self] decision, terrain, wasDenied, resultGen in
            Task { @MainActor in
                guard let self = self, self.itermAutomationEnabled else { return }
                if wasDenied {
                    guard self.authGate.isActiveDenial(deniedGeneration: resultGen) else { return }
                    self.handleAutomationDenied()
                    return
                }
                guard self.textAvoidanceEnabled,
                      self.itermStatus != .denied,
                      self.textScanEpoch == scanEpoch,
                      self.authGate.isActiveSuccess(generation: resultGen) else {
                    return
                }
                if decision != self.lastTextDecision {
                    self.lastTextDecision = decision
                    self.onTextAvoidanceChanged?(decision)
                }
                if let t = terrain {
                    self.lastTerrainMap = t
                    self.onTerrainUpdated?(t)
                }
            }
        }
    }

    private struct RawWindow {
        let windowID: CGWindowID
        let ownerName: String
        let ownerPID: pid_t
        let windowName: String
        let cgBounds: CGRect
        let appKitFrame: NSRect
    }

    private func fetchOnScreenNormalWindows() -> (windows: [RawWindow], myWindowIndex: Int?) {
        let myPID = ProcessInfo.processInfo.processIdentifier
        let opts: CGWindowListOption = [.optionOnScreenOnly, .excludeDesktopElements]
        guard let list = CGWindowListCopyWindowInfo(opts, kCGNullWindowID) as? [[String: Any]] else {
            return ([], nil)
        }
        let primaryHeight = NSScreen.screens.first?.frame.height ?? 0
        var windows: [RawWindow] = []
        windows.reserveCapacity(list.count)
        var myIdx: Int?

        for info in list {
            guard let layer = info[kCGWindowLayer as String] as? Int, layer == 0 else { continue }
            guard let pidVal = info[kCGWindowOwnerPID as String] as? Int32 else { continue }
            if pidVal == myPID {
                if myIdx == nil {
                    myIdx = windows.count
                }
                continue
            }
            guard let widVal = info[kCGWindowNumber as String] as? UInt32 else { continue }
            guard let boundsDict = info[kCGWindowBounds as String] as? NSDictionary,
                  let cgRect = CGRect(dictionaryRepresentation: boundsDict) else { continue }
            if cgRect.width < 120 || cgRect.height < 80 { continue }

            let owner = (info[kCGWindowOwnerName as String] as? String) ?? ""
            let name = (info[kCGWindowName as String] as? String) ?? ""
            let appKitY = primaryHeight - (cgRect.origin.y + cgRect.size.height)
            let appKitFrame = NSRect(x: cgRect.origin.x, y: appKitY, width: cgRect.size.width, height: cgRect.size.height)

            windows.append(RawWindow(
                windowID: CGWindowID(widVal),
                ownerName: owner,
                ownerPID: pid_t(pidVal),
                windowName: name,
                cgBounds: cgRect,
                appKitFrame: appKitFrame
            ))
        }
        return (windows, myIdx)
    }

    private func tickGeometry(forceEmit: Bool) {
        let (windows, myIdx) = fetchOnScreenNormalWindows()
        let (sessions, fallback) = sessionsProvider?() ?? ([], nil)
        let target = resolveBestTarget(windows: windows, myWindowIndex: myIdx, sessions: sessions, fallback: fallback)

        let now = Date()
        if let t = target {
            if t.windowID == lastTrackedWID && t.anchorFrame != lastTrackedRect {
                boostUntil = now.addingTimeInterval(1.2)
            }
            lastTrackedWID = t.windowID
            lastTrackedRect = t.anchorFrame
        }
        if now < boostUntil {
            scheduleGeomTimer(interval: 1.0 / 60.0)
        } else {
            scheduleGeomTimer(interval: 0.25)
        }

        if forceEmit || target != lastEmittedTarget || (target?.needsZOrderSync == true) {
            let switchedSession = (target?.matchedITermUUID != lastEmittedTarget?.matchedITermUUID)
            lastEmittedTarget = target
            if switchedSession {
                resetTextDodgeSlot()
            }
            onTargetChanged?(target)
        }
    }

    private func resolveBestTarget(windows: [RawWindow], myWindowIndex: Int?, sessions: [StateEvent], fallback: StateEvent?) -> AnchorTarget? {
        var allLive = sessions
        if let fb = fallback, !allLive.contains(where: { sameSession($0, fb) }) {
            allLive.append(fb)
        }

        let petSize = petSizeProvider?() ?? CGSize(width: 168, height: 154)
        let minW = petSize.width + 160
        let minH = petSize.height + 90
        let frontPID = NSWorkspace.shared.frontmostApplication?.processIdentifier

        var firstCandidate: AnchorTarget?

        for (idx, win) in windows.enumerated() {
            guard isKnownTerminalOwner(win.ownerName) else { continue }
            // Skip tiny transient sheets, popovers, search bars, or utility windows so
            // they never shadow the real terminal window behind them and trigger hidePanel().
            guard win.appKitFrame.width >= minW && win.appKitFrame.height >= minH else { continue }

            let needsReorder = occlusionSyncEnabled && (myWindowIndex != idx)
            let isITerm = win.ownerName.lowercased().contains("iterm")

            var candidate: AnchorTarget?
            if let (matched, matchedUUID, paneRect) = matchSessionAndPane(for: win, liveSessions: allLive, fallback: fallback) {
                let effectiveRect = (paneRect.width >= minW && paneRect.height >= minH) ? paneRect : win.appKitFrame
                let occluded = isCornerOccluded(targetIdx: idx, windows: windows, targetFrame: effectiveRect)
                candidate = AnchorTarget(
                    windowID: win.windowID,
                    ownerName: win.ownerName,
                    ownerPID: win.ownerPID,
                    windowFrame: win.appKitFrame,
                    anchorFrame: effectiveRect,
                    matchedSession: matched,
                    matchedITermUUID: matchedUUID,
                    isITerm: isITerm,
                    isOccludedAtDefaultCorner: occluded,
                    needsZOrderSync: needsReorder
                )
            } else if allowPreviewAnchor {
                let occluded = isCornerOccluded(targetIdx: idx, windows: windows, targetFrame: win.appKitFrame)
                candidate = AnchorTarget(
                    windowID: win.windowID,
                    ownerName: win.ownerName,
                    ownerPID: win.ownerPID,
                    windowFrame: win.appKitFrame,
                    anchorFrame: win.appKitFrame,
                    matchedSession: nil,
                    matchedITermUUID: nil,
                    isITerm: isITerm,
                    isOccludedAtDefaultCorner: occluded,
                    needsZOrderSync: needsReorder
                )
            }

            if let c = candidate {
                if frontPID != nil && c.ownerPID == frontPID {
                    return c
                }
                if firstCandidate == nil {
                    firstCandidate = c
                }
            }
        }
        return firstCandidate
    }

    private func bestMatchingSession(in liveSessions: [StateEvent], uuid: String, tty: String) -> StateEvent? {
        func pickBest(_ subset: [StateEvent]) -> StateEvent? {
            guard !subset.isEmpty else { return nil }
            let now = Date()
            if let urgent = subset.first(where: {
                let (st, stale) = $0.effectiveState(now: now)
                return !stale && st.isUrgent
            }) {
                return urgent
            }
            return subset.first
        }
        if !uuid.isEmpty {
            let uuidMatches = liveSessions.filter {
                $0.validTerminalSessionID?.caseInsensitiveCompare(uuid) == .orderedSame
            }
            if let picked = pickBest(uuidMatches) {
                return picked
            }
        }
        if !tty.isEmpty {
            // Only match TTY for sessions without a conflicting or invalid terminal UUID.
            let ttyMatches = liveSessions.filter {
                $0.terminalSessionIDInvalid != true &&
                    ($0.terminalSessionID?.isEmpty ?? true) &&
                    $0.terminalTTYInvalid != true &&
                    $0.terminalTTY == tty
            }
            if let picked = pickBest(ttyMatches) {
                return picked
            }
        }
        return nil
    }

    private func matchSessionAndPane(for win: RawWindow, liveSessions: [StateEvent], fallback: StateEvent?) -> (StateEvent, String?, NSRect)? {
        let lowerOwner = win.ownerName.lowercased()

        if lowerOwner.contains("iterm") {
            if itermAutomationEnabled, let tab = itermTabs[win.windowID] {
                // 1. Prefer the active pane/session in this visible tab (UUID-first).
                if let activeIdx = tab.sessions.firstIndex(where: { $0.uuid.caseInsensitiveCompare(tab.activeSessionID) == .orderedSame }) {
                    let s = tab.sessions[activeIdx]
                    if let exact = bestMatchingSession(in: liveSessions, uuid: s.uuid, tty: s.tty) {
                        let paneRect = computeITermPaneFrame(windowFrame: win.appKitFrame, tab: tab, sessionIndex: activeIdx)
                        return (exact, s.uuid, paneRect)
                    }
                }
                // 2. Check any other visible pane in the same split tab (UUID-first).
                for (i, s) in tab.sessions.enumerated() {
                    if let exact = bestMatchingSession(in: liveSessions, uuid: s.uuid, tty: s.tty) {
                        let paneRect = computeITermPaneFrame(windowFrame: win.appKitFrame, tab: tab, sessionIndex: i)
                        return (exact, s.uuid, paneRect)
                    }
                }
                // 3. Title-based agy / codex fallback (Codex CLI shares one app-server
                //    daemon ITERM_SESSION_ID across tabs, so title matching preserves anchoring).
                if matchesAgyWindowTitle(win.windowName) {
                    if let anyAgy = liveSessions.first(where: { $0.source == "agy" && $0.terminalSessionIDInvalid != true && ($0.terminalSessionID?.isEmpty ?? true) }) {
                        return (anyAgy, tab.activeSessionID, win.appKitFrame)
                    }
                    if let fb = fallback, fb.source == "agy", fb.terminalSessionIDInvalid != true, (fb.terminalSessionID?.isEmpty ?? true) {
                        return (fb, tab.activeSessionID, win.appKitFrame)
                    }
                    let synth = synthesizeAgyEvent(fromTitle: win.windowName, sessionUUID: tab.activeSessionID)
                    return (synth, tab.activeSessionID, win.appKitFrame)
                }
                if win.windowName.lowercased().contains("codex") {
                    if let codexEv = liveSessions.first(where: { $0.source == "codex" && terminalProgramMatches(owner: win.ownerName, program: $0.terminalProgram) })
                        ?? liveSessions.first(where: { $0.source == "codex" }) {
                        return (codexEv, tab.activeSessionID, win.appKitFrame)
                    }
                }
                return nil
            }

            if matchesAgyWindowTitle(win.windowName) {
                if let ev = liveSessions.first(where: { $0.source == "agy" }) ?? fallback {
                    return (ev, ev.validTerminalSessionID, win.appKitFrame)
                }
                return (synthesizeAgyEvent(fromTitle: win.windowName, sessionUUID: nil), nil, win.appKitFrame)
            }
            if !itermAutomationEnabled || itermStatus != .connected {
                if let termMatch = liveSessions.first(where: { terminalProgramMatches(owner: win.ownerName, program: $0.terminalProgram) }) {
                    return (termMatch, termMatch.validTerminalSessionID, win.appKitFrame)
                }
                if let any = liveSessions.first(where: { $0.terminalProgram?.isEmpty ?? true }) {
                    return (any, any.validTerminalSessionID, win.appKitFrame)
                }
            }
            return nil
        }

        // Non-iTerm2 terminals (Ghostty, WezTerm, Terminal.app, Kitty, Warp, VS Code, GoLand...)
        if let termMatch = liveSessions.first(where: { terminalProgramMatches(owner: win.ownerName, program: $0.terminalProgram) }) {
            return (termMatch, nil, win.appKitFrame)
        }
        if matchesAgyWindowTitle(win.windowName), let ev = liveSessions.first(where: { $0.source == "agy" }) ?? fallback {
            return (ev, nil, win.appKitFrame)
        }
        return nil
    }

    /// Computes proportional pane sub-rect for single-pane, N-column horizontal
    /// splits (Cmd+D), and N-row vertical splits (Cmd+Shift+D) using AppleScript
    /// columns & rows; falls back cleanly to windowFrame on mixed 3+ L-splits.
    private func computeITermPaneFrame(windowFrame: NSRect, tab: ITermVisibleTab, sessionIndex: Int) -> NSRect {
        let sessions = tab.sessions
        guard sessions.count > 1, sessionIndex >= 0, sessionIndex < sessions.count else {
            return windowFrame
        }
        let target = sessions[sessionIndex]
        guard target.cols > 0, target.rows > 0 else { return windowFrame }

        let allSameRows = sessions.allSatisfy { abs($0.rows - target.rows) <= 1 }
        if allSameRows {
            let totalCols = sessions.reduce(0) { $0 + max(1, $1.cols) }
            let leftCols = sessions[0..<sessionIndex].reduce(0) { $0 + max(1, $1.cols) }
            let x = windowFrame.minX + windowFrame.width * (CGFloat(leftCols) / CGFloat(totalCols))
            let w = windowFrame.width * (CGFloat(target.cols) / CGFloat(totalCols))
            return NSRect(x: floor(x), y: windowFrame.minY, width: floor(w), height: windowFrame.height)
        }

        let allSameCols = sessions.allSatisfy { abs($0.cols - target.cols) <= 1 }
        if allSameCols {
            let topChrome: CGFloat = 46
            let innerH = max(80, windowFrame.height - topChrome)
            let totalRows = sessions.reduce(0) { $0 + max(1, $1.rows) }
            let aboveRows = sessions[0..<sessionIndex].reduce(0) { $0 + max(1, $1.rows) }
            let paneH = innerH * (CGFloat(target.rows) / CGFloat(totalRows))
            let topOffset = topChrome + innerH * (CGFloat(aboveRows) / CGFloat(totalRows))
            let y = windowFrame.maxY - topOffset - paneH
            return NSRect(x: windowFrame.minX, y: floor(y), width: windowFrame.width, height: floor(paneH))
        }

        return windowFrame
    }

    private func matchesAgyWindowTitle(_ title: String) -> Bool {
        let trimmed = title.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return false }
        return Self.agyTitlePrefixes.contains { trimmed.hasPrefix($0) }
    }

    private func synthesizeAgyEvent(fromTitle title: String, sessionUUID: String?) -> StateEvent {
        let trimmed = title.trimmingCharacters(in: .whitespacesAndNewlines)
        let st: String
        if trimmed.hasPrefix("⚡") {
            st = BuddyState.subagentsRunning.rawValue
        } else if trimmed.hasPrefix("✦") {
            st = BuddyState.working.rawValue
        } else if trimmed.hasPrefix("◈") {
            st = BuddyState.waitingApproval.rawValue
        } else if trimmed.hasPrefix("✕") {
            st = BuddyState.error.rawValue
        } else {
            st = BuddyState.idle.rawValue
        }
        // Never treat arbitrary text after "·" in an OS window title as a sanitized
        // workspace name (it may be an untrusted conversation title or personal path).
        // Verified workspace labels come exclusively from sanitized Go state JSON.
        return StateEvent(
            version: 1,
            source: "agy",
            state: st,
            subagentCount: nil,
            label: nil,
            model: nil,
            branch: nil,
            workspace: nil,
            contextPercent: nil,
            sessionID: nil,
            sessionKey: nil,
            terminalProgram: "iTerm.app",
            terminalSessionID: sessionUUID,
            terminalSessionIDInvalid: nil,
            terminalTTY: nil,
            terminalTTYInvalid: nil,
            hostPID: nil,
            updatedAt: Date(),
            rawEvent: "window_title"
        )
    }

    static func isKnownTerminalOwnerName(_ owner: String) -> Bool {
        let o = owner.lowercased()
        return o.contains("iterm")
            || o == "terminal"
            || o.contains("ghostty")
            || o.contains("wezterm")
            || o.contains("kitty")
            || o.contains("warp")
            || o.contains("alacritty")
            || o == "code"
            || o.contains("visual studio code")
            || o.contains("cursor")
            || o.contains("goland")
            || o.contains("webstorm")
            || o.contains("intellij")
            || o.contains("rustrover")
            || o.contains("zed")
    }

    private func isKnownTerminalOwner(_ owner: String) -> Bool {
        Self.isKnownTerminalOwnerName(owner)
    }

    private func terminalProgramMatches(owner: String, program: String?) -> Bool {
        guard let prog = program?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased(), !prog.isEmpty else {
            return false
        }
        let o = owner.lowercased()
        if prog.contains("iterm") && o.contains("iterm") { return true }
        if (prog == "apple_terminal" || prog == "terminal") && o == "terminal" { return true }
        if prog.contains("ghostty") && o.contains("ghostty") { return true }
        if prog.contains("wezterm") && o.contains("wezterm") { return true }
        if prog.contains("kitty") && o.contains("kitty") { return true }
        if prog.contains("warp") && o.contains("warp") { return true }
        if prog.contains("alacritty") && o.contains("alacritty") { return true }
        if prog.contains("vscode") && (o == "code" || o.contains("visual studio code") || o.contains("cursor")) { return true }
        if prog.contains("jetbrains") && (o.contains("goland") || o.contains("intellij") || o.contains("webstorm") || o.contains("rustrover")) { return true }
        return false
    }

    private func sameSession(_ a: StateEvent, _ b: StateEvent) -> Bool {
        if let ida = a.logicalSessionIdentity, let idb = b.logicalSessionIdentity {
            return ida == idb
        }
        return false
    }

    private func isCornerOccluded(targetIdx: Int, windows: [RawWindow], targetFrame: NSRect) -> Bool {
        guard targetIdx > 0 else { return false }
        let probe = NSRect(x: targetFrame.maxX - 150, y: targetFrame.minY + 60, width: 120, height: 100)
        for upper in windows[0..<targetIdx] {
            let inter = upper.appKitFrame.intersection(probe)
            if !inter.isNull && (inter.width * inter.height) > (probe.width * probe.height * 0.5) {
                return true
            }
        }
        return false
    }
}
