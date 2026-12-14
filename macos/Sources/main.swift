import AppKit
import CoreGraphics
import QuartzCore

@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate {
    private var statusItem: NSStatusItem!
    private var panel: OverlayPanel!
    private var canvasView: PixelCanvasView!
    private let configStore = ConfigStore()
    private let watcher = StateWatcher()
    private let tracker = WindowTracker()

    private var themes: [CompiledTheme] = []
    private var loadedDLCs: [String: DLCManifestModel] = [:]
    private var loadedDLCOrder: [String] = []
    private var themeReloadGeneration: UInt64 = 0
    private var progressionThemePref: String = "auto"
    private var disabledDLCs: [String] = []
    private var activeThemeName: String = "astra"
    private var scale: SpriteScale = .medium
    private var speed: SpeedMode = .medium
    private var uiLocale: UILocale = .zh
    private var placementMode: PlacementMode = .attached
    private var terminalOnly: Bool = true
    private var occlusionSync: Bool = true
    private var itermAutomation: Bool = false
    private var clickThrough: Bool = false
    private var textAvoidance: Bool = true
    private var textInteractionMode: TextInteractionMode = .terrain
    private var popOutUrgent: Bool = false
    private var showPillOnHover: Bool = true
    private var manuallyHidden: Bool = false

    private var anchorInsetRight: CGFloat = 24
    private var anchorInsetBottom: CGFloat = 78
    private var floatingOriginX: Double?
    private var floatingOriginY: Double?
    private var activeTextDodge: TextAvoidanceResult?
    private let habitat = HabitatPhysicsEngine()
    private var habitatTimer: Timer?
    private var lastHabitatTickAt: Date = Date()
    private var latestHabitatPose: HabitatFramePose?
    private var lastHabitatWindowID: CGWindowID = 0
    private var locomotionOverride: LocomotionKind?

    private var demoMode: Bool = false
    private var demoTimer: Timer?
    private var demoIndex: Int = 0
    private var manualOverrideState: BuddyState?
    private var previewStageOverride: Int?

    private var allLiveSessions: [StateEvent] = []
    private var fallbackEvent: StateEvent?
    private var growthProfile: GrowthProfile?
    private var currentAnchor: AnchorTarget?

    private var activeEvent: StateEvent?
    private var displayedState: BuddyState = .idle
    private var displayedStale: Bool = false
    private var frameIndex: Int = 0
    private var animTimer: Timer?
    private var isDragging: Bool = false
    private var isContextMenuOpen: Bool = false
    private var lastOrderedRelativeTo: CGWindowID = 0
    private var optionGrabTimer: Timer?
    private var isOptionHeld: Bool = false

    private var isPreviewActive: Bool {
        demoMode || manualOverrideState != nil || previewStageOverride != nil || isPlayingEvolution || isPlayingTradeOrb
    }

    private var isFrontmostAppAllowedForTerminalOnly: Bool {
        guard terminalOnly else { return true }
        guard let front = NSWorkspace.shared.frontmostApplication else { return true }
        let myPID = ProcessInfo.processInfo.processIdentifier
        if front.processIdentifier == myPID {
            return true
        }
        if let anchor = currentAnchor {
            return front.processIdentifier == anchor.ownerPID
        }
        return WindowTracker.isKnownTerminalOwnerName(front.localizedName ?? "")
    }

    private func effectiveLocomotion() -> LocomotionKind {
        if let ov = locomotionOverride {
            return ov
        }
        return currentTheme()?.locomotion(for: resolvedStageNumber()) ?? .walker
    }

    private var isHabitatTerrainActive: Bool {
        placementMode == .attached
            && textInteractionMode == .terrain
            && currentAnchor != nil
            && !isShowingEgg
            && !isPlayingEvolution
            && !isPlayingTradeOrb
            && !manuallyHidden
            && speed != .off
    }

    // Evolution, Trade Orb & Achievement celebration state
    private let launchedAt = Date()
    private var lastCelebratedEvolutionAt: Date?
    private var lastCelebratedAchievementAt: Date?
    private var lastCelebratedHatchAt: Date?
    private var lastCelebratedTradeAt: Date?
    private var evoAnimTimer: Timer?
    private var evoAnimStep: Int = 0
    private var evoFromStage: Int = 1
    private var evoToStage: Int = 2
    private var isPlayingEvolution: Bool = false
    private var evoIsDemoPreview: Bool = false
    private var isPlayingTradeOrb: Bool = false
    private var tradeOrbTimer: Timer?
    private var tradeOrbStart: Date = Date()
    private var tradeOrbTargetSpecies: String?
    private var tradeOrbTargetChroma: Int = 0
    private var tradeOrbSwappedMidpoint: Bool = false
    private var tradeOrbIsDemo: Bool = false
    private var chromaPreviewHueShift: Int?
    private var toastClearTimer: Timer?

    // M6 Personality poke reaction & Driven Hyper-Drive burst state
    private var pokeTimer: Timer?
    private var pokeStartAt: Date?
    private var activePokeDuration: TimeInterval = 0
    private var activePokePersonality: PersonalityKind = .calm
    private var hyperBoostUntil: Date?

    // Retro-cyber pixel-art confirmation HUD (Hatch & Evolution ceremonies)
    private var ceremonyPanel: PixelCeremonyPanel!
    private var forgeWorkshop: ForgeWorkshopWindowController?
    private var activeCeremonyKind: CeremonyKind?
    private var ceremonyStage: CeremonyDisplayStage = .compactBadge
    private var dismissedCeremonyKeys: Set<String> = []

    func applicationDidFinishLaunching(_ notification: Notification) {
        terminateOtherInstances()

        configStore.onChange = { [weak self] cfg, fromExternal in
            self?.applyConfig(cfg, initial: false, fromExternal: fromExternal)
        }
        configStore.start()
        disabledDLCs = configStore.current.disabledDLCs
        progressionThemePref = configStore.current.progressionTheme
        // Load trusted embedded Core Atlas synchronously for instant launch,
        // then discover external DLC & Workshop packs asynchronously off the main thread.
        themes = ThemeStore.loadBuiltinOnly()
        applyConfig(configStore.current, initial: true, fromExternal: false)

        if currentTheme() == nil, let first = themes.first {
            activeThemeName = first.name
        }

        setupStatusItem()
        setupOverlayWindow()
        setupWorkspaceObserver()
        setupStateWatcher()
        setupWindowTracker()
        setupGlobalHotKeyAndOptionGrab()
        reconcileAll(forceOrder: true)

        reloadThemeBundleAsync(desiredSpecies: normalizeSpeciesSlug(configStore.current.activeSpecies))
    }

    private func reloadThemeBundleAsync(
        desiredSpecies: String? = nil,
        onFinished: (@MainActor (Int, Int) -> Void)? = nil
    ) {
        themeReloadGeneration &+= 1
        let gen = themeReloadGeneration
        let disabledCopy = disabledDLCs
        Task.detached(priority: .userInitiated) {
            let res = ThemeStore.loadBundle(disabledDLCs: disabledCopy)
            await MainActor.run { [weak self] in
                guard let self = self, self.themeReloadGeneration == gen else { return }
                self.themes = res.themes
                self.loadedDLCs = res.dlcs
                self.loadedDLCOrder = res.dlcOrder
                if let want = desiredSpecies, !want.isEmpty, self.themes.contains(where: { $0.name == want }) {
                    self.activeThemeName = want
                } else if self.currentTheme() == nil, let first = self.themes.first {
                    self.activeThemeName = first.name
                }
                if self.panel != nil {
                    self.resizePanelForThemeOrScale()
                }
                self.rebuildStatusMenu()
                onFinished?(self.speciesThemes.count, self.loadedDLCOrder.count)
            }
        }
    }

    private func activeProgressionTheme(for theme: CompiledTheme?) -> ProgressionThemeModel? {
        let pref = progressionThemePref.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        if pref == "default" || pref == "off" || pref == "none" {
            return nil
        }
        if pref.isEmpty || pref == "auto" {
            guard let dlcID = theme?.dlcPack else { return nil }
            return loadedDLCs[dlcID]?.progressionTheme
        }
        return loadedDLCs[pref]?.progressionTheme
    }

    private func formattedLevelBadge(for level: Int, theme: CompiledTheme?) -> String {
        activeProgressionTheme(for: theme)?.formatLevelBadge(level: level, locale: uiLocale) ?? "Lv.\(level)"
    }

    func applicationWillTerminate(_ notification: Notification) {
        GlobalHotKeyManager.shared.unregister()
        optionGrabTimer?.invalidate()
        habitatTimer?.invalidate()
        configStore.stop()
        watcher.stop()
        tracker.stop()
        animTimer?.invalidate()
        demoTimer?.invalidate()
        evoAnimTimer?.invalidate()
        tradeOrbTimer?.invalidate()
        toastClearTimer?.invalidate()
        pokeTimer?.invalidate()
        ceremonyPanel?.dismiss()
    }

    private func setupGlobalHotKeyAndOptionGrab() {
        GlobalHotKeyManager.shared.registerControlOptionH { [weak self] in
            self?.popMenuAtMouseLocation()
        }
        optionGrabTimer?.invalidate()
        let timer = Timer(timeInterval: 0.12, repeats: true) { [weak self] _ in
            Task { @MainActor in
                self?.pollOptionKeyForGrab()
            }
        }
        RunLoop.main.add(timer, forMode: .common)
        optionGrabTimer = timer
    }

    private func popMenuAtMouseLocation() {
        let menu = buildMenu()
        beginContextMenuCommandPause()
        menu.popUp(positioning: nil, at: NSEvent.mouseLocation, in: nil)
        endContextMenuCommandPause()
    }

    private func beginContextMenuCommandPause() {
        clearPokeAnimation()
        isContextMenuOpen = true
        canvasView?.showCommandQuestionMark = true
        canvasView?.questionMarkPhase = 0
        canvasView?.tiltDegrees = 0
        canvasView?.bobOffsetY = 0
        canvasView?.squashX = 1.0
        canvasView?.squashY = 1.0
        canvasView?.habitatFX = .none
        canvasView?.displayIfNeeded()
    }

    private func endContextMenuCommandPause() {
        isContextMenuOpen = false
        canvasView?.showCommandQuestionMark = false
        lastHabitatTickAt = Date()
        if placementMode == .attached, let anchor = currentAnchor, panel != nil, panel.isVisible, habitat.isInitialized {
            habitat.reset(
                toLocalOrigin: NSPoint(x: panel.frame.minX - anchor.anchorFrame.minX, y: panel.frame.minY - anchor.anchorFrame.minY),
                paneSize: anchor.anchorFrame.size,
                petSize: panel.frame.size,
                holdSeconds: 1.2
            )
        }
    }

    private func pollOptionKeyForGrab() {
        guard panel != nil, panel.isVisible else {
            isOptionHeld = false
            canvasView?.setExternalHovered(false)
            return
        }

        // Support hover-to-reveal pill even while click_through / ghostFade ignores mouse events.
        if showPillOnHover && panel.ignoresMouseEvents {
            let hovered = canvasView.containsScreenPointInSprite(NSEvent.mouseLocation)
            canvasView.setExternalHovered(hovered)
        } else {
            canvasView?.setExternalHovered(false)
        }

        let needsGrabSupport = clickThrough || (activeTextDodge?.ghostFade == true) || (latestHabitatPose?.ghostFade == true)
        guard needsGrabSupport else {
            isOptionHeld = false
            return
        }
        let flags = CGEventSource.flagsState(.combinedSessionState)
        let optNow = flags.contains(.maskAlternate)
        if optNow != isOptionHeld {
            isOptionHeld = optNow
            // Only adjust click-through & ghost-fade visibility — NEVER call full
            // reconcileAll() or reset window origin when Option is pressed/released.
            updateOptionGrabInteraction()
        }
    }

    private func updateOptionGrabInteraction() {
        guard panel != nil, panel.isVisible else { return }
        let ghostFade = isHabitatTerrainActive
            ? (latestHabitatPose?.ghostFade == true)
            : ((textInteractionMode == .dodge && currentAnchor?.isITerm == true) ? (activeTextDodge?.ghostFade == true) : false)
        panel.ignoresMouseEvents = (clickThrough || ghostFade) && !isOptionHeld && !isDragging
        if ghostFade && !displayedState.isUrgent && !isPlayingEvolution {
            let targetAlpha: CGFloat = isOptionHeld ? 0.85 : (latestHabitatPose?.alpha ?? 0.18)
            if abs(panel.alphaValue - targetAlpha) > 0.02 {
                panel.alphaValue = targetAlpha
            }
        }
    }

    private func terminateOtherInstances() {
        guard let myBundleID = Bundle.main.bundleIdentifier else { return }
        let myPID = ProcessInfo.processInfo.processIdentifier
        for app in NSRunningApplication.runningApplications(withBundleIdentifier: myBundleID) where app.processIdentifier != myPID {
            app.terminate()
        }
    }

    private func t(_ zh: String, _ en: String) -> String {
        uiLocale == .en ? en : zh
    }

    private func normalizeSpeciesSlug(_ raw: String) -> String {
        switch raw.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case "monster": return "astra"
        case "fire": return "pyro"
        default: return raw.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        }
    }

    private func applyConfig(_ cfg: HexmossConfig, initial: Bool, fromExternal: Bool) {
        let disabledDLCsChanged = (disabledDLCs != cfg.disabledDLCs)
        let progressionThemeChanged = (progressionThemePref != cfg.progressionTheme)
        disabledDLCs = cfg.disabledDLCs
        progressionThemePref = cfg.progressionTheme

        let normalizedSpecies = normalizeSpeciesSlug(cfg.activeSpecies)
        // Auto-discover newly forged packs or DLC toggles asynchronously off the main thread!
        if !initial && (disabledDLCsChanged || !themes.contains(where: { $0.name == normalizedSpecies })) {
            reloadThemeBundleAsync(desiredSpecies: normalizedSpecies)
        }
        let resolvedSpecies: String
        if themes.contains(where: { $0.name == normalizedSpecies }) {
            resolvedSpecies = normalizedSpecies
        } else if themes.contains(where: { $0.name == activeThemeName }) {
            resolvedSpecies = activeThemeName
        } else {
            resolvedSpecies = themes.first?.name ?? "astra"
        }

        let themeChanged = (activeThemeName != resolvedSpecies)
        let scaleChanged = (scale != cfg.spriteScale)
        let speedChanged = (speed != cfg.speedMode)
        let localeChanged = (uiLocale != cfg.uiLocale)
        let placementChanged = (placementMode != cfg.placementMode)
        let terminalOnlyChanged = (terminalOnly != cfg.terminalOnly)
        let occlusionChanged = (occlusionSync != cfg.occlusionSync)
        let itermAutoChanged = (itermAutomation != cfg.itermAutomation)
        let dodgeChanged = (textAvoidance != cfg.avoidText)
        let textModeChanged = (textInteractionMode != cfg.textInteractionMode)
        let clickThroughChanged = (clickThrough != cfg.clickThrough)
        let hoverPillChanged = (showPillOnHover != cfg.showPillOnHover)
        let insetsChanged = (abs(Double(anchorInsetRight) - cfg.anchorInsetRight) > 0.5 ||
                             abs(Double(anchorInsetBottom) - cfg.anchorInsetBottom) > 0.5)
        let floatingChanged = (floatingOriginX != cfg.floatingX || floatingOriginY != cfg.floatingY)

        activeThemeName = resolvedSpecies
        scale = cfg.spriteScale
        speed = cfg.speedMode
        uiLocale = cfg.uiLocale
        placementMode = cfg.placementMode
        terminalOnly = cfg.terminalOnly
        occlusionSync = cfg.occlusionSync
        itermAutomation = cfg.itermAutomation
        textInteractionMode = cfg.textInteractionMode
        textAvoidance = (textInteractionMode != .off)
        clickThrough = cfg.clickThrough
        popOutUrgent = cfg.popOutUrgent
        showPillOnHover = cfg.showPillOnHover
        anchorInsetRight = CGFloat(max(0, min(2000, cfg.anchorInsetRight)))
        anchorInsetBottom = CGFloat(max(0, min(2000, cfg.anchorInsetBottom)))
        floatingOriginX = cfg.floatingX
        floatingOriginY = cfg.floatingY

        tracker.isAttachedMode = (placementMode == .attached)
        tracker.occlusionSyncEnabled = occlusionSync
        tracker.itermAutomationEnabled = itermAutomation
        tracker.textAvoidanceEnabled = textAvoidance
        if !textAvoidance || !itermAutomation {
            activeTextDodge = nil
            habitat.updateTerrain(nil)
        }
        canvasView?.showPillOnHover = showPillOnHover

        guard !initial, panel != nil else { return }

        if fromExternal {
            if occlusionChanged {
                showToast(
                    occlusionSync ? t("✓ 层级：同层自然遮挡", "✓ Layer: Occlusion Sync") : t("✓ 层级：悬浮置顶", "✓ Layer: Always on Top"),
                    accent: NSColor(hex: "#4CE0C5")!,
                    duration: 2.2
                )
            } else if itermAutoChanged {
                showToast(
                    itermAutomation
                        ? t("✓ iTerm2 增强联动已开启（分屏与文字读屏）", "✓ iTerm2 Enhanced Bridge: ON")
                        : t("✓ iTerm2 增强联动已关闭（零自动化模式）", "✓ iTerm2 Enhanced Bridge: OFF"),
                    accent: NSColor(hex: "#4CE0C5")!,
                    duration: 2.4
                )
            } else if placementChanged {
                showToast(
                    placementMode == .attached ? t("✓ 模式：窗口贴附", "✓ Mode: Terminal Dock") : t("✓ 模式：全局悬浮", "✓ Mode: Global Float"),
                    accent: NSColor(hex: "#4CE0C5")!,
                    duration: 2.2
                )
            } else if terminalOnlyChanged {
                showToast(
                    terminalOnly ? t("✓ 仅 Agent 终端显示", "✓ Terminal Only: ON") : t("✓ 全窗口保持显示", "✓ Terminal Only: OFF"),
                    accent: NSColor(hex: "#4CE0C5")!,
                    duration: 2.2
                )
            } else if textModeChanged || dodgeChanged {
                let modeMsg: String
                switch textInteractionMode {
                case .terrain: modeMsg = t("✓ 生态地形互动：开启", "✓ Habitat Terrain: ON")
                case .dodge: modeMsg = t("✓ 经典轻量避让：开启", "✓ Classic Dodge: ON")
                case .off: modeMsg = t("✓ 文字避让：关闭", "✓ Avoid Text: OFF")
                }
                showToast(modeMsg, accent: NSColor(hex: "#4CE0C5")!, duration: 2.2)
            } else if clickThroughChanged {
                showToast(
                    clickThrough ? t("✓ 点击穿透：开启 (按住⌥可抓取)", "✓ Click-Through: ON (Hold ⌥ to grab)") : t("✓ 点击穿透：关闭", "✓ Click-Through: OFF"),
                    accent: NSColor(hex: "#FFD166")!,
                    duration: 2.5
                )
            } else if hoverPillChanged {
                showToast(
                    showPillOnHover ? t("✓ 悬停显示底部胶囊：开启", "✓ Hover Bottom Pill: ON") : t("✓ 悬停显示底部胶囊：关闭", "✓ Hover Bottom Pill: OFF"),
                    accent: NSColor(hex: "#4CE0C5")!,
                    duration: 1.8
                )
            } else if localeChanged {
                showToast("✓ \(uiLocale.displayName)", accent: NSColor(hex: "#4CE0C5")!, duration: 1.8)
            } else if scaleChanged {
                showToast(t("✓ 尺寸：\(scale.configKey)", "✓ Size: \(scale.configKey)"), accent: NSColor(hex: "#4CE0C5")!, duration: 1.8)
            } else if disabledDLCsChanged {
                showToast(t("✓ 资料片扩展已同步（\(loadedDLCOrder.count) 个启用）", "✓ DLC Packs Synced (\(loadedDLCOrder.count) active)"), accent: NSColor(hex: "#C29BFF")!, duration: 2.2)
            } else if progressionThemeChanged {
                showToast(t("✓ 成长皮肤：\(progressionThemePref)", "✓ Progression Skin: \(progressionThemePref)"), accent: NSColor(hex: "#C29BFF")!, duration: 2.0)
            }
        }

        if themeChanged {
            previewStageOverride = nil
            frameIndex = 0
            if growthProfile?.activeSpecies?.lowercased() != activeThemeName {
                watcher.patchProfilePreferences(activeSpecies: activeThemeName)
            }
        }
        if placementChanged || occlusionChanged || terminalOnlyChanged {
            lastOrderedRelativeTo = 0
        }

        if themeChanged || scaleChanged {
            resizePanelForThemeOrScale()
        } else {
            if floatingChanged && (placementMode == .floating || (!terminalOnly && currentAnchor == nil)) {
                panel.restoreFloatingOriginOrDefault(savedX: floatingOriginX, savedY: floatingOriginY)
            }
            reconcileAll(forceOrder: placementChanged || occlusionChanged || terminalOnlyChanged, animateSlotGlide: dodgeChanged || insetsChanged)
            if speedChanged {
                rescheduleAnimationTimer(visible: panel.isVisible)
            }
        }

        if (itermAutoChanged || textModeChanged || dodgeChanged || insetsChanged || scaleChanged) && itermAutomation && textAvoidance {
            tracker.triggerImmediateTextScan()
        }
    }

    private var speciesThemes: [CompiledTheme] {
        themes.filter { !$0.isEgg }
    }

    private var eggThemes: [CompiledTheme] {
        themes.filter { $0.isEgg }
    }

    private func currentTheme() -> CompiledTheme? {
        speciesThemes.first(where: { $0.name == activeThemeName }) ?? speciesThemes.first ?? themes.first
    }

    private func displayedTheme() -> CompiledTheme? {
        if !isPreviewActive,
           let egg = growthProfile?.activeEgg,
           let eggTheme = eggThemes.first(where: { $0.name == egg.eggID.lowercased() }) {
            return eggTheme
        }
        return currentTheme()
    }

    private var isShowingEgg: Bool {
        !isPreviewActive && growthProfile?.activeEgg != nil && displayedTheme()?.isEgg == true
    }

    private func currentSpeciesProgress() -> SpeciesProgress {
        let name = currentTheme()?.name ?? activeThemeName
        return growthProfile?.progress(for: name) ?? SpeciesProgress(
            species: name,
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

    private func resolvedChromaHueShift() -> Int {
        if isShowingEgg {
            return 0
        }
        if isPlayingTradeOrb {
            return tradeOrbSwappedMidpoint ? tradeOrbTargetChroma : currentSpeciesProgress().effectiveChromaShift
        }
        if let preview = chromaPreviewHueShift {
            return preview
        }
        return currentSpeciesProgress().effectiveChromaShift
    }

    private func resolvedPersonality() -> PersonalityKind {
        currentSpeciesProgress().effectivePersonality
    }

    private func isHyperDriveActive() -> Bool {
        guard !isShowingEgg, resolvedPersonality() == .driven else { return false }
        if let until = hyperBoostUntil, until > Date() {
            return true
        }
        return displayedState == .working || displayedState == .subagentsRunning || displayedState == .thinking
    }

    private func resolvedStageNumber() -> Int {
        if isPlayingEvolution {
            return canvasView.activeStage
        }
        if let preview = previewStageOverride {
            return preview
        }
        if isShowingEgg, let egg = growthProfile?.activeEgg {
            return egg.liveStage()
        }
        return currentSpeciesProgress().effectiveDisplayStage
    }

    private func setupStatusItem() {
        statusItem = NSStatusBar.system.statusItem(withLength: NSStatusItem.squareLength)
        updateMenuBarIcon()
        rebuildStatusMenu()
    }

    private func updateMenuBarIcon() {
        guard let button = statusItem?.button else { return }
        let anyUrgent = anyLiveUrgentSession() != nil || displayedState.isUrgent
        let urgentColor = anyLiveUrgentSession()?.effectiveState().0.accentColor ?? displayedState.accentColor
        button.image = makeMenuBarIcon(urgent: anyUrgent, accent: urgentColor)
        button.image?.isTemplate = !anyUrgent
        let sp = currentSpeciesProgress()
        let lvBadge = formattedLevelBadge(for: sp.level, theme: currentTheme())
        button.toolTip = "Hexmoss · \(lvBadge) · \(currentCaption())"
    }

    private func makeMenuBarIcon(urgent: Bool, accent: NSColor) -> NSImage {
        let size = NSSize(width: 18, height: 18)
        let fillColor: CGColor = urgent ? accent.cgColor : NSColor.black.cgColor
        let img = NSImage(size: size, flipped: true) { _ in
            guard let ctx = NSGraphicsContext.current?.cgContext else { return false }
            ctx.saveGState()
            ctx.setAllowsAntialiasing(true)
            ctx.setShouldAntialias(true)
            // Design space 36x36 scaled into 18x18pt (macOS renders natively at @1x/@2x/@3x Retina DPI)
            ctx.scaleBy(x: 0.5, y: 0.5)

            // 1. Open hexagonal cradle (C6 Apple SF harmonized R=1.6)
            let cradlePts = [
                CGPoint(x: 5.0, y: 16.4),
                CGPoint(x: 5.0, y: 25.0),
                CGPoint(x: 18.0, y: 32.5),
                CGPoint(x: 31.0, y: 25.0),
                CGPoint(x: 31.0, y: 16.4),
            ]
            let cradle = CGMutablePath()
            cradle.move(to: cradlePts[0])
            for i in 1..<(cradlePts.count - 1) {
                cradle.addArc(tangent1End: cradlePts[i], tangent2End: cradlePts[i + 1], radius: 1.6)
            }
            cradle.addLine(to: cradlePts[cradlePts.count - 1])
            ctx.setStrokeColor(fillColor)
            ctx.setLineWidth(2.6)
            ctx.setLineJoin(.round)
            ctx.setLineCap(.round)
            ctx.addPath(cradle)
            ctx.strokePath()

            // 2. Floating asymmetric botanical leaves (crisp breathing gap above crown)
            let leftLeaf = CGMutablePath()
            leftLeaf.move(to: CGPoint(x: 16.8, y: 12.4))
            leftLeaf.addCurve(to: CGPoint(x: 9.0, y: 5.8), control1: CGPoint(x: 11.6, y: 12.6), control2: CGPoint(x: 8.6, y: 9.8))
            leftLeaf.addCurve(to: CGPoint(x: 16.8, y: 12.4), control1: CGPoint(x: 13.0, y: 5.4), control2: CGPoint(x: 16.4, y: 8.2))
            leftLeaf.closeSubpath()

            let rightLeaf = CGMutablePath()
            rightLeaf.move(to: CGPoint(x: 19.0, y: 12.4))
            rightLeaf.addCurve(to: CGPoint(x: 29.0, y: 3.6), control1: CGPoint(x: 19.4, y: 6.2), control2: CGPoint(x: 23.6, y: 3.0))
            rightLeaf.addCurve(to: CGPoint(x: 19.0, y: 12.4), control1: CGPoint(x: 29.2, y: 9.0), control2: CGPoint(x: 25.0, y: 12.6))
            rightLeaf.closeSubpath()

            ctx.setFillColor(fillColor)
            ctx.addPath(leftLeaf)
            ctx.addPath(rightLeaf)
            ctx.fillPath()

            // 3. Soft-bottom moss spirit dome with pure vector vertical pill eye cutouts (C6-2)
            ctx.beginTransparencyLayer(auxiliaryInfo: nil)
            let body = CGMutablePath()
            body.move(to: CGPoint(x: 8.8, y: 22.8))
            body.addCurve(to: CGPoint(x: 18.0, y: 14.0), control1: CGPoint(x: 8.8, y: 17.0), control2: CGPoint(x: 12.6, y: 14.0))
            body.addCurve(to: CGPoint(x: 27.2, y: 22.8), control1: CGPoint(x: 23.4, y: 14.0), control2: CGPoint(x: 27.2, y: 17.0))
            body.addQuadCurve(to: CGPoint(x: 26.0, y: 24.4), control: CGPoint(x: 27.2, y: 23.9))
            body.addLine(to: CGPoint(x: 19.3, y: 28.2))
            body.addQuadCurve(to: CGPoint(x: 16.7, y: 28.2), control: CGPoint(x: 18.0, y: 28.9))
            body.addLine(to: CGPoint(x: 10.0, y: 24.4))
            body.addQuadCurve(to: CGPoint(x: 8.8, y: 22.8), control: CGPoint(x: 8.8, y: 23.9))
            body.closeSubpath()
            ctx.setFillColor(fillColor)
            ctx.addPath(body)
            ctx.fillPath()

            ctx.setBlendMode(.clear)
            ctx.setFillColor(NSColor.black.cgColor)
            ctx.addPath(CGPath(roundedRect: CGRect(x: 12.5, y: 18.0, width: 3.2, height: 5.4), cornerWidth: 1.6, cornerHeight: 1.6, transform: nil))
            ctx.addPath(CGPath(roundedRect: CGRect(x: 20.3, y: 18.0, width: 3.2, height: 5.4), cornerWidth: 1.6, cornerHeight: 1.6, transform: nil))
            ctx.fillPath()
            ctx.endTransparencyLayer()

            ctx.restoreGState()
            return true
        }
        img.isTemplate = !urgent
        return img
    }

    private func setupOverlayWindow() {
        let theme = currentTheme()
        let size = PixelCanvasView.preferredSize(for: theme, scale: scale.cgFloat)
        panel = OverlayPanel(contentRect: NSRect(origin: .zero, size: size))
        canvasView = PixelCanvasView(frame: NSRect(origin: .zero, size: size))
        canvasView.autoresizingMask = [.width, .height]
        canvasView.theme = theme
        canvasView.activeStage = resolvedStageNumber()
        canvasView.pixelScale = scale.cgFloat
        canvasView.showPillOnHover = showPillOnHover
        canvasView.dragBoundsProvider = { [weak self] in
            guard let self = self, self.placementMode == .attached else { return nil }
            return self.currentAnchor?.anchorFrame
        }
        canvasView.onDragStarted = { [weak self] in
            self?.isDragging = true
        }
        canvasView.onDragMoved = { [weak self] origin in
            guard let self = self else { return }
            self.isDragging = true
            if self.ceremonyPanel?.isVisible == true {
                self.ceremonyPanel.reposition(anchoredTo: NSRect(origin: origin, size: self.panel.frame.size))
            }
        }
        canvasView.onDragEnded = { [weak self] origin in
            guard let self = self else { return }
            self.isDragging = false
            self.persistDraggedOrigin(origin)
            self.updateOptionGrabInteraction()
        }
        canvasView.onMouseInteractionEnded = { [weak self] in
            guard let self = self else { return }
            self.isDragging = false
            self.updateOptionGrabInteraction()
        }
        canvasView.onDoubleClick = { [weak self] in
            self?.activateTargetTerminal()
        }
        canvasView.onPrimaryClick = { [weak self] in
            guard let self = self else { return }
            if !self.handleReadyCeremonyClick() {
                self.triggerCreaturePoke()
            }
        }
        canvasView.onUrgentClick = { [weak self] in
            guard let self = self else { return }
            if let ev = self.activeApprovalTarget() {
                self.focusSession(ev)
            } else {
                self.activateTargetTerminal()
            }
        }
        canvasView.contextMenuProvider = { [weak self] in
            self?.buildMenu() ?? NSMenu()
        }
        canvasView.onContextMenuWillOpen = { [weak self] in
            self?.beginContextMenuCommandPause()
        }
        canvasView.onContextMenuDidClose = { [weak self] in
            self?.endContextMenuCommandPause()
        }
        panel.contentView = canvasView
        panel.ignoresMouseEvents = clickThrough
        panel.applyPlacementMode(placementMode, forceFloating: !occlusionSync)

        ceremonyPanel = PixelCeremonyPanel()
        ceremonyPanel.ceremonyView.onOpenConfirm = { [weak self] in
            guard let self = self else { return }
            self.ceremonyStage = .confirmCard
            self.syncCeremonyHUD()
        }
        ceremonyPanel.ceremonyView.onConfirm = { [weak self] in
            guard let self = self, let kind = self.activeCeremonyKind else { return }
            self.ceremonyPanel.dismiss()
            self.activeCeremonyKind = nil
            self.ceremonyStage = .compactBadge
            switch kind {
            case .hatch:
                self.hatchEggFromMenu()
            case .evolve:
                self.confirmEvolutionFromMenu()
            case .demoEvolve:
                self.triggerDemoEvolutionFlash()
            }
        }
        ceremonyPanel.ceremonyView.onDismiss = { [weak self] in
            guard let self = self else { return }
            if let kind = self.activeCeremonyKind {
                if case .demoEvolve = kind {
                    self.activeCeremonyKind = nil
                } else {
                    self.dismissedCeremonyKeys.insert(kind.trackingKey)
                }
            }
            self.ceremonyStage = .compactBadge
            self.ceremonyPanel.dismiss()
        }
    }

    private func persistDraggedOrigin(_ origin: NSPoint) {
        if placementMode == .attached, let anchor = currentAnchor {
            let insetRight = max(8.0, Double(anchor.anchorFrame.maxX - (origin.x + panel.frame.width)))
            let insetBottom = max(18.0, Double(origin.y - anchor.anchorFrame.minY))
            anchorInsetRight = CGFloat(insetRight)
            anchorInsetBottom = CGFloat(insetBottom)
            tracker.resetTextDodgeSlot()
            habitat.reset(
                toLocalOrigin: NSPoint(x: origin.x - anchor.anchorFrame.minX, y: origin.y - anchor.anchorFrame.minY),
                paneSize: anchor.anchorFrame.size,
                petSize: panel.frame.size,
                holdSeconds: 3.5
            )
            lastHabitatWindowID = anchor.windowID
            configStore.update { cfg in
                cfg.anchorInsetRight = insetRight
                cfg.anchorInsetBottom = insetBottom
            }
            if occlusionSync {
                panel.order(.above, relativeTo: Int(anchor.windowID))
            }
            tracker.triggerImmediateTextScan()
        } else {
            floatingOriginX = Double(origin.x)
            floatingOriginY = Double(origin.y)
            configStore.update { cfg in
                cfg.floatingX = Double(origin.x)
                cfg.floatingY = Double(origin.y)
            }
        }
    }

    private func resizePanelForThemeOrScale() {
        let th = displayedTheme()
        let newSize = PixelCanvasView.preferredSize(for: th, scale: scale.cgFloat)
        var frame = panel.frame
        frame.size = newSize
        panel.setFrame(frame, display: true)
        canvasView.pixelScale = scale.cgFloat
        canvasView.theme = th
        canvasView.activeStage = resolvedStageNumber()
        reconcileAll(forceOrder: true)
    }

    private func setupWorkspaceObserver() {
        let nc = NSWorkspace.shared.notificationCenter
        nc.addObserver(
            self,
            selector: #selector(frontmostAppChanged(_:)),
            name: NSWorkspace.didActivateApplicationNotification,
            object: nil
        )
        nc.addObserver(
            self,
            selector: #selector(activeSpaceChanged(_:)),
            name: NSWorkspace.activeSpaceDidChangeNotification,
            object: nil
        )
    }

    @objc private func frontmostAppChanged(_ notification: Notification) {
        tracker.triggerImmediateRefresh()
        reconcileAll(forceOrder: true)
    }

    @objc private func activeSpaceChanged(_ notification: Notification) {
        tracker.triggerImmediateRefresh()
        reconcileAll(forceOrder: true)
        // Re-sync once macOS Space transition animation settles.
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.35) { [weak self] in
            self?.tracker.triggerImmediateRefresh()
            self?.reconcileAll(forceOrder: true)
        }
    }

    private func setupStateWatcher() {
        watcher.onUpdate = { [weak self] sessions, fallback in
            guard let self = self else { return }
            self.allLiveSessions = sessions
            self.fallbackEvent = fallback
            self.tracker.triggerImmediateRefresh()
            self.tracker.triggerImmediateTextScan()
            self.reconcileAll(forceOrder: false)
        }
        watcher.onModelSync = { [weak self] sessions, fallback in
            guard let self = self else { return }
            self.allLiveSessions = sessions
            self.fallbackEvent = fallback
        }
        watcher.onProfileUpdate = { [weak self] prof in
            guard let self = self else { return }
            self.handleProfileUpdate(prof)
        }
        watcher.onProfilePatchError = { [weak self] msg in
            guard let self = self else { return }
            self.showToast("⚠ \(msg)", accent: NSColor(hex: "#F59E0B")!, duration: 3.0)
        }
        watcher.start()
    }

    private func handleProfileUpdate(_ prof: GrowthProfile) {
        let firstLoad = (growthProfile == nil)
        let prevEggID = growthProfile?.activeEgg?.eggID
        growthProfile = prof

        if firstLoad {
            lastCelebratedEvolutionAt = prof.lastEvolution?.at
            lastCelebratedAchievementAt = prof.lastAchievement?.at
            lastCelebratedHatchAt = prof.lastHatch?.at
            lastCelebratedTradeAt = prof.lastTrade?.at
        } else {
            if let tr = prof.lastTrade, let ts = tr.at,
               ts > launchedAt, ts != lastCelebratedTradeAt {
                lastCelebratedTradeAt = ts
                let slug = (tr.species ?? activeThemeName).lowercased()
                if !themes.contains(where: { $0.name == slug }) {
                    reloadThemeBundleAsync(desiredSpecies: slug)
                }
                let isChroma = (tr.chroma == true) && ((tr.chromaHueShift ?? 0) != 0)
                let hue = isChroma ? ((tr.chromaHueShift ?? 0) % 360 + 360) % 360 : 0
                let label = tr.stageName ?? slug
                let peer = tr.title ?? "@peer"
                let toast = isChroma
                    ? t("✦ 棱彩通信交换！来自 \(peer) → \(label)", "✦ Chroma Trade from \(peer) → \(label)")
                    : t("⚡ 通信交换完成！来自 \(peer) → \(label)", "⚡ Trade Complete from \(peer) → \(label)")
                startTradeOrbAnimation(targetSpecies: slug, targetChroma: hue, toast: toast, isChroma: isChroma, isDemo: false)
            } else if let hatch = prof.lastHatch, let ts = hatch.at,
               ts > launchedAt, ts != lastCelebratedHatchAt {
                lastCelebratedHatchAt = ts
                if let spName = hatch.species, !spName.isEmpty {
                    let slug = spName.lowercased()
                    if !themes.contains(where: { $0.name == slug }) {
                        themes = ThemeStore.loadAll()
                    }
                    activeThemeName = slug
                }
                let label = hatch.stageName ?? activeThemeName
                startEvolutionFlash(from: 1, to: 1, toast: t("✨ 破壳诞生！\(label)", "✨ Hatched! \(label)"))
            } else if let evo = prof.lastEvolution, let ts = evo.at,
               ts > launchedAt, ts != lastCelebratedEvolutionAt {
                lastCelebratedEvolutionAt = ts
                let fromS = evo.fromStage ?? 1
                let toS = evo.toStage ?? 2
                let label = evo.stageName ?? "Stage \(toS)"
                let lv = evo.level ?? currentSpeciesProgress().level
                if evo.kind == "evolution_ready" {
                    showToast(
                        t("✨ 进化就绪！按 ⌃⌥H 确认进化 → \(label)", "✨ Ready to Evolve! Press ⌃⌥H → \(label)"),
                        accent: NSColor(hex: "#4CE0C5")!,
                        duration: 5.0
                    )
                } else {
                    startEvolutionFlash(from: fromS, to: toS, toast: t("★ 进化！\(label) (Lv.\(lv))", "★ Evolved! \(label) (Lv.\(lv))"))
                }
            } else if let ach = prof.lastAchievement, let ts = ach.at,
                      ts > launchedAt, ts != lastCelebratedAchievementAt {
                lastCelebratedAchievementAt = ts
                let title = ach.title ?? ach.id ?? "New"
                let xp = ach.rewardXP ?? 0
                showToast("🏆 \(title) (+\(xp) XP)", accent: NSColor(hex: "#FFD166")!, duration: 4.5)
            }
        }

        if prevEggID != prof.activeEgg?.eggID {
            canvasView?.theme = displayedTheme()
            frameIndex = 0
        }
        if !isPlayingEvolution && !isPlayingTradeOrb {
            canvasView?.theme = displayedTheme()
            canvasView?.activeStage = resolvedStageNumber()
            canvasView?.chromaHueShift = resolvedChromaHueShift()
        }
        reconcileAll(forceOrder: false)
    }

    private func startTradeOrbAnimation(targetSpecies: String, targetChroma: Int, toast: String, isChroma: Bool, isDemo: Bool) {
        tradeOrbTimer?.invalidate()
        ceremonyPanel?.dismiss()
        stopHabitatTimerAndResetVisuals()
        manuallyHidden = false
        isPlayingTradeOrb = true
        tradeOrbIsDemo = isDemo
        tradeOrbTargetSpecies = targetSpecies
        tradeOrbTargetChroma = targetChroma
        tradeOrbSwappedMidpoint = false
        tradeOrbStart = Date()
        canvasView.tradeOrbChromaAccent = isChroma
        canvasView.tradeOrbProgress = 0.01
        tracker.allowPreviewAnchor = true
        showToast(
            toast,
            accent: isChroma ? NSColor(hex: "#E879F9")! : NSColor(hex: "#4CE0C5")!,
            duration: 4.8
        )
        reconcileAll(forceOrder: true)

        let timer = Timer(timeInterval: 1.0 / 30.0, repeats: true) { [weak self] _ in
            Task { @MainActor in
                self?.stepTradeOrbAnimation()
            }
        }
        RunLoop.main.add(timer, forMode: .common)
        tradeOrbTimer = timer
    }

    private func stepTradeOrbAnimation() {
        let duration: TimeInterval = 2.6
        let elapsed = Date().timeIntervalSince(tradeOrbStart)
        let p = CGFloat(min(1.0, max(0.0, elapsed / duration)))

        if p >= 0.52 && !tradeOrbSwappedMidpoint {
            tradeOrbSwappedMidpoint = true
            if let slug = tradeOrbTargetSpecies {
                if !tradeOrbIsDemo {
                    activeThemeName = slug
                }
                if let nextTheme = speciesThemes.first(where: { $0.name == slug }) {
                    canvasView.theme = nextTheme
                    canvasView.activeStage = tradeOrbIsDemo ? 1 : currentSpeciesProgress().effectiveDisplayStage
                }
            }
            canvasView.chromaHueShift = tradeOrbTargetChroma
        }

        canvasView.tradeOrbProgress = p

        if p >= 1.0 {
            tradeOrbTimer?.invalidate()
            tradeOrbTimer = nil
            isPlayingTradeOrb = false
            canvasView.tradeOrbProgress = 0
            if tradeOrbIsDemo {
                // Restore original species after demo orb preview finishes cleanly.
                canvasView.theme = displayedTheme()
                canvasView.activeStage = resolvedStageNumber()
            }
            canvasView.chromaHueShift = resolvedChromaHueShift()
            tracker.allowPreviewAnchor = isPreviewActive
            tracker.triggerImmediateRefresh()
            reconcileAll(forceOrder: true)
        }
    }

    private func startEvolutionFlash(from: Int, to: Int, toast: String) {
        evoAnimTimer?.invalidate()
        ceremonyPanel?.dismiss()
        isPlayingEvolution = true
        evoFromStage = from
        evoToStage = to
        evoAnimStep = 0
        showToast(toast, accent: NSColor(hex: "#FFD166")!, duration: 5.0)

        let timer = Timer(timeInterval: 0.14, repeats: true) { [weak self] _ in
            Task { @MainActor in
                self?.stepEvolutionFlash()
            }
        }
        RunLoop.main.add(timer, forMode: .common)
        evoAnimTimer = timer
    }

    private func stepEvolutionFlash() {
        evoAnimStep += 1
        if evoAnimStep >= 20 {
            evoAnimTimer?.invalidate()
            evoAnimTimer = nil
            isPlayingEvolution = false
            if evoIsDemoPreview {
                evoIsDemoPreview = false
                previewStageOverride = nil
            }
            canvasView.flashSilhouette = false
            canvasView.activeStage = resolvedStageNumber()
            tracker.allowPreviewAnchor = isPreviewActive
            tracker.triggerImmediateRefresh()
            reconcileAll(forceOrder: true)
            return
        }
        // Alternating white-silhouette pulse accelerating into the evolved form.
        let isWhiteFlash = (evoAnimStep % 2 == 1)
        canvasView.flashSilhouette = isWhiteFlash
        if !isWhiteFlash {
            let showNew = (evoAnimStep > 12) || (evoAnimStep % 4 == 0)
            canvasView.activeStage = showNew ? evoToStage : evoFromStage
        }
    }

    private func showToast(_ text: String, accent: NSColor, duration: TimeInterval) {
        toastClearTimer?.invalidate()
        canvasView.toastText = text
        canvasView.toastAccent = accent
        let timer = Timer(timeInterval: duration, repeats: false) { [weak self] _ in
            Task { @MainActor in
                self?.canvasView.toastText = nil
                self?.canvasView.toastAccent = nil
            }
        }
        RunLoop.main.add(timer, forMode: .common)
        toastClearTimer = timer
    }

    private func setupWindowTracker() {
        tracker.sessionsProvider = { [weak self] in
            guard let self = self else { return ([], nil) }
            return (self.allLiveSessions, self.fallbackEvent)
        }
        tracker.petSizeProvider = { [weak self] in
            self?.panel.frame.size ?? CGSize(width: 168, height: 122)
        }
        tracker.preferredRightInsetProvider = { [weak self] in
            self?.anchorInsetRight ?? 24
        }
        tracker.preferredBottomInsetProvider = { [weak self] in
            self?.anchorInsetBottom ?? 78
        }
        tracker.isAttachedMode = (placementMode == .attached)
        tracker.occlusionSyncEnabled = occlusionSync
        tracker.itermAutomationEnabled = itermAutomation
        tracker.textAvoidanceEnabled = textAvoidance
        tracker.allowPreviewAnchor = isPreviewActive
        tracker.onTargetChanged = { [weak self] target in
            guard let self = self else { return }
            let winChanged = (self.currentAnchor?.windowID != target?.windowID)
            self.currentAnchor = target
            self.reconcileAll(forceOrder: winChanged)
        }
        tracker.onStatusChanged = { [weak self] _ in
            self?.rebuildStatusMenu()
        }
        tracker.onTextAvoidanceChanged = { [weak self] decision in
            guard let self = self else { return }
            let changed = (self.activeTextDodge != decision)
            self.activeTextDodge = decision
            if changed && self.textInteractionMode == .dodge {
                self.reconcileAll(forceOrder: false, animateSlotGlide: true)
            }
        }
        tracker.onTerrainUpdated = { [weak self] terrain in
            guard let self = self else { return }
            self.habitat.updateTerrain(terrain)
        }
        tracker.start()
    }

    private func allLiveApprovalSessions(now: Date = Date()) -> [StateEvent] {
        var out: [StateEvent] = []
        var seen = Set<String>()
        for ev in allLiveSessions {
            let (st, stale) = ev.effectiveState(now: now)
            if !stale && st == .waitingApproval {
                let key = ev.sessionIdentityKey
                if seen.insert(key).inserted {
                    out.append(ev)
                }
            }
        }
        if let fb = fallbackEvent {
            let (st, stale) = fb.effectiveState(now: now)
            if !stale && st == .waitingApproval {
                let key = fb.sessionIdentityKey
                if seen.insert(key).inserted {
                    out.append(fb)
                }
            }
        }
        return out
    }

    private func activeApprovalTarget(now: Date = Date()) -> StateEvent? {
        if let active = activeEvent {
            let (st, stale) = active.effectiveState(now: now)
            if !stale && st == .waitingApproval {
                return active
            }
        }
        return allLiveApprovalSessions(now: now).first
    }

    private func anyLiveUrgentSession() -> StateEvent? {
        let now = Date()
        for ev in allLiveSessions {
            let (st, stale) = ev.effectiveState(now: now)
            if !stale && st.isUrgent {
                return ev
            }
        }
        if let fb = fallbackEvent {
            let (st, stale) = fb.effectiveState(now: now)
            if !stale && st.isUrgent {
                return fb
            }
        }
        return nil
    }

    private func currentCaption() -> String {
        let lv = currentSpeciesProgress().level
        if demoMode {
            return "\(displayedState.icon) demo · \(displayedState.shortLabel)"
        }
        if let manual = manualOverrideState {
            return "\(manual.icon) preview · \(manual.shortLabel)"
        }
        if let previewStage = previewStageOverride, let th = currentTheme() {
            let stObj = th.stageObj(for: previewStage)
            return "★ \(stObj.dexTag) \(stObj.title.isEmpty ? stObj.name : stObj.title)"
        }
        if isShowingEgg, let egg = growthProfile?.activeEgg {
            if egg.isReady() {
                return t("神秘蛋可破壳（点菜单孵化）", "Egg Ready (Hatch in Menu)")
            }
            let pct = egg.overallPercent()
            return t("孵化中 \(pct)% · 时长\(egg.timePercent())% 热量\(egg.heatPercent)%", "Incubating \(pct)% · T:\(egg.timePercent())% H:\(egg.heatPercent)%")
        }
        if let ev = activeEvent {
            return ev.caption(effectiveState: displayedState, isStale: displayedStale, levelTag: "Lv.\(lv)")
        }
        return "\(displayedState.icon) \(displayedState.shortLabel) · Lv.\(lv)"
    }

    private func reconcileAll(forceOrder: Bool, animateSlotGlide: Bool = false) {
        guard panel != nil else { return }

        let now = Date()
        let urgentOverlayEvent: StateEvent? = (placementMode == .attached && popOutUrgent) ? anyLiveUrgentSession() : nil

        let resolvedEvent: StateEvent?
        if placementMode == .attached {
            if let matched = currentAnchor?.matchedSession {
                resolvedEvent = matched
            } else if let urgent = urgentOverlayEvent {
                resolvedEvent = urgent
            } else if !terminalOnly {
                resolvedEvent = allLiveSessions.first ?? fallbackEvent
            } else {
                resolvedEvent = nil
            }
        } else {
            resolvedEvent = allLiveSessions.first ?? fallbackEvent
        }
        activeEvent = resolvedEvent

        let nextState: BuddyState
        let nextStale: Bool
        if demoMode {
            let states = BuddyState.previewCases
            nextState = states[demoIndex % states.count]
            nextStale = false
        } else if let manual = manualOverrideState {
            nextState = manual
            nextStale = false
        } else if isShowingEgg, let egg = growthProfile?.activeEgg, egg.isReady(now: now) {
            nextState = .hatching
            nextStale = false
        } else if let ev = resolvedEvent {
            (nextState, nextStale) = ev.effectiveState(now: now)
        } else {
            nextState = .idle
            nextStale = false
        }

        let stateChanged = (nextState != displayedState)
        displayedState = nextState
        displayedStale = nextStale
        if stateChanged {
            frameIndex = 0
        }

        if !isPlayingEvolution && !isPlayingTradeOrb {
            canvasView.theme = displayedTheme()
            canvasView.activeStage = resolvedStageNumber()
            canvasView.chromaHueShift = resolvedChromaHueShift()
        }
        let plate = resolvedNameplate()
        canvasView.nameplateNumber = plate.number
        canvasView.nameplateTitle = plate.title
        canvasView.effectiveState = displayedState
        canvasView.caption = compactHoverStatus()
        if !demoMode && manualOverrideState == nil && displayedState == .waitingApproval,
           let target = activeApprovalTarget(now: now) {
            let pendingCount = max(1, allLiveApprovalSessions(now: now).count)
            canvasView.urgentStatusPill = target.compactApprovalPill(for: uiLocale, pendingCount: pendingCount)
        } else {
            canvasView.urgentStatusPill = nil
        }
        canvasView.frameIndex = frameIndex
        updateMenuBarIcon()

        if manuallyHidden {
            hidePanel()
            rebuildStatusMenu()
            return
        }

        let isActiveCelebration = isPlayingEvolution || isPlayingTradeOrb
        if placementMode == .floating {
            if terminalOnly && !isActiveCelebration && !isFrontmostAppAllowedForTerminalOnly {
                if !(popOutUrgent && anyLiveUrgentSession() != nil) {
                    hidePanel()
                    rebuildStatusMenu()
                    return
                }
            }
            stopHabitatTimerAndResetVisuals()
            panel.applyPlacementMode(.floating, forceFloating: true)
            panel.ignoresMouseEvents = clickThrough && !isOptionHeld
            if !panel.isVisible {
                panel.restoreFloatingOriginOrDefault(savedX: floatingOriginX, savedY: floatingOriginY)
                panel.alphaValue = 1.0
                panel.orderFrontRegardless()
            } else {
                panel.alphaValue = 1.0
                panel.orderFrontRegardless()
            }
            lastOrderedRelativeTo = 0
            rescheduleAnimationTimer(visible: true)
            rebuildStatusMenu()
            return
        }

        // Attached Mode
        if let anchor = currentAnchor {
            // Strictly honor `terminal_only`: when another non-terminal app becomes frontmost,
            // hide immediately (unless user explicitly enabled urgent pop-out or a celebration is playing).
            if terminalOnly && !isActiveCelebration && !isFrontmostAppAllowedForTerminalOnly {
                if !(popOutUrgent && displayedState.isUrgent) {
                    hidePanel()
                    rebuildStatusMenu()
                    return
                }
            }

            let minW = panel.frame.width + 160
            let minH = panel.frame.height + 90
            let fitsInsideAnchor = anchor.anchorFrame.width >= minW && anchor.anchorFrame.height >= minH

            if !fitsInsideAnchor {
                hidePanel()
                rebuildStatusMenu()
                return
            }

            let shouldFloatAbove = !occlusionSync || (popOutUrgent && displayedState.isUrgent && anchor.isOccludedAtDefaultCorner)
            panel.applyPlacementMode(.attached, forceFloating: shouldFloatAbove)

            if isHabitatTerrainActive {
                // Habitat terrain physics owns live (x, y), alpha, flip, tilt & FX at 30fps.
                if !habitat.isInitialized || lastHabitatWindowID != anchor.windowID {
                    let startOrigin = panel.anchoredOrigin(
                        inside: anchor.anchorFrame,
                        insetRight: anchorInsetRight,
                        insetBottom: anchorInsetBottom
                    )
                    panel.setFrameOrigin(startOrigin)
                    habitat.reset(
                        toLocalOrigin: NSPoint(x: startOrigin.x - anchor.anchorFrame.minX, y: startOrigin.y - anchor.anchorFrame.minY),
                        paneSize: anchor.anchorFrame.size,
                        petSize: panel.frame.size
                    )
                    lastHabitatWindowID = anchor.windowID
                }
                habitat.setMode(effectiveLocomotion())
                ensureHabitatTimerRunning()
            } else {
                stopHabitatTimerAndResetVisuals()

                let dodge = (textInteractionMode == .dodge && anchor.isITerm) ? activeTextDodge : nil
                let effectiveRightInset = dodge?.insetRight ?? anchorInsetRight
                let effectiveBottomInset = dodge?.insetBottom ?? anchorInsetBottom
                let ghostFade = (dodge?.ghostFade == true) && !displayedState.isUrgent && !isPlayingEvolution

                // Ghost-fade or click-through temporarily lifts while holding Option so user can right-click/drag.
                panel.ignoresMouseEvents = (clickThrough || ghostFade) && !isOptionHeld

                if !isDragging && !isContextMenuOpen {
                    let targetOrigin = panel.anchoredOrigin(
                        inside: anchor.anchorFrame,
                        insetRight: effectiveRightInset,
                        insetBottom: effectiveBottomInset
                    )
                    if panel.frame.origin != targetOrigin {
                        if animateSlotGlide && panel.isVisible {
                            NSAnimationContext.runAnimationGroup { ctx in
                                ctx.duration = 0.28
                                ctx.timingFunction = CAMediaTimingFunction(name: .easeInEaseOut)
                                panel.animator().setFrameOrigin(targetOrigin)
                            }
                        } else {
                            panel.setFrameOrigin(targetOrigin)
                        }
                    }
                }

                let desiredAlpha: CGFloat = ghostFade ? (isOptionHeld ? 0.85 : 0.18) : 1.0
                if abs(panel.alphaValue - desiredAlpha) > 0.02 {
                    NSAnimationContext.runAnimationGroup { ctx in
                        ctx.duration = 0.20
                        panel.animator().alphaValue = desiredAlpha
                    }
                } else {
                    panel.alphaValue = desiredAlpha
                }
            }

            if shouldFloatAbove {
                panel.orderFrontRegardless()
                lastOrderedRelativeTo = 0
            } else if !panel.isVisible || forceOrder || anchor.needsZOrderSync || lastOrderedRelativeTo != anchor.windowID {
                panel.order(.above, relativeTo: Int(anchor.windowID))
                lastOrderedRelativeTo = anchor.windowID
            }
            rescheduleAnimationTimer(visible: true)
        } else if !terminalOnly || isActiveCelebration || (isPreviewActive && isFrontmostAppAllowedForTerminalOnly) {
            stopHabitatTimerAndResetVisuals()
            // Non-terminal fallback (terminal_only=false) or active Atlas/Evolution/Demo preview.
            panel.applyPlacementMode(.floating, forceFloating: true)
            panel.ignoresMouseEvents = clickThrough && !isOptionHeld
            if !panel.isVisible || lastOrderedRelativeTo != 0 {
                panel.restoreFloatingOriginOrDefault(savedX: floatingOriginX, savedY: floatingOriginY)
                panel.alphaValue = 1.0
                panel.orderFrontRegardless()
            } else {
                panel.alphaValue = 1.0
                panel.orderFrontRegardless()
            }
            lastOrderedRelativeTo = 0
            rescheduleAnimationTimer(visible: true)
        } else if urgentOverlayEvent != nil {
            panel.applyPlacementMode(.floating, forceFloating: true)
            panel.ignoresMouseEvents = clickThrough && !isOptionHeld
            if !panel.isVisible {
                panel.setFrameOrigin(panel.position(at: .bottomRight))
                panel.alphaValue = 1.0
                panel.orderFrontRegardless()
            }
            lastOrderedRelativeTo = 0
            rescheduleAnimationTimer(visible: true)
        } else {
            hidePanel()
        }

        syncCeremonyHUD()
        rebuildStatusMenu()
    }

    private func hidePanel() {
        stopHabitatTimerAndResetVisuals()
        ceremonyPanel?.dismiss()
        if panel.isVisible {
            panel.orderOut(nil)
        }
        lastOrderedRelativeTo = 0
        rescheduleAnimationTimer(visible: false)
    }

    private func resolvePendingCeremonyKind() -> CeremonyKind? {
        if case .demoEvolve = activeCeremonyKind {
            return activeCeremonyKind
        }
        if isShowingEgg, let egg = growthProfile?.activeEgg, egg.isReady() {
            let eggTitle = eggThemes.first(where: { $0.name == egg.eggID.lowercased() })?.stageObj(for: 1).shortName(for: uiLocale)
                ?? eggThemes.first(where: { $0.name == egg.eggID.lowercased() })?.displayName
                ?? egg.eggID
            return .hatch(eggID: egg.eggID, eggTitle: eggTitle)
        }
        let sp = currentSpeciesProgress()
        if previewStageOverride == nil, sp.hasPendingEvolution, let nextStage = sp.pendingEvolutionStage, let th = currentTheme() {
            let curName = th.stageObj(for: resolvedStageNumber()).shortName(for: uiLocale)
            let nextName = th.stageObj(for: nextStage).shortName(for: uiLocale)
            return .evolve(species: sp.species, fromName: curName, toName: nextName, toStage: nextStage)
        }
        return nil
    }

    private func syncCeremonyHUD() {
        guard ceremonyPanel != nil, panel != nil else { return }
        guard panel.isVisible, !manuallyHidden, !isPlayingEvolution, !isPlayingTradeOrb else {
            ceremonyPanel.dismiss()
            return
        }
        guard let kind = resolvePendingCeremonyKind() else {
            activeCeremonyKind = nil
            ceremonyStage = .compactBadge
            ceremonyPanel.dismiss()
            return
        }
        if activeCeremonyKind?.trackingKey != kind.trackingKey {
            activeCeremonyKind = kind
            if case .demoEvolve = kind {
                ceremonyStage = .confirmCard
            } else {
                ceremonyStage = .compactBadge
            }
        } else {
            activeCeremonyKind = kind
        }

        if dismissedCeremonyKeys.contains(kind.trackingKey) && ceremonyStage == .compactBadge {
            ceremonyPanel.dismiss()
            return
        }
        ceremonyPanel.present(kind: kind, stage: ceremonyStage, locale: uiLocale, anchoredTo: panel.frame)
    }

    private func ensureHabitatTimerRunning() {
        if habitatTimer != nil { return }
        lastHabitatTickAt = Date()
        let timer = Timer(timeInterval: 1.0 / 30.0, repeats: true) { [weak self] _ in
            Task { @MainActor in
                self?.stepHabitatTick()
            }
        }
        RunLoop.main.add(timer, forMode: .common)
        habitatTimer = timer
        stepHabitatTick()
    }

    private func stopHabitatTimerAndResetVisuals() {
        habitatTimer?.invalidate()
        habitatTimer = nil
        latestHabitatPose = nil
        canvasView?.flipHorizontal = false
        canvasView?.tiltDegrees = 0
        canvasView?.bobOffsetY = 0
        canvasView?.scaleMultiplier = 1.0
        canvasView?.squashX = 1.0
        canvasView?.squashY = 1.0
        canvasView?.habitatFX = .none
    }

    private func stepHabitatTick() {
        guard isHabitatTerrainActive, let anchor = currentAnchor, panel.isVisible, !isDragging else {
            return
        }
        // Freeze position completely while right-click / ⌃⌥H command menu is open,
        // politely bobbing the head "?" bubble so the menu stays rock-steady.
        if isContextMenuOpen {
            lastHabitatTickAt = Date()
            canvasView.questionMarkPhase += 0.16
            return
        }
        // When user holds Option and hovers near the creature to grab/right-click it,
        // politely hold still without advancing or resetting its position.
        if isOptionHeld && panel.frame.insetBy(dx: -16, dy: -16).contains(NSEvent.mouseLocation) {
            lastHabitatTickAt = Date()
            panel.ignoresMouseEvents = false
            if latestHabitatPose?.ghostFade == true {
                panel.alphaValue = 0.85
            }
            return
        }
        let now = Date()
        let dt = now.timeIntervalSince(lastHabitatTickAt)
        lastHabitatTickAt = now

        let sp = currentSpeciesProgress()
        let personality = resolvedPersonality()
        let mouseScreen = NSEvent.mouseLocation
        let cursorLocal = NSPoint(
            x: mouseScreen.x - anchor.anchorFrame.minX,
            y: mouseScreen.y - anchor.anchorFrame.minY
        )
        habitat.setMode(effectiveLocomotion())
        let pose = habitat.step(
            dt: dt,
            paneSize: anchor.anchorFrame.size,
            petSize: panel.frame.size,
            preferredRightInset: anchorInsetRight,
            preferredBottomInset: anchorInsetBottom,
            buddyState: displayedState,
            speciesLevel: sp.level,
            stageNum: resolvedStageNumber(),
            personality: personality,
            cursorLocalPos: cursorLocal
        )
        latestHabitatPose = pose

        let screenOrigin = NSPoint(
            x: floor(anchor.anchorFrame.minX + pose.localOrigin.x),
            y: floor(anchor.anchorFrame.minY + pose.localOrigin.y)
        )
        if panel.frame.origin != screenOrigin {
            panel.setFrameOrigin(screenOrigin)
            if ceremonyPanel?.isVisible == true {
                ceremonyPanel.reposition(anchoredTo: panel.frame)
            }
        }
        panel.alphaValue = (pose.ghostFade && isOptionHeld) ? 0.85 : pose.alpha
        panel.ignoresMouseEvents = (clickThrough || pose.ghostFade) && !isOptionHeld && !isDragging

        canvasView.flipHorizontal = pose.flipX
        canvasView.tiltDegrees = pose.tiltDegrees
        canvasView.bobOffsetY = pose.bobOffsetY
        canvasView.scaleMultiplier = pose.scaleMultiplier
        canvasView.squashX = pose.squashX
        canvasView.squashY = pose.squashY
        canvasView.breatheEnabled = (speed != .off)
        canvasView.breathPhase += dt * 1.5
        canvasView.habitatFX = pose.fx
        let hyperNow = pose.hyperAura || isHyperDriveActive()
        canvasView.hyperAuraActive = hyperNow
        if hyperNow {
            canvasView.hyperAuraPhase += dt
        }
    }

    private func rescheduleAnimationTimer(visible: Bool) {
        if !visible || speed == .off {
            animTimer?.invalidate()
            animTimer = nil
            if speed == .off {
                frameIndex = 0
                canvasView?.frameIndex = 0
            }
            return
        }
        let anim = displayedTheme()?.animation(for: displayedState, stage: resolvedStageNumber())
        let baseFPS = anim?.fps ?? displayedState.defaultFPS
        let effectiveFPS = max(0.5, min(24.0, baseFPS * speed.multiplier))
        let desiredInterval = 1.0 / effectiveFPS

        if let existing = animTimer, abs(existing.timeInterval - desiredInterval) < 0.01 {
            return
        }
        animTimer?.invalidate()
        let timer = Timer(timeInterval: desiredInterval, repeats: true) { [weak self] _ in
            Task { @MainActor in
                self?.advanceFrame()
            }
        }
        RunLoop.main.add(timer, forMode: .common)
        animTimer = timer
    }

    private func advanceFrame() {
        guard let anim = displayedTheme()?.animation(for: displayedState, stage: resolvedStageNumber()),
              !anim.frames.isEmpty else { return }
        frameIndex = (frameIndex + 1) % anim.frames.count
        canvasView.frameIndex = frameIndex
        canvasView.breatheEnabled = (speed != .off)
        if !isHabitatTerrainActive {
            canvasView.breathPhase += 0.25
            let hyperNow = isHyperDriveActive()
            canvasView.hyperAuraActive = hyperNow
            if hyperNow {
                canvasView.hyperAuraPhase += 0.22
            }
        }
        if canvasView.chromaHueShift != 0 {
            canvasView.chromaPrismPhase += 0.35
        }
        if isContextMenuOpen {
            canvasView.questionMarkPhase += 0.45
        }
    }

    private func bundleIdentifier(forTerminalProgram rawProgram: String?) -> String? {
        let p = (rawProgram ?? "").trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !p.isEmpty else { return nil }
        if p.contains("iterm") { return "com.googlecode.iterm2" }
        if p.contains("apple_terminal") || p == "terminal" { return "com.apple.Terminal" }
        if p.contains("ghostty") { return "com.mitchellh.ghostty" }
        if p.contains("wezterm") { return "com.github.wez.wezterm" }
        if p.contains("kitty") { return "net.kovidgoyal.kitty" }
        if p.contains("alacritty") { return "org.alacritty" }
        if p.contains("warp") { return "dev.warp.Warp-Stable" }
        if p.contains("cursor") { return "com.todesktop.230313mzl4w4u92" }
        if p.contains("vscode") || p.contains("visual studio code") { return "com.microsoft.VSCode" }
        return nil
    }

    private func focusSession(_ ev: StateEvent) {
        let tag = ev.approvalTargetTag(includeTTY: true)
        let bundleID = bundleIdentifier(forTerminalProgram: ev.terminalProgram)
        let isITermTarget = (bundleID == "com.googlecode.iterm2") ||
            (bundleID == nil && currentAnchor?.isITerm == true)

        if isITermTarget && itermAutomation && tracker.itermStatus != .denied {
            tracker.focusITermSession(uuid: ev.terminalSessionID, tty: ev.terminalTTY) { [weak self] matched in
                guard let self = self else { return }
                if matched && self.itermAutomation && self.tracker.itermStatus != .denied {
                    self.showToast(
                        self.t("◈ 已切换：\(tag)", "◈ Focused: \(tag)"),
                        accent: NSColor(hex: "#FFD166") ?? .systemYellow,
                        duration: 2.6
                    )
                } else {
                    self.activateHostAppForSession(bundleID: bundleID)
                    self.showToast(
                        self.t("◈ 请切到 \(tag)", "◈ Switch to \(tag)"),
                        accent: NSColor(hex: "#FFD166") ?? .systemYellow,
                        duration: 3.4
                    )
                }
            }
            return
        }

        activateHostAppForSession(bundleID: bundleID)
        showToast(
            t("◈ 请切到 \(tag)", "◈ Switch to \(tag)"),
            accent: NSColor(hex: "#FFD166") ?? .systemYellow,
            duration: 3.4
        )
    }

    private func activateHostAppForSession(bundleID: String?) {
        if let bid = bundleID,
           let app = NSRunningApplication.runningApplications(withBundleIdentifier: bid).first {
            app.activate()
            return
        }
        activateTargetTerminal()
    }

    @objc private func focusPendingApprovalFromMenu(_ sender: NSMenuItem) {
        guard let key = sender.representedObject as? String else { return }
        if let match = allLiveApprovalSessions().first(where: { $0.sessionIdentityKey == key }) {
            focusSession(match)
        } else {
            rebuildStatusMenu()
            showToast(
                t("◈ 该待审批会话已结束", "◈ Approval request already cleared"),
                accent: NSColor(hex: "#94A3B8") ?? .secondaryLabelColor,
                duration: 2.2
            )
        }
    }

    private func activateTargetTerminal() {
        if let pid = currentAnchor?.ownerPID,
           let app = NSRunningApplication(processIdentifier: pid) {
            app.activate()
            return
        }
        if let app = NSRunningApplication.runningApplications(withBundleIdentifier: "com.googlecode.iterm2").first {
            app.activate()
        }
    }

    private func rebuildStatusMenu() {
        statusItem?.menu = buildMenu()
    }

    private func menuSymbol(_ name: String) -> NSImage? {
        guard let img = NSImage(systemSymbolName: name, accessibilityDescription: nil) else {
            return nil
        }
        let cfg = NSImage.SymbolConfiguration(pointSize: 13, weight: .regular)
        let configured = img.withSymbolConfiguration(cfg) ?? img
        configured.isTemplate = true
        return configured
    }

    private func makePendingApprovalMenuItem(for pending: StateEvent) -> NSMenuItem {
        let item = NSMenuItem(
            title: pending.approvalMenuTitle(for: uiLocale),
            action: #selector(focusPendingApprovalFromMenu(_:)),
            keyEquivalent: ""
        )
        item.image = menuSymbol("exclamationmark.circle.fill")
        item.representedObject = pending.sessionIdentityKey
        item.target = self
        return item
    }

    private func buildMenu() -> NSMenu {
        let menu = NSMenu()
        let sp = currentSpeciesProgress()
        let theme = currentTheme()
        let stageObj = theme?.stageObj(for: resolvedStageNumber())
        let (bar, pct) = GrowthProfile.progressBar(xp: sp.xp, level: sp.level)

        // 1. Compact Header & Live Status (keeps top-level menu sleek & narrow)
        let shortPartnerName = sp.sanitizedNickname ?? stageObj?.shortName(for: uiLocale) ?? activeThemeName
        let headerLvBadge = formattedLevelBadge(for: sp.level, theme: theme)
        let chromaBadge = sp.isChroma ? t(" · 棱彩", " · Chroma") : ""
        let growthHeader = NSMenuItem(
            title: "\(shortPartnerName) · \(headerLvBadge) (\(pct)%)\(chromaBadge)",
            action: nil,
            keyEquivalent: ""
        )
        growthHeader.image = menuSymbol(sp.isChroma ? "sparkles" : "star.fill")
        growthHeader.isEnabled = false
        menu.addItem(growthHeader)

        let statusLine: String
        let statusLive: Bool
        if let anchor = currentAnchor, activeEvent != nil || isPreviewActive {
            let stateText = displayedState.menuTitle(for: uiLocale)
            statusLine = "\(t("贴附", "Docked")) \(anchor.ownerName) · \(stateText)"
            statusLive = true
        } else if placementMode == .attached && terminalOnly {
            let count = allLiveSessions.count
            statusLine = count > 0
                ? t("后台 \(count) 个会话", "\(count) Session(s) in Background")
                : t("等待 Agent CLI…", "Waiting for Agent CLI…")
            statusLive = false
        } else {
            statusLine = displayedState.menuTitle(for: uiLocale)
            statusLive = (activeEvent != nil || isPreviewActive)
        }
        let statusItemRow = NSMenuItem(title: statusLine, action: nil, keyEquivalent: "")
        statusItemRow.image = menuSymbol(statusLive ? "dot.radiowaves.left.and.right" : "circle")
        statusItemRow.isEnabled = false
        menu.addItem(statusItemRow)

        let pendingApprovals = allLiveApprovalSessions()
        let maxInlineApprovals = 5
        for pending in pendingApprovals.prefix(maxInlineApprovals) {
            menu.addItem(makePendingApprovalMenuItem(for: pending))
        }
        if pendingApprovals.count > maxInlineApprovals {
            let overflow = Array(pendingApprovals.dropFirst(maxInlineApprovals))
            let moreRoot = NSMenuItem(
                title: t("更多待审批 (\(overflow.count))", "More Approvals (\(overflow.count))"),
                action: nil,
                keyEquivalent: ""
            )
            moreRoot.image = menuSymbol("ellipsis.circle")
            let moreMenu = NSMenu()
            for pending in overflow {
                moreMenu.addItem(makePendingApprovalMenuItem(for: pending))
            }
            moreRoot.submenu = moreMenu
            menu.addItem(moreRoot)
        }

        // Conditional urgent actions only when ready/needed
        if sp.hasPendingEvolution, let nextStage = sp.pendingEvolutionStage, let th = theme {
            let nextObj = th.stageObj(for: nextStage)
            let nextName = nextObj.shortName(for: uiLocale)
            let evolveBtn = NSMenuItem(
                title: t("确认进化 → \(nextName)", "Evolve → \(nextName)"),
                action: #selector(confirmEvolutionFromMenu),
                keyEquivalent: ""
            )
            evolveBtn.image = menuSymbol("sparkles")
            evolveBtn.target = self
            menu.addItem(evolveBtn)
        }

        if isShowingEgg, let activeEgg = growthProfile?.activeEgg, activeEgg.isReady() {
            let hatchTopBtn = NSMenuItem(
                title: t("破壳孵化神秘蛋", "Hatch Mystery Egg"),
                action: #selector(hatchEggFromMenu),
                keyEquivalent: ""
            )
            hatchTopBtn.image = menuSymbol("sparkles")
            hatchTopBtn.target = self
            menu.addItem(hatchTopBtn)
        }

        if itermAutomation && tracker.itermStatus == .denied {
            let warn = NSMenuItem(
                title: t("iTerm2 权限未授权（重试）", "iTerm2 Automation Denied (Retry)"),
                action: #selector(retryITermPermission),
                keyEquivalent: ""
            )
            warn.image = menuSymbol("exclamationmark.triangle")
            warn.target = self
            menu.addItem(warn)
        }
        menu.addItem(.separator())

        // 2. Core Partner & Collection Group
        let atlasMenuRoot = NSMenuItem(title: t("图鉴与成长", "Atlas & Growth"), action: nil, keyEquivalent: "")
        atlasMenuRoot.image = menuSymbol("book.closed")
        let atlasMenu = NSMenu()

        let dexPrefix = stageObj?.dexTag ?? ""
        let elemShort = ElementCatalog.shortLabel(theme?.element ?? "", for: uiLocale)
        let fullPartnerTitle = stageObj?.shortName(for: uiLocale) ?? activeThemeName
        let detailRow = NSMenuItem(
            title: "\(dexPrefix) \(fullPartnerTitle) · \(elemShort) · [\(bar)] \(pct)%",
            action: nil,
            keyEquivalent: ""
        )
        detailRow.isEnabled = false
        atlasMenu.addItem(detailRow)

        let turns = growthProfile?.totalTurns ?? 0
        let tools = growthProfile?.totalTools ?? 0
        let subs = growthProfile?.totalSubagentRuns ?? 0
        let streak = growthProfile?.streakDays ?? 0
        let trades = growthProfile?.totalTrades ?? 0
        let tradePart = trades > 0 ? t(" · 交换 \(trades)", " · Trades \(trades)") : ""
        let statsRow = NSMenuItem(
            title: t("轮次 \(turns) · 工具 \(tools) · 协作 \(subs) · \(streak)天\(tradePart)", "Turns \(turns) · Tools \(tools) · Swarm \(subs) · \(streak)d\(tradePart)"),
            action: nil,
            keyEquivalent: ""
        )
        statsRow.isEnabled = false
        atlasMenu.addItem(statsRow)

        if let dlcID = theme?.dlcPack {
            let dlcName = loadedDLCs[dlcID]?.effectiveTitle(for: uiLocale) ?? dlcID
            let dlcRow = NSMenuItem(title: "\(t("资料片", "DLC")): \(dlcName)", action: nil, keyEquivalent: "")
            dlcRow.image = menuSymbol("shippingbox")
            dlcRow.isEnabled = false
            atlasMenu.addItem(dlcRow)
        }
        if let ot = sp.originalTrainer, !ot.isEmpty {
            let otRow = NSMenuItem(title: "\(t("原始训练家", "Original Trainer")): \(ot)", action: nil, keyEquivalent: "")
            otRow.image = menuSymbol("arrow.left.arrow.right")
            otRow.isEnabled = false
            atlasMenu.addItem(otRow)
        }
        if let badge = theme?.creatorBadge {
            let cRow = NSMenuItem(title: "\(t("创作者", "Creator")): \(badge)", action: nil, keyEquivalent: "")
            cRow.image = menuSymbol("person.crop.circle")
            cRow.isEnabled = false
            atlasMenu.addItem(cRow)
        }

        atlasMenu.addItem(.separator())

        let editNickTitle = sp.sanitizedNickname.map { t("修改昵称（\($0)）…", "Edit Nickname (\($0))…") }
            ?? t("编辑昵称…", "Edit Nickname…")
        let editNickItem = NSMenuItem(title: editNickTitle, action: #selector(editNicknameFromMenu), keyEquivalent: "")
        editNickItem.image = menuSymbol("pencil")
        editNickItem.target = self
        atlasMenu.addItem(editNickItem)

        let lockItem = NSMenuItem(title: t("定形锁（暂不进化）", "Form Lock"), action: #selector(toggleFormLock), keyEquivalent: "")
        lockItem.target = self
        lockItem.state = sp.isLocked ? .on : .off
        atlasMenu.addItem(lockItem)

        let dlcsWithSkins = loadedDLCOrder.compactMap { id -> (String, DLCManifestModel, ProgressionThemeModel)? in
            guard let m = loadedDLCs[id], let pt = m.progressionTheme else { return nil }
            return (id, m, pt)
        }
        if !dlcsWithSkins.isEmpty {
            let skinRoot = NSMenuItem(title: t("成长等级皮肤", "Rank Skin"), action: nil, keyEquivalent: "")
            skinRoot.image = menuSymbol("seal")
            let skinMenu = NSMenu()
            let autoSkin = NSMenuItem(title: t("自动跟随 DLC", "Auto (Follow DLC)"), action: #selector(selectProgressionThemeFromMenu(_:)), keyEquivalent: "")
            autoSkin.target = self
            autoSkin.representedObject = "auto"
            autoSkin.state = (progressionThemePref == "auto" || progressionThemePref.isEmpty) ? .on : .off
            skinMenu.addItem(autoSkin)

            let defaultSkin = NSMenuItem(title: t("经典等级 (Lv.1–50)", "Classic (Lv.1–50)"), action: #selector(selectProgressionThemeFromMenu(_:)), keyEquivalent: "")
            defaultSkin.target = self
            defaultSkin.representedObject = "default"
            defaultSkin.state = (progressionThemePref == "default") ? .on : .off
            skinMenu.addItem(defaultSkin)

            skinMenu.addItem(.separator())
            for (dlcID, m, pt) in dlcsWithSkins {
                let skinTitle = pt.displayName ?? m.effectiveTitle(for: uiLocale)
                let mi = NSMenuItem(title: skinTitle, action: #selector(selectProgressionThemeFromMenu(_:)), keyEquivalent: "")
                mi.image = menuSymbol("shippingbox")
                mi.target = self
                mi.representedObject = dlcID
                mi.state = (progressionThemePref == dlcID) ? .on : .off
                skinMenu.addItem(mi)
            }
            skinRoot.submenu = skinMenu
            atlasMenu.addItem(skinRoot)
        }

        // 5-Dimensional AI Nutrients Submenu
        let nut = growthProfile?.nutrients
        let activePT = activeProgressionTheme(for: theme)
        let nutRoot = NSMenuItem(title: t("5 维 AI 养分", "5D AI Nutrients"), action: nil, keyEquivalent: "")
        nutRoot.image = menuSymbol("bolt")
        let nutMenu = NSMenu()
        let nutRows: [(String, String, Int)] = [
            ("compute", t("算力", "Compute"), nut?.computeVal ?? 0),
            ("craft", t("工具", "Craft"), nut?.craftVal ?? 0),
            ("swarm", t("协作", "Swarm"), nut?.swarmVal ?? 0),
            ("grit", t("韧性", "Grit"), nut?.gritVal ?? 0),
            ("night", t("夜行", "Night"), nut?.nightVal ?? 0),
        ]
        for (key, fallbackLbl, val) in nutRows {
            let lbl = activePT?.nutrientLabel(for: key, fallback: fallbackLbl) ?? fallbackLbl
            let mi = NSMenuItem(title: "\(lbl)  \(val)", action: nil, keyEquivalent: "")
            mi.isEnabled = false
            nutMenu.addItem(mi)
        }
        nutRoot.submenu = nutMenu
        atlasMenu.addItem(nutRoot)

        // Mystery Egg Hatchery Submenu
        let eggRoot = NSMenuItem(title: t("神秘蛋孵化屋", "Mystery Egg Hatchery"), action: nil, keyEquivalent: "")
        eggRoot.image = menuSymbol("gift")
        let eggMenu = NSMenu()
        if let activeEgg = growthProfile?.activeEgg {
            let eggTitle = eggThemes.first(where: { $0.name == activeEgg.eggID.lowercased() })?.displayName ?? activeEgg.eggID
            let statusStr = activeEgg.isReady()
                ? t("\(eggTitle) 已就绪 (100%)", "\(eggTitle) Ready (100%)")
                : t("\(eggTitle) · 时长 \(activeEgg.timePercent())% · 热量 \(activeEgg.heatPercent)%", "\(eggTitle) · T:\(activeEgg.timePercent())% H:\(activeEgg.heatPercent)%")
            let stRow = NSMenuItem(title: statusStr, action: nil, keyEquivalent: "")
            stRow.image = menuSymbol(activeEgg.isReady() ? "sparkles" : "clock")
            stRow.isEnabled = false
            eggMenu.addItem(stRow)

            if activeEgg.isReady() {
                let hatchNow = NSMenuItem(title: t("立即破壳孵化", "Hatch Now"), action: #selector(hatchEggFromMenu), keyEquivalent: "")
                hatchNow.image = menuSymbol("sparkles")
                hatchNow.target = self
                eggMenu.addItem(hatchNow)
            }
            let cancelEgg = NSMenuItem(title: t("取消孵蛋", "Cancel Incubation"), action: #selector(cancelEggFromMenu), keyEquivalent: "")
            cancelEgg.target = self
            eggMenu.addItem(cancelEgg)
            eggMenu.addItem(.separator())
        }
        for eg in eggThemes {
            let mi = NSMenuItem(
                title: t("领养 \(eg.displayName) (2h)", "Adopt \(eg.displayName) (2h)"),
                action: #selector(adoptEggFromMenu(_:)),
                keyEquivalent: ""
            )
            mi.image = menuSymbol("gift")
            mi.target = self
            mi.representedObject = "\(eg.name):0"
            eggMenu.addItem(mi)

            let miFast = NSMenuItem(
                title: t("速孵体验：\(eg.displayName) (1m)", "Fast Demo: \(eg.displayName) (1m)"),
                action: #selector(adoptEggFromMenu(_:)),
                keyEquivalent: ""
            )
            miFast.image = menuSymbol("bolt")
            miFast.target = self
            miFast.representedObject = "\(eg.name):1"
            eggMenu.addItem(miFast)
        }
        eggRoot.submenu = eggMenu
        atlasMenu.addItem(eggRoot)

        // Achievements Submenu
        let unlockedAchMap = growthProfile?.achievements ?? [:]
        let achRoot = NSMenuItem(
            title: t("成就 (\(unlockedAchMap.count)/\(AchievementCatalog.all.count))", "Achievements (\(unlockedAchMap.count)/\(AchievementCatalog.all.count))"),
            action: nil,
            keyEquivalent: ""
        )
        achRoot.image = menuSymbol("trophy")
        let achMenu = NSMenu()
        for a in AchievementCatalog.all {
            let got = unlockedAchMap[a.id] != nil
            let achLabel = uiLocale == .en ? a.name : a.title
            let mi = NSMenuItem(title: "\(achLabel)  +\(a.rewardXP) XP", action: nil, keyEquivalent: "")
            mi.image = menuSymbol(got ? "trophy.fill" : "circle")
            mi.isEnabled = false
            achMenu.addItem(mi)
        }
        achRoot.submenu = achMenu
        atlasMenu.addItem(achRoot)

        // Atlas Forms Submenu (keeps Atlas & Growth concise!)
        let totalForms = speciesThemes.reduce(0) { $0 + $1.stages.count }
        let unlockedForms = speciesThemes.reduce(0) { acc, th in
            let prog = growthProfile?.progress(for: th.name)
            return acc + th.stages.filter { prog?.hasUnlocked(stage: $0.stage) ?? ($0.stage == 1) }.count
        }
        let formsRoot = NSMenuItem(
            title: t("全形态图鉴 (\(unlockedForms)/\(totalForms))", "All Forms (\(unlockedForms)/\(totalForms))"),
            action: nil,
            keyEquivalent: ""
        )
        formsRoot.image = menuSymbol("square.grid.2x2")
        let formsMenu = NSMenu()
        for th in speciesThemes {
            let prog = growthProfile?.progress(for: th.name)
            let thElem = ElementCatalog.shortLabel(th.element, for: uiLocale)
            for st in th.stages {
                let unlocked = prog?.hasUnlocked(stage: st.stage) ?? (st.stage == 1)
                let req = unlocked ? thElem : "\(thElem) · Lv.\(st.minLevel)"
                let chromaTag = (prog?.isChroma == true) ? t(" · 棱彩", " · Chroma") : ""
                let mi = NSMenuItem(
                    title: "\(st.dexTag) \(st.shortName(for: uiLocale)) (\(req)\(chromaTag))",
                    action: #selector(selectAtlasForm(_:)),
                    keyEquivalent: ""
                )
                mi.image = menuSymbol(unlocked ? "star.fill" : "lock")
                mi.target = self
                mi.representedObject = "\(th.name):\(st.stage):\(unlocked ? "1" : "0")"
                let isCurrent = (!isShowingEgg && th.name == activeThemeName && resolvedStageNumber() == st.stage)
                mi.state = isCurrent ? .on : .off
                formsMenu.addItem(mi)
            }
        }
        formsRoot.submenu = formsMenu
        atlasMenu.addItem(formsRoot)

        atlasMenu.addItem(.separator())
        let reloadPacksItem = NSMenuItem(title: t("刷新本地图鉴与资料片", "Reload Packs & DLCs"), action: #selector(reloadCustomPacksFromMenu), keyEquivalent: "")
        reloadPacksItem.image = menuSymbol("arrow.clockwise")
        reloadPacksItem.target = self
        atlasMenu.addItem(reloadPacksItem)

        atlasMenuRoot.submenu = atlasMenu
        menu.addItem(atlasMenuRoot)

        let forgeItem = NSMenuItem(
            title: t("创意工坊…", "Forge Workshop…"),
            action: #selector(openForgeWorkshopFromMenu),
            keyEquivalent: ""
        )
        forgeItem.image = menuSymbol("paintbrush")
        forgeItem.target = self
        menu.addItem(forgeItem)

        // Species quick-switcher (concise rows)
        let themeItem = NSMenuItem(title: t("切换物种", "Species"), action: nil, keyEquivalent: "")
        themeItem.image = menuSymbol("pawprint")
        let themeMenu = NSMenu()
        let makeSpeciesItem: (CompiledTheme) -> NSMenuItem = { spTheme in
            let prog = self.growthProfile?.progress(for: spTheme.name)
            let lvStr = self.formattedLevelBadge(for: prog?.level ?? 1, theme: spTheme)
            let elem = ElementCatalog.shortLabel(spTheme.element, for: self.uiLocale)
            let name = spTheme.stageObj(for: 1).shortName(for: self.uiLocale)
            let mi = NSMenuItem(
                title: "\(name) · \(elem) · \(lvStr)",
                action: #selector(self.selectTheme(_:)),
                keyEquivalent: ""
            )
            mi.target = self
            mi.representedObject = spTheme.name
            mi.state = (!self.isShowingEgg && spTheme.name == self.activeThemeName) ? .on : .off
            return mi
        }
        let coreSpecies = speciesThemes.filter { !$0.isCustom && $0.dlcPack == nil }
        let forgedSpecies = speciesThemes.filter { $0.isCustom && $0.dlcPack == nil }
        for spTheme in coreSpecies {
            themeMenu.addItem(makeSpeciesItem(spTheme))
        }
        if !loadedDLCOrder.isEmpty {
            themeMenu.addItem(.separator())
            for dlcID in loadedDLCOrder {
                let dlcSpecies = speciesThemes.filter { $0.dlcPack == dlcID }
                guard !dlcSpecies.isEmpty else { continue }
                let dlcTitle = loadedDLCs[dlcID]?.effectiveTitle(for: uiLocale) ?? dlcID
                let dlcRoot = NSMenuItem(title: "\(dlcTitle) (\(dlcSpecies.count))", action: nil, keyEquivalent: "")
                dlcRoot.image = menuSymbol("shippingbox")
                let dlcSub = NSMenu()
                for spTheme in dlcSpecies {
                    dlcSub.addItem(makeSpeciesItem(spTheme))
                }
                dlcRoot.submenu = dlcSub
                themeMenu.addItem(dlcRoot)
            }
        }
        if !forgedSpecies.isEmpty {
            themeMenu.addItem(.separator())
            let forgedRoot = NSMenuItem(title: t("工坊原创 (\(forgedSpecies.count))", "Forged (\(forgedSpecies.count))"), action: nil, keyEquivalent: "")
            forgedRoot.image = menuSymbol("paintbrush")
            let forgedSub = NSMenu()
            for spTheme in forgedSpecies {
                forgedSub.addItem(makeSpeciesItem(spTheme))
            }
            forgedRoot.submenu = forgedSub
            themeMenu.addItem(forgedRoot)
        }
        themeMenu.addItem(.separator())
        let reloadThemes = NSMenuItem(title: t("刷新图鉴", "Reload Packs"), action: #selector(reloadCustomThemes), keyEquivalent: "r")
        reloadThemes.image = menuSymbol("arrow.clockwise")
        reloadThemes.target = self
        themeMenu.addItem(reloadThemes)
        themeItem.submenu = themeMenu
        menu.addItem(themeItem)

        menu.addItem(.separator())

        // 3. Appearance & Behavior Submenu
        let appearRoot = NSMenuItem(title: t("外观与行为", "Appearance & Behavior"), action: nil, keyEquivalent: "")
        appearRoot.image = menuSymbol("macwindow")
        let appearMenu = NSMenu()

        let modeItem = NSMenuItem(title: t("显示模式", "Placement"), action: nil, keyEquivalent: "")
        modeItem.image = menuSymbol("macwindow")
        let modeMenu = NSMenu()
        for pm in PlacementMode.allCases {
            let mi = NSMenuItem(title: pm.title(for: uiLocale), action: #selector(selectPlacementMode(_:)), keyEquivalent: "")
            mi.target = self
            mi.representedObject = pm.rawValue
            mi.state = (pm == placementMode) ? .on : .off
            modeMenu.addItem(mi)
        }
        modeItem.submenu = modeMenu
        appearMenu.addItem(modeItem)

        let posItem = NSMenuItem(
            title: placementMode == .attached ? t("贴附位置", "Dock Position") : t("快速移位", "Snap Corner"),
            action: nil,
            keyEquivalent: ""
        )
        posItem.image = menuSymbol("square.grid.2x2")
        let posMenu = NSMenu()
        if placementMode == .attached {
            for preset in WindowDockPreset.allCases {
                let mi = NSMenuItem(title: preset.title(for: uiLocale), action: #selector(selectWindowDockPreset(_:)), keyEquivalent: "")
                mi.target = self
                mi.representedObject = preset.rawValue
                posMenu.addItem(mi)
            }
        } else {
            for corner in ScreenCorner.allCases {
                let mi = NSMenuItem(title: corner.title(for: uiLocale), action: #selector(snapCorner(_:)), keyEquivalent: "")
                mi.target = self
                mi.representedObject = corner.rawValue
                posMenu.addItem(mi)
            }
        }
        posItem.submenu = posMenu
        appearMenu.addItem(posItem)

        let sizeItem = NSMenuItem(title: t("尺寸", "Size"), action: nil, keyEquivalent: "")
        sizeItem.image = menuSymbol("arrow.up.left.and.arrow.down.right")
        let sizeMenu = NSMenu()
        for sc in SpriteScale.allCases {
            let mi = NSMenuItem(title: sc.title(for: uiLocale), action: #selector(selectScale(_:)), keyEquivalent: "")
            mi.target = self
            mi.tag = sc.rawValue
            mi.state = (sc == scale) ? .on : .off
            sizeMenu.addItem(mi)
        }
        sizeItem.submenu = sizeMenu
        appearMenu.addItem(sizeItem)

        let speedItem = NSMenuItem(title: t("动画速度", "Animation Speed"), action: nil, keyEquivalent: "")
        speedItem.image = menuSymbol("speedometer")
        let speedMenu = NSMenu()
        for spMode in SpeedMode.allCases {
            let mi = NSMenuItem(title: spMode.title(for: uiLocale), action: #selector(selectSpeed(_:)), keyEquivalent: "")
            mi.target = self
            mi.representedObject = spMode.rawValue
            mi.state = (spMode == speed) ? .on : .off
            speedMenu.addItem(mi)
        }
        speedItem.submenu = speedMenu
        appearMenu.addItem(speedItem)

        appearMenu.addItem(.separator())

        let curPers = resolvedPersonality()
        let persItem = NSMenuItem(
            title: t("性格（\(curPers.shortTitle(for: uiLocale))）", "Personality (\(curPers.shortTitle(for: uiLocale)))"),
            action: nil,
            keyEquivalent: ""
        )
        persItem.image = menuSymbol(curPers.sfSymbol)
        let persMenu = NSMenu()
        for pk in PersonalityKind.allCases {
            let mi = NSMenuItem(title: pk.menuTitle(for: uiLocale), action: #selector(selectPersonalityFromMenu(_:)), keyEquivalent: "")
            mi.image = menuSymbol(pk.sfSymbol)
            mi.target = self
            mi.representedObject = pk.rawValue
            mi.state = (pk == curPers) ? .on : .off
            persMenu.addItem(mi)
        }
        persMenu.addItem(.separator())
        let pokeNow = NSMenuItem(title: t("戳一下伴侣", "Poke Partner"), action: #selector(pokePartnerFromMenu), keyEquivalent: "")
        pokeNow.image = menuSymbol("hand.tap")
        pokeNow.target = self
        persMenu.addItem(pokeNow)
        persItem.submenu = persMenu
        appearMenu.addItem(persItem)

        let locItem = NSMenuItem(title: t("生态行为", "Habitat Locomotion"), action: nil, keyEquivalent: "")
        locItem.image = menuSymbol("leaf")
        let locMenu = NSMenu()
        let autoLoc = currentTheme()?.locomotion(for: resolvedStageNumber()) ?? .walker
        let autoLocItem = NSMenuItem(
            title: t("自动（\(autoLoc.shortTitle(for: uiLocale))）", "Auto (\(autoLoc.shortTitle(for: uiLocale)))"),
            action: #selector(clearLocomotionOverride),
            keyEquivalent: ""
        )
        autoLocItem.target = self
        autoLocItem.state = (locomotionOverride == nil) ? .on : .off
        locMenu.addItem(autoLocItem)
        locMenu.addItem(.separator())
        for loc in LocomotionKind.allCases {
            let mi = NSMenuItem(title: loc.menuTitle(for: uiLocale), action: #selector(selectLocomotionOverride(_:)), keyEquivalent: "")
            mi.image = menuSymbol(loc.sfSymbol)
            mi.target = self
            mi.representedObject = loc.rawValue
            mi.state = (locomotionOverride == loc) ? .on : .off
            locMenu.addItem(mi)
        }
        locItem.submenu = locMenu
        appearMenu.addItem(locItem)

        let textModeItem = NSMenuItem(title: t("文字互动", "Text Interaction"), action: nil, keyEquivalent: "")
        textModeItem.image = menuSymbol("text.alignleft")
        let textModeMenu = NSMenu()
        for tm in TextInteractionMode.allCases {
            let mi = NSMenuItem(title: tm.title(for: uiLocale), action: #selector(selectTextInteractionMode(_:)), keyEquivalent: "")
            mi.target = self
            mi.representedObject = tm.rawValue
            mi.state = (tm == textInteractionMode) ? .on : .off
            textModeMenu.addItem(mi)
        }
        textModeItem.submenu = textModeMenu
        appearMenu.addItem(textModeItem)

        appearRoot.submenu = appearMenu
        menu.addItem(appearRoot)

        // 4. Preferences Submenu (all toggles + iTerm2 opt-in + Language + Shortcuts)
        let prefsRoot = NSMenuItem(title: t("偏好设置", "Preferences"), action: nil, keyEquivalent: "")
        prefsRoot.image = menuSymbol("gearshape")
        let prefsMenu = NSMenu()

        let termOnlyItem = NSMenuItem(title: t("仅在终端窗口显示", "Terminal Only"), action: #selector(toggleTerminalOnly), keyEquivalent: "")
        termOnlyItem.target = self
        termOnlyItem.state = terminalOnly ? .on : .off
        prefsMenu.addItem(termOnlyItem)

        let occSyncItem = NSMenuItem(title: t("智能遮挡同步", "Occlusion Sync"), action: #selector(toggleOcclusionSync), keyEquivalent: "")
        occSyncItem.target = self
        occSyncItem.state = occlusionSync ? .on : .off
        prefsMenu.addItem(occSyncItem)

        let clickThroughItem = NSMenuItem(title: t("常驻点击穿透", "Click-Through"), action: #selector(toggleClickThrough), keyEquivalent: "")
        clickThroughItem.target = self
        clickThroughItem.state = clickThrough ? .on : .off
        prefsMenu.addItem(clickThroughItem)

        let popOutItem = NSMenuItem(title: t("审批/报错置顶提醒", "Pop-Out on Urgent"), action: #selector(togglePopOutUrgent), keyEquivalent: "")
        popOutItem.target = self
        popOutItem.state = popOutUrgent ? .on : .off
        prefsMenu.addItem(popOutItem)

        let pillItem = NSMenuItem(title: t("悬停显示底部胶囊", "Hover Status Pill"), action: #selector(toggleShowPillOnHover), keyEquivalent: "")
        pillItem.target = self
        pillItem.state = showPillOnHover ? .on : .off
        prefsMenu.addItem(pillItem)

        prefsMenu.addItem(.separator())

        let itermAutoItem = NSMenuItem(
            title: t("iTerm2 增强联动（需自动化权限）", "iTerm2 Enhanced Bridge (Automation)"),
            action: #selector(toggleITermAutomation),
            keyEquivalent: ""
        )
        itermAutoItem.target = self
        itermAutoItem.state = itermAutomation ? .on : .off
        prefsMenu.addItem(itermAutoItem)

        let langItem = NSMenuItem(title: t("语言 (Language)", "Language"), action: nil, keyEquivalent: "")
        langItem.image = menuSymbol("globe")
        let langMenu = NSMenu()
        for loc in UILocale.allCases {
            let mi = NSMenuItem(title: loc.displayName, action: #selector(selectLocale(_:)), keyEquivalent: "")
            mi.target = self
            mi.representedObject = loc.rawValue
            mi.state = (loc == uiLocale) ? .on : .off
            langMenu.addItem(mi)
        }
        langItem.submenu = langMenu
        prefsMenu.addItem(langItem)

        prefsMenu.addItem(.separator())
        let shortcutHint = NSMenuItem(
            title: t("快捷键：⌃⌥H 菜单 · 按住 ⌥ 抓取", "Shortcuts: ⌃⌥H Menu · Hold ⌥ Grab"),
            action: nil,
            keyEquivalent: ""
        )
        shortcutHint.isEnabled = false
        prefsMenu.addItem(shortcutHint)

        prefsRoot.submenu = prefsMenu
        menu.addItem(prefsRoot)

        // 5. Preview & Demos Submenu
        let previewItem = NSMenuItem(title: t("预览与演示", "Preview & Demos"), action: nil, keyEquivalent: "")
        previewItem.image = menuSymbol("eye")
        let previewMenu = NSMenu()

        let demoItem = NSMenuItem(title: t("演示循环模式", "Demo Loop"), action: #selector(toggleDemoMode), keyEquivalent: "")
        demoItem.target = self
        demoItem.state = demoMode ? .on : .off
        previewMenu.addItem(demoItem)

        let liveItem = NSMenuItem(title: t("跟随真实会话", "Follow Live Session"), action: #selector(clearPreviewState), keyEquivalent: "")
        liveItem.target = self
        liveItem.state = (!demoMode && manualOverrideState == nil && previewStageOverride == nil) ? .on : .off
        previewMenu.addItem(liveItem)

        previewMenu.addItem(.separator())
        for st in BuddyState.previewCases {
            let mi = NSMenuItem(title: st.menuTitle(for: uiLocale), action: #selector(selectPreviewState(_:)), keyEquivalent: "")
            mi.image = menuSymbol(st.sfSymbol)
            mi.target = self
            mi.representedObject = st.rawValue
            mi.state = (!demoMode && manualOverrideState == st) ? .on : .off
            previewMenu.addItem(mi)
        }

        previewMenu.addItem(.separator())
        let evoDemoItem = NSMenuItem(title: t("演示进化仪式", "Preview Evolution UI"), action: #selector(triggerDemoPixelCeremony), keyEquivalent: "")
        evoDemoItem.image = menuSymbol("sparkles")
        evoDemoItem.target = self
        previewMenu.addItem(evoDemoItem)

        let tradeOrbDemoItem = NSMenuItem(title: t("演示光球交换", "Preview Trade Orb"), action: #selector(triggerDemoTradeOrb), keyEquivalent: "")
        tradeOrbDemoItem.image = menuSymbol("arrow.triangle.2.circlepath")
        tradeOrbDemoItem.target = self
        previewMenu.addItem(tradeOrbDemoItem)

        let chromaPreviewItem = NSMenuItem(title: t("预览棱彩配色", "Preview Chroma"), action: #selector(toggleChromaPreview), keyEquivalent: "")
        chromaPreviewItem.target = self
        chromaPreviewItem.state = (chromaPreviewHueShift != nil) ? .on : .off
        previewMenu.addItem(chromaPreviewItem)

        previewItem.submenu = previewMenu
        menu.addItem(previewItem)

        menu.addItem(.separator())

        let hideItem = NSMenuItem(
            title: manuallyHidden ? t("显示 Hexmoss", "Show Hexmoss") : t("暂时隐藏", "Hide Hexmoss"),
            action: #selector(toggleHidden),
            keyEquivalent: "h"
        )
        hideItem.image = menuSymbol(manuallyHidden ? "eye" : "eye.slash")
        hideItem.target = self
        menu.addItem(hideItem)

        let appVer = (Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String) ?? "0.8.2"
        let quitItem = NSMenuItem(title: t("退出 Hexmoss (v\(appVer))", "Quit Hexmoss (v\(appVer))"), action: #selector(quitApp), keyEquivalent: "q")
        quitItem.image = menuSymbol("power")
        quitItem.target = self
        menu.addItem(quitItem)

        return menu
    }

    // MARK: - Actions

    @objc private func retryITermPermission() {
        tracker.retryITermAutomation()
    }

    @objc private func toggleFormLock() {
        let sp = currentSpeciesProgress()
        watcher.patchProfilePreferences(speciesKey: sp.species, locked: !sp.isLocked)
    }

    @discardableResult
    private func handleReadyCeremonyClick() -> Bool {
        guard let kind = resolvePendingCeremonyKind() else { return false }
        dismissedCeremonyKeys.remove(kind.trackingKey)
        activeCeremonyKind = kind
        ceremonyStage = .confirmCard
        syncCeremonyHUD()
        return true
    }

    @objc private func openForgeWorkshopFromMenu() {
        isContextMenuOpen = false
        canvasView?.showCommandQuestionMark = false
        DispatchQueue.main.async { [weak self] in
            guard let self = self else { return }
            if self.forgeWorkshop == nil {
                let ctrl = ForgeWorkshopWindowController(locale: self.uiLocale)
                ctrl.onForgeCompleted = { [weak self] forgedSlug, equipped in
                    guard let self = self else { return }
                    self.reloadThemeBundleAsync(desiredSpecies: equipped ? forgedSlug : nil) { [weak self] _, _ in
                        guard let self = self else { return }
                        if equipped && !forgedSlug.isEmpty && self.themes.contains(where: { $0.name == forgedSlug }) {
                            self.activeThemeName = forgedSlug
                            self.previewStageOverride = nil
                            self.frameIndex = 0
                            self.resizePanelForThemeOrScale()
                        }
                        let toast = equipped
                            ? self.t("✦ 工坊新伙伴已上场：\(forgedSlug)", "✦ Forged & Equipped: \(forgedSlug)")
                            : self.t("✦ 已登记入图鉴：\(forgedSlug)", "✦ Registered in Atlas: \(forgedSlug)")
                        self.showToast(toast, accent: NSColor(hex: "#4CE0C5")!, duration: 3.0)
                        self.reconcileAll(forceOrder: true)
                        self.rebuildStatusMenu()
                    }
                }
                self.forgeWorkshop = ctrl
            }
            self.forgeWorkshop?.showWorkshop(locale: self.uiLocale)
        }
    }

    @objc private func pokePartnerFromMenu() {
        isContextMenuOpen = false
        canvasView?.showCommandQuestionMark = false
        DispatchQueue.main.async { [weak self] in
            self?.triggerCreaturePoke()
        }
    }

    @objc private func selectPersonalityFromMenu(_ sender: NSMenuItem) {
        guard let raw = sender.representedObject as? String,
              let pk = PersonalityKind(rawValue: raw) else { return }
        let sp = currentSpeciesProgress()
        watcher.patchProfilePreferences(speciesKey: sp.species, personality: pk.rawValue)
        showToast(
            t("✓ 性格已切换：\(pk.bilingualLabel)", "✓ Personality: \(pk.bilingualLabel)"),
            accent: NSColor(hex: "#FFD166")!,
            duration: 2.2
        )
        // Give an immediate micro-preview right after context menu closes!
        if pk == .driven {
            hyperBoostUntil = Date().addingTimeInterval(2.6)
        } else {
            hyperBoostUntil = nil
        }
        isContextMenuOpen = false
        canvasView?.showCommandQuestionMark = false
        DispatchQueue.main.async { [weak self] in
            self?.triggerCreaturePoke(overridePersonality: pk)
        }
    }

    private func triggerCreaturePoke(overridePersonality: PersonalityKind? = nil) {
        guard !isShowingEgg, !isPlayingEvolution, !isPlayingTradeOrb, !isContextMenuOpen else { return }
        let pers = overridePersonality ?? resolvedPersonality()
        pokeTimer?.invalidate()
        activePokePersonality = pers
        pokeStartAt = Date()

        switch pers {
        case .calm:
            activePokeDuration = 1.65
            canvasView.pokeReaction = .heart
            showToast(pers.pokeToast(for: uiLocale), accent: NSColor(hex: "#F9A8D4")!, duration: 1.9)
        case .driven:
            activePokeDuration = 2.10
            hyperBoostUntil = Date().addingTimeInterval(2.6)
            canvasView.pokeReaction = .spark
            canvasView.hyperAuraActive = true
            showToast(pers.pokeToast(for: uiLocale), accent: NSColor(hex: "#FFD166")!, duration: 2.1)
        case .playful:
            activePokeDuration = 1.55
            canvasView.pokeReaction = .note
            habitat.triggerPlayfulScamper()
            showToast(pers.pokeToast(for: uiLocale), accent: NSColor(hex: "#4CE0C5")!, duration: 1.9)
        case .feisty:
            activePokeDuration = 1.75
            canvasView.pokeReaction = .tantrum
            showToast(pers.pokeToast(for: uiLocale), accent: NSColor(hex: "#FB7185")!, duration: 2.0)
        }

        let timer = Timer(timeInterval: 1.0 / 30.0, repeats: true) { [weak self] _ in
            Task { @MainActor in
                self?.stepPokeAnimation()
            }
        }
        RunLoop.main.add(timer, forMode: .common)
        pokeTimer = timer
        stepPokeAnimation()
    }

    private func stepPokeAnimation() {
        guard let start = pokeStartAt else {
            clearPokeAnimation()
            return
        }
        let elapsed = Date().timeIntervalSince(start)
        if elapsed >= activePokeDuration || isContextMenuOpen {
            clearPokeAnimation()
            return
        }
        let fadeOut = min(1.0, max(0.0, (activePokeDuration - elapsed) / 0.35))
        canvasView.pokeReactionPhase = elapsed
        if activePokePersonality == .driven {
            canvasView.hyperAuraActive = true
            canvasView.hyperAuraPhase += 1.0 / 30.0
        }

        switch activePokePersonality {
        case .feisty:
            // Restrained, cute huffy bristle: +12% puff, snappy little hops, raised-paw pose, gentle shake (no frantic flipping!)
            let hopWave = abs(sin(elapsed * 16.5))
            let shake = sin(elapsed * 26.0)
            let puff = 0.12 * fadeOut
            canvasView.pokeStateOverride = .working
            canvasView.pokeFrameOverride = (Int(elapsed * 6.0) % 2 == 0) ? 1 : 3
            canvasView.pokeFlipOverride = nil
            canvasView.pokeOffsetY = CGFloat(hopWave * 8.5 * fadeOut)
            canvasView.pokeTiltDegrees = CGFloat(shake * 7.5 * fadeOut)
            canvasView.pokeSquashX = 1.0 + CGFloat(puff + (0.4 - hopWave) * 0.09 * fadeOut)
            canvasView.pokeSquashY = 1.0 + CGFloat(0.04 * fadeOut - (0.4 - hopWave) * 0.09 * fadeOut)
        case .driven:
            // Excited paws-up cheer pose + blazing Hyper-Drive aura
            let hopWave = abs(sin(elapsed * 11.0)) * max(0.0, 1.0 - elapsed / 1.4)
            canvasView.pokeStateOverride = .working
            canvasView.pokeFrameOverride = 1
            canvasView.pokeOffsetY = CGFloat(hopWave * 8.0)
            canvasView.pokeTiltDegrees = CGFloat(sin(elapsed * 12.0) * 4.0 * fadeOut)
            canvasView.pokeSquashX = 1.0 - CGFloat(hopWave * 0.08)
            canvasView.pokeSquashY = 1.0 + CGFloat(hopWave * 0.10)
        case .playful:
            // Cheeky paw-wave pose + quick bounce + scamper
            let bounce = abs(sin(elapsed * 13.0)) * max(0.0, 1.0 - elapsed / 1.2)
            canvasView.pokeStateOverride = .idle
            canvasView.pokeFrameOverride = 14
            canvasView.pokeOffsetY = CGFloat(bounce * 7.0)
            canvasView.pokeTiltDegrees = CGFloat(sin(elapsed * 14.0) * 6.5 * fadeOut)
            canvasView.pokeSquashX = 1.0 + CGFloat((0.4 - bounce) * 0.10)
            canvasView.pokeSquashY = 1.0 - CGFloat((0.4 - bounce) * 0.10)
        case .calm:
            // Blissful closed-eye smile frame + soft nuzzle sway + floating heart
            let sway = sin(elapsed * 5.2)
            canvasView.pokeStateOverride = .idle
            canvasView.pokeFrameOverride = 8
            canvasView.pokeOffsetY = CGFloat(max(0, sway) * 3.0 * fadeOut)
            canvasView.pokeTiltDegrees = CGFloat(sway * 3.0 * fadeOut)
            canvasView.pokeSquashX = 1.0 + CGFloat(sway * 0.04 * fadeOut)
            canvasView.pokeSquashY = 1.0 - CGFloat(sway * 0.04 * fadeOut)
        }
    }

    private func clearPokeAnimation() {
        pokeTimer?.invalidate()
        pokeTimer = nil
        pokeStartAt = nil
        canvasView?.pokeReaction = nil
        canvasView?.pokeReactionPhase = 0
        canvasView?.pokeStateOverride = nil
        canvasView?.pokeFrameOverride = nil
        canvasView?.pokeFlipOverride = nil
        canvasView?.pokeOffsetY = 0
        canvasView?.pokeTiltDegrees = 0
        canvasView?.pokeSquashX = 1.0
        canvasView?.pokeSquashY = 1.0
        canvasView?.hyperAuraActive = isHyperDriveActive()
    }

    @objc private func triggerDemoPixelCeremony() {
        guard let th = currentTheme() else { return }
        let curStage = resolvedStageNumber()
        let nextStage = min(th.stages.count, curStage + 1)
        let fromName = th.stageObj(for: curStage).shortName(for: uiLocale)
        let toName = th.stageObj(for: nextStage == curStage ? 1 : nextStage).shortName(for: uiLocale)
        manuallyHidden = false
        activeCeremonyKind = .demoEvolve(fromName: fromName, toName: toName)
        ceremonyStage = .confirmCard
        if !panel.isVisible {
            reconcileAll(forceOrder: true)
        } else {
            syncCeremonyHUD()
        }
    }

    @objc private func triggerDemoTradeOrb() {
        let curName = currentTheme()?.name ?? activeThemeName
        let altTheme = speciesThemes.first(where: { $0.name != curName }) ?? currentTheme()
        let targetSlug = altTheme?.name ?? curName
        let targetLabel = altTheme?.stageObj(for: 1).shortName(for: uiLocale) ?? targetSlug
        startTradeOrbAnimation(
            targetSpecies: targetSlug,
            targetChroma: 165,
            toast: t("⚡ 演示通信光球交换 → ✦ 棱彩 \(targetLabel)", "⚡ Demo Trade Orb → ✦ Chroma \(targetLabel)"),
            isChroma: true,
            isDemo: true
        )
    }

    @objc private func toggleChromaPreview() {
        if chromaPreviewHueShift != nil {
            chromaPreviewHueShift = nil
            showToast(t("✓ 已恢复原始配色", "✓ Restored Original Palette"), accent: NSColor(hex: "#4CE0C5")!, duration: 1.8)
        } else {
            chromaPreviewHueShift = 165
            showToast(t("✦ 预览棱彩异变配色 (+165°)", "✦ Previewing Chroma Shift (+165°)"), accent: NSColor(hex: "#E879F9")!, duration: 2.2)
        }
        tracker.allowPreviewAnchor = isPreviewActive
        reconcileAll(forceOrder: false)
    }

    @objc private func confirmEvolutionFromMenu() {
        let sp = currentSpeciesProgress()
        guard sp.hasPendingEvolution else { return }
        watcher.runHexmossCLI(arguments: ["evolve", "--species", sp.species]) { [weak self] ok in
            guard let self = self else { return }
            if !ok {
                self.showToast(self.t("⚠ 暂未满足进化条件", "⚠ Evolution not ready"), accent: NSColor(hex: "#FFD166")!, duration: 2.2)
            }
        }
    }

    @objc private func reloadCustomPacksFromMenu() {
        reloadThemeBundleAsync { [weak self] after, dlcCount in
            guard let self = self else { return }
            self.showToast(
                self.t("✓ 图鉴已刷新（共 \(after) 物种 · \(dlcCount) 资料片）", "✓ Atlas Reloaded (\(after) species · \(dlcCount) DLCs)"),
                accent: NSColor(hex: "#4CE0C5")!,
                duration: 2.2
            )
        }
    }

    @objc private func selectProgressionThemeFromMenu(_ sender: NSMenuItem) {
        guard let raw = sender.representedObject as? String else { return }
        configStore.update { $0.progressionTheme = raw }
    }

    @objc private func adoptEggFromMenu(_ sender: NSMenuItem) {
        guard let raw = sender.representedObject as? String else { return }
        let parts = raw.split(separator: ":")
        guard parts.count == 2 else { return }
        let eggID = String(parts[0])
        let fast = (parts[1] == "1")
        var args = ["hatch", "--adopt", eggID]
        if fast { args.append("--fast") }
        previewStageOverride = nil
        manualOverrideState = nil
        demoMode = false
        watcher.runHexmossCLI(arguments: args) { [weak self] ok in
            guard let self = self, ok else { return }
            self.showToast(
                self.t("🥚 开始温育神秘蛋！", "🥚 Egg incubation started!"),
                accent: NSColor(hex: "#FFD166")!,
                duration: 2.8
            )
            self.reconcileAll(forceOrder: true)
        }
    }

    @objc private func hatchEggFromMenu() {
        watcher.runHexmossCLI(arguments: ["hatch", "--now"]) { [weak self] ok in
            guard let self = self, !ok else { return }
            self.showToast(
                self.t("🥚 时长或热量未满，继续编码温育吧！", "🥚 Needs more time or coding heat!"),
                accent: NSColor(hex: "#FFD166")!,
                duration: 2.5
            )
        }
    }

    @objc private func cancelEggFromMenu() {
        watcher.runHexmossCLI(arguments: ["hatch", "--cancel"]) { [weak self] _ in
            self?.reconcileAll(forceOrder: true)
        }
    }

    @objc private func triggerDemoEvolutionFlash() {
        guard let th = currentTheme(), th.stages.count >= 2 else { return }
        let cur = resolvedStageNumber()
        let next = (cur < th.stages.count) ? (cur + 1) : 1
        let stObj = th.stageObj(for: next)
        manuallyHidden = false
        evoIsDemoPreview = true
        previewStageOverride = next
        tracker.allowPreviewAnchor = true
        startEvolutionFlash(from: cur, to: next, toast: "★ 预览进化：\(stObj.fullLabel)")
        tracker.triggerImmediateRefresh()
        reconcileAll(forceOrder: true)
    }

    @objc private func selectAtlasForm(_ sender: NSMenuItem) {
        guard let raw = sender.representedObject as? String else { return }
        let parts = raw.split(separator: ":")
        guard parts.count == 3, let stageNum = Int(parts[1]) else { return }
        let species = String(parts[0])
        let unlocked = (parts[2] == "1")

        manuallyHidden = false
        activeThemeName = species
        configStore.update { $0.activeSpecies = species }
        if unlocked {
            previewStageOverride = nil
            watcher.patchProfilePreferences(activeSpecies: species, speciesKey: species, displayStageOverride: stageNum)
            tracker.allowPreviewAnchor = isPreviewActive
        } else {
            previewStageOverride = stageNum
            tracker.allowPreviewAnchor = true
        }
        frameIndex = 0
        tracker.triggerImmediateRefresh()
        resizePanelForThemeOrScale()
    }

    @objc private func selectPlacementMode(_ sender: NSMenuItem) {
        guard let raw = sender.representedObject as? String, let pm = PlacementMode(rawValue: raw) else { return }
        configStore.update { $0.placement = pm.rawValue }
    }

    @objc private func selectWindowDockPreset(_ sender: NSMenuItem) {
        guard let raw = sender.representedObject as? String, let preset = WindowDockPreset(rawValue: raw) else { return }
        let nextRight = 24.0
        let nextBottom: Double
        if let anchor = currentAnchor {
            switch preset {
            case .bottomRight:
                nextBottom = 78.0
            case .middleRight:
                nextBottom = Double(max(48, (anchor.anchorFrame.height - panel.frame.height) / 2.0))
            case .topRight:
                nextBottom = Double(max(48, anchor.anchorFrame.height - panel.frame.height - 56))
            }
        } else {
            nextBottom = 78.0
        }
        tracker.resetTextDodgeSlot()
        configStore.update { cfg in
            cfg.anchorInsetRight = nextRight
            cfg.anchorInsetBottom = nextBottom
        }
    }

    @objc private func selectTheme(_ sender: NSMenuItem) {
        guard let name = sender.representedObject as? String else { return }
        previewStageOverride = nil
        watcher.patchProfilePreferences(activeSpecies: name)
        configStore.update { $0.activeSpecies = name }
    }

    @objc private func reloadCustomThemes() {
        reloadThemeBundleAsync()
    }

    @objc private func selectScale(_ sender: NSMenuItem) {
        guard let sc = SpriteScale(rawValue: sender.tag) else { return }
        configStore.update { $0.scale = sc.configKey }
    }

    @objc private func selectSpeed(_ sender: NSMenuItem) {
        guard let raw = sender.representedObject as? String, let sp = SpeedMode(rawValue: raw) else { return }
        configStore.update { $0.speed = sp.rawValue }
    }

    @objc private func selectLocale(_ sender: NSMenuItem) {
        guard let raw = sender.representedObject as? String, let loc = UILocale(rawValue: raw) else { return }
        configStore.update { $0.locale = loc.rawValue }
    }

    @objc private func toggleTerminalOnly() {
        configStore.update { $0.terminalOnly.toggle() }
    }

    @objc private func toggleOcclusionSync() {
        configStore.update { $0.occlusionSync.toggle() }
    }

    @objc private func toggleITermAutomation() {
        let next = !itermAutomation
        configStore.update { $0.itermAutomation = next }
        showToast(
            next
                ? t("✓ iTerm2 增强联动已开启（仅前台活跃会话运行）", "✓ iTerm2 Enhanced Bridge: ON (Active Foreground Only)")
                : t("✓ iTerm2 增强联动已关闭（零自动化权限模式）", "✓ iTerm2 Enhanced Bridge: OFF (Zero Automation Mode)"),
            accent: NSColor(hex: "#4CE0C5")!,
            duration: 2.5
        )
    }

    @objc private func selectTextInteractionMode(_ sender: NSMenuItem) {
        guard let raw = sender.representedObject as? String, let tm = TextInteractionMode(rawValue: raw) else { return }
        configStore.update { cfg in
            cfg.textInteraction = tm.rawValue
            cfg.avoidText = (tm != .off)
        }
    }

    @objc private func clearLocomotionOverride() {
        locomotionOverride = nil
        habitat.setMode(effectiveLocomotion())
        showToast(t("✓ 生态行为：自动 (\(effectiveLocomotion().bilingualLabel))", "✓ Habitat: Auto (\(effectiveLocomotion().bilingualLabel))"), accent: NSColor(hex: "#4CE0C5")!, duration: 2.0)
        reconcileAll(forceOrder: false)
    }

    @objc private func selectLocomotionOverride(_ sender: NSMenuItem) {
        guard let raw = sender.representedObject as? String, let loc = LocomotionKind(rawValue: raw) else { return }
        locomotionOverride = loc
        if textInteractionMode != .terrain {
            configStore.update { cfg in
                cfg.textInteraction = TextInteractionMode.terrain.rawValue
                cfg.avoidText = true
            }
        }
        habitat.setMode(loc)
        tracker.triggerImmediateTextScan()
        showToast("✓ \(loc.bilingualLabel)", accent: NSColor(hex: "#4CE0C5")!, duration: 2.2)
        reconcileAll(forceOrder: false)
    }

    @objc private func toggleTextAvoidance() {
        configStore.update { cfg in
            cfg.avoidText.toggle()
            cfg.textInteraction = cfg.avoidText ? TextInteractionMode.terrain.rawValue : TextInteractionMode.off.rawValue
        }
    }

    @objc private func togglePopOutUrgent() {
        configStore.update { $0.popOutUrgent.toggle() }
    }

    @objc private func toggleClickThrough() {
        configStore.update { $0.clickThrough.toggle() }
    }

    private func resolvedNameplate() -> (number: String, title: String) {
        if let shown = displayedTheme(), shown.isEgg {
            let eggStage = shown.stageObj(for: resolvedStageNumber())
            let eggLabel = eggStage.shortName(for: uiLocale)
            return ("", "🥚 \(eggLabel.isEmpty ? shown.displayName : eggLabel)")
        }
        guard let theme = currentTheme() else {
            return ("", activeThemeName)
        }
        let stageNum = resolvedStageNumber()
        let stageObj = theme.stageObj(for: stageNum)
        let num = stageObj.dexNumber > 0 ? stageObj.dexTag : ""
        let defaultName = stageObj.shortName(for: uiLocale)
        if previewStageOverride == nil, let nick = currentSpeciesProgress().sanitizedNickname, !nick.isEmpty {
            return (num, nick)
        }
        return (num, defaultName.isEmpty ? theme.displayName : defaultName)
    }

    private func compactHoverStatus() -> String {
        if isShowingEgg, let egg = growthProfile?.activeEgg {
            return egg.isReady() ? t("✨ 可破壳", "✨ Ready") : "\(egg.overallPercent())%"
        }
        if previewStageOverride == nil && currentSpeciesProgress().hasPendingEvolution {
            return t("✨ 可进化!", "✨ Evolve!")
        }
        if let previewStage = previewStageOverride, let th = currentTheme() {
            let stObj = th.stageObj(for: previewStage)
            return "Lv.\(stObj.minLevel)+"
        }
        if isHyperDriveActive() {
            return t("🔥 超燃", "🔥 hyper")
        }
        let pIcon = resolvedPersonality().icon
        switch displayedState {
        case .idle:
            return "\(pIcon) \(t("空闲", "idle"))"
        case .thinking:
            return t("◌ 思考", "◌ think")
        case .working:
            return t("✦ 工作", "✦ work")
        case .subagentsRunning:
            if let cnt = activeEvent?.subagentCount, cnt > 0 {
                return "⚡×\(cnt)"
            }
            return t("⚡ 协作", "⚡ swarm")
        case .waitingApproval:
            if let target = activeApprovalTarget() {
                return target.compactApprovalPill(for: uiLocale, pendingCount: max(1, allLiveApprovalSessions().count))
            }
            return t("◈ 待审批", "◈ approve?")
        case .error:
            return t("✕ 报错", "✕ error!")
        case .sleeping:
            return "☽ Zzz"
        case .hatching:
            return t("✨ 破壳", "✨ hatch")
        }
    }

    @objc private func toggleShowPillOnHover() {
        configStore.update { $0.showPillOnHover.toggle() }
    }

    @objc private func editNicknameFromMenu() {
        guard let theme = currentTheme() else { return }
        let sp = currentSpeciesProgress()
        let stageObj = theme.stageObj(for: resolvedStageNumber())
        let defaultName = stageObj.shortName(for: uiLocale)
        let dexPrefix = stageObj.dexNumber > 0 ? "\(stageObj.dexTag) " : ""

        var draft = sp.sanitizedNickname ?? ""
        var errorHint: String? = nil

        while true {
            NSApp.activate(ignoringOtherApps: true)
            let alert = NSAlert()
            alert.alertStyle = .informational
            alert.messageText = t(
                "编辑昵称 · \(dexPrefix)\(defaultName)",
                "Edit Nickname · \(dexPrefix)\(defaultName)"
            )
            let baseHint = t(
                "最多 6 个汉字或 12 个英文/数字（仅支持常用汉字、A-Z、0-9 及 - _ · 空格），留空恢复默认名称。",
                "Max 6 CJK chars or 12 ASCII chars (common CJK, A-Z, 0-9, and - _ · space only). Leave empty to restore default."
            )
            if let err = errorHint {
                alert.informativeText = "⚠ \(err)\n\n\(baseHint)"
            } else {
                alert.informativeText = baseHint
            }

            let input = NSTextField(frame: NSRect(x: 0, y: 0, width: 260, height: 24))
            input.stringValue = draft
            input.placeholderString = defaultName
            input.lineBreakMode = .byTruncatingTail
            alert.accessoryView = input
            alert.addButton(withTitle: t("保存", "Save"))
            alert.addButton(withTitle: t("恢复默认", "Reset Default"))
            alert.addButton(withTitle: t("取消", "Cancel"))
            alert.window.initialFirstResponder = input

            let resp = alert.runModal()
            if resp == .alertThirdButtonReturn {
                return
            }
            if resp == .alertSecondButtonReturn {
                watcher.patchProfilePreferences(speciesKey: theme.name, nickname: .some(nil))
                showToast(
                    t("✓ 已恢复默认名称：\(dexPrefix)\(defaultName)", "✓ Restored: \(dexPrefix)\(defaultName)"),
                    accent: NSColor(hex: "#4CE0C5")!,
                    duration: 2.0
                )
                reconcileAll(forceOrder: false)
                return
            }

            draft = input.stringValue
            switch NicknameValidator.validate(draft) {
            case .valid(let clean):
                if clean.isEmpty {
                    watcher.patchProfilePreferences(speciesKey: theme.name, nickname: .some(nil))
                    showToast(
                        t("✓ 已恢复默认名称：\(dexPrefix)\(defaultName)", "✓ Restored: \(dexPrefix)\(defaultName)"),
                        accent: NSColor(hex: "#4CE0C5")!,
                        duration: 2.0
                    )
                } else {
                    watcher.patchProfilePreferences(speciesKey: theme.name, nickname: .some(clean))
                    showToast(
                        t("✓ 昵称已更新：\(dexPrefix)\(clean)", "✓ Nickname: \(dexPrefix)\(clean)"),
                        accent: NSColor(hex: "#4CE0C5")!,
                        duration: 2.0
                    )
                }
                reconcileAll(forceOrder: false)
                return
            case .invalid(let zh, let en):
                errorHint = t(zh, en)
            }
        }
    }

    @objc private func snapCorner(_ sender: NSMenuItem) {
        guard let raw = sender.representedObject as? String, let corner = ScreenCorner(rawValue: raw) else { return }
        let pt = panel.position(at: corner)
        panel.setFrameOrigin(pt)
        configStore.update { cfg in
            cfg.floatingX = Double(pt.x)
            cfg.floatingY = Double(pt.y)
        }
    }

    @objc private func toggleDemoMode() {
        manuallyHidden = false
        demoMode.toggle()
        manualOverrideState = nil
        demoTimer?.invalidate()
        demoTimer = nil
        tracker.allowPreviewAnchor = isPreviewActive
        if demoMode {
            demoIndex = 0
            let timer = Timer(timeInterval: 2.5, repeats: true) { [weak self] _ in
                Task { @MainActor in
                    guard let self = self else { return }
                    self.demoIndex = (self.demoIndex + 1) % BuddyState.previewCases.count
                    self.reconcileAll(forceOrder: false)
                }
            }
            RunLoop.main.add(timer, forMode: .common)
            demoTimer = timer
        }
        tracker.triggerImmediateRefresh()
        reconcileAll(forceOrder: true)
    }

    @objc private func clearPreviewState() {
        demoMode = false
        demoTimer?.invalidate()
        demoTimer = nil
        manualOverrideState = nil
        previewStageOverride = nil
        chromaPreviewHueShift = nil
        tracker.allowPreviewAnchor = false
        tracker.triggerImmediateRefresh()
        reconcileAll(forceOrder: true)
    }

    @objc private func selectPreviewState(_ sender: NSMenuItem) {
        guard let raw = sender.representedObject as? String, let st = BuddyState(rawValue: raw) else { return }
        manuallyHidden = false
        demoMode = false
        demoTimer?.invalidate()
        demoTimer = nil
        manualOverrideState = st
        tracker.allowPreviewAnchor = isPreviewActive
        tracker.triggerImmediateRefresh()
        reconcileAll(forceOrder: true)
    }

    @objc private func toggleHidden() {
        manuallyHidden.toggle()
        reconcileAll(forceOrder: true)
    }

    @objc private func quitApp() {
        NSApp.terminate(nil)
    }
}

@main
@MainActor
struct HexmossApp {
    private static var delegate: AppDelegate?

    static func main() {
        let app = NSApplication.shared
        app.setActivationPolicy(.accessory)
        let d = AppDelegate()
        delegate = d
        app.delegate = d
        app.run()
    }
}
