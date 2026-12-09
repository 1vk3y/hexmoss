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
    let slotIndex: Int       // 0 = bottom-right above prompt, 1 = lower-mid, 2 = upper-mid, 3 = top-right
    let insetBottom: CGFloat // computed AppKit bottom inset inside pane frame
    let ghostFade: Bool      // true when all right-side slots collide with text -> fade 18% + click-through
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

/// Queries active iTerm2 windows and visible tab/pane layout off the main thread
/// using a precompiled NSAppleScript.
private final class ITermScriptRunner: @unchecked Sendable {
    private let queue = DispatchQueue(label: "dev.nyxo.iterm-bridge", qos: .utility)
    private var compiled: NSAppleScript?
    private var inFlight = false
    private var denied = false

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

    func resetDenied() {
        queue.async {
            self.denied = false
        }
    }

    func query(completion: @escaping @Sendable ([CGWindowID: ITermVisibleTab], ITermBridgeStatus) -> Void) {
        queue.async {
            if self.denied {
                completion([:], .denied)
                return
            }
            if self.inFlight { return }
            self.inFlight = true
            defer { self.inFlight = false }

            if self.compiled == nil {
                let s = NSAppleScript(source: Self.scriptSource)
                var compileErr: NSDictionary?
                if s?.compileAndReturnError(&compileErr) == true {
                    self.compiled = s
                } else {
                    completion([:], .unavailable)
                    return
                }
            }

            var errInfo: NSDictionary?
            guard let desc = self.compiled?.executeAndReturnError(&errInfo) else {
                let errNum = (errInfo?[NSAppleScript.errorNumber] as? Int) ?? 0
                if errNum == -1743 {
                    self.denied = true
                    completion([:], .denied)
                } else {
                    completion([:], .unavailable)
                }
                return
            }

            let raw = desc.stringValue ?? ""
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
            completion(result, .connected)
        }
    }
}

/// Low-frequency background scanner that inspects visible iTerm2 screen lines
/// in-memory (zero Screen Recording permission, never logs or stores text) and
/// picks a clear right-margin slot—or triggers ghost-fade when full-width code
/// fills the entire right edge.
private final class ITermTextDodgeScanner: @unchecked Sendable {
    private let queue = DispatchQueue(label: "dev.nyxo.text-dodge", qos: .background)
    private var compiled: NSAppleScript?
    private var inFlight = false
    private var lastSlot: Int = 0
    private var lastSlotSwitchAt: Date = .distantPast
    private var nextAllowedScanAt: Date = .distantPast

    private static let scriptSource = """
    tell application "iTerm2"
      if (count of windows) is 0 then return ""
      set s to current session of current tab of front window
      set c to columns of s
      set r to rows of s
      set sid to unique ID of s
      set txt to contents of s
      return sid & "\t" & (c as text) & "\t" & (r as text) & "\n" & txt
    end tell
    """

    func reset() {
        queue.async {
            self.lastSlot = 0
            self.lastSlotSwitchAt = .distantPast
            self.nextAllowedScanAt = .distantPast
        }
    }

    func scan(
        expectedSessionUUID: String?,
        paneSize: CGSize,
        petSize: CGSize,
        preferredBottomInset: CGFloat,
        completion: @escaping @Sendable (TextAvoidanceResult?) -> Void
    ) {
        queue.async {
            let now = Date()
            if self.inFlight || now < self.nextAllowedScanAt { return }
            self.inFlight = true
            defer { self.inFlight = false }

            if self.compiled == nil {
                let s = NSAppleScript(source: Self.scriptSource)
                var compileErr: NSDictionary?
                if s?.compileAndReturnError(&compileErr) == true {
                    self.compiled = s
                } else {
                    completion(nil)
                    return
                }
            }

            let t0 = CFAbsoluteTimeGetCurrent()
            var errInfo: NSDictionary?
            guard let desc = self.compiled?.executeAndReturnError(&errInfo),
                  let raw = desc.stringValue, !raw.isEmpty else {
                completion(nil)
                return
            }
            let elapsedMs = (CFAbsoluteTimeGetCurrent() - t0) * 1000.0
            // Adaptive backoff for huge scrollback sessions so CPU stays minimal.
            if elapsedMs > 500 {
                self.nextAllowedScanAt = Date().addingTimeInterval(6.0)
            } else if elapsedMs > 250 {
                self.nextAllowedScanAt = Date().addingTimeInterval(3.5)
            } else {
                self.nextAllowedScanAt = Date().addingTimeInterval(1.4)
            }

            guard let nl = raw.firstIndex(of: "\n") else {
                completion(nil)
                return
            }
            let header = raw[..<nl].split(separator: "\t")
            guard header.count >= 3,
                  let cols = Int(header[1]), cols >= 40,
                  let rows = Int(header[2]), rows >= 12 else {
                completion(nil)
                return
            }
            let sid = String(header[0])
            if let exp = expectedSessionUUID, !exp.isEmpty, sid.caseInsensitiveCompare(exp) != .orderedSame {
                completion(nil)
                return
            }

            let body = raw[raw.index(after: nl)...]
            // Extract only the visible viewport (last `rows` lines).
            let allLines = body.split(separator: "\n", omittingEmptySubsequences: false)
            let startIdx = max(0, allLines.count - rows)
            let visibleLines = Array(allLines[startIdx...])
            let widths = visibleLines.map { Self.displayWidth(of: $0) }

            let usableTopChrome: CGFloat = 46
            let innerH = max(120, paneSize.height - usableTopChrome)
            let charW = max(5.0, paneSize.width / CGFloat(cols))
            let charH = max(10.0, innerH / CGFloat(rows))

            let petCols = Int(ceil(petSize.width / charW)) + 2
            let petRows = max(3, Int(ceil(petSize.height / charH)))
            let safeColThreshold = max(20, cols - petCols)

            // Reserve bottom 6 rows for prompt box / statusLine and top 2 rows for chrome.
            let minRow = 2
            let maxStartRow = max(minRow, rows - 6 - petRows)
            let span = max(0, maxStartRow - minRow)

            // 4 ordered candidate slots (0 = bottom-right above prompt -> 3 = top-right).
            let slotRows: [Int] = [
                maxStartRow,
                minRow + Int(Double(span) * 0.66),
                minRow + Int(Double(span) * 0.33),
                minRow,
            ]

            func slotIsClear(_ startRow: Int) -> Bool {
                let endRow = min(widths.count, startRow + petRows)
                guard startRow < endRow else { return true }
                for r in startRow..<endRow {
                    if widths[r] > safeColThreshold {
                        return false
                    }
                }
                return true
            }

            func insetForSlot(_ idx: Int) -> CGFloat {
                if idx == 0 {
                    return preferredBottomInset
                }
                let startRow = slotRows[idx]
                let rowsFromBottom = max(0, rows - (startRow + petRows))
                return max(preferredBottomInset, CGFloat(rowsFromBottom) * charH + 10)
            }

            let clearFlags = slotRows.map { slotIsClear($0) }

            // Hysteresis: if current slot is already clear, hold completely still!
            let cur = min(max(0, self.lastSlot), slotRows.count - 1)
            if clearFlags[cur] {
                completion(TextAvoidanceResult(slotIndex: cur, insetBottom: insetForSlot(cur), ghostFade: false))
                return
            }

            // Pick nearest clear slot with 1.2s cooldown anti-jitter.
            let candidates = (0..<slotRows.count).filter { clearFlags[$0] }
            if let best = candidates.min(by: { abs($0 - cur) < abs($1 - cur) }) {
                if now.timeIntervalSince(self.lastSlotSwitchAt) >= 1.2 {
                    self.lastSlot = best
                    self.lastSlotSwitchAt = now
                    completion(TextAvoidanceResult(slotIndex: best, insetBottom: insetForSlot(best), ghostFade: false))
                } else {
                    completion(TextAvoidanceResult(slotIndex: cur, insetBottom: insetForSlot(cur), ghostFade: false))
                }
                return
            }

            // All 4 right-margin slots have text -> ghost fade to 18% + temporary click-through!
            completion(TextAvoidanceResult(slotIndex: cur, insetBottom: insetForSlot(cur), ghostFade: true))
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

    private let itermRunner = ITermScriptRunner()
    private let textScanner = ITermTextDodgeScanner()
    private var itermTabs: [CGWindowID: ITermVisibleTab] = [:]
    private(set) var itermStatus: ITermBridgeStatus = .idle

    private var geomTimer: Timer?
    private var itermTimer: Timer?
    private var textTimer: Timer?
    private var currentInterval: TimeInterval = 0.25
    private var boostUntil: Date = .distantPast
    private var lastTrackedRect: NSRect = .zero
    private var lastTrackedWID: CGWindowID = 0

    var sessionsProvider: (() -> ([StateEvent], StateEvent?))?
    var petSizeProvider: (() -> CGSize)?
    var preferredBottomInsetProvider: (() -> CGFloat)?
    var allowPreviewAnchor: Bool = false
    var textAvoidanceEnabled: Bool = true {
        didSet {
            if !textAvoidanceEnabled {
                textScanner.reset()
                if lastTextDecision != nil {
                    lastTextDecision = nil
                    onTextAvoidanceChanged?(nil)
                }
            }
        }
    }

    var onTargetChanged: ((AnchorTarget?) -> Void)?
    var onStatusChanged: ((ITermBridgeStatus) -> Void)?
    var onTextAvoidanceChanged: ((TextAvoidanceResult?) -> Void)?

    private var lastEmittedTarget: AnchorTarget?
    private var lastTextDecision: TextAvoidanceResult?

    func start() {
        scheduleGeomTimer(interval: 0.25)

        itermTimer?.invalidate()
        let it = Timer(timeInterval: 0.45, repeats: true) { [weak self] _ in
            Task { @MainActor in
                self?.refreshITermTabsIfRunning()
            }
        }
        RunLoop.main.add(it, forMode: .common)
        itermTimer = it

        textTimer?.invalidate()
        let tt = Timer(timeInterval: 1.5, repeats: true) { [weak self] _ in
            Task { @MainActor in
                self?.runTextAvoidanceScanIfEligible()
            }
        }
        RunLoop.main.add(tt, forMode: .common)
        textTimer = tt

        refreshITermTabsIfRunning()
        tickGeometry(forceEmit: true)
    }

    func stop() {
        geomTimer?.invalidate()
        geomTimer = nil
        itermTimer?.invalidate()
        itermTimer = nil
        textTimer?.invalidate()
        textTimer = nil
    }

    func triggerImmediateRefresh() {
        refreshITermTabsIfRunning()
        tickGeometry(forceEmit: true)
    }

    func retryITermAutomation() {
        itermRunner.resetDenied()
        itermStatus = .idle
        refreshITermTabsIfRunning()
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

    private func refreshITermTabsIfRunning() {
        guard isITermRunning() else {
            if !itermTabs.isEmpty {
                itermTabs = [:]
                tickGeometry(forceEmit: false)
            }
            return
        }
        itermRunner.query { [weak self] tabs, status in
            Task { @MainActor in
                guard let self = self else { return }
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

    private func runTextAvoidanceScanIfEligible() {
        guard textAvoidanceEnabled,
              itermStatus == .connected,
              let target = lastEmittedTarget,
              target.isITerm,
              !target.isOccludedAtDefaultCorner else {
            return
        }
        // Only scan when iTerm2 is frontmost (so `front window` matches target reliably).
        let frontPID = NSWorkspace.shared.frontmostApplication?.processIdentifier
        guard frontPID == target.ownerPID else { return }

        let petSize = petSizeProvider?() ?? CGSize(width: 148, height: 122)
        let prefBottom = preferredBottomInsetProvider?() ?? 78
        textScanner.scan(
            expectedSessionUUID: target.matchedITermUUID,
            paneSize: target.anchorFrame.size,
            petSize: petSize,
            preferredBottomInset: prefBottom
        ) { [weak self] decision in
            Task { @MainActor in
                guard let self = self, self.textAvoidanceEnabled else { return }
                if decision != self.lastTextDecision {
                    self.lastTextDecision = decision
                    self.onTextAvoidanceChanged?(decision)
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

        for (idx, win) in windows.enumerated() {
            guard isKnownTerminalOwner(win.ownerName) else { continue }
            let needsReorder = (myWindowIndex != idx)
            let isITerm = win.ownerName.lowercased().contains("iterm")

            if let (matched, matchedUUID, paneRect) = matchSessionAndPane(for: win, liveSessions: allLive, fallback: fallback) {
                let occluded = isCornerOccluded(targetIdx: idx, windows: windows, targetFrame: paneRect)
                return AnchorTarget(
                    windowID: win.windowID,
                    ownerName: win.ownerName,
                    ownerPID: win.ownerPID,
                    windowFrame: win.appKitFrame,
                    anchorFrame: paneRect,
                    matchedSession: matched,
                    matchedITermUUID: matchedUUID,
                    isITerm: isITerm,
                    isOccludedAtDefaultCorner: occluded,
                    needsZOrderSync: needsReorder
                )
            }

            if allowPreviewAnchor {
                let occluded = isCornerOccluded(targetIdx: idx, windows: windows, targetFrame: win.appKitFrame)
                return AnchorTarget(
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
        }
        return nil
    }

    private func matchSessionAndPane(for win: RawWindow, liveSessions: [StateEvent], fallback: StateEvent?) -> (StateEvent, String?, NSRect)? {
        let lowerOwner = win.ownerName.lowercased()

        if lowerOwner.contains("iterm") {
            if let tab = itermTabs[win.windowID] {
                // 1. Prefer the active pane/session in this visible tab.
                if let activeIdx = tab.sessions.firstIndex(where: { $0.uuid.caseInsensitiveCompare(tab.activeSessionID) == .orderedSame }) {
                    let s = tab.sessions[activeIdx]
                    if let exact = liveSessions.first(where: {
                        (!s.uuid.isEmpty && $0.terminalSessionID?.caseInsensitiveCompare(s.uuid) == .orderedSame) ||
                        (!s.tty.isEmpty && $0.terminalTTY == s.tty)
                    }) {
                        let paneRect = computeITermPaneFrame(windowFrame: win.appKitFrame, tab: tab, sessionIndex: activeIdx)
                        return (exact, s.uuid, paneRect)
                    }
                }
                // 2. Check any other visible pane in the same split tab.
                for (i, s) in tab.sessions.enumerated() {
                    if let exact = liveSessions.first(where: { ev in
                        (!s.uuid.isEmpty && ev.terminalSessionID?.caseInsensitiveCompare(s.uuid) == .orderedSame) ||
                        (!s.tty.isEmpty && ev.terminalTTY == s.tty)
                    }) {
                        let paneRect = computeITermPaneFrame(windowFrame: win.appKitFrame, tab: tab, sessionIndex: i)
                        return (exact, s.uuid, paneRect)
                    }
                }
                // 3. Transitional fallback if an already-open agy tab hasn't emitted yet since upgrade.
                if matchesAgyWindowTitle(win.windowName) {
                    if let anyAgy = liveSessions.first(where: { $0.source == "agy" && ($0.terminalSessionID?.isEmpty ?? true) }) {
                        return (anyAgy, tab.activeSessionID, win.appKitFrame)
                    }
                    if let fb = fallback, fb.source == "agy", (fb.terminalSessionID?.isEmpty ?? true) {
                        return (fb, tab.activeSessionID, win.appKitFrame)
                    }
                }
                return nil
            }

            if matchesAgyWindowTitle(win.windowName), let ev = liveSessions.first(where: { $0.source == "agy" }) ?? fallback {
                return (ev, ev.terminalSessionID, win.appKitFrame)
            }
            if itermStatus == .denied || itermStatus == .unavailable {
                if let termMatch = liveSessions.first(where: { terminalProgramMatches(owner: win.ownerName, program: $0.terminalProgram) }) {
                    return (termMatch, termMatch.terminalSessionID, win.appKitFrame)
                }
                if let any = liveSessions.first(where: { $0.terminalProgram?.isEmpty ?? true }) {
                    return (any, any.terminalSessionID, win.appKitFrame)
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

    private func isKnownTerminalOwner(_ owner: String) -> Bool {
        let o = owner.lowercased()
        return o.contains("iterm")
            || o == "terminal"
            || o.contains("ghostty")
            || o.contains("wezterm")
            || o.contains("kitty")
            || o.contains("warp")
            || o.contains("alacritty")
            || o == "code"
            || o.contains("cursor")
            || o.contains("goland")
            || o.contains("webstorm")
            || o.contains("intellij")
            || o.contains("rustrover")
            || o.contains("zed")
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
        if prog.contains("vscode") && (o == "code" || o.contains("cursor")) { return true }
        if prog.contains("jetbrains") && (o.contains("goland") || o.contains("intellij") || o.contains("webstorm") || o.contains("rustrover")) { return true }
        return false
    }

    private func sameSession(_ a: StateEvent, _ b: StateEvent) -> Bool {
        if let sa = a.terminalSessionID, !sa.isEmpty, let sb = b.terminalSessionID, !sb.isEmpty {
            return sa == sb
        }
        if let pa = a.hostPID, pa > 0, let pb = b.hostPID, pb > 0 {
            return pa == pb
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
