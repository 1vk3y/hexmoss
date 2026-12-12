import Darwin
import Foundation

/// Mirrors Go's `pkg/config.Config` (`~/.config/hexmoss/config.json`) so changes
/// made via `hexmoss config set ...` and the macOS menu bar stay in live 2-way sync.
struct HexmossConfig: Codable, Equatable {
    var version: Int = 1
    var activeSpecies: String = "astra"
    var placement: String = "attached"       // attached | floating
    var terminalOnly: Bool = true
    var occlusionSync: Bool = true
    var itermAutomation: Bool = false
    var avoidText: Bool = true
    var textInteraction: String = "terrain"  // terrain | dodge | off
    var clickThrough: Bool = false
    var popOutUrgent: Bool = false
    var showPillOnHover: Bool = true
    var scale: String = "medium"             // small | medium | large
    var speed: String = "medium"             // fast | medium | slow | off
    var locale: String = "zh"                // zh | en
    var anchorInsetRight: Double = 24
    var anchorInsetBottom: Double = 78
    var floatingX: Double?
    var floatingY: Double?
    var progressionTheme: String = "auto"    // auto | default | <dlc-id>
    var disabledDLCs: [String] = []

    enum CodingKeys: String, CodingKey {
        case version
        case activeSpecies = "active_species"
        case placement
        case terminalOnly = "terminal_only"
        case occlusionSync = "occlusion_sync"
        case itermAutomation = "iterm_automation"
        case avoidText = "avoid_text"
        case textInteraction = "text_interaction"
        case clickThrough = "click_through"
        case popOutUrgent = "pop_out_urgent"
        case showPillOnHover = "show_pill_on_hover"
        case scale
        case speed
        case locale
        case anchorInsetRight = "anchor_inset_right"
        case anchorInsetBottom = "anchor_inset_bottom"
        case floatingX = "floating_x"
        case floatingY = "floating_y"
        case progressionTheme = "progression_theme"
        case disabledDLCs = "disabled_dlcs"
    }

    init() {}

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        let def = HexmossConfig()
        version = (try? c.decodeIfPresent(Int.self, forKey: .version)) ?? def.version
        activeSpecies = ((try? c.decodeIfPresent(String.self, forKey: .activeSpecies)) ?? def.activeSpecies).lowercased()
        placement = ((try? c.decodeIfPresent(String.self, forKey: .placement)) ?? def.placement).lowercased()
        terminalOnly = (try? c.decodeIfPresent(Bool.self, forKey: .terminalOnly)) ?? def.terminalOnly
        occlusionSync = (try? c.decodeIfPresent(Bool.self, forKey: .occlusionSync)) ?? def.occlusionSync
        itermAutomation = (try? c.decodeIfPresent(Bool.self, forKey: .itermAutomation)) ?? def.itermAutomation
        avoidText = (try? c.decodeIfPresent(Bool.self, forKey: .avoidText)) ?? def.avoidText
        if let ti = try? c.decodeIfPresent(String.self, forKey: .textInteraction), !ti.isEmpty {
            textInteraction = ti.lowercased()
        } else {
            textInteraction = avoidText ? def.textInteraction : "off"
        }
        clickThrough = (try? c.decodeIfPresent(Bool.self, forKey: .clickThrough)) ?? def.clickThrough
        popOutUrgent = (try? c.decodeIfPresent(Bool.self, forKey: .popOutUrgent)) ?? def.popOutUrgent
        showPillOnHover = (try? c.decodeIfPresent(Bool.self, forKey: .showPillOnHover)) ?? def.showPillOnHover
        scale = ((try? c.decodeIfPresent(String.self, forKey: .scale)) ?? def.scale).lowercased()
        speed = ((try? c.decodeIfPresent(String.self, forKey: .speed)) ?? def.speed).lowercased()
        locale = ((try? c.decodeIfPresent(String.self, forKey: .locale)) ?? def.locale).lowercased()
        anchorInsetRight = (try? c.decodeIfPresent(Double.self, forKey: .anchorInsetRight)) ?? def.anchorInsetRight
        anchorInsetBottom = (try? c.decodeIfPresent(Double.self, forKey: .anchorInsetBottom)) ?? def.anchorInsetBottom
        floatingX = try? c.decodeIfPresent(Double.self, forKey: .floatingX)
        floatingY = try? c.decodeIfPresent(Double.self, forKey: .floatingY)
        let rawProg = ((try? c.decodeIfPresent(String.self, forKey: .progressionTheme)) ?? def.progressionTheme)
            .trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        progressionTheme = rawProg.isEmpty ? def.progressionTheme : rawProg
        if let rawDisabled = try? c.decodeIfPresent([String].self, forKey: .disabledDLCs) {
            disabledDLCs = Array(Set(rawDisabled.map { $0.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() }.filter { !$0.isEmpty })).sorted()
        } else {
            disabledDLCs = []
        }
    }

    var placementMode: PlacementMode {
        PlacementMode(rawValue: placement) ?? .attached
    }

    var spriteScale: SpriteScale {
        switch scale {
        case "small": return .small
        case "large": return .large
        default: return .medium
        }
    }

    var speedMode: SpeedMode {
        SpeedMode(rawValue: speed) ?? .medium
    }

    var uiLocale: UILocale {
        locale.lowercased() == "en" ? .en : .zh
    }

    var textInteractionMode: TextInteractionMode {
        if !avoidText { return .off }
        return TextInteractionMode(rawValue: textInteraction.lowercased()) ?? .terrain
    }
}

@MainActor
final class ConfigStore {
    let configURL: URL
    private var dirSource: DispatchSourceFileSystemObject?
    private var pollTimer: Timer?
    private var lastRawData: Data?

    private(set) var current: HexmossConfig = HexmossConfig()
    /// Called whenever config changes; `fromExternal` is true when edited by CLI / outside Hexmoss.app.
    var onChange: ((HexmossConfig, Bool) -> Void)?

    init(configURL: URL = ConfigStore.defaultConfigURL()) {
        self.configURL = configURL
    }

    nonisolated static func defaultConfigURL() -> URL {
        let env = ProcessInfo.processInfo.environment
        if let explicit = env["HEXMOSS_CONFIG"]?.trimmingCharacters(in: .whitespacesAndNewlines), !explicit.isEmpty {
            return URL(fileURLWithPath: explicit)
        }
        if let xdg = env["XDG_CONFIG_HOME"]?.trimmingCharacters(in: .whitespacesAndNewlines), !xdg.isEmpty {
            return URL(fileURLWithPath: xdg)
                .appendingPathComponent("hexmoss", isDirectory: true)
                .appendingPathComponent("config.json")
        }
        return FileManager.default.homeDirectoryForCurrentUser
            .appendingPathComponent(".config/hexmoss/config.json")
    }

    func start() {
        ensureDir()
        if !FileManager.default.fileExists(atPath: configURL.path) {
            save(current, notify: false)
        } else {
            reload(forceEmit: false)
        }
        attachDirSource()

        pollTimer?.invalidate()
        let timer = Timer(timeInterval: 0.3, repeats: true) { [weak self] _ in
            Task { @MainActor in
                self?.reload(forceEmit: false)
            }
        }
        RunLoop.main.add(timer, forMode: .common)
        pollTimer = timer
    }

    func stop() {
        pollTimer?.invalidate()
        pollTimer = nil
        dirSource?.cancel()
        dirSource = nil
    }

    func update(_ mutate: (inout HexmossConfig) -> Void) {
        var next = current
        mutate(&next)
        save(next, notify: true)
    }

    private func save(_ cfg: HexmossConfig, notify: Bool) {
        ensureDir()
        let enc = JSONEncoder()
        enc.outputFormatting = [.prettyPrinted, .sortedKeys]
        guard let data = try? enc.encode(cfg) else { return }
        let tmp = configURL.deletingLastPathComponent().appendingPathComponent(".config-mac-\(UUID().uuidString).tmp")
        do {
            try data.write(to: tmp, options: [.atomic])
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: tmp.path)
            if rename(tmp.path, configURL.path) != 0 {
                _ = try FileManager.default.replaceItemAt(configURL, withItemAt: tmp)
            }
            lastRawData = data
            let changed = (cfg != current)
            current = cfg
            if notify && changed {
                onChange?(cfg, false)
            }
        } catch {
            try? FileManager.default.removeItem(at: tmp)
            let changed = (cfg != current)
            current = cfg
            if notify && changed {
                onChange?(cfg, false)
            }
        }
    }

    private func ensureDir() {
        try? FileManager.default.createDirectory(at: configURL.deletingLastPathComponent(), withIntermediateDirectories: true)
    }

    private func attachDirSource() {
        let fd = open(configURL.deletingLastPathComponent().path, O_EVTONLY)
        guard fd >= 0 else { return }
        let src = DispatchSource.makeFileSystemObjectSource(
            fileDescriptor: fd,
            eventMask: [.write, .rename, .attrib],
            queue: .main
        )
        src.setEventHandler { [weak self] in
            Task { @MainActor in
                self?.reload(forceEmit: false)
            }
        }
        src.setCancelHandler { [fd] in
            close(fd)
        }
        src.resume()
        dirSource = src
    }

    private func reload(forceEmit: Bool) {
        guard let attrs = try? FileManager.default.attributesOfItem(atPath: configURL.path) else {
            return
        }
        let size = (attrs[.size] as? NSNumber)?.intValue ?? 0
        guard size > 0, size <= 32 * 1024 else { return }

        guard let data = try? Data(contentsOf: configURL) else { return }
        if !forceEmit, data == lastRawData { return }
        lastRawData = data

        guard let decoded = try? JSONDecoder().decode(HexmossConfig.self, from: data) else {
            return
        }
        if forceEmit || decoded != current {
            current = decoded
            onChange?(decoded, true)
        }
    }
}
