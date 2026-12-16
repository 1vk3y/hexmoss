import AppKit
import CoreGraphics
import CryptoKit
import Darwin
import Foundation

enum UILocale: String, CaseIterable {
    case zh
    case en

    var displayName: String {
        switch self {
        case .zh: return "简体中文"
        case .en: return "English"
        }
    }
}

enum BuddyState: String, CaseIterable {
    case idle
    case thinking
    case working
    case subagentsRunning = "subagents_running"
    case waitingApproval = "waiting_approval"
    case error
    case sleeping
    case hatching

    static let previewCases: [BuddyState] = [
        .idle, .thinking, .working, .subagentsRunning, .waitingApproval, .error, .sleeping
    ]

    var icon: String {
        switch self {
        case .idle: return "·"
        case .thinking: return "◌"
        case .working: return "✦"
        case .subagentsRunning: return "»"
        case .waitingApproval: return "◈"
        case .error: return "✕"
        case .sleeping: return "☽"
        case .hatching: return "◎"
        }
    }

    var sfSymbol: String {
        switch self {
        case .idle: return "circle"
        case .thinking: return "ellipsis.circle"
        case .working: return "gearshape"
        case .subagentsRunning: return "bolt"
        case .waitingApproval: return "exclamationmark.circle"
        case .error: return "xmark.circle"
        case .sleeping: return "moon.zzz"
        case .hatching: return "sparkles"
        }
    }

    var shortLabel: String {
        switch self {
        case .idle: return "idle"
        case .thinking: return "thinking"
        case .working: return "working"
        case .subagentsRunning: return "subagents"
        case .waitingApproval: return "approval?"
        case .error: return "error!"
        case .sleeping: return "sleeping"
        case .hatching: return "hatching"
        }
    }

    func menuTitle(for locale: UILocale) -> String {
        switch (self, locale) {
        case (.idle, .zh): return "空闲"
        case (.thinking, .zh): return "思考中"
        case (.working, .zh): return "工作中"
        case (.subagentsRunning, .zh): return "子代理并行"
        case (.waitingApproval, .zh): return "等待审批"
        case (.error, .zh): return "出错"
        case (.sleeping, .zh): return "打盹 (Zzz)"
        case (.hatching, .zh): return "破壳孵化"
        case (.idle, .en): return "Idle"
        case (.thinking, .en): return "Thinking"
        case (.working, .en): return "Working"
        case (.subagentsRunning, .en): return "Subagents"
        case (.waitingApproval, .en): return "Approval?"
        case (.error, .en): return "Error"
        case (.sleeping, .en): return "Sleeping (Zzz)"
        case (.hatching, .en): return "Hatching"
        }
    }

    var accentColor: NSColor {
        switch self {
        case .idle: return NSColor(hex: "#8AA8D6") ?? .systemBlue
        case .thinking: return NSColor(hex: "#A78BFA") ?? .systemPurple
        case .working: return NSColor(hex: "#4CE0C5") ?? .systemTeal
        case .subagentsRunning: return NSColor(hex: "#7BF7DE") ?? .systemCyan
        case .waitingApproval: return NSColor(hex: "#FFD166") ?? .systemYellow
        case .error: return NSColor(hex: "#FF5A73") ?? .systemRed
        case .sleeping: return NSColor(hex: "#64748B") ?? .systemGray
        case .hatching: return NSColor(hex: "#FFE066") ?? .systemYellow
        }
    }

    var defaultFPS: Double {
        switch self {
        case .idle: return 2.5
        case .thinking: return 3.0
        case .working: return 5.0
        case .subagentsRunning: return 6.0
        case .waitingApproval: return 4.0
        case .error: return 4.0
        case .sleeping: return 2.0
        case .hatching: return 5.0
        }
    }

    var isUrgent: Bool {
        self == .waitingApproval || self == .error
    }
}

enum SpeedMode: String, CaseIterable {
    case fast
    case medium
    case slow
    case off

    var multiplier: Double {
        switch self {
        case .fast: return 1.6
        case .medium: return 1.0
        case .slow: return 0.5
        case .off: return 0.0
        }
    }

    func title(for locale: UILocale) -> String {
        switch (self, locale) {
        case (.fast, .zh): return "快"
        case (.medium, .zh): return "中"
        case (.slow, .zh): return "慢"
        case (.off, .zh): return "静止"
        case (.fast, .en): return "Fast"
        case (.medium, .en): return "Medium"
        case (.slow, .en): return "Slow"
        case (.off, .en): return "Off (Static)"
        }
    }
}

enum SpriteScale: Int, CaseIterable {
    case small = 4
    case medium = 5
    case large = 6

    var configKey: String {
        switch self {
        case .small: return "small"
        case .medium: return "medium"
        case .large: return "large"
        }
    }

    func title(for locale: UILocale) -> String {
        switch (self, locale) {
        case (.small, .zh): return "小 (88×64)"
        case (.medium, .zh): return "中 (110×80)"
        case (.large, .zh): return "大 (132×96)"
        case (.small, .en): return "Small (88×64)"
        case (.medium, .en): return "Medium (110×80)"
        case (.large, .en): return "Large (132×96)"
        }
    }

    var cgFloat: CGFloat { CGFloat(rawValue) }
}

enum TextInteractionMode: String, CaseIterable {
    case terrain
    case dodge
    case off

    func title(for locale: UILocale) -> String {
        switch (self, locale) {
        case (.terrain, .zh): return "生态漫游"
        case (.dodge, .zh): return "轻量避让"
        case (.off, .zh): return "固定停靠"
        case (.terrain, .en): return "Habitat Roam"
        case (.dodge, .en): return "Classic Dodge"
        case (.off, .en): return "Fixed Dock"
        }
    }
}

enum LocomotionKind: String, CaseIterable, Sendable {
    case walker
    case flier
    case swimmer
    case phaser
    case rooted

    var bilingualLabel: String {
        switch self {
        case .walker: return "陆行 / Walker"
        case .flier: return "飞行 / Flier"
        case .swimmer: return "游弋 / Swimmer"
        case .phaser: return "跃迁 / Phaser"
        case .rooted: return "扎根 / Rooted"
        }
    }

    var sfSymbol: String {
        switch self {
        case .walker: return "pawprint"
        case .flier: return "wind"
        case .swimmer: return "drop"
        case .phaser: return "bolt"
        case .rooted: return "leaf"
        }
    }

    func shortTitle(for locale: UILocale) -> String {
        switch (self, locale) {
        case (.walker, .zh): return "陆行"
        case (.flier, .zh): return "飞行"
        case (.swimmer, .zh): return "游弋"
        case (.phaser, .zh): return "跃迁"
        case (.rooted, .zh): return "扎根"
        case (.walker, .en): return "Walker"
        case (.flier, .en): return "Flier"
        case (.swimmer, .en): return "Swimmer"
        case (.phaser, .en): return "Phaser"
        case (.rooted, .en): return "Rooted"
        }
    }

    func menuTitle(for locale: UILocale) -> String {
        switch (self, locale) {
        case (.walker, .zh): return "陆行 · 行走跳跃"
        case (.flier, .zh): return "飞行 · 空中滑翔"
        case (.swimmer, .zh): return "游弋 · 自由畅游"
        case (.phaser, .zh): return "跃迁 · 相位瞬移"
        case (.rooted, .zh): return "扎根 · 窗沿生长"
        case (.walker, .en): return "Walker · Walk & Jump"
        case (.flier, .en): return "Flier · Aerial Cruise"
        case (.swimmer, .en): return "Swimmer · Free Swim"
        case (.phaser, .en): return "Phaser · Blink Teleport"
        case (.rooted, .en): return "Rooted · Edge Anchor"
        }
    }
}

enum PersonalityKind: String, CaseIterable, Sendable {
    case calm
    case driven
    case playful
    case feisty

    var sfSymbol: String {
        switch self {
        case .calm: return "moon"
        case .driven: return "flame"
        case .playful: return "hare"
        case .feisty: return "bolt"
        }
    }

    var icon: String {
        switch self {
        case .calm: return "☽"
        case .driven: return "✦"
        case .playful: return "♪"
        case .feisty: return "!"
        }
    }

    func shortTitle(for locale: UILocale) -> String {
        switch (self, locale) {
        case (.calm, .zh): return "安静"
        case (.driven, .zh): return "进取"
        case (.playful, .zh): return "调皮"
        case (.feisty, .zh): return "暴躁"
        case (.calm, .en): return "Calm"
        case (.driven, .en): return "Driven"
        case (.playful, .en): return "Playful"
        case (.feisty, .en): return "Feisty"
        }
    }

    var bilingualLabel: String {
        switch self {
        case .calm: return "安静 / Calm"
        case .driven: return "进取 / Driven"
        case .playful: return "调皮 / Playful"
        case .feisty: return "暴躁 / Feisty"
        }
    }

    func menuTitle(for locale: UILocale) -> String {
        switch (self, locale) {
        case (.calm, .zh): return "安静 · 静谧陪伴"
        case (.driven, .zh): return "进取 · 繁忙超燃"
        case (.playful, .zh): return "调皮 · 好奇爱溜"
        case (.feisty, .zh): return "暴躁 · 高冷炸毛"
        case (.calm, .en): return "Calm · Quiet Companion"
        case (.driven, .en): return "Driven · Busy Hyper-Aura"
        case (.playful, .en): return "Playful · Curious & Quick"
        case (.feisty, .en): return "Feisty · Fiery Tantrum"
        }
    }

    func pokeToast(for locale: UILocale) -> String {
        switch (self, locale) {
        case (.calm, .zh): return "♡ 蹭蹭～安静陪着你"
        case (.driven, .zh): return "🔥 干劲满满！全速冲刺！"
        case (.playful, .zh): return "♪ 嘻嘻，差点被你抓到！"
        case (.feisty, .zh): return "💢 别戳我！(炸毛暴跳)"
        case (.calm, .en): return "♡ Cozy purr~ quietly by your side"
        case (.driven, .en): return "🔥 Fired up! Hyper-Drive!"
        case (.playful, .en): return "♪ Hehe, almost caught me!"
        case (.feisty, .en): return "💢 Hey! Hands off! (Huff!)"
        }
    }

    var dwellMultiplier: Double {
        switch self {
        case .calm: return 1.70
        case .driven: return 0.90
        case .playful: return 0.78
        case .feisty: return 0.95
        }
    }

    var speedMultiplier: CGFloat {
        switch self {
        case .calm: return 0.72
        case .driven: return 1.10
        case .playful: return 1.04
        case .feisty: return 1.14
        }
    }

    static func defaultFor(species: String) -> PersonalityKind {
        switch species.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case "astra", "luxprism": return .playful
        case "pyro", "arcglow": return .driven
        case "bitcrab": return .feisty
        case "sylva", "lotus", "wisp", "bonsai", "tideray", "glowcap": return .calm
        default: return .calm
        }
    }

    static func parse(_ raw: String?, species: String) -> PersonalityKind {
        if let r = raw?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased(),
           let parsed = PersonalityKind(rawValue: r) {
            return parsed
        }
        return defaultFor(species: species)
    }
}

enum PokeReactionKind: Equatable, Sendable {
    case heart    // Calm: gentle floating pixel heart
    case spark    // Driven: energized golden lightning spark
    case note     // Playful: cheeky mint music note
    case tantrum  // Feisty: furious pixel anger vein + sparks + hopping tantrum
}

enum ElementCatalog {
    static func label(_ element: String) -> String {
        switch element.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case "cosmic": return "星 / Cosmic"
        case "flame": return "火 / Flame"
        case "grass": return "草 / Grass"
        case "volt": return "电 / Volt"
        case "shadow": return "暗 / Shadow"
        case "cyber": return "机 / Cyber"
        case "aqua": return "水 / Aqua"
        case "light": return "光 / Light"
        default: return element.isEmpty ? "自定义 / Custom" : element
        }
    }

    static func shortLabel(_ element: String, for locale: UILocale) -> String {
        switch (element.trimmingCharacters(in: .whitespacesAndNewlines).lowercased(), locale) {
        case ("cosmic", .zh): return "星"
        case ("flame", .zh): return "火"
        case ("grass", .zh): return "草"
        case ("volt", .zh): return "电"
        case ("shadow", .zh): return "暗"
        case ("cyber", .zh): return "机"
        case ("aqua", .zh): return "水"
        case ("light", .zh): return "光"
        case ("cosmic", .en): return "Cosmic"
        case ("flame", .en): return "Flame"
        case ("grass", .en): return "Grass"
        case ("volt", .en): return "Volt"
        case ("shadow", .en): return "Shadow"
        case ("cyber", .en): return "Cyber"
        case ("aqua", .en): return "Aqua"
        case ("light", .en): return "Light"
        default:
            if element.isEmpty { return locale == .en ? "Custom" : "自定义" }
            return element
        }
    }
}

enum PlacementMode: String, CaseIterable {
    case attached
    case floating

    func title(for locale: UILocale) -> String {
        switch (self, locale) {
        case (.attached, .zh): return "贴附终端窗口"
        case (.floating, .zh): return "全局自由悬浮"
        case (.attached, .en): return "Dock to Terminal"
        case (.floating, .en): return "Float Globally"
        }
    }
}

enum WindowDockPreset: String, CaseIterable {
    case bottomRight
    case middleRight
    case topRight

    func title(for locale: UILocale) -> String {
        switch (self, locale) {
        case (.bottomRight, .zh): return "右下角"
        case (.middleRight, .zh): return "右侧居中"
        case (.topRight, .zh): return "右上角"
        case (.bottomRight, .en): return "Bottom-Right"
        case (.middleRight, .en): return "Middle-Right"
        case (.topRight, .en): return "Top-Right"
        }
    }
}

enum ScreenCorner: String, CaseIterable {
    case bottomRight
    case topRight
    case bottomLeft
    case topLeft

    func title(for locale: UILocale) -> String {
        switch (self, locale) {
        case (.bottomRight, .zh): return "屏幕右下角"
        case (.topRight, .zh): return "屏幕右上角"
        case (.bottomLeft, .zh): return "屏幕左下角"
        case (.topLeft, .zh): return "屏幕左上角"
        case (.bottomRight, .en): return "Bottom-Right Corner"
        case (.topRight, .en): return "Top-Right Corner"
        case (.bottomLeft, .en): return "Bottom-Left Corner"
        case (.topLeft, .en): return "Top-Left Corner"
        }
    }
}

/// Lossless UTC timestamp (`seconds` since Unix epoch + `nanoseconds` in 0..<1_000_000_000)
/// parsed directly from RFC3339 / ISO-8601 strings so microsecond and nanosecond
/// ordering is never lost to `ISO8601DateFormatter`'s millisecond truncation or
/// `Double`-backed `Date` rounding.
struct PreciseTimestamp: Equatable, Comparable, Hashable {
    let seconds: Int64
    let nanoseconds: Int32

    static let distantPast = PreciseTimestamp(seconds: Int64.min, nanoseconds: 0)

    static func < (lhs: PreciseTimestamp, rhs: PreciseTimestamp) -> Bool {
        if lhs.seconds != rhs.seconds { return lhs.seconds < rhs.seconds }
        return lhs.nanoseconds < rhs.nanoseconds
    }

    var date: Date {
        Date(timeIntervalSince1970: Double(seconds) + Double(nanoseconds) / 1_000_000_000.0)
    }

    static func parseRFC3339(_ raw: String) -> PreciseTimestamp? {
        let b = Array(raw.utf8)
        let n = b.count
        // Minimum valid RFC3339 string: "YYYY-MM-DDTHH:MM:SSZ" (20 bytes)
        guard n >= 20 else { return nil }

        func digit(_ idx: Int) -> Int? {
            guard idx < n else { return nil }
            let c = b[idx]
            guard c >= 0x30 && c <= 0x39 else { return nil }
            return Int(c - 0x30)
        }
        func readInt(_ start: Int, _ count: Int) -> Int? {
            var val = 0
            for k in 0..<count {
                guard let d = digit(start + k) else { return nil }
                val = val * 10 + d
            }
            return val
        }

        guard let year = readInt(0, 4),
              b[4] == 0x2D, // '-'
              let month = readInt(5, 2),
              b[7] == 0x2D, // '-'
              let day = readInt(8, 2),
              b[10] == 0x54 || b[10] == 0x74 || b[10] == 0x20, // 'T', 't', or ' '
              let hour = readInt(11, 2),
              b[13] == 0x3A, // ':'
              let minute = readInt(14, 2),
              b[16] == 0x3A, // ':'
              let second = readInt(17, 2) else {
            return nil
        }

        guard month >= 1 && month <= 12,
              hour >= 0 && hour <= 23,
              minute >= 0 && minute <= 59,
              second >= 0 && second <= 59 else {
            return nil
        }
        let isLeap = (year % 4 == 0 && year % 100 != 0) || (year % 400 == 0)
        let maxDay: Int
        switch month {
        case 2: maxDay = isLeap ? 29 : 28
        case 4, 6, 9, 11: maxDay = 30
        default: maxDay = 31
        }
        guard day >= 1 && day <= maxDay else { return nil }

        var idx = 19
        var nanos: Int32 = 0
        if idx < n && (b[idx] == 0x2E || b[idx] == 0x2C) { // '.' or ','
            idx += 1
            var fracDigits = 0
            while idx < n, let d = digit(idx) {
                if fracDigits < 9 {
                    nanos = nanos * 10 + Int32(d)
                }
                fracDigits += 1
                idx += 1
            }
            guard fracDigits >= 1 else { return nil }
            var pad = fracDigits
            while pad < 9 {
                nanos *= 10
                pad += 1
            }
        }

        guard idx < n else { return nil }
        let offsetSeconds: Int64
        if b[idx] == 0x5A || b[idx] == 0x7A { // 'Z' or 'z'
            idx += 1
            offsetSeconds = 0
        } else if b[idx] == 0x2B || b[idx] == 0x2D { // '+' or '-'
            let sign: Int64 = (b[idx] == 0x2B) ? 1 : -1
            idx += 1
            guard let tzH = readInt(idx, 2) else { return nil }
            idx += 2
            if idx < n && b[idx] == 0x3A { // optional ':'
                idx += 1
            }
            guard let tzM = readInt(idx, 2) else { return nil }
            idx += 2
            guard tzH >= 0 && tzH <= 23 && tzM >= 0 && tzM <= 59 else { return nil }
            offsetSeconds = sign * Int64(tzH * 3600 + tzM * 60)
        } else {
            return nil
        }
        guard idx == n else { return nil }

        // Howard Hinnant's exact civil-from-days formula -> days since 1970-01-01.
        let y = Int64(year) - (month <= 2 ? 1 : 0)
        let era = (y >= 0 ? y : y - 399) / 400
        let yoe = y - era * 400
        let mp = Int64(month) + (month > 2 ? -3 : 9)
        let doy = (153 * mp + 2) / 5 + Int64(day) - 1
        let doe = yoe * 365 + yoe / 4 - yoe / 100 + doy
        let days = era * 146097 + doe - 719468
        let utcSeconds = days * 86400 + Int64(hour) * 3600 + Int64(minute) * 60 + Int64(second) - offsetSeconds
        return PreciseTimestamp(seconds: utcSeconds, nanoseconds: nanos)
    }
}

struct StateEvent: Decodable, Equatable {
    let version: Int?
    let source: String?
    let state: String?
    let subagentCount: Int?
    let label: String?
    let model: String?
    let branch: String?
    let workspace: String?
    let contextPercent: Int?
    let sessionID: String?
    let sessionKey: String?
    let terminalProgram: String?
    let terminalSessionID: String?
    let terminalSessionIDInvalid: Bool?
    let terminalTTY: String?
    let terminalTTYInvalid: Bool?
    let hostPID: Int?
    let updatedAt: Date?
    let updatedAtPrecise: PreciseTimestamp?
    let rawEvent: String?

    init(
        version: Int?,
        source: String?,
        state: String?,
        subagentCount: Int?,
        label: String?,
        model: String?,
        branch: String?,
        workspace: String?,
        contextPercent: Int?,
        sessionID: String?,
        sessionKey: String?,
        terminalProgram: String?,
        terminalSessionID: String?,
        terminalSessionIDInvalid: Bool?,
        terminalTTY: String?,
        terminalTTYInvalid: Bool?,
        hostPID: Int?,
        updatedAt: Date?,
        updatedAtPrecise: PreciseTimestamp? = nil,
        rawEvent: String?
    ) {
        self.version = version
        self.source = source
        self.state = state
        self.subagentCount = subagentCount
        self.label = label
        self.model = model
        self.branch = branch
        self.workspace = workspace
        self.contextPercent = contextPercent
        self.sessionID = sessionID
        self.sessionKey = sessionKey
        self.terminalProgram = terminalProgram
        self.terminalSessionID = terminalSessionID
        self.terminalSessionIDInvalid = terminalSessionIDInvalid
        self.terminalTTY = terminalTTY
        self.terminalTTYInvalid = terminalTTYInvalid
        self.hostPID = hostPID
        self.updatedAt = updatedAt
        self.updatedAtPrecise = updatedAtPrecise
        self.rawEvent = rawEvent
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        version = try c.decodeIfPresent(Int.self, forKey: .version)
        source = try c.decodeIfPresent(String.self, forKey: .source)
        state = try c.decodeIfPresent(String.self, forKey: .state)
        subagentCount = try c.decodeIfPresent(Int.self, forKey: .subagentCount)
        label = try c.decodeIfPresent(String.self, forKey: .label)
        model = try c.decodeIfPresent(String.self, forKey: .model)
        branch = try c.decodeIfPresent(String.self, forKey: .branch)
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace)
        contextPercent = try c.decodeIfPresent(Int.self, forKey: .contextPercent)
        sessionID = try c.decodeIfPresent(String.self, forKey: .sessionID)
        sessionKey = try c.decodeIfPresent(String.self, forKey: .sessionKey)
        terminalProgram = try c.decodeIfPresent(String.self, forKey: .terminalProgram)
        terminalSessionID = try c.decodeIfPresent(String.self, forKey: .terminalSessionID)
        terminalSessionIDInvalid = try c.decodeIfPresent(Bool.self, forKey: .terminalSessionIDInvalid)
        terminalTTY = try c.decodeIfPresent(String.self, forKey: .terminalTTY)
        terminalTTYInvalid = try c.decodeIfPresent(Bool.self, forKey: .terminalTTYInvalid)
        hostPID = try c.decodeIfPresent(Int.self, forKey: .hostPID)
        rawEvent = try c.decodeIfPresent(String.self, forKey: .rawEvent)

        if let rawTS = try c.decodeIfPresent(String.self, forKey: .updatedAt) {
            if let pt = PreciseTimestamp.parseRFC3339(rawTS) {
                updatedAtPrecise = pt
                updatedAt = pt.date
            } else {
                let d = try c.decode(Date.self, forKey: .updatedAt)
                updatedAt = d
                updatedAtPrecise = nil
            }
        } else {
            updatedAt = nil
            updatedAtPrecise = nil
        }
    }

    enum CodingKeys: String, CodingKey {
        case version
        case source
        case state
        case subagentCount = "subagent_count"
        case label
        case model
        case branch
        case workspace
        case contextPercent = "context_percent"
        case sessionID = "session_id"
        case sessionKey = "session_key"
        case terminalProgram = "terminal_program"
        case terminalSessionID = "terminal_session_id"
        case terminalSessionIDInvalid = "terminal_session_id_invalid"
        case terminalTTY = "terminal_tty"
        case terminalTTYInvalid = "terminal_tty_invalid"
        case hostPID = "host_pid"
        case updatedAt = "updated_at"
        case rawEvent = "raw_event"
    }

    static let defaultIdleAfter: TimeInterval = 45.0
    static let sleepAfter: TimeInterval = 300.0
    static let minApprovalHold: TimeInterval = 300.0
    static let legacyFreshWindow: TimeInterval = 7200.0

    var parsedState: BuddyState {
        guard let raw = state?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased(),
              let st = BuddyState(rawValue: raw) else {
            return .idle
        }
        return st
    }

    var isHostAlive: Bool {
        if let pid = hostPID, pid != 0 {
            guard let safePID = pid_t(exactly: pid), safePID > 1 else {
                return false
            }
            if kill(safePID, 0) == 0 {
                return true
            }
            return errno == EPERM
        }
        guard let updated = updatedAt else { return false }
        return Date().timeIntervalSince(updated) <= Self.legacyFreshWindow
    }

    func effectiveState(now: Date = Date(), idleAfter: TimeInterval = StateEvent.defaultIdleAfter) -> (BuddyState, Bool) {
        let st = parsedState
        if let updated = updatedAt, (st == .idle || st == .sleeping), now.timeIntervalSince(updated) >= StateEvent.sleepAfter {
            return (.sleeping, true)
        }
        if st == .idle || st == .sleeping || idleAfter <= 0 {
            return (st, false)
        }
        guard let updated = updatedAt else {
            return (st, false)
        }
        var limit = idleAfter
        if st == .waitingApproval && limit < StateEvent.minApprovalHold {
            limit = StateEvent.minApprovalHold
        }
        let elapsed = now.timeIntervalSince(updated)
        if elapsed >= StateEvent.sleepAfter {
            return (.sleeping, true)
        }
        if elapsed > limit {
            return (.idle, true)
        }
        return (st, false)
    }

    var shortSourceBadge: String {
        let raw = (source ?? "").trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        switch raw {
        case "codex": return "Codex"
        case "claude": return "Claude"
        case "agy": return "agy"
        case "gemini": return "Gemini"
        case "opencode": return "OpenCode"
        case "", "generic": return "CLI"
        default: return raw
        }
    }

    var cleanWorkspace: String? {
        let ws = (workspace ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        return ws.isEmpty ? nil : ws
    }

    var shortTTYName: String? {
        guard terminalTTYInvalid != true else { return nil }
        let raw = (terminalTTY ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        guard raw.hasPrefix("/dev/tty"), !raw.contains("..") else { return nil }
        let trimmed = String(raw.dropFirst(5))
        return trimmed.isEmpty ? nil : trimmed
    }

    var cleanToolLabel: String? {
        guard let raw = label, !raw.isEmpty else { return nil }
        // Validate the COMPLETE raw label BEFORE any trimming or lossy cleaning
        // so control characters (\t, \n, \r, ESC), Unicode format controls, or
        // whitespace can never pass through or get concatenated into a tool label.
        for s in raw.unicodeScalars {
            let v = s.value
            if v < 0x20 || v == 0x7F || (v >= 0x80 && v <= 0x9F) || s.properties.generalCategory == .format {
                return nil
            }
        }
        if raw.rangeOfCharacter(from: .whitespacesAndNewlines) != nil {
            return nil
        }
        // Unified full-string filtering matching Go shortToolLabel: reject env
        // assignments, absolute/relative paths, tilde names, drive/URL colons,
        // parent traversals, or leading dots.
        if raw.contains("=") || raw.contains("/") || raw.contains("\\") || raw.contains("~") || raw.contains(":") || raw.contains("..") {
            return nil
        }
        if raw.hasPrefix(".") {
            return nil
        }
        switch raw.lowercased() {
        case "approve?", "approval?", "waiting_approval", "working", "thinking", "idle", "error":
            return nil
        default:
            return raw
        }
    }

    var normalizedSourceKey: String {
        let raw = (source ?? "").trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !raw.isEmpty else { return "generic" }
        var out = ""
        out.reserveCapacity(min(raw.count, 32))
        for s in raw.unicodeScalars {
            let v = s.value
            if (v >= 0x61 && v <= 0x7A) || (v >= 0x30 && v <= 0x39) || v == 0x2D || v == 0x5F {
                out.unicodeScalars.append(s)
                if out.utf8.count >= 32 { break }
            }
        }
        return out.isEmpty ? "generic" : out
    }

    /// Computes the exact same 128-bit SHA-256 logical session key as Go's
    /// `adapter.CanonicalLogicalSessionKey(source, rawSessionID)` so untruncated
    /// pre-v0.8.2 mirrors deduplicate cleanly against newer canonical mirrors.
    static func canonicalLogicalSessionKey(normalizedSource: String, sessionID: String) -> String {
        var data = Data(normalizedSource.utf8)
        data.append(0)
        data.append(contentsOf: sessionID.utf8)
        let digest = SHA256.hash(data: data)
        let hex = digest.prefix(16).map { String(format: "%02x", $0) }.joined()
        return "lsid:\(normalizedSource):\(hex)"
    }

    /// Shared cross-language display-cell upper bound matching Go's
    /// `adapter.IsRecoverableLegacySessionID` in `pkg/adapter/event.go`
    /// byte-for-byte across ASCII, accented Latin, combining marks, CJK,
    /// Emoji, and the 62-65 cell truncation boundary.
    static let legacySessionIDMaxWidth = 62

    private static func isLegacySpaceScalar(_ v: UInt32) -> Bool {
        if v == 0x20 || (v >= 0x09 && v <= 0x0D) { return true }
        if v == 0x85 || v == 0xA0 || v == 0x1680 { return true }
        if v >= 0x2000 && v <= 0x200A { return true }
        if v == 0x2028 || v == 0x2029 || v == 0x202F || v == 0x205F || v == 0x3000 { return true }
        return false
    }

    private static func isLegacyForbiddenScalar(_ v: UInt32) -> Bool {
        if v <= 0x1F || v == 0x7F || (v >= 0x80 && v <= 0x9F) { return true }
        if v >= 0x202A && v <= 0x202E { return true }
        if v >= 0x2066 && v <= 0x2069 { return true }
        if v == 0x200E || v == 0x200F || v == 0x061C || v == 0x200B || v == 0xFEFF { return true }
        return false
    }

    private static func legacySessionIDScalarWidth(_ v: UInt32) -> Int {
        if (v >= 0x0300 && v <= 0x036F)
            || (v >= 0xFE20 && v <= 0xFE2F) {
            return 0
        }
        if (v >= 0x0020 && v <= 0x007E)
            || (v >= 0x00A0 && v <= 0x02FF)
            || (v >= 0x0370 && v <= 0x052F)
            || (v >= 0x1E00 && v <= 0x1FFF)
            || (v >= 0x2010 && v <= 0x2027)
            || (v >= 0x2030 && v <= 0x205E) {
            return 1
        }
        return 2
    }

    static func legacySessionIDCellWidth(_ sid: String) -> Int {
        guard !sid.isEmpty else { return -1 }
        var firstV: UInt32?
        var lastV: UInt32?
        var width = 0
        for scalar in sid.unicodeScalars {
            let v = scalar.value
            if firstV == nil { firstV = v }
            lastV = v
            if isLegacyForbiddenScalar(v) { return -1 }
            width += legacySessionIDScalarWidth(v)
        }
        guard let f = firstV, let l = lastV else { return -1 }
        if isLegacySpaceScalar(f) || isLegacySpaceScalar(l) { return -1 }
        return width
    }

    static func isRecoverableLegacySessionID(_ sid: String) -> Bool {
        let w = legacySessionIDCellWidth(sid)
        return w >= 0 && w <= legacySessionIDMaxWidth
    }

    /// Validated canonical logical session digest (`lsid:<source>:<32hex>`) produced
    /// by Go from the full untruncated, case-sensitive session ID.
    var validatedSessionKey: String? {
        guard let raw = sessionKey, raw.hasPrefix("lsid:") else { return nil }
        let rest = raw.dropFirst(5)
        guard let colonIdx = rest.firstIndex(of: ":") else { return nil }
        let src = rest[..<colonIdx]
        let hex = rest[rest.index(after: colonIdx)...]
        guard !src.isEmpty, src.count <= 32, hex.count == 32 else { return nil }
        for s in src.unicodeScalars {
            let v = s.value
            let ok = (v >= 0x61 && v <= 0x7A) || (v >= 0x30 && v <= 0x39) || v == 0x2D || v == 0x5F
            if !ok { return nil }
        }
        for s in hex.unicodeScalars {
            let v = s.value
            let ok = (v >= 0x30 && v <= 0x39) || (v >= 0x61 && v <= 0x66)
            if !ok { return nil }
        }
        return raw
    }

    /// Validated ASCII terminal session ID, returning nil for absent or invalid values.
    var validTerminalSessionID: String? {
        guard terminalSessionIDInvalid != true, let raw = terminalSessionID, !raw.isEmpty else {
            return nil
        }
        let scalars = Array(raw.unicodeScalars)
        guard scalars.count <= 96, let first = scalars.first else { return nil }
        let fv = first.value
        guard (fv >= 0x30 && fv <= 0x39) || (fv >= 0x41 && fv <= 0x5A) || (fv >= 0x61 && fv <= 0x7A) else {
            return nil
        }
        for s in scalars {
            let v = s.value
            let ok = (v >= 0x30 && v <= 0x39) || (v >= 0x41 && v <= 0x5A) || (v >= 0x61 && v <= 0x7A)
                || v == 0x2D || v == 0x5F || v == 0x2E || v == 0x3A
            if !ok { return nil }
        }
        return raw
    }

    /// True when the event carried a malformed non-empty terminal UUID (distinct
    /// from genuinely absent UUID so storage & UI identity never merge it into TTY).
    var hasInvalidTerminalSessionID: Bool {
        if terminalSessionIDInvalid == true { return true }
        if let raw = terminalSessionID, !raw.isEmpty, validTerminalSessionID == nil {
            return true
        }
        return false
    }

    /// Logical session identity prioritizing the full-length canonical `session_key`
    /// digest (and computing the identical canonical SHA-256 digest for untruncated
    /// legacy `session_id`s while keeping potentially truncated legacy IDs isolated).
    /// When logical ID is absent and terminal UUID is invalid, isolates into an
    /// `invtsid:` namespace rather than falling back to shared `tty:`.
    var logicalSessionIdentity: String? {
        if let sk = validatedSessionKey {
            return sk
        }
        if let rawSID = sessionID, !rawSID.isEmpty {
            let trimmed = rawSID.trimmingCharacters(in: .whitespacesAndNewlines)
            if !trimmed.isEmpty {
                if Self.isRecoverableLegacySessionID(rawSID) {
                    return Self.canonicalLogicalSessionKey(normalizedSource: normalizedSourceKey, sessionID: rawSID)
                }
                // Encode raw UTF-8 bytes as pure ASCII Base64 so Swift's Unicode
                // canonical equivalence (e.g. NFC "\u{00E9}" == NFD "e\u{0301}")
                // never merges distinct unrecoverable legacy session IDs in Set/UI.
                let utf8Key = Data(rawSID.utf8).base64EncodedString()
                return "legacy-lsid:\(normalizedSourceKey):\(utf8Key)"
            }
        }
        if hasInvalidTerminalSessionID {
            if let pid = hostPID, pid > 0 {
                return "invtsid:\(normalizedSourceKey):pid:\(pid)"
            }
            if let tty = shortTTYName {
                return "invtsid:\(normalizedSourceKey):tty:\(tty.lowercased())"
            }
            return "invtsid:\(normalizedSourceKey)"
        }
        if let tsid = validTerminalSessionID {
            return "tsid:\(tsid.lowercased())"
        }
        if let tty = shortTTYName { return "tty:\(tty.lowercased())" }
        if let pid = hostPID, pid > 0 { return "pid:\(pid)" }
        return nil
    }

    var sessionIdentityKey: String {
        if let id = logicalSessionIdentity {
            return id
        }
        return "src:\(normalizedSourceKey)|\(Int(updatedAt?.timeIntervalSince1970 ?? 0))"
    }

    /// Exact UTC timestamp with nanosecond precision for strict precedence ordering.
    var preciseTimestamp: PreciseTimestamp {
        if let pt = updatedAtPrecise { return pt }
        guard let d = updatedAt else { return .distantPast }
        let ti = d.timeIntervalSince1970
        let sec = Int64(floor(ti))
        let ns = Int32(max(0, min(999_999_999, Int64(((ti - Double(sec)) * 1_000_000_000.0).rounded()))))
        return PreciseTimestamp(seconds: sec, nanoseconds: ns)
    }

    /// Precedence order when reconciling primary `state.json`, legacy fallback
    /// `state.json`, canonical `sessions/`, and legacy `sessions/` for the same
    /// logical session:
    ///   1. Strictly newer lossless UTC timestamp (seconds + nanoseconds) wins.
    ///   2. On exact nanosecond tie, canonical schema (`validatedSessionKey != nil`)
    ///      supersedes legacy records lacking `session_key`.
    static func isHigherPrecedence(_ lhs: StateEvent, than rhs: StateEvent) -> Bool {
        let lt = lhs.preciseTimestamp
        let rt = rhs.preciseTimestamp
        if lt != rt { return lt > rt }
        let lh = (lhs.validatedSessionKey != nil)
        let rh = (rhs.validatedSessionKey != nil)
        if lh != rh { return lh }
        return false
    }

    /// Reconciles candidate events (mirrors + primary/legacy fallback states)
    /// uniformly by logical session identity and precedence BEFORE any caller
    /// filters by state (e.g. `.waitingApproval` or `.isUrgent`), so an older or
    /// same-timestamp legacy fallback can never resurrect an already-cleared
    /// approval.
    static func mergeCanonicalSessions(_ events: [StateEvent]) -> [StateEvent] {
        let sorted = events.sorted { isHigherPrecedence($0, than: $1) }
        var out: [StateEvent] = []
        out.reserveCapacity(sorted.count)
        var seenIdentities = Set<String>()
        for ev in sorted {
            let key = ev.sessionIdentityKey
            if !seenIdentities.insert(key).inserted { continue }
            out.append(ev)
        }
        return out
    }

    func approvalTargetTag(includeTTY: Bool = false) -> String {
        var parts: [String] = [shortSourceBadge]
        if let ws = cleanWorkspace {
            parts.append(ws)
        } else if let tty = shortTTYName {
            parts.append(tty)
        } else if let pid = hostPID, pid > 0 {
            parts.append("pid \(pid)")
        }
        var base = parts.joined(separator: " · ")
        var details: [String] = []
        if let tool = cleanToolLabel {
            details.append(tool)
        }
        if includeTTY, cleanWorkspace != nil, let tty = shortTTYName {
            details.append(tty)
        }
        if !details.isEmpty {
            base += " (\(details.joined(separator: " · ")))"
        }
        return base
    }

    func compactApprovalPill(for locale: UILocale, pendingCount: Int) -> String {
        let prefix: String
        if pendingCount > 1 {
            prefix = (locale == .zh) ? "◈ \(pendingCount)待审批" : "◈ \(pendingCount) approvals"
        } else {
            prefix = (locale == .zh) ? "◈ 待审批" : "◈ approve"
        }
        return "\(prefix) · \(approvalTargetTag(includeTTY: false))"
    }

    func approvalMenuTitle(for locale: UILocale) -> String {
        let prefix = (locale == .zh) ? "待审批：" : "Approve: "
        return prefix + approvalTargetTag(includeTTY: true)
    }

    func caption(effectiveState: BuddyState, isStale: Bool, levelTag: String? = nil) -> String {
        let src = (source ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        let lbl = (label ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        let lvSuffix = (levelTag.flatMap { $0.isEmpty ? nil : " · \($0)" }) ?? ""

        if effectiveState == .subagentsRunning, let count = subagentCount, count > 0 {
            if !src.isEmpty && src != "generic" {
                return "\(effectiveState.icon) \(src) · \(count) subagents"
            }
            return "\(effectiveState.icon) \(count) subagents"
        }

        if !isStale && effectiveState != .idle {
            if !src.isEmpty && src != "generic" && !lbl.isEmpty && lbl.lowercased() != effectiveState.shortLabel {
                return "\(effectiveState.icon) \(src) · \(lbl)"
            }
            if !src.isEmpty && src != "generic" {
                return "\(effectiveState.icon) \(src) · \(effectiveState.shortLabel)\(lvSuffix)"
            }
            if !lbl.isEmpty {
                return "\(effectiveState.icon) \(lbl)"
            }
        }

        if !src.isEmpty && src != "generic" && effectiveState == .idle && !isStale {
            return "\(effectiveState.icon) \(src) · idle\(lvSuffix)"
        }
        return "\(effectiveState.icon) \(effectiveState.shortLabel)\(lvSuffix)"
    }
}

// MARK: - Nickname Validation (Shared Parity with Go pkg/growth/nickname.go)

enum NicknameValidationResult: Equatable {
    case valid(String)
    case invalid(zh: String, en: String)
}

enum NicknameValidator {
    static let maxDisplayWidth: Int = 12

    /// Validates a creature nickname against strict width & safe-character rules:
    /// - Empty (after trimming outer ASCII spaces) is valid and clears the nickname.
    /// - Allowed scalars: A-Z, a-z, 0-9 (width 1), common CJK U+4E00..U+9FFF (width 2),
    ///   and safe separators '-', '_', '·' (U+00B7), single ASCII space ' ' (width 1).
    /// - Rejects rare CJK extensions, emojis, combining marks (Zalgo), zero-width/bidi
    ///   control characters, newlines/tabs, and any overflow past 12 visual units.
    static func validate(_ raw: String) -> NicknameValidationResult {
        for scalar in raw.unicodeScalars {
            if scalar.value == 0x0A || scalar.value == 0x0D || scalar.value == 0x09 {
                return .invalid(
                    zh: "昵称不能包含换行或制表符。",
                    en: "Nickname cannot contain newlines or tabs."
                )
            }
        }
        let trimmed = raw.trimmingCharacters(in: CharacterSet(charactersIn: " "))
        if trimmed.isEmpty {
            return .valid("")
        }

        var width = 0
        var hasContent = false
        var prevSpace = false

        for scalar in trimmed.unicodeScalars {
            let v = scalar.value
            if (v >= 0x41 && v <= 0x5A) || (v >= 0x61 && v <= 0x7A) || (v >= 0x30 && v <= 0x39) {
                width += 1
                hasContent = true
                prevSpace = false
            } else if v >= 0x4E00 && v <= 0x9FFF {
                width += 2
                hasContent = true
                prevSpace = false
            } else if v == 0x2D || v == 0x5F || v == 0x00B7 {
                width += 1
                prevSpace = false
            } else if v == 0x20 {
                if prevSpace {
                    return .invalid(
                        zh: "昵称不能包含连续空格。",
                        en: "Nickname cannot contain consecutive spaces."
                    )
                }
                width += 1
                prevSpace = true
            } else {
                return .invalid(
                    zh: "包含不支持的字符「\(String(scalar))」。仅支持常用汉字、A-Z、0-9 及 - _ · 空格。",
                    en: "Unsupported character \"\(String(scalar))\". Only common CJK, A-Z, 0-9, and - _ · space are allowed."
                )
            }

            if width > maxDisplayWidth {
                return .invalid(
                    zh: "昵称过长：最多 6 个汉字或 12 个英文/数字（视觉宽度 ≤ \(maxDisplayWidth)）。",
                    en: "Nickname too long: max 6 CJK chars or 12 ASCII chars (visual width ≤ \(maxDisplayWidth))."
                )
            }
        }

        if !hasContent {
            return .invalid(
                zh: "昵称至少需要包含 1 个汉字、字母或数字。",
                en: "Nickname must include at least one letter, digit, or CJK character."
            )
        }
        return .valid(trimmed)
    }

    static func sanitizeOrNil(_ raw: String?) -> String? {
        guard let raw = raw, !raw.isEmpty else { return nil }
        if case .valid(let clean) = validate(raw), !clean.isEmpty {
            return clean
        }
        return nil
    }
}

// MARK: - Growth, Atlas & Achievements Models

struct SpeciesProgress: Decodable, Equatable {
    let species: String
    let nickname: String?
    let personality: String?
    let level: Int
    let xp: Int
    let totalXP: Int
    let stage: Int
    let pendingEvolutionStage: Int?
    let unlockedStages: [Int]?
    let locked: Bool?
    let displayStageOverride: Int?
    let creatorHandle: String?
    let creatorTag: String?
    let chroma: Bool?
    let chromaHueShift: Int?
    let originalTrainer: String?
    let tradeCount: Int?
    let mutationTag: String?
    let evolvedAt: Date?

    enum CodingKeys: String, CodingKey {
        case species
        case nickname
        case personality
        case level
        case xp
        case totalXP = "total_xp"
        case stage
        case pendingEvolutionStage = "pending_evolution_stage"
        case unlockedStages = "unlocked_stages"
        case locked
        case displayStageOverride = "display_stage_override"
        case creatorHandle = "creator_handle"
        case creatorTag = "creator_tag"
        case chroma
        case chromaHueShift = "chroma_hue_shift"
        case originalTrainer = "original_trainer"
        case tradeCount = "trade_count"
        case mutationTag = "mutation_tag"
        case evolvedAt = "evolved_at"
    }

    var isChroma: Bool {
        chroma == true && effectiveChromaShift != 0
    }

    var effectiveChromaShift: Int {
        guard chroma == true, let raw = chromaHueShift else { return 0 }
        return ((raw % 360) + 360) % 360
    }

    var sanitizedNickname: String? {
        NicknameValidator.sanitizeOrNil(nickname)
    }

    var effectivePersonality: PersonalityKind {
        PersonalityKind.parse(personality, species: species)
    }

    var hasPendingEvolution: Bool {
        !isLocked && (pendingEvolutionStage ?? 0) > max(1, stage)
    }

    func hasUnlocked(stage s: Int) -> Bool {
        if s <= 1 { return true }
        return (unlockedStages ?? [1]).contains(s)
    }

    var effectiveDisplayStage: Int {
        if let ov = displayStageOverride, ov > 0, hasUnlocked(stage: ov) {
            return ov
        }
        return max(1, stage)
    }

    var isLocked: Bool {
        locked ?? false
    }
}

struct NoticeEvent: Decodable, Equatable {
    let kind: String
    let species: String?
    let fromStage: Int?
    let toStage: Int?
    let stageName: String?
    let level: Int?
    let id: String?
    let title: String?
    let rewardXP: Int?
    let originalTrainer: String?
    let chroma: Bool?
    let chromaHueShift: Int?
    let mutationTag: String?
    let at: Date?

    enum CodingKeys: String, CodingKey {
        case kind
        case species
        case fromStage = "from_stage"
        case toStage = "to_stage"
        case stageName = "stage_name"
        case level
        case id
        case title
        case rewardXP = "reward_xp"
        case originalTrainer = "original_trainer"
        case chroma
        case chromaHueShift = "chroma_hue_shift"
        case mutationTag = "mutation_tag"
        case at
    }
}

struct NutrientsModel: Decodable, Equatable {
    let compute: Int?
    let craft: Int?
    let swarm: Int?
    let grit: Int?
    let night: Int?

    var computeVal: Int { compute ?? 0 }
    var craftVal: Int { craft ?? 0 }
    var swarmVal: Int { swarm ?? 0 }
    var gritVal: Int { grit ?? 0 }
    var nightVal: Int { night ?? 0 }
}

struct ActiveEggModel: Decodable, Equatable {
    let eggID: String
    let startedAt: Date?
    let requiredMinutes: Int?
    let requiredHeat: Int?
    let currentHeat: Int?
    let nutrients: NutrientsModel?
    let stage: Int?
    let readyToHatch: Bool?

    enum CodingKeys: String, CodingKey {
        case eggID = "egg_id"
        case startedAt = "started_at"
        case requiredMinutes = "required_minutes"
        case requiredHeat = "required_heat"
        case currentHeat = "current_heat"
        case nutrients
        case stage
        case readyToHatch = "ready_to_hatch"
    }

    func timePercent(now: Date = Date()) -> Int {
        guard let started = startedAt else { return 0 }
        let req = max(1, requiredMinutes ?? 120)
        let elapsedMin = max(0, now.timeIntervalSince(started) / 60.0)
        if !elapsedMin.isFinite || elapsedMin <= 0 { return 0 }
        let ratio = elapsedMin / Double(req)
        if !ratio.isFinite || ratio >= 1.0 { return 100 }
        return min(100, max(0, Int(ratio * 100.0)))
    }

    var heatPercent: Int {
        let req = max(1, requiredHeat ?? 100)
        let cur = currentHeat ?? 0
        if cur <= 0 { return 0 }
        if cur >= req { return 100 }
        let ratio = Double(cur) / Double(req)
        if !ratio.isFinite { return 100 }
        return min(100, max(0, Int(ratio * 100.0)))
    }

    func isReady(now: Date = Date()) -> Bool {
        if readyToHatch == true { return true }
        return timePercent(now: now) >= 100 && heatPercent >= 100
    }

    func overallPercent(now: Date = Date()) -> Int {
        let t = timePercent(now: now)
        let h = heatPercent
        if t >= 100 && h >= 100 { return 100 }
        return min(99, (t + h) / 2)
    }

    func liveStage(now: Date = Date()) -> Int {
        if isReady(now: now) || overallPercent(now: now) >= 85 { return 3 }
        if overallPercent(now: now) >= 40 { return 2 }
        return max(1, stage ?? 1)
    }
}

struct GrowthProfile: Decodable, Equatable {
    let version: Int?
    let activeSpecies: String?
    let species: [String: SpeciesProgress]?
    let nutrients: NutrientsModel?
    let activeEgg: ActiveEggModel?
    let totalHatched: Int?
    let totalTrades: Int?
    let achievements: [String: Date]?
    let totalTurns: Int?
    let totalTools: Int?
    let totalSubagentRuns: Int?
    let maxParallelSubagents: Int?
    let totalApprovals: Int?
    let totalRecoveries: Int?
    let cliCounts: [String: Int]?
    let streakDays: Int?
    let lastEvolution: NoticeEvent?
    let lastAchievement: NoticeEvent?
    let lastHatch: NoticeEvent?
    let lastTrade: NoticeEvent?

    enum CodingKeys: String, CodingKey {
        case version
        case activeSpecies = "active_species"
        case species
        case nutrients
        case activeEgg = "active_egg"
        case totalHatched = "total_hatched"
        case totalTrades = "total_trades"
        case achievements
        case totalTurns = "total_turns"
        case totalTools = "total_tools"
        case totalSubagentRuns = "total_subagent_runs"
        case maxParallelSubagents = "max_parallel_subagents"
        case totalApprovals = "total_approvals"
        case totalRecoveries = "total_recoveries"
        case cliCounts = "cli_counts"
        case streakDays = "streak_days"
        case lastEvolution = "last_evolution"
        case lastAchievement = "last_achievement"
        case lastHatch = "last_hatch"
        case lastTrade = "last_trade"
    }

    static func xpForNextLevel(_ level: Int) -> Int {
        return 40 + (max(1, level) - 1) * 20
    }

    static func progressBar(xp: Int, level: Int, width: Int = 8) -> (String, Int) {
        if level >= 99 {
            return (String(repeating: "█", count: width), 100)
        }
        let need = max(1, xpForNextLevel(level))
        let pct = min(100, max(0, (xp * 100) / need))
        let filled = min(width, (pct * width) / 100)
        return (String(repeating: "█", count: filled) + String(repeating: "░", count: width - filled), pct)
    }

    func progress(for name: String) -> SpeciesProgress {
        let key = name.lowercased()
        if let sp = species?[key] {
            return sp
        }
        return SpeciesProgress(
            species: key,
            nickname: nil,
            personality: nil,
            level: 1,
            xp: 0,
            totalXP: 0,
            stage: 1,
            pendingEvolutionStage: nil,
            unlockedStages: [1],
            locked: false,
            displayStageOverride: 0,
            creatorHandle: nil,
            creatorTag: nil,
            chroma: nil,
            chromaHueShift: nil,
            originalTrainer: nil,
            tradeCount: nil,
            mutationTag: nil,
            evolvedAt: nil
        )
    }
}

struct AchievementMeta {
    let id: String
    let title: String
    let name: String
    let rewardXP: Int
}

enum AchievementCatalog {
    static let all: [AchievementMeta] = [
        AchievementMeta(id: "first_spark", title: "初遇火花", name: "First Spark", rewardXP: 20),
        AchievementMeta(id: "ten_turns", title: "渐入佳境", name: "In The Flow", rewardXP: 30),
        AchievementMeta(id: "century_coder", title: "百战码神", name: "Century Coder", rewardXP: 60),
        AchievementMeta(id: "tool_smith", title: "工具匠人", name: "Tool Smith", rewardXP: 30),
        AchievementMeta(id: "swarm_rookie", title: "蜂群初现", name: "Swarm Rookie", rewardXP: 25),
        AchievementMeta(id: "swarm_commander", title: "蜂群指挥官", name: "Swarm Commander", rewardXP: 50),
        AchievementMeta(id: "trust_and_verify", title: "审慎之眼", name: "Trust & Verify", rewardXP: 35),
        AchievementMeta(id: "bug_slayer", title: "逆境翻盘", name: "Bug Slayer", rewardXP: 40),
        AchievementMeta(id: "night_owl", title: "深夜码农", name: "Night Owl", rewardXP: 35),
        AchievementMeta(id: "polyglot_trainer", title: "多栖训练家", name: "Polyglot Trainer", rewardXP: 40),
        AchievementMeta(id: "streak_3", title: "三日连击", name: "3-Day Streak", rewardXP: 40),
        AchievementMeta(id: "first_evolution", title: "初次进化", name: "First Evolution", rewardXP: 50),
        AchievementMeta(id: "apex_form", title: "终极形态", name: "Apex Form", rewardXP: 60),
        AchievementMeta(id: "egg_keeper", title: "孵蛋守护者", name: "Egg Keeper", rewardXP: 30),
        AchievementMeta(id: "balanced_diet", title: "五维均衡", name: "Balanced Diet", rewardXP: 45),
        AchievementMeta(id: "trio_collector", title: "三栖伙伴", name: "Trio Collector", rewardXP: 60),
        AchievementMeta(id: "first_trade", title: "量子握手", name: "Quantum Handshake", rewardXP: 40),
        AchievementMeta(id: "chroma_spark", title: "棱彩异变", name: "Chroma Resonance", rewardXP: 80),
    ]
}

// MARK: - Declarative JSON Species Packs

struct FrameSpec: Decodable {
    let color: String?
    let pixels: [String]?
}

struct StateAnimSpec: Decodable {
    let fps: Int?
    let frames: [FrameSpec]
}

struct EvolutionStageSpec: Decodable {
    let stage: Int
    let dexNumber: Int?
    let name: String?
    let title: String?
    let minLevel: Int?
    let locomotion: String?
    let description: String?
    let palette: [String: String]?
    let states: [String: StateAnimSpec]
}

struct CreatorMetaSpec: Decodable {
    let handle: String?
    let tag: String?
    let pubkeyShort: String?
    let forgedWith: String?
    let createdAt: String?

    enum CodingKeys: String, CodingKey {
        case handle
        case tag
        case pubkeyShort = "pubkey_short"
        case forgedWith = "forged_with"
        case createdAt = "created_at"
    }
}

struct ThemeSpec: Decodable {
    let name: String
    let localAlias: String?
    let displayName: String?
    let description: String?
    let kind: String?
    let starter: Bool?
    let dexNumber: Int?
    let element: String?
    let locomotion: String?
    let rarity: String?
    let dlcPack: String?
    let genomeHash: String?
    let creator: CreatorMetaSpec?
    let renderMode: String?
    let width: Int
    let height: Int
    let palette: [String: String]?
    let states: [String: StateAnimSpec]?
    let evolutions: [EvolutionStageSpec]?

    enum CodingKeys: String, CodingKey {
        case name, displayName, description, kind, starter, dexNumber, element, locomotion, rarity
        case localAlias = "local_alias"
        case dlcPack = "dlc_pack"
        case genomeHash = "genome_hash"
        case creator, renderMode, width, height, palette, states, evolutions
    }
}

struct ProgressionTierModel: Decodable, Equatable {
    let minLevel: Int
    let labelZH: String?
    let labelEN: String?

    enum CodingKeys: String, CodingKey {
        case minLevel = "min_level"
        case labelZH = "label_zh"
        case labelEN = "label_en"
    }
}

struct ProgressionThemeModel: Decodable, Equatable {
    let id: String
    let displayName: String?
    let nutrientLabels: [String: String]?
    let tiers: [ProgressionTierModel]?

    enum CodingKeys: String, CodingKey {
        case id
        case displayName = "display_name"
        case nutrientLabels = "nutrient_labels"
        case tiers
    }

    func tier(for level: Int) -> ProgressionTierModel? {
        guard let tiers = tiers, !tiers.isEmpty else { return nil }
        var best: ProgressionTierModel?
        for t in tiers {
            if level >= t.minLevel {
                if best == nil || t.minLevel >= best!.minLevel {
                    best = t
                }
            }
        }
        return best
    }

    func formatLevelBadge(level: Int, locale: UILocale) -> String {
        let base = "Lv.\(level)"
        guard let matched = tier(for: level) else { return base }
        let zh = matched.labelZH?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let en = matched.labelEN?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        switch locale {
        case .en:
            if !en.isEmpty { return "\(base) · \(en)" }
            if !zh.isEmpty { return "\(base) · \(zh)" }
            return base
        case .zh:
            if !zh.isEmpty { return "\(base) · \(zh)" }
            if !en.isEmpty { return "\(base) · \(en)" }
            return base
        }
    }

    func nutrientLabel(for key: String, fallback: String) -> String {
        if let mapped = nutrientLabels?[key.lowercased()]?.trimmingCharacters(in: .whitespacesAndNewlines), !mapped.isEmpty {
            return mapped
        }
        return fallback
    }
}

struct DLCManifestModel: Decodable, Equatable {
    let id: String
    let name: String?
    let titleZH: String?
    let titleEN: String?
    let version: String?
    let description: String?
    let author: String?
    let license: String?
    let speciesFiles: [String]?
    let eggFiles: [String]?
    let progressionTheme: ProgressionThemeModel?

    enum CodingKeys: String, CodingKey {
        case id, name, version, description, author, license
        case titleZH = "title_zh"
        case titleEN = "title_en"
        case speciesFiles = "species_files"
        case eggFiles = "egg_files"
        case progressionTheme = "progression_theme"
    }

    var normalizedID: String {
        id.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    }

    func effectiveTitle(for locale: UILocale) -> String {
        let zh = titleZH?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let en = titleEN?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        switch locale {
        case .en:
            if !en.isEmpty { return en }
            if !zh.isEmpty { return zh }
        case .zh:
            if !zh.isEmpty { return zh }
            if !en.isEmpty { return en }
        }
        if let n = name?.trimmingCharacters(in: .whitespacesAndNewlines), !n.isEmpty {
            return n
        }
        return normalizedID
    }
}

struct CompiledFrame {
    let rows: [[UInt8]]
}

struct CompiledAnimation {
    let fps: Double
    let frames: [CompiledFrame]
}

struct CompiledStage {
    let stage: Int
    let dexNumber: Int
    let name: String
    let title: String
    let minLevel: Int
    let locomotion: LocomotionKind?
    let palette: [UInt8: CGColor]
    let animations: [BuddyState: CompiledAnimation]

    var fullLabel: String {
        if !title.isEmpty && !name.isEmpty {
            return "\(title) (\(name))"
        }
        return !title.isEmpty ? title : name
    }

    func shortName(for locale: UILocale) -> String {
        switch locale {
        case .zh:
            return !title.isEmpty ? title : name
        case .en:
            return !name.isEmpty ? name : title
        }
    }

    var dexTag: String {
        dexNumber > 0 ? String(format: "#%03d", dexNumber) : "---"
    }

    func animation(for state: BuddyState) -> CompiledAnimation {
        if let anim = animations[state], !anim.frames.isEmpty {
            return anim
        }
        if (state == .subagentsRunning || state == .thinking), let work = animations[.working], !work.frames.isEmpty {
            return work
        }
        if let idle = animations[.idle], !idle.frames.isEmpty {
            return idle
        }
        if let first = animations.values.first(where: { !$0.frames.isEmpty }) {
            return first
        }
        return CompiledAnimation(fps: 2, frames: [])
    }
}

struct CompiledTheme {
    let name: String
    let displayName: String
    let kind: String
    let isStarter: Bool
    let element: String
    let defaultLocomotion: LocomotionKind
    let rarity: String
    let dlcPack: String?
    let genomeHash: String?
    let creatorHandle: String?
    let creatorTag: String?
    let pixelWidth: Int
    let pixelHeight: Int
    let stages: [CompiledStage]
    let isCustom: Bool

    var isEgg: Bool { kind == "egg" }

    var creatorBadge: String? {
        guard let h = creatorHandle, !h.isEmpty else { return nil }
        if let tag = creatorTag, !tag.isEmpty {
            return "by \(h) · \(tag)"
        }
        return "by \(h)"
    }

    func locomotion(for stageNum: Int) -> LocomotionKind {
        stageObj(for: stageNum).locomotion ?? defaultLocomotion
    }

    func stageObj(for stageNum: Int) -> CompiledStage {
        if let exact = stages.first(where: { $0.stage == stageNum }) {
            return exact
        }
        if let lower = stages.filter({ $0.stage <= stageNum }).max(by: { $0.stage < $1.stage }) {
            return lower
        }
        return stages[0]
    }

    func animation(for state: BuddyState, stage: Int = 1) -> CompiledAnimation {
        stageObj(for: stage).animation(for: state)
    }

    func palette(for stage: Int = 1) -> [UInt8: CGColor] {
        stageObj(for: stage).palette
    }

    private static func compilePalette(base: [String: String]?, override: [String: String]? = nil) -> [UInt8: CGColor] {
        var merged = base ?? [:]
        if let ov = override {
            for (k, v) in ov { merged[k] = v }
        }
        var palette: [UInt8: CGColor] = [:]
        for (k, v) in merged {
            guard k.utf8.count == 1, let byte = k.utf8.first else { continue }
            let val = v.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            if val == "transparent" || val == "none" || val.isEmpty { continue }
            if let color = NSColor(hex: val)?.cgColor {
                palette[byte] = color
            }
        }
        return palette
    }

    private static func compileStates(_ rawStates: [String: StateAnimSpec], pxW: Int, pxH: Int) -> [BuddyState: CompiledAnimation] {
        var anims: [BuddyState: CompiledAnimation] = [:]
        for (rawState, animSpec) in rawStates {
            guard let st = BuddyState(rawValue: rawState) else { continue }
            var compiledFrames: [CompiledFrame] = []
            for fr in animSpec.frames {
                guard let pxLines = fr.pixels, !pxLines.isEmpty else { continue }
                var grid: [[UInt8]] = []
                grid.reserveCapacity(pxH)
                for rowIdx in 0..<pxH {
                    if rowIdx < pxLines.count {
                        var bytes = Array(pxLines[rowIdx].utf8)
                        if bytes.count < pxW {
                            bytes.append(contentsOf: repeatElement(UInt8(ascii: "."), count: pxW - bytes.count))
                        } else if bytes.count > pxW {
                            bytes = Array(bytes.prefix(pxW))
                        }
                        grid.append(bytes)
                    } else {
                        grid.append(Array(repeating: UInt8(ascii: "."), count: pxW))
                    }
                }
                compiledFrames.append(CompiledFrame(rows: grid))
            }
            if !compiledFrames.isEmpty {
                let fps = (animSpec.fps ?? 0) > 0 ? Double(animSpec.fps!) : st.defaultFPS
                anims[st] = CompiledAnimation(fps: fps, frames: compiledFrames)
            }
        }
        return anims
    }

    static func compile(from spec: ThemeSpec, isCustom: Bool, dlcPackOverride: String? = nil) -> CompiledTheme? {
        let mode = (spec.renderMode ?? "").lowercased()
        let hasPalette = !(spec.palette?.isEmpty ?? true)
        guard mode == "pixel" || (mode.isEmpty && hasPalette) else { return nil }
        guard spec.width >= 1, spec.width <= 32, spec.height >= 1, spec.height <= 16 else { return nil }

        let pxW = spec.width
        let pxH = spec.height * 2
        let display = (spec.displayName?.trimmingCharacters(in: .whitespacesAndNewlines)).flatMap { $0.isEmpty ? nil : $0 } ?? spec.name
        let basePalette = compilePalette(base: spec.palette)

        var compiledStages: [CompiledStage] = []
        if let evs = spec.evolutions, !evs.isEmpty {
            let safeBaseDex: Int = {
                guard let d = spec.dexNumber, d > 0, d <= 999_999 else { return 0 }
                return d
            }()
            for (idx, ev) in evs.prefix(16).enumerated() {
                let anims = compileStates(ev.states, pxW: pxW, pxH: pxH)
                guard let idle = anims[.idle], !idle.frames.isEmpty else { continue }
                let pal = (ev.palette?.isEmpty ?? true) ? basePalette : compilePalette(base: spec.palette, override: ev.palette)
                let dex: Int
                if let evDex = ev.dexNumber, evDex >= 0, evDex <= 999_999 {
                    dex = evDex
                } else if safeBaseDex > 0 {
                    dex = min(999_999, safeBaseDex + idx)
                } else {
                    dex = 0
                }
                compiledStages.append(CompiledStage(
                    stage: max(1, min(99, ev.stage)),
                    dexNumber: dex,
                    name: ev.name ?? display,
                    title: ev.title ?? "",
                    minLevel: max(1, min(999, ev.minLevel ?? 1)),
                    locomotion: ev.locomotion.flatMap { LocomotionKind(rawValue: $0.lowercased()) },
                    palette: pal,
                    animations: anims
                ))
            }
            compiledStages.sort { $0.stage < $1.stage }
        }

        if compiledStages.isEmpty, let states = spec.states {
            let anims = compileStates(states, pxW: pxW, pxH: pxH)
            guard let idle = anims[.idle], !idle.frames.isEmpty else { return nil }
            let singleDex = (spec.dexNumber ?? 0)
            compiledStages.append(CompiledStage(
                stage: 1,
                dexNumber: (singleDex >= 0 && singleDex <= 999_999) ? singleDex : 0,
                name: display,
                title: "",
                minLevel: 1,
                locomotion: nil,
                palette: basePalette,
                animations: anims
            ))
        }

        guard !compiledStages.isEmpty else { return nil }
        let baseLoc = spec.locomotion.flatMap { LocomotionKind(rawValue: $0.lowercased()) } ?? .walker
        let resolvedDLC = dlcPackOverride ?? spec.dlcPack?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let normalizedDLC = (resolvedDLC?.isEmpty == true) ? nil : resolvedDLC
        let resolvedName: String = {
            if let alias = spec.localAlias?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased(), !alias.isEmpty {
                return alias
            }
            return spec.name.lowercased()
        }()
        return CompiledTheme(
            name: resolvedName,
            displayName: display,
            kind: (spec.kind ?? "species").lowercased(),
            isStarter: spec.starter ?? false,
            element: spec.element ?? "custom",
            defaultLocomotion: baseLoc,
            rarity: spec.rarity ?? "common",
            dlcPack: normalizedDLC,
            genomeHash: spec.genomeHash,
            creatorHandle: spec.creator?.handle,
            creatorTag: spec.creator?.tag,
            pixelWidth: pxW,
            pixelHeight: pxH,
            stages: compiledStages,
            isCustom: isCustom
        )
    }
}

struct ThemeBundleLoadResult: @unchecked Sendable {
    let themes: [CompiledTheme]
    let dlcs: [String: DLCManifestModel]
    let dlcOrder: [String]
}

enum ThemeStore {
    static let maxCustomFileBytes = 256 * 1024
    static let maxManifestBytes = 64 * 1024

    /// Safely opens and reads up to `maxBytes` from a regular non-symlink file,
    /// rejecting FIFOs/devices/symlinks and enforcing containment inside `confinedRoot`.
    private static func readBoundedRegularFile(at url: URL, maxBytes: Int, confinedRoot: URL? = nil) -> Data? {
        var lst = stat()
        guard lstat(url.path, &lst) == 0 else { return nil }
        guard (lst.st_mode & S_IFMT) == S_IFREG else { return nil }
        if lst.st_size > Int64(maxBytes) { return nil }

        let resolvedFile = url.resolvingSymlinksInPath().standardizedFileURL
        if let root = confinedRoot {
            let resolvedRoot = root.resolvingSymlinksInPath().standardizedFileURL.path
            let prefix = resolvedRoot.hasSuffix("/") ? resolvedRoot : (resolvedRoot + "/")
            guard resolvedFile.path.hasPrefix(prefix) else { return nil }
        }

        let fd = open(resolvedFile.path, O_RDONLY | O_NOFOLLOW | O_NONBLOCK)
        guard fd >= 0 else { return nil }
        defer { close(fd) }

        var fst = stat()
        guard fstat(fd, &fst) == 0, (fst.st_mode & S_IFMT) == S_IFREG else { return nil }
        if fst.st_size > Int64(maxBytes) { return nil }

        let fh = FileHandle(fileDescriptor: fd, closeOnDealloc: false)
        guard let data = try? fh.read(upToCount: maxBytes + 1), data.count <= maxBytes else {
            return nil
        }
        return data
    }

    static func defaultDLCDirectory() -> URL {
        let env = ProcessInfo.processInfo.environment
        if let explicit = env["HEXMOSS_DLC_DIR"]?.trimmingCharacters(in: .whitespacesAndNewlines), !explicit.isEmpty {
            return URL(fileURLWithPath: explicit, isDirectory: true)
        }
        if let xdg = env["XDG_CONFIG_HOME"]?.trimmingCharacters(in: .whitespacesAndNewlines), !xdg.isEmpty {
            return URL(fileURLWithPath: xdg, isDirectory: true)
                .appendingPathComponent("hexmoss", isDirectory: true)
                .appendingPathComponent("dlc", isDirectory: true)
        }
        return FileManager.default.homeDirectoryForCurrentUser
            .appendingPathComponent(".config/hexmoss/dlc", isDirectory: true)
    }

    static func loadBuiltinOnly() -> [CompiledTheme] {
        var out: [CompiledTheme] = []
        if let resURL = Bundle.main.url(forResource: "themes", withExtension: "json"),
           let data = try? Data(contentsOf: resURL),
           let specs = try? JSONDecoder().decode([ThemeSpec].self, from: data) {
            for spec in specs {
                if let compiled = CompiledTheme.compile(from: spec, isCustom: false) {
                    out.append(compiled)
                }
            }
        }
        return out
    }

    static func loadAll() -> [CompiledTheme] {
        loadBundle(disabledDLCs: []).themes
    }

    static func loadBundle(disabledDLCs: [String]) -> ThemeBundleLoadResult {
        var byName: [String: CompiledTheme] = [:]
        var order: [String] = []
        var dlcs: [String: DLCManifestModel] = [:]
        var dlcOrder: [String] = []

        func register(_ compiled: CompiledTheme) {
            if byName[compiled.name] == nil {
                order.append(compiled.name)
            }
            byName[compiled.name] = compiled
        }

        // 1. Embedded Core Atlas packs exported from Go packs/*.json (--builtin-only)
        for compiled in loadBuiltinOnly() {
            register(compiled)
        }

        // 2. Discover enabled DLC expansion packs from ~/.config/hexmoss/dlc/<id>/dlc-manifest.json
        let disabledSet = Set(disabledDLCs.map { $0.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() })
        let dlcRoot = defaultDLCDirectory()
        if let subdirs = try? FileManager.default.contentsOfDirectory(
            at: dlcRoot,
            includingPropertiesForKeys: [.isDirectoryKey, .isSymbolicLinkKey],
            options: [.skipsHiddenFiles]
        ) {
            for sub in subdirs.sorted(by: { $0.lastPathComponent < $1.lastPathComponent }) {
                let rv = try? sub.resourceValues(forKeys: [.isDirectoryKey, .isSymbolicLinkKey])
                guard rv?.isDirectory == true, rv?.isSymbolicLink != true else { continue }
                let manifestURL = sub.appendingPathComponent("dlc-manifest.json")
                guard let mData = readBoundedRegularFile(at: manifestURL, maxBytes: maxManifestBytes, confinedRoot: sub),
                      let manifest = try? JSONDecoder().decode(DLCManifestModel.self, from: mData) else {
                    continue
                }
                let dlcID = manifest.normalizedID
                guard !dlcID.isEmpty, !disabledSet.contains(dlcID) else { continue }
                dlcs[dlcID] = manifest
                dlcOrder.append(dlcID)

                var relPaths: [String] = []
                if let s = manifest.speciesFiles { relPaths.append(contentsOf: s) }
                if let e = manifest.eggFiles { relPaths.append(contentsOf: e) }
                if relPaths.isEmpty {
                    for folder in ["packs", "eggs"] {
                        let folderURL = sub.appendingPathComponent(folder, isDirectory: true)
                        if let files = try? FileManager.default.contentsOfDirectory(
                            at: folderURL,
                            includingPropertiesForKeys: [.isRegularFileKey, .isSymbolicLinkKey],
                            options: [.skipsHiddenFiles]
                        ) {
                            for f in files.sorted(by: { $0.lastPathComponent < $1.lastPathComponent }) where f.pathExtension.lowercased() == "json" {
                                relPaths.append("\(folder)/\(f.lastPathComponent)")
                            }
                        }
                    }
                }
                for rel in relPaths.prefix(128) {
                    let trimmed = rel.trimmingCharacters(in: .whitespacesAndNewlines)
                    guard !trimmed.isEmpty, !trimmed.hasPrefix("/"), !trimmed.contains(".."), !trimmed.contains("\\") else {
                        continue
                    }
                    let packURL = sub.appendingPathComponent(trimmed)
                    guard let pData = readBoundedRegularFile(at: packURL, maxBytes: maxCustomFileBytes, confinedRoot: sub),
                          let spec = try? JSONDecoder().decode(ThemeSpec.self, from: pData),
                          let compiled = CompiledTheme.compile(from: spec, isCustom: false, dlcPackOverride: dlcID) else {
                        continue
                    }
                    register(compiled)
                }
            }
        }

        // 3. Discover dynamic local Workshop / Forged JSON species packs (respecting XDG_CONFIG_HOME / XDG_CACHE_HOME)
        let home = FileManager.default.homeDirectoryForCurrentUser
        let env = ProcessInfo.processInfo.environment
        let xdgCfgBase: URL = {
            if let xdg = env["XDG_CONFIG_HOME"]?.trimmingCharacters(in: .whitespacesAndNewlines), !xdg.isEmpty {
                return URL(fileURLWithPath: xdg, isDirectory: true)
            }
            return home.appendingPathComponent(".config", isDirectory: true)
        }()
        let xdgCacheBase: URL = {
            if let xdg = env["XDG_CACHE_HOME"]?.trimmingCharacters(in: .whitespacesAndNewlines), !xdg.isEmpty {
                return URL(fileURLWithPath: xdg, isDirectory: true)
            }
            return home.appendingPathComponent(".cache", isDirectory: true)
        }()
        let customDirs = [
            xdgCacheBase.appendingPathComponent("hexmoss/packs", isDirectory: true),
            xdgCfgBase.appendingPathComponent("hexmoss/packs", isDirectory: true),
            home.appendingPathComponent(".config/agy/buddies", isDirectory: true),
            home.appendingPathComponent(".gemini/antigravity-cli/buddies", isDirectory: true),
        ]
        for dir in customDirs {
            guard let files = try? FileManager.default.contentsOfDirectory(
                at: dir,
                includingPropertiesForKeys: [.isRegularFileKey, .isSymbolicLinkKey],
                options: [.skipsHiddenFiles]
            ) else { continue }
            for file in files.sorted(by: { $0.lastPathComponent < $1.lastPathComponent }) {
                guard file.pathExtension.lowercased() == "json" else { continue }
                guard let data = readBoundedRegularFile(at: file, maxBytes: maxCustomFileBytes, confinedRoot: dir),
                      let spec = try? JSONDecoder().decode(ThemeSpec.self, from: data),
                      let compiled = CompiledTheme.compile(from: spec, isCustom: true) else {
                    continue
                }
                register(compiled)
            }
        }

        return ThemeBundleLoadResult(
            themes: order.compactMap { byName[$0] },
            dlcs: dlcs,
            dlcOrder: dlcOrder
        )
    }
}

extension NSColor {
    convenience init?(hex: String) {
        var s = hex.trimmingCharacters(in: .whitespacesAndNewlines)
        if s.hasPrefix("#") { s.removeFirst() }
        guard s.count == 6, let value = UInt32(s, radix: 16) else { return nil }
        let r = CGFloat((value >> 16) & 0xFF) / 255.0
        let g = CGFloat((value >> 8) & 0xFF) / 255.0
        let b = CGFloat(value & 0xFF) / 255.0
        self.init(srgbRed: r, green: g, blue: b, alpha: 1.0)
    }
}

extension CGColor {
    /// Deterministic Chroma hue shift matching Go `pkg/sprite/chroma.go`:
    /// preserves dark pixel outlines (luma < 45), near-white specular eye glints
    /// (luma > 235 && rgbChroma < 0.15), and neutral grays while rotating vivid
    /// chromatic hues with a gentle +0.08 cyber-prism vibrancy boost.
    func chromaShifted(degrees: Int) -> CGColor {
        let deg = ((degrees % 360) + 360) % 360
        if deg == 0 { return self }
        guard let ns = NSColor(cgColor: self)?.usingColorSpace(.sRGB) else { return self }
        let r = Double(ns.redComponent)
        let g = Double(ns.greenComponent)
        let b = Double(ns.blueComponent)
        let a = ns.alphaComponent
        let luma = (2126.0 * (r * 255.0) + 7152.0 * (g * 255.0) + 722.0 * (b * 255.0)) / 10000.0
        if luma < 45.0 { return self }

        let maxV = max(r, max(g, b))
        let minV = min(r, min(g, b))
        let rgbChroma = maxV - minV
        if luma > 235.0 && rgbChroma < 0.15 { return self }
        if rgbChroma < 0.06 { return self }

        let l = (maxV + minV) / 2.0
        var s = (l > 0.5) ? (rgbChroma / max(1e-6, 2.0 - maxV - minV)) : (rgbChroma / max(1e-6, maxV + minV))
        var h: Double
        if maxV == r {
            h = (g - b) / rgbChroma + (g < b ? 6.0 : 0.0)
        } else if maxV == g {
            h = (b - r) / rgbChroma + 2.0
        } else {
            h = (r - g) / rgbChroma + 4.0
        }
        h = (h / 6.0 + Double(deg) / 360.0).truncatingRemainder(dividingBy: 1.0)
        if h < 0 { h += 1.0 }
        if s >= 0.12 && s < 0.90 {
            s = min(0.92, s + 0.08)
        }

        let q = (l < 0.5) ? (l * (1.0 + s)) : (l + s - l * s)
        let p = 2.0 * l - q
        func hue2rgb(_ tIn: Double) -> Double {
            var t = tIn
            if t < 0 { t += 1.0 }
            if t > 1 { t -= 1.0 }
            if t < 1.0 / 6.0 { return p + (q - p) * 6.0 * t }
            if t < 1.0 / 2.0 { return q }
            if t < 2.0 / 3.0 { return p + (q - p) * (2.0 / 3.0 - t) * 6.0 }
            return p
        }
        let nr = CGFloat(min(1.0, max(0.0, hue2rgb(h + 1.0 / 3.0))))
        let ng = CGFloat(min(1.0, max(0.0, hue2rgb(h))))
        let nb = CGFloat(min(1.0, max(0.0, hue2rgb(h - 1.0 / 3.0))))
        return NSColor(srgbRed: nr, green: ng, blue: nb, alpha: a).cgColor
    }
}

extension JSONDecoder {
    static func hexmossEventDecoder() -> JSONDecoder {
        let decoder = JSONDecoder()
        let isoFrac = ISO8601DateFormatter()
        isoFrac.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let isoPlain = ISO8601DateFormatter()
        isoPlain.formatOptions = [.withInternetDateTime]

        decoder.dateDecodingStrategy = .custom { dec in
            let container = try dec.singleValueContainer()
            let str = try container.decode(String.self)
            if let pt = PreciseTimestamp.parseRFC3339(str) { return pt.date }
            if let d = isoFrac.date(from: str) { return d }
            if let d = isoPlain.date(from: str) { return d }
            throw DecodingError.dataCorruptedError(in: container, debugDescription: "Invalid ISO8601 date: \(str)")
        }
        return decoder
    }
}
