import AppKit
import CoreGraphics

@MainActor
final class PixelCanvasView: NSView {
    static let sidePadding: CGFloat = 18
    static let topPadding: CGFloat = 28
    static let bottomPillReserve: CGFloat = 30

    var theme: CompiledTheme? {
        didSet {
            updateTrackingAreas()
            needsDisplay = true
        }
    }
    var activeStage: Int = 1 {
        didSet { needsDisplay = true }
    }
    var effectiveState: BuddyState = .idle {
        didSet { needsDisplay = true }
    }
    var frameIndex: Int = 0 {
        didSet { needsDisplay = true }
    }
    var caption: String = "· idle" {
        didSet { needsDisplay = true }
    }
    /// Non-empty when a live session is awaiting user approval; rendered as a
    /// persistent golden source badge beneath the creature without requiring hover.
    var urgentStatusPill: String? {
        didSet {
            if oldValue != urgentStatusPill {
                needsDisplay = true
            }
        }
    }
    var toastText: String? {
        didSet { needsDisplay = true }
    }
    var toastAccent: NSColor? {
        didSet { needsDisplay = true }
    }
    var flashSilhouette: Bool = false {
        didSet { needsDisplay = true }
    }
    var pixelScale: CGFloat = SpriteScale.medium.cgFloat {
        didSet {
            updateTrackingAreas()
            needsDisplay = true
        }
    }
    var showPillOnHover: Bool = true {
        didSet {
            if !showPillOnHover {
                externalHovered = false
            }
            if oldValue != showPillOnHover {
                needsDisplay = true
            }
        }
    }
    var nameplateNumber: String = "" {
        didSet {
            if oldValue != nameplateNumber {
                needsDisplay = true
            }
        }
    }
    var nameplateTitle: String = "" {
        didSet {
            if oldValue != nameplateTitle {
                needsDisplay = true
            }
        }
    }
    var flipHorizontal: Bool = false {
        didSet { if oldValue != flipHorizontal { needsDisplay = true } }
    }
    var tiltDegrees: CGFloat = 0 {
        didSet { if abs(oldValue - tiltDegrees) > 0.15 { needsDisplay = true } }
    }
    var bobOffsetY: CGFloat = 0 {
        didSet { if abs(oldValue - bobOffsetY) > 0.15 { needsDisplay = true } }
    }
    var scaleMultiplier: CGFloat = 1.0 {
        didSet { if abs(oldValue - scaleMultiplier) > 0.005 { needsDisplay = true } }
    }
    var squashX: CGFloat = 1.0 {
        didSet { if abs(oldValue - squashX) > 0.004 { needsDisplay = true } }
    }
    var squashY: CGFloat = 1.0 {
        didSet { if abs(oldValue - squashY) > 0.004 { needsDisplay = true } }
    }
    var breathPhase: Double = 0 {
        didSet {
            if abs(oldValue - breathPhase) > 0.03 { needsDisplay = true }
        }
    }
    var breatheEnabled: Bool = true
    var habitatFX: HabitatFX = .none {
        didSet { if oldValue != habitatFX { needsDisplay = true } }
    }
    var chromaHueShift: Int = 0 {
        didSet {
            if oldValue != chromaHueShift {
                cachedChromaKey = ""
                cachedChromaPalette = [:]
                needsDisplay = true
            }
        }
    }
    var chromaPrismPhase: Double = 0 {
        didSet {
            if chromaHueShift != 0 { needsDisplay = true }
        }
    }
    /// 0 = inactive; (0...1) drives the 4-phase Cyber-Orb communication transfer FX.
    var tradeOrbProgress: CGFloat = 0 {
        didSet {
            if abs(oldValue - tradeOrbProgress) > 0.002 || (oldValue > 0 && tradeOrbProgress == 0) {
                needsDisplay = true
            }
        }
    }
    var tradeOrbChromaAccent: Bool = false
    var showCommandQuestionMark: Bool = false {
        didSet {
            if oldValue != showCommandQuestionMark { needsDisplay = true }
        }
    }
    var questionMarkPhase: Double = 0 {
        didSet {
            if showCommandQuestionMark { needsDisplay = true }
        }
    }
    // M6 Personality VFX: Driven Hyper-Drive aura + click/poke emotional reactions
    var hyperAuraActive: Bool = false {
        didSet {
            if oldValue != hyperAuraActive { needsDisplay = true }
        }
    }
    var hyperAuraPhase: Double = 0 {
        didSet {
            if hyperAuraActive { needsDisplay = true }
        }
    }
    var pokeReaction: PokeReactionKind? {
        didSet {
            if oldValue != pokeReaction { needsDisplay = true }
        }
    }
    var pokeReactionPhase: Double = 0 {
        didSet {
            if pokeReaction != nil { needsDisplay = true }
        }
    }
    var pokeOffsetY: CGFloat = 0 {
        didSet { if abs(oldValue - pokeOffsetY) > 0.1 { needsDisplay = true } }
    }
    var pokeTiltDegrees: CGFloat = 0 {
        didSet { if abs(oldValue - pokeTiltDegrees) > 0.1 { needsDisplay = true } }
    }
    var pokeSquashX: CGFloat = 1.0 {
        didSet { if abs(oldValue - pokeSquashX) > 0.004 { needsDisplay = true } }
    }
    var pokeSquashY: CGFloat = 1.0 {
        didSet { if abs(oldValue - pokeSquashY) > 0.004 { needsDisplay = true } }
    }
    var pokeStateOverride: BuddyState? {
        didSet { if oldValue != pokeStateOverride { needsDisplay = true } }
    }
    var pokeFrameOverride: Int? {
        didSet { if oldValue != pokeFrameOverride { needsDisplay = true } }
    }
    var pokeFlipOverride: Bool? {
        didSet { if oldValue != pokeFlipOverride { needsDisplay = true } }
    }

    private var cachedChromaKey: String = ""
    private var cachedChromaPalette: [UInt8: CGColor] = [:]

    var onDragStarted: (() -> Void)?
    var onDragMoved: ((NSPoint) -> Void)?
    var onDragEnded: ((NSPoint) -> Void)?
    var onMouseInteractionEnded: (() -> Void)?
    var dragBoundsProvider: (() -> NSRect?)?
    var onDoubleClick: (() -> Void)?
    var onPrimaryClick: (() -> Void)?
    var onUrgentClick: (() -> Void)?
    var contextMenuProvider: (() -> NSMenu)?
    var onContextMenuWillOpen: (() -> Void)?
    var onContextMenuDidClose: (() -> Void)?

    private var isHovered: Bool = false {
        didSet {
            if oldValue != isHovered {
                needsDisplay = true
            }
        }
    }
    private var externalHovered: Bool = false {
        didSet {
            if oldValue != externalHovered {
                needsDisplay = true
            }
        }
    }

    func setExternalHovered(_ hovered: Bool) {
        externalHovered = hovered
    }

    /// Normalizes pixel size so 22x16, 24x24, and 32x32 sprites render at crisp,
    /// balanced visual heights inside the terminal without oversized 32x32 sprites.
    static func effectivePixelScale(for theme: CompiledTheme?, baseScale: CGFloat) -> CGFloat {
        let pxH = CGFloat(theme?.pixelHeight ?? 16)
        if pxH <= 18 {
            return baseScale
        }
        let targetH: CGFloat = (pxH <= 26) ? (16.0 * baseScale * 1.15) : (16.0 * baseScale * 1.25)
        let raw = max(1.5, targetH / pxH)
        return max(1.5, (raw * 2.0).rounded() / 2.0)
    }

    private var renderPixelScale: CGFloat {
        Self.effectivePixelScale(for: theme, baseScale: pixelScale)
    }

    /// Returns true if the given macOS screen point lies over the creature sprite body
    /// (excluding the invisible bottom pill reserve), enabling hover-pill detection even
    /// when `click_through = true` (`panel.ignoresMouseEvents = true`).
    func containsScreenPointInSprite(_ screenPoint: NSPoint) -> Bool {
        guard let win = window, win.isVisible else { return false }
        let frame = win.frame
        let pxW = CGFloat(theme?.pixelWidth ?? 22)
        let pxH = CGFloat(theme?.pixelHeight ?? 16)
        let effScale = renderPixelScale
        let spriteW = pxW * effScale
        let spriteH = pxH * effScale
        let pad: CGFloat = 6
        let originX = frame.minX + floor((frame.width - spriteW) / 2.0) - pad
        let topY = frame.maxY - Self.topPadding + pad
        let bottomY = topY - spriteH - pad * 2
        let hitRect = NSRect(x: originX, y: bottomY, width: spriteW + pad * 2, height: spriteH + pad * 2)
        return hitRect.contains(screenPoint)
    }
    private var trackingArea: NSTrackingArea?
    private var dragStartMouse: NSPoint?
    private var dragStartOrigin: NSPoint?
    private var didDrag: Bool = false

    override var isFlipped: Bool { true }
    override var isOpaque: Bool { false }

    static func preferredSize(for theme: CompiledTheme?, scale: CGFloat) -> NSSize {
        let pxW = CGFloat(theme?.pixelWidth ?? 22)
        let pxH = CGFloat(theme?.pixelHeight ?? 16)
        let effScale = effectivePixelScale(for: theme, baseScale: scale)
        let width = max(196, pxW * effScale + sidePadding * 2)
        let height = pxH * effScale + topPadding + bottomPillReserve
        return NSSize(width: width, height: height)
    }

    override func updateTrackingAreas() {
        super.updateTrackingAreas()
        if let existing = trackingArea {
            removeTrackingArea(existing)
        }
        let pxW = CGFloat(theme?.pixelWidth ?? 22)
        let pxH = CGFloat(theme?.pixelHeight ?? 16)
        let effScale = renderPixelScale
        let spriteW = pxW * effScale
        let spriteH = pxH * effScale
        let pad: CGFloat = 6
        let originX = floor((bounds.width - spriteW) / 2.0) - pad
        let spriteRect = NSRect(
            x: max(0, originX),
            y: max(0, Self.topPadding - pad),
            width: min(bounds.width, spriteW + pad * 2),
            height: min(bounds.height, spriteH + pad * 2)
        )
        let area = NSTrackingArea(
            rect: spriteRect,
            options: [.mouseEnteredAndExited, .activeAlways],
            owner: self,
            userInfo: nil
        )
        addTrackingArea(area)
        trackingArea = area
    }

    override func mouseEntered(with event: NSEvent) {
        isHovered = true
    }

    override func mouseExited(with event: NSEvent) {
        isHovered = false
    }

    override func acceptsFirstMouse(for event: NSEvent?) -> Bool {
        return true
    }

    override func mouseDown(with event: NSEvent) {
        guard let win = window else { return }
        dragStartMouse = NSEvent.mouseLocation
        dragStartOrigin = win.frame.origin
        didDrag = false
        onDragStarted?()
    }

    override func mouseDragged(with event: NSEvent) {
        guard let startMouse = dragStartMouse,
              let startOrigin = dragStartOrigin,
              let win = window else { return }
        let current = NSEvent.mouseLocation
        let dx = current.x - startMouse.x
        let dy = current.y - startMouse.y
        if hypot(dx, dy) > 2.5 {
            didDrag = true
        }
        let proposed = NSPoint(x: startOrigin.x + dx, y: startOrigin.y + dy)
        let clamped = clampOrigin(proposed, size: win.frame.size)
        win.setFrameOrigin(clamped)
        onDragMoved?(clamped)
    }

    override func mouseUp(with event: NSEvent) {
        if didDrag, let win = window {
            onDragEnded?(win.frame.origin)
        } else {
            onMouseInteractionEnded?()
            if event.clickCount >= 2 {
                onDoubleClick?()
            } else {
                onPrimaryClick?()
                if effectiveState.isUrgent {
                    onUrgentClick?()
                }
            }
        }
        dragStartMouse = nil
        dragStartOrigin = nil
        didDrag = false
    }

    override func rightMouseDown(with event: NSEvent) {
        guard let menu = contextMenuProvider?() else {
            super.rightMouseDown(with: event)
            return
        }
        onContextMenuWillOpen?()
        displayIfNeeded()
        NSMenu.popUpContextMenu(menu, with: event, for: self)
        onContextMenuDidClose?()
    }

    private func clampOrigin(_ origin: NSPoint, size: NSSize) -> NSPoint {
        if let anchorRect = dragBoundsProvider?() {
            let minX = anchorRect.minX + 12
            let maxX = max(minX, anchorRect.maxX - size.width - 8)
            let minY = anchorRect.minY + 18
            let maxY = max(minY, anchorRect.maxY - size.height - 34)
            return NSPoint(
                x: min(max(origin.x, minX), maxX),
                y: min(max(origin.y, minY), maxY)
            )
        }
        let screens = NSScreen.screens
        guard !screens.isEmpty else { return origin }
        let center = NSPoint(x: origin.x + size.width / 2, y: origin.y + size.height / 2)
        let screen = screens.first(where: { $0.frame.contains(center) }) ?? NSScreen.main ?? screens[0]
        let vf = screen.visibleFrame
        let minX = vf.minX - size.width * 0.25
        let maxX = vf.maxX - size.width * 0.75
        let minY = vf.minY
        let maxY = vf.maxY - size.height
        return NSPoint(
            x: min(max(origin.x, minX), maxX),
            y: min(max(origin.y, minY), maxY)
        )
    }

    override func draw(_ dirtyRect: NSRect) {
        guard let ctx = NSGraphicsContext.current?.cgContext else { return }
        ctx.clear(bounds)

        guard let theme = theme else { return }
        let stageObj = theme.stageObj(for: activeStage)
        let activeDrawState = (tradeOrbProgress <= 0 && !showCommandQuestionMark) ? (pokeStateOverride ?? effectiveState) : effectiveState
        let anim = stageObj.animation(for: activeDrawState)
        guard !anim.frames.isEmpty else { return }
        let activeDrawIndex = (tradeOrbProgress <= 0 && !showCommandQuestionMark) ? (pokeFrameOverride ?? frameIndex) : frameIndex
        let frame = anim.frames[abs(activeDrawIndex) % anim.frames.count]
        let palette = resolvedPalette(for: theme, stageObj: stageObj)

        let effScale = renderPixelScale
        let spriteW = CGFloat(theme.pixelWidth) * effScale
        let spriteH = CGFloat(theme.pixelHeight) * effScale
        let originX = floor((bounds.width - spriteW) / 2.0)
        let originY = Self.topPadding - bobOffsetY - pokeOffsetY

        // M6 Driven Hyper-Drive pixel flame aura drawn cleanly behind the creature
        if tradeOrbProgress <= 0 && hyperAuraActive && !showCommandQuestionMark {
            drawHyperDriveAuraFX(in: ctx, originX: originX, originY: originY, spriteW: spriteW, spriteH: spriteH, phase: hyperAuraPhase)
        }
        // M6 Feisty Bristled-Fur radial spikes drawn behind/around the puffed-up creature
        if tradeOrbProgress <= 0 && pokeReaction == .tantrum && !showCommandQuestionMark {
            drawBristledFurSpikesFX(in: ctx, originX: originX, originY: originY, spriteW: spriteW, spriteH: spriteH, phase: pokeReactionPhase)
        }

        // Ambient root tendrils drawn cleanly behind rooted plants
        if tradeOrbProgress <= 0, case let .rootsAndBloom(vitality, blooming, phase) = habitatFX {
            drawRootedHabitatFX(in: ctx, originX: originX, originY: originY, spriteW: spriteW, spriteH: spriteH, vitality: vitality, blooming: blooming, phase: phase)
        }

        // Compute dynamic scale & silhouette tint during Cyber-Orb trade animation
        var orbSpriteScale: CGFloat = 1.0
        var orbHideSprite: Bool = false
        var orbFlashSprite: Bool = false
        if tradeOrbProgress > 0 {
            let p = tradeOrbProgress
            if p < 0.34 {
                let k = p / 0.34
                orbSpriteScale = max(0.08, 1.0 - k * 0.88)
                orbFlashSprite = k > 0.22
            } else if p < 0.72 {
                orbHideSprite = true
            } else {
                let k = min(1.0, (p - 0.72) / 0.28)
                // Smooth overshoot bounce revealing the newly received partner
                let easeOut = 1.0 - pow(1.0 - k, 3.0)
                orbSpriteScale = 0.14 + 0.86 * easeOut
                orbFlashSprite = k < 0.30
            }
        }

        if !orbHideSprite {
            ctx.saveGState()
            ctx.setShouldAntialias(false)

            // Organic foot-anchored Q-bouncy squash & stretch breathing secondary motion
            var breathX: CGFloat = 1.0
            var breathY: CGFloat = 1.0
            if breatheEnabled && tradeOrbProgress <= 0 && !showCommandQuestionMark {
                let amp: Double
                let freq: Double
                switch effectiveState {
                case .working, .subagentsRunning:
                    amp = 0.048
                    freq = 2.2
                case .sleeping:
                    amp = 0.036
                    freq = 0.65
                case .waitingApproval:
                    amp = 0.038
                    freq = 1.9
                case .thinking:
                    amp = 0.026
                    freq = 1.35
                default:
                    amp = 0.026
                    freq = 1.0
                }
                let s = CGFloat(sin(breathPhase * freq) * amp)
                breathX = 1.0 + s
                breathY = 1.0 - s
            }

            // Pivot around bottom-center (feet) so breathing & landing squash keep feet planted on text!
            let pivotX = originX + spriteW * 0.5
            let pivotY = (tradeOrbProgress > 0) ? (originY + spriteH * 0.5) : (originY + spriteH)
            let finalScaleX = scaleMultiplier * orbSpriteScale * squashX * breathX * pokeSquashX
            let finalScaleY = scaleMultiplier * orbSpriteScale * squashY * breathY * pokeSquashY
            let totalTilt = tiltDegrees + pokeTiltDegrees
            let effectiveFlip = pokeFlipOverride ?? flipHorizontal
            let needsTransform = effectiveFlip || abs(totalTilt) > 0.1 || abs(finalScaleX - 1.0) > 0.004 || abs(finalScaleY - 1.0) > 0.004
            if needsTransform {
                ctx.translateBy(x: pivotX, y: pivotY)
                if abs(totalTilt) > 0.1 {
                    ctx.rotate(by: totalTilt * .pi / 180.0)
                }
                let sx: CGFloat = (effectiveFlip ? -1.0 : 1.0) * finalScaleX
                let sy: CGFloat = finalScaleY
                ctx.scaleBy(x: sx, y: sy)
                ctx.translateBy(x: -pivotX, y: -pivotY)
            }

            let isFlashing = flashSilhouette || orbFlashSprite
            if isFlashing {
                let glowColor = orbFlashSprite
                    ? (tradeOrbChromaAccent
                        ? NSColor(srgbRed: 0.91, green: 0.47, blue: 0.98, alpha: 0.95).cgColor
                        : NSColor(srgbRed: 0.30, green: 0.92, blue: 0.88, alpha: 0.95).cgColor)
                    : NSColor(srgbRed: 1.0, green: 0.94, blue: 0.65, alpha: 0.95).cgColor
                ctx.setShadow(offset: .zero, blur: 10.0, color: glowColor)
            } else if pokeReaction == .tantrum && !showCommandQuestionMark {
                // Subtle warm coral edge rim (toned down cleanly — no harsh oversized red halo)
                ctx.setShadow(
                    offset: CGSize(width: 0, height: 1),
                    blur: 4.5,
                    color: NSColor(srgbRed: 0.98, green: 0.36, blue: 0.38, alpha: 0.45).cgColor
                )
            } else {
                ctx.setShadow(
                    offset: CGSize(width: 0, height: 2),
                    blur: 5.5,
                    color: NSColor.black.withAlphaComponent(0.45).cgColor
                )
            }
            ctx.beginTransparencyLayer(auxiliaryInfo: nil)

            let flashColor = orbFlashSprite
                ? NSColor(srgbRed: 0.82, green: 0.99, blue: 1.0, alpha: 1.0).cgColor
                : NSColor(srgbRed: 1.0, green: 0.97, blue: 0.85, alpha: 1.0).cgColor

            for (rIdx, row) in frame.rows.enumerated() {
                let y = originY + CGFloat(rIdx) * effScale
                var cIdx = 0
                while cIdx < row.count {
                    let key = row[cIdx]
                    guard let color = palette[key] else {
                        cIdx += 1
                        continue
                    }
                    var runEnd = cIdx + 1
                    while runEnd < row.count && row[runEnd] == key {
                        runEnd += 1
                    }
                    let x = originX + CGFloat(cIdx) * effScale
                    let runW = CGFloat(runEnd - cIdx) * effScale
                    ctx.setFillColor(isFlashing ? flashColor : color)
                    ctx.fill(CGRect(x: x, y: y, width: runW, height: effScale))
                    cIdx = runEnd
                }
            }

            ctx.endTransparencyLayer()
            ctx.restoreGState()
        }

        // Cyber-Orb communication transfer VFX (overrides habitat FX while active)
        if tradeOrbProgress > 0 {
            drawTradeOrbFX(
                in: ctx,
                originX: originX,
                originY: originY,
                spriteW: spriteW,
                spriteH: spriteH,
                progress: tradeOrbProgress,
                chromaAccent: tradeOrbChromaAccent
            )
        } else {
            // Foreground pixel-art ambient habitat FX (bubbles / glitch scan / ledge grip sparks)
            switch habitatFX {
            case .bubbles(let phase):
                drawWaterBubblesFX(in: ctx, originX: originX, originY: originY, spriteW: spriteW, spriteH: spriteH, phase: phase)
            case .glitchScan(let intensity, let phase):
                drawGlitchScanFX(in: ctx, originX: originX, originY: originY, spriteW: spriteW, spriteH: spriteH, intensity: intensity, phase: phase)
            case .ledgeGrip(let phase):
                drawLedgeGripFX(in: ctx, originX: originX, originY: originY, spriteW: spriteW, spriteH: spriteH, phase: phase)
            case .rootsAndBloom, .none:
                break
            }
            if chromaHueShift != 0 {
                drawChromaPrismFX(in: ctx, originX: originX, originY: originY, spriteW: spriteW, spriteH: spriteH, phase: chromaPrismPhase)
            }
        }

        // Cute pixel-art "?" command-waiting speech bubble when right-click menu is open
        if showCommandQuestionMark {
            drawCommandQuestionBubble(in: ctx, originX: originX, originY: originY, spriteW: spriteW, phase: questionMarkPhase)
        } else if let reaction = pokeReaction, tradeOrbProgress <= 0 {
            drawPokeReactionFX(in: ctx, originX: originX, originY: originY, spriteW: spriteW, spriteH: spriteH, kind: reaction, phase: pokeReactionPhase)
        }

        let hasToast = !(toastText ?? "").isEmpty
        let hasUrgentPill = !hasToast && effectiveState == .waitingApproval && !(urgentStatusPill ?? "").isEmpty
        let isEffectivelyHovered = isHovered || externalHovered
        let showPill = hasToast || hasUrgentPill || (showPillOnHover && isEffectivelyHovered)
        if showPill {
            drawStatusPill(in: ctx, belowY: Self.topPadding + spriteH + 4, hasToast: hasToast, hasUrgentPill: hasUrgentPill)
        }
    }

    private func drawWaterBubblesFX(in ctx: CGContext, originX: CGFloat, originY: CGFloat, spriteW: CGFloat, spriteH: CGFloat, phase: Double) {
        ctx.saveGState()
        ctx.setShouldAntialias(false)
        let trailX = flipHorizontal ? (originX + spriteW + 2) : (originX - 8)
        for i in 0..<3 {
            let cycle = (phase * 0.75 + Double(i) * 0.33).truncatingRemainder(dividingBy: 1.0)
            let bx = floor(trailX + CGFloat(sin(phase * 3.0 + Double(i) * 2.1)) * 4.0)
            let by = floor(originY + spriteH * 0.65 - CGFloat(cycle) * spriteH * 0.72)
            let sz: CGFloat = (i == 0) ? 4 : 3
            let alpha = CGFloat(1.0 - cycle) * 0.85
            ctx.setFillColor(NSColor(srgbRed: 0.42, green: 0.86, blue: 1.0, alpha: alpha).cgColor)
            ctx.fill(CGRect(x: bx, y: by, width: sz, height: sz))
            ctx.setFillColor(NSColor(white: 1.0, alpha: alpha * 0.9).cgColor)
            ctx.fill(CGRect(x: bx, y: by, width: 1.5, height: 1.5))
        }
        ctx.restoreGState()
    }

    private func drawGlitchScanFX(in ctx: CGContext, originX: CGFloat, originY: CGFloat, spriteW: CGFloat, spriteH: CGFloat, intensity: CGFloat, phase: Double) {
        ctx.saveGState()
        ctx.setShouldAntialias(false)
        let lines = 4
        for i in 0..<lines {
            let t = (phase * 6.0 + Double(i) * 1.7).truncatingRemainder(dividingBy: 1.0)
            let ly = floor(originY + CGFloat(t) * spriteH)
            let lx = floor(originX - 6 + CGFloat(sin(phase * 19.0 + Double(i))) * 8)
            let lw = floor(spriteW * (0.35 + CGFloat(i % 2) * 0.4))
            let col = (i % 2 == 0)
                ? NSColor(srgbRed: 0.30, green: 0.90, blue: 0.82, alpha: min(0.85, intensity)).cgColor
                : NSColor(srgbRed: 0.72, green: 0.55, blue: 1.0, alpha: min(0.80, intensity)).cgColor
            ctx.setFillColor(col)
            ctx.fill(CGRect(x: lx, y: ly, width: lw, height: 2.0))
        }
        ctx.restoreGState()
    }

    private func drawRootedHabitatFX(in ctx: CGContext, originX: CGFloat, originY: CGFloat, spriteW: CGFloat, spriteH: CGFloat, vitality: Int, blooming: Bool, phase: Double) {
        ctx.saveGState()
        ctx.setShouldAntialias(false)
        let baseY = floor(originY + spriteH - 3)
        let cx = floor(originX + spriteW * 0.5)
        let vineDark = NSColor(srgbRed: 0.14, green: 0.46, blue: 0.28, alpha: 0.92).cgColor
        let leafMint = NSColor(srgbRed: 0.42, green: 0.91, blue: 0.61, alpha: 0.95).cgColor
        let petalPink = NSColor(srgbRed: 1.0, green: 0.58, blue: 0.68, alpha: 0.95).cgColor
        let pollenGold = NSColor(srgbRed: 1.0, green: 0.88, blue: 0.40, alpha: 0.90).cgColor

        // Organic spreading root tendrils scaling with vitality (1..5)
        let spread = CGFloat(10 + vitality * 6)
        ctx.setFillColor(vineDark)
        ctx.fill(CGRect(x: cx - spread, y: baseY + 1, width: spread * 2, height: 3))
        ctx.fill(CGRect(x: cx - spread - 4, y: baseY + 3, width: 8, height: 2))
        ctx.fill(CGRect(x: cx + spread - 4, y: baseY + 3, width: 8, height: 2))

        // Sprouting edge leaves
        ctx.setFillColor(leafMint)
        for i in 0..<min(4, vitality) {
            let side: CGFloat = (i % 2 == 0) ? -1 : 1
            let dist = CGFloat(12 + (i / 2) * 14)
            let sway = CGFloat(sin(phase * 2.2 + Double(i))) * 1.5
            ctx.fill(CGRect(x: floor(cx + side * dist), y: floor(baseY - 3 + sway), width: 5, height: 3))
        }

        // Blooming petals & floating golden spores when AI is active or vitality >= 3
        if blooming || vitality >= 3 {
            ctx.setFillColor(petalPink)
            ctx.fill(CGRect(x: floor(cx - spread + 2), y: baseY - 5, width: 4, height: 4))
            ctx.fill(CGRect(x: floor(cx + spread - 6), y: baseY - 5, width: 4, height: 4))
            if blooming {
                for i in 0..<3 {
                    let cyc = (phase * 0.55 + Double(i) * 0.33).truncatingRemainder(dividingBy: 1.0)
                    let px = floor(originX + spriteW * CGFloat(0.2 + Double(i) * 0.3) + CGFloat(sin(phase * 2.8 + Double(i))) * 6)
                    let py = floor(originY + spriteH * 0.4 - CGFloat(cyc) * 26)
                    ctx.setFillColor(pollenGold)
                    ctx.fill(CGRect(x: px, y: py, width: 3, height: 3))
                }
            }
        }
        ctx.restoreGState()
    }

    private func resolvedPalette(for theme: CompiledTheme, stageObj: CompiledStage) -> [UInt8: CGColor] {
        let deg = ((chromaHueShift % 360) + 360) % 360
        if deg == 0 {
            return stageObj.palette
        }
        let key = "\(theme.name):\(stageObj.stage):\(deg)"
        if key == cachedChromaKey && !cachedChromaPalette.isEmpty {
            return cachedChromaPalette
        }
        var shifted: [UInt8: CGColor] = [:]
        shifted.reserveCapacity(stageObj.palette.count)
        for (k, col) in stageObj.palette {
            shifted[k] = col.chromaShifted(degrees: deg)
        }
        cachedChromaKey = key
        cachedChromaPalette = shifted
        return shifted
    }

    private func drawChromaPrismFX(in ctx: CGContext, originX: CGFloat, originY: CGFloat, spriteW: CGFloat, spriteH: CGFloat, phase: Double) {
        ctx.saveGState()
        ctx.setShouldAntialias(false)
        let prismColors: [NSColor] = [
            NSColor(srgbRed: 0.30, green: 0.94, blue: 0.88, alpha: 0.92),
            NSColor(srgbRed: 0.92, green: 0.48, blue: 0.98, alpha: 0.92),
            NSColor(srgbRed: 1.00, green: 0.86, blue: 0.40, alpha: 0.92),
        ]
        for i in 0..<3 {
            let cyc = (phase * 0.42 + Double(i) * 0.33).truncatingRemainder(dividingBy: 1.0)
            let twinkle = CGFloat(sin(cyc * .pi))
            if twinkle < 0.15 { continue }
            let angle = phase * 1.1 + Double(i) * 2.1
            let sx = floor(originX + spriteW * (0.18 + CGFloat(i) * 0.32) + CGFloat(cos(angle)) * 7.0)
            let sy = floor(originY + spriteH * 0.65 - CGFloat(cyc) * spriteH * 0.72)
            let col = prismColors[i % prismColors.count].withAlphaComponent(twinkle * 0.90).cgColor
            ctx.setFillColor(col)
            // Crisp 4-point pixel diamond star (+)
            ctx.fill(CGRect(x: sx, y: sy - 2, width: 2, height: 6))
            ctx.fill(CGRect(x: sx - 2, y: sy, width: 6, height: 2))
            ctx.setFillColor(NSColor(white: 1.0, alpha: twinkle).cgColor)
            ctx.fill(CGRect(x: sx, y: sy, width: 2, height: 2))
        }
        ctx.restoreGState()
    }

    /// Stepped pixel-art Cyber-Orb transfer animation (100% original cyberpunk link FX):
    ///   0.00..0.34 -> Condense outgoing creature into glowing neon pixel data-orb
    ///   0.34..0.52 -> Rocket orb upward along vertical quantum link beam
    ///   0.52..0.72 -> Incoming partner orb descends down the quantum beam
    ///   0.72..1.00 -> Radial pixel starburst shockwave revealing received partner!
    private func drawTradeOrbFX(
        in ctx: CGContext,
        originX: CGFloat,
        originY: CGFloat,
        spriteW: CGFloat,
        spriteH: CGFloat,
        progress p: CGFloat,
        chromaAccent: Bool
    ) {
        ctx.saveGState()
        ctx.setShouldAntialias(false)

        let cx = floor(originX + spriteW * 0.5)
        let cy = floor(originY + spriteH * 0.5)
        let cyan = NSColor(srgbRed: 0.30, green: 0.94, blue: 0.88, alpha: 1.0)
        let magenta = NSColor(srgbRed: 0.92, green: 0.45, blue: 0.98, alpha: 1.0)
        let gold = NSColor(srgbRed: 1.00, green: 0.86, blue: 0.40, alpha: 1.0)
        let primary = (p >= 0.52 && chromaAccent) ? magenta : cyan
        let secondary = (p >= 0.52 && chromaAccent) ? gold : magenta

        func drawPixelOrb(centerX: CGFloat, centerY: CGFloat, radius: CGFloat, alpha: CGFloat) {
            let r = max(4, floor(radius))
            let px: CGFloat = 3
            ctx.setShadow(offset: .zero, blur: 10, color: primary.withAlphaComponent(alpha * 0.9).cgColor)
            // Stepped octagon pixel orb shell
            ctx.setFillColor(primary.withAlphaComponent(alpha).cgColor)
            ctx.fill(CGRect(x: centerX - r, y: centerY - r * 0.55, width: r * 2, height: r * 1.1))
            ctx.fill(CGRect(x: centerX - r * 0.55, y: centerY - r, width: r * 1.1, height: r * 2))
            // Inner energy core
            let inner = max(3, floor(r * 0.62))
            ctx.setFillColor(secondary.withAlphaComponent(alpha * 0.95).cgColor)
            ctx.fill(CGRect(x: centerX - inner, y: centerY - inner * 0.6, width: inner * 2, height: inner * 1.2))
            ctx.fill(CGRect(x: centerX - inner * 0.6, y: centerY - inner, width: inner * 1.2, height: inner * 2))
            // Bright white quantum pixel heart
            ctx.setFillColor(NSColor(white: 1.0, alpha: alpha).cgColor)
            ctx.fill(CGRect(x: centerX - px, y: centerY - px, width: px * 2, height: px * 2))
            ctx.setShadow(offset: .zero, blur: 0, color: nil)
        }

        if p < 0.34 {
            let k = p / 0.34
            // Contracting cyber scan ring
            let ringR = max(8, (1.0 - k) * spriteW * 0.52 + 8)
            ctx.setFillColor(cyan.withAlphaComponent(0.85 * k).cgColor)
            ctx.fill(CGRect(x: cx - ringR, y: cy - 1.5, width: ringR * 2, height: 3))
            ctx.fill(CGRect(x: cx - 1.5, y: cy - ringR * 0.75, width: 3, height: ringR * 1.5))
            drawPixelOrb(centerX: cx, centerY: cy, radius: 5 + 11 * k, alpha: min(1.0, k * 1.4))
        } else if p < 0.52 {
            let k = (p - 0.34) / 0.18
            let easeIn = k * k
            let orbY = cy - easeIn * (cy + 14)
            // Vertical quantum beam trail
            let beamW: CGFloat = max(4, 14 * (1.0 - k * 0.6))
            ctx.setFillColor(cyan.withAlphaComponent(0.55 * (1.0 - k * 0.4)).cgColor)
            ctx.fill(CGRect(x: cx - beamW * 0.5, y: max(0, orbY), width: beamW, height: max(4, cy - orbY + 10)))
            ctx.setFillColor(NSColor(white: 1.0, alpha: 0.85 * (1.0 - k * 0.5)).cgColor)
            ctx.fill(CGRect(x: cx - 2, y: max(0, orbY), width: 4, height: max(4, cy - orbY + 6)))
            drawPixelOrb(centerX: cx, centerY: orbY, radius: 14 - 4 * k, alpha: 1.0 - k * 0.25)
        } else if p < 0.72 {
            let k = (p - 0.52) / 0.20
            let easeOut = 1.0 - pow(1.0 - k, 2.0)
            let orbY = -10 + easeOut * (cy + 10)
            let beamW: CGFloat = 6 + 8 * k
            ctx.setFillColor(primary.withAlphaComponent(0.55).cgColor)
            ctx.fill(CGRect(x: cx - beamW * 0.5, y: 0, width: beamW, height: max(4, orbY + 4)))
            ctx.setFillColor(NSColor(white: 1.0, alpha: 0.85).cgColor)
            ctx.fill(CGRect(x: cx - 2, y: 0, width: 4, height: max(4, orbY + 2)))
            drawPixelOrb(centerX: cx, centerY: orbY, radius: 10 + 7 * k, alpha: 1.0)
        } else {
            let k = min(1.0, (p - 0.72) / 0.28)
            let fade = 1.0 - k
            // Expanding pixel shockwave particles (8 radial sparks)
            let burstR = 10 + k * max(spriteW, spriteH) * 0.68
            for i in 0..<8 {
                let angle = Double(i) * (.pi / 4.0) + Double(k) * 0.45
                let sx = floor(cx + CGFloat(cos(angle)) * burstR)
                let sy = floor(cy + CGFloat(sin(angle)) * burstR * 0.82)
                let sz: CGFloat = (i % 2 == 0) ? 4 : 3
                let col = (i % 2 == 0) ? primary : secondary
                ctx.setFillColor(col.withAlphaComponent(fade).cgColor)
                ctx.fill(CGRect(x: sx - sz * 0.5, y: sy - sz * 0.5, width: sz, height: sz))
            }
            if k < 0.45 {
                let orbFade = 1.0 - (k / 0.45)
                drawPixelOrb(centerX: cx, centerY: cy, radius: 16 + 10 * k, alpha: orbFade)
            }
        }

        ctx.restoreGState()
    }

    private func drawCommandQuestionBubble(in ctx: CGContext, originX: CGFloat, originY: CGFloat, spriteW: CGFloat, phase: Double) {
        ctx.saveGState()
        ctx.setShouldAntialias(false)

        // Crisp 2pt pixel grid (9x10 logical pixels = 18x20pt) floating above the creature's head
        let px: CGFloat = 2.0
        let bob = CGFloat(sin(phase) * 1.5)
        let bx = floor(originX + spriteW * 0.5 - 4.5 * px)
        let by = max(1.0, floor(originY - 9.0 * px + bob))

        let grid: [String] = [
            ".BBBBBBB.",
            "BFFFFFFFB",
            "BFFQQQFFB",
            "BFQFFFQFB",
            "BFFFFQFFB",
            "BFFFQFFFB",
            "BFFFFFFFB",
            "BFFFQFFFB",
            ".BBB.BBB.",
            "...B.B...",
        ]

        let border = NSColor(srgbRed: 0.30, green: 0.88, blue: 0.77, alpha: 0.98).cgColor
        let fill = NSColor(srgbRed: 0.06, green: 0.09, blue: 0.15, alpha: 0.96).cgColor
        let qGold = NSColor(srgbRed: 1.00, green: 0.85, blue: 0.38, alpha: 1.0).cgColor

        ctx.setShadow(offset: CGSize(width: 0, height: 1), blur: 4.0, color: NSColor.black.withAlphaComponent(0.55).cgColor)
        ctx.beginTransparencyLayer(auxiliaryInfo: nil)

        for (rIdx, row) in grid.enumerated() {
            for (cIdx, ch) in row.enumerated() {
                let col: CGColor?
                switch ch {
                case "B": col = border
                case "F": col = fill
                case "Q": col = qGold
                default: col = nil
                }
                guard let c = col else { continue }
                ctx.setFillColor(c)
                ctx.fill(CGRect(x: bx + CGFloat(cIdx) * px, y: by + CGFloat(rIdx) * px, width: px, height: px))
            }
        }
        // Subtle pointer tip pixel
        ctx.setFillColor(border)
        ctx.fill(CGRect(x: bx + 4.0 * px, y: by + 10.0 * px, width: px, height: px))

        ctx.endTransparencyLayer()
        ctx.restoreGState()
    }

    /// Stepped pixel-art Hyper-Drive flame/energy aura for Driven personality during busy AI sessions.
    private func drawHyperDriveAuraFX(in ctx: CGContext, originX: CGFloat, originY: CGFloat, spriteW: CGFloat, spriteH: CGFloat, phase: Double) {
        ctx.saveGState()
        ctx.setShouldAntialias(false)

        let outerOrange = NSColor(srgbRed: 1.00, green: 0.42, blue: 0.18, alpha: 0.58).cgColor
        let innerGold = NSColor(srgbRed: 1.00, green: 0.84, blue: 0.28, alpha: 0.72).cgColor
        let plasmaCyan = NSColor(srgbRed: 0.30, green: 0.94, blue: 0.86, alpha: 0.82).cgColor

        let cx = originX + spriteW * 0.5
        let baseY = originY + spriteH

        // 7 stepped rising pixel flame tongues forming a crisp aura silhouette behind the creature
        let columns: [(offsetFrac: CGFloat, heightFrac: CGFloat, freq: Double, phaseShift: Double)] = [
            (-0.56, 0.38, 8.2, 0.0),
            (-0.42, 0.62, 7.1, 1.3),
            (-0.22, 0.82, 9.0, 2.4),
            ( 0.00, 0.94, 7.8, 0.7),
            ( 0.22, 0.82, 8.6, 1.9),
            ( 0.42, 0.62, 7.3, 3.1),
            ( 0.56, 0.38, 8.8, 4.2),
        ]
        for col in columns {
            let flicker = CGFloat(0.76 + 0.24 * sin(phase * col.freq + col.phaseShift))
            let flameH = floor(spriteH * col.heightFrac * flicker)
            let w: CGFloat = 6.0
            let fx = floor(cx + col.offsetFrac * spriteW - w * 0.5)
            let fy = floor(baseY - flameH)
            ctx.setFillColor(outerOrange)
            ctx.fill(CGRect(x: fx, y: fy, width: w, height: flameH))
            ctx.setFillColor(innerGold)
            ctx.fill(CGRect(x: fx + 2, y: fy + 4, width: max(2, w - 4), height: max(2, flameH - 6)))
        }

        // 4 rising hyper-energy sparks
        for i in 0..<4 {
            let cyc = (phase * 0.95 + Double(i) * 0.25).truncatingRemainder(dividingBy: 1.0)
            let sx = floor(originX + spriteW * CGFloat(0.12 + Double(i) * 0.25) + CGFloat(sin(phase * 4.0 + Double(i))) * 4.0)
            let sy = floor(baseY - 6 - CGFloat(cyc) * (spriteH + 14))
            ctx.setFillColor(i % 2 == 0 ? innerGold : plasmaCyan)
            ctx.fill(CGRect(x: sx, y: sy, width: 3, height: 3))
        }
        ctx.restoreGState()
    }

    /// Outward-radiating stepped-pixel bristled fur & static spikes during a Feisty tantrum,
    /// visually puffing up the creature's silhouette like a startled bristled cat!
    private func drawBristledFurSpikesFX(in ctx: CGContext, originX: CGFloat, originY: CGFloat, spriteW: CGFloat, spriteH: CGFloat, phase: Double) {
        ctx.saveGState()
        ctx.setShouldAntialias(false)

        let cx = originX + spriteW * 0.5
        let cy = originY + spriteH * 0.48
        let rx = spriteW * 0.46
        let ry = spriteH * 0.44
        let pulse = CGFloat(0.75 + 0.25 * abs(sin(phase * 14.0)))

        let spikeOuter = NSColor(srgbRed: 1.00, green: 0.42, blue: 0.44, alpha: 0.78).cgColor
        let spikeTip = NSColor(srgbRed: 1.00, green: 0.88, blue: 0.42, alpha: 0.85).cgColor

        // 6 petite, crisp pixel bristle ticks near ears & cheeks (expressive without visual clutter)
        let angles: [Double] = [-2.55, -2.05, -1.09, -0.59, -3.02, -0.12]
        for (idx, baseAngle) in angles.enumerated() {
            let angle = baseAngle + sin(phase * 10.0 + Double(idx)) * 0.06
            let cosA = CGFloat(cos(angle))
            let sinA = CGFloat(sin(angle))
            let spikeLen: CGFloat = (idx < 4 ? 7.0 : 5.5) * pulse
            for step in 0..<2 {
                let frac = CGFloat(step)
                let distX = rx + 1.5 + spikeLen * frac
                let distY = ry + 1.0 + spikeLen * frac
                let pxSize: CGFloat = (step == 0) ? 3.0 : 2.0
                let sx = floor(cx + cosA * distX - pxSize * 0.5)
                let sy = floor(cy + sinA * distY - pxSize * 0.5)
                ctx.setFillColor(step == 0 ? spikeOuter : spikeTip)
                ctx.fill(CGRect(x: sx, y: sy, width: pxSize, height: pxSize))
            }
        }
        ctx.restoreGState()
    }

    /// Stepped pixel-art emotional reaction icons popped above the creature when clicked/poked.
    private func drawPokeReactionFX(in ctx: CGContext, originX: CGFloat, originY: CGFloat, spriteW: CGFloat, spriteH: CGFloat, kind: PokeReactionKind, phase: Double) {
        ctx.saveGState()
        ctx.setShouldAntialias(false)

        let px: CGFloat = 2.0
        let grid: [String]
        let primary: CGColor
        let highlight: CGColor

        switch kind {
        case .tantrum:
            // Classic stepped-pixel anime anger vein (💢)
            grid = [
                "..A..A..",
                ".AA..AA.",
                "AA....AA",
                "........",
                "AA....AA",
                ".AA..AA.",
                "..A..A..",
            ]
            primary = NSColor(srgbRed: 0.98, green: 0.24, blue: 0.30, alpha: 1.0).cgColor
            highlight = NSColor(srgbRed: 1.00, green: 0.88, blue: 0.35, alpha: 1.0).cgColor
        case .heart:
            grid = [
                ".HH.HH.",
                "HPHHHPH",
                "HHHHHHH",
                ".HHHHH.",
                "..HHH..",
                "...H...",
            ]
            primary = NSColor(srgbRed: 0.98, green: 0.45, blue: 0.66, alpha: 1.0).cgColor
            highlight = NSColor(srgbRed: 1.00, green: 0.86, blue: 0.92, alpha: 1.0).cgColor
        case .spark:
            grid = [
                "...PP..",
                "..PP...",
                ".PPPP..",
                "...PP..",
                "..PP...",
                ".PP....",
                ".P.....",
            ]
            primary = NSColor(srgbRed: 1.00, green: 0.84, blue: 0.26, alpha: 1.0).cgColor
            highlight = NSColor(srgbRed: 0.98, green: 0.99, blue: 1.00, alpha: 1.0).cgColor
        case .note:
            grid = [
                "...NNN.",
                "...N..N",
                "...N...",
                "...N...",
                ".NNN...",
                "NPN....",
                ".NN....",
            ]
            primary = NSColor(srgbRed: 0.30, green: 0.94, blue: 0.84, alpha: 1.0).cgColor
            highlight = NSColor(srgbRed: 0.92, green: 1.00, blue: 0.98, alpha: 1.0).cgColor
        }

        let gridW = CGFloat(grid.first?.count ?? 7) * px
        let gridH = CGFloat(grid.count) * px
        let driftY: CGFloat = (kind == .tantrum)
            ? CGFloat(sin(phase * 22.0) * 2.0)
            : CGFloat(-min(10.0, phase * 4.5))
        let bx: CGFloat = (kind == .tantrum)
            ? floor(originX + spriteW * 0.72)
            : floor(originX + (spriteW - gridW) * 0.5)
        let by = max(1.0, floor(originY - gridH - 1.0 + driftY))

        ctx.setShadow(offset: CGSize(width: 0, height: 1), blur: 3.0, color: NSColor.black.withAlphaComponent(0.55).cgColor)
        ctx.beginTransparencyLayer(auxiliaryInfo: nil)

        for (rIdx, row) in grid.enumerated() {
            for (cIdx, ch) in row.enumerated() {
                guard ch != "." else { continue }
                let col: CGColor = (ch == "P") ? highlight : primary
                ctx.setFillColor(col)
                ctx.fill(CGRect(x: bx + CGFloat(cIdx) * px, y: by + CGFloat(rIdx) * px, width: px, height: px))
            }
        }

        // Extra crackling fury sparks on both sides during a Feisty tantrum!
        if kind == .tantrum {
            let pulse = abs(sin(phase * 18.0))
            let sparkCol = NSColor(srgbRed: 1.0, green: 0.85, blue: 0.30, alpha: CGFloat(0.65 + 0.35 * pulse)).cgColor
            ctx.setFillColor(sparkCol)
            let lx = floor(originX - 4 - CGFloat(pulse) * 3)
            let rx = floor(originX + spriteW + 2 + CGFloat(pulse) * 3)
            let midY = floor(originY + spriteH * 0.32)
            ctx.fill(CGRect(x: lx, y: midY, width: 4, height: 2))
            ctx.fill(CGRect(x: lx + 1, y: midY - 4, width: 2, height: 2))
            ctx.fill(CGRect(x: rx, y: midY - 2, width: 4, height: 2))
            ctx.fill(CGRect(x: rx + 1, y: midY + 3, width: 2, height: 2))
        }

        ctx.endTransparencyLayer()
        ctx.restoreGState()
    }

    private func drawLedgeGripFX(in ctx: CGContext, originX: CGFloat, originY: CGFloat, spriteW: CGFloat, spriteH: CGFloat, phase: Double) {
        ctx.saveGState()
        ctx.setShouldAntialias(false)
        let sparkAlpha = CGFloat(0.55 + 0.45 * abs(sin(phase * 12.0)))
        ctx.setFillColor(NSColor(srgbRed: 1.0, green: 0.86, blue: 0.40, alpha: sparkAlpha).cgColor)
        ctx.fill(CGRect(x: floor(originX - 2), y: floor(originY + 8), width: 3, height: 3))
        ctx.fill(CGRect(x: floor(originX - 6), y: floor(originY + 13), width: 2, height: 2))
        ctx.restoreGState()
    }

    private func drawStatusPill(in ctx: CGContext, belowY: CGFloat, hasToast: Bool, hasUrgentPill: Bool) {
        let attrStr = NSMutableAttributedString()
        let para = NSMutableParagraphStyle()
        para.lineBreakMode = .byTruncatingTail
        para.alignment = .center

        if hasToast, let tt = toastText {
            let accent = toastAccent ?? NSColor(hex: "#FFD166")!
            let toastAttrs: [NSAttributedString.Key: Any] = [
                .font: NSFont.monospacedSystemFont(ofSize: 10.0, weight: .medium),
                .foregroundColor: accent,
                .paragraphStyle: para,
            ]
            attrStr.append(NSAttributedString(string: tt, attributes: toastAttrs))
        } else if hasUrgentPill, let up = urgentStatusPill {
            let urgentAttrs: [NSAttributedString.Key: Any] = [
                .font: NSFont.systemFont(ofSize: 10.0, weight: .semibold),
                .foregroundColor: NSColor(hex: "#FFD166") ?? .systemYellow,
                .paragraphStyle: para,
            ]
            attrStr.append(NSAttributedString(string: up, attributes: urgentAttrs))
        } else {
            let numFont = NSFont.monospacedSystemFont(ofSize: 9.5, weight: .semibold)
            let nameFont = NSFont.systemFont(ofSize: 10.0, weight: .medium)
            let statusFont = NSFont.systemFont(ofSize: 9.5, weight: .medium)

            if !nameplateNumber.isEmpty {
                attrStr.append(NSAttributedString(string: nameplateNumber, attributes: [
                    .font: numFont,
                    .foregroundColor: NSColor(srgbRed: 0.64, green: 0.87, blue: 0.90, alpha: 0.88),
                    .paragraphStyle: para,
                ]))
            }
            if !nameplateNumber.isEmpty && !nameplateTitle.isEmpty {
                attrStr.append(NSAttributedString(string: " ", attributes: [.font: numFont, .paragraphStyle: para]))
            }
            if !nameplateTitle.isEmpty {
                attrStr.append(NSAttributedString(string: nameplateTitle, attributes: [
                    .font: nameFont,
                    .foregroundColor: NSColor(white: 0.96, alpha: 0.93),
                    .paragraphStyle: para,
                ]))
            }
            let statusStr = caption.trimmingCharacters(in: .whitespacesAndNewlines)
            if !statusStr.isEmpty {
                if attrStr.length > 0 {
                    attrStr.append(NSAttributedString(string: " · ", attributes: [
                        .font: statusFont,
                        .foregroundColor: NSColor(white: 0.75, alpha: 0.52),
                        .paragraphStyle: para,
                    ]))
                }
                let statusColor = (effectiveState == .idle || effectiveState == .sleeping)
                    ? NSColor(white: 0.85, alpha: 0.78)
                    : effectiveState.accentColor.withAlphaComponent(0.92)
                attrStr.append(NSAttributedString(string: statusStr, attributes: [
                    .font: statusFont,
                    .foregroundColor: statusColor,
                    .paragraphStyle: para,
                ]))
            }
        }
        guard attrStr.length > 0 else { return }

        let textSize = attrStr.size()
        let padH: CGFloat = 9
        let padV: CGFloat = 3.0
        let maxPillW = bounds.width - 4
        let pillW = min(maxPillW, ceil(textSize.width) + padH * 2)
        let pillH = min(Self.bottomPillReserve - 6, ceil(textSize.height) + padV * 2)
        let pillX = floor((bounds.width - pillW) / 2.0)
        let pillY = floor(belowY)
        let pillRect = CGRect(x: pillX, y: pillY, width: pillW, height: pillH)
        let radius = pillH / 2.0

        ctx.saveGState()
        ctx.setShouldAntialias(true)
        let path = CGPath(roundedRect: pillRect, cornerWidth: radius, cornerHeight: radius, transform: nil)
        ctx.addPath(path)
        if hasUrgentPill {
            ctx.setFillColor(NSColor(srgbRed: 0.11, green: 0.09, blue: 0.04, alpha: 0.78).cgColor)
            ctx.fillPath()
            ctx.addPath(path)
            ctx.setStrokeColor(NSColor(srgbRed: 1.0, green: 0.82, blue: 0.40, alpha: 0.55).cgColor)
            ctx.setLineWidth(1.0)
            ctx.strokePath()
        } else {
            // Borderless, high-transparency frosted tint (zero stroke).
            let bgAlpha: CGFloat = hasToast ? 0.56 : 0.40
            ctx.setFillColor(NSColor(srgbRed: 0.05, green: 0.07, blue: 0.11, alpha: bgAlpha).cgColor)
            ctx.fillPath()
        }
        ctx.restoreGState()

        let textH = ceil(textSize.height)
        let drawY = pillY + floor((pillH - textH) / 2.0) - 0.5
        let drawRect = CGRect(
            x: pillX + padH,
            y: drawY,
            width: max(8, pillW - padH * 2),
            height: textH + 1
        )
        attrStr.draw(in: drawRect)
    }
}
