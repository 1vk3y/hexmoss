import AppKit
import CoreGraphics

// MARK: - Retro-Cyber Pixel-Art Confirmation HUD (Hatch & Evolution Ceremonies)

enum CeremonyKind: Equatable {
    case hatch(eggID: String, eggTitle: String)
    case evolve(species: String, fromName: String, toName: String, toStage: Int)
    case demoEvolve(fromName: String, toName: String)

    var trackingKey: String {
        switch self {
        case .hatch(let eggID, _):
            return "hatch:\(eggID)"
        case .evolve(let sp, _, _, let toStage):
            return "evolve:\(sp):\(toStage)"
        case .demoEvolve:
            return "demo:evolve"
        }
    }

    var isHatch: Bool {
        if case .hatch = self { return true }
        return false
    }

    var accentColor: NSColor {
        isHatch ? (NSColor(hex: "#FFD166") ?? .systemYellow) : (NSColor(hex: "#4CE0C5") ?? .systemTeal)
    }

    func badgeLabel(locale: UILocale) -> String {
        switch (self, locale) {
        case (.hatch, .zh): return "✨ 破壳"
        case (.hatch, .en): return "✨ HATCH"
        case (.evolve, .zh), (.demoEvolve, .zh): return "✨ 进化"
        case (.evolve, .en), (.demoEvolve, .en): return "✨ EVOLVE"
        }
    }

    func cardHeader(locale: UILocale) -> String {
        switch (self, locale) {
        case (.hatch(_, let title), .zh):
            return "✦ \(title) · 蓄能完毕"
        case (.hatch(_, let title), .en):
            return "✦ \(title) · READY"
        case (.evolve(_, let fromN, let toN, _), .zh), (.demoEvolve(let fromN, let toN), .zh):
            return "✦ 进化就绪：\(fromN) → \(toN)"
        case (.evolve(_, let fromN, let toN, _), .en), (.demoEvolve(let fromN, let toN), .en):
            return "✦ EVOLVE: \(fromN) → \(toN)"
        }
    }

    func cardSubtitle(locale: UILocale) -> String {
        switch (self, locale) {
        case (.hatch, .zh):
            return "点击确认举行破壳诞生仪式"
        case (.hatch, .en):
            return "Confirm to start the hatching ceremony"
        case (.evolve, .zh):
            return "点击确认触发进化闪光仪式"
        case (.evolve, .en):
            return "Confirm to trigger the evolution flash"
        case (.demoEvolve, .zh):
            return "体验像素级确认与进化闪光演出"
        case (.demoEvolve, .en):
            return "Preview pixel ceremony & evolution flash"
        }
    }

    func confirmButtonLabel(locale: UILocale) -> String {
        switch (self, locale) {
        case (.hatch, .zh): return "立即破壳"
        case (.hatch, .en): return "HATCH NOW"
        case (.evolve, .zh), (.demoEvolve, .zh): return "确认进化"
        case (.evolve, .en), (.demoEvolve, .en): return "EVOLVE"
        }
    }

    func cancelButtonLabel(locale: UILocale) -> String {
        locale == .en ? "LATER" : "暂缓"
    }
}

enum CeremonyDisplayStage: Equatable {
    case compactBadge
    case confirmCard
}

@MainActor
final class PixelCeremonyView: NSView {
    var kind: CeremonyKind = .demoEvolve(fromName: "火苗", toName: "焰灵") {
        didSet { needsDisplay = true }
    }
    var stage: CeremonyDisplayStage = .compactBadge {
        didSet {
            hoveredButton = nil
            pressedButton = nil
            needsDisplay = true
        }
    }
    var locale: UILocale = .zh {
        didSet { needsDisplay = true }
    }
    var animTick: Int = 0 {
        didSet { needsDisplay = true }
    }

    var onOpenConfirm: (() -> Void)?
    var onConfirm: (() -> Void)?
    var onDismiss: (() -> Void)?

    private enum HitButton: Equatable {
        case primary
        case secondary
    }

    private var primaryRect: CGRect = .zero
    private var secondaryRect: CGRect = .zero
    private var hoveredButton: HitButton? {
        didSet { if oldValue != hoveredButton { needsDisplay = true } }
    }
    private var pressedButton: HitButton? {
        didSet { if oldValue != pressedButton { needsDisplay = true } }
    }
    private var trackingArea: NSTrackingArea?

    override var isFlipped: Bool { true }
    override var isOpaque: Bool { false }

    static func size(for stage: CeremonyDisplayStage) -> NSSize {
        switch stage {
        case .compactBadge:
            return NSSize(width: 136, height: 34)
        case .confirmCard:
            return NSSize(width: 248, height: 104)
        }
    }

    override func acceptsFirstMouse(for event: NSEvent?) -> Bool { true }

    override func updateTrackingAreas() {
        super.updateTrackingAreas()
        if let existing = trackingArea {
            removeTrackingArea(existing)
        }
        let area = NSTrackingArea(
            rect: bounds,
            options: [.mouseMoved, .mouseEnteredAndExited, .activeAlways, .inVisibleRect],
            owner: self,
            userInfo: nil
        )
        addTrackingArea(area)
        trackingArea = area
    }

    private func hitTestButton(at pt: NSPoint) -> HitButton? {
        if primaryRect.contains(pt) { return .primary }
        if secondaryRect.contains(pt) { return .secondary }
        return nil
    }

    override func mouseMoved(with event: NSEvent) {
        let pt = convert(event.locationInWindow, from: nil)
        hoveredButton = hitTestButton(at: pt)
    }

    override func mouseExited(with event: NSEvent) {
        hoveredButton = nil
        pressedButton = nil
    }

    override func mouseDown(with event: NSEvent) {
        let pt = convert(event.locationInWindow, from: nil)
        pressedButton = hitTestButton(at: pt)
    }

    override func mouseDragged(with event: NSEvent) {
        let pt = convert(event.locationInWindow, from: nil)
        hoveredButton = hitTestButton(at: pt)
    }

    override func mouseUp(with event: NSEvent) {
        let pt = convert(event.locationInWindow, from: nil)
        let released = hitTestButton(at: pt)
        let started = pressedButton
        pressedButton = nil
        guard let target = released, target == started else { return }

        switch (stage, target) {
        case (.compactBadge, .primary):
            onOpenConfirm?()
        case (.compactBadge, .secondary):
            onDismiss?()
        case (.confirmCard, .primary):
            onConfirm?()
        case (.confirmCard, .secondary):
            onDismiss?()
        }
    }

    override func draw(_ dirtyRect: NSRect) {
        guard let ctx = NSGraphicsContext.current?.cgContext else { return }
        ctx.clear(bounds)
        ctx.setShouldAntialias(false)

        switch stage {
        case .compactBadge:
            drawCompactBadge(in: ctx)
        case .confirmCard:
            drawConfirmCard(in: ctx)
        }
    }

    // MARK: - Stepped Pixel-Art Drawing Primitives

    /// Draws an authentic retro RPG / cyber stepped-pixel panel (cut corners, crisp 2px pixel outline).
    private func drawPixelBox(
        in ctx: CGContext,
        rect: CGRect,
        px: CGFloat = 2,
        fill: NSColor,
        border: NSColor,
        innerGlow: NSColor? = nil,
        shadow: Bool = true
    ) {
        let x = floor(rect.minX)
        let y = floor(rect.minY)
        let w = floor(rect.width)
        let h = floor(rect.height)

        if shadow {
            ctx.setFillColor(NSColor(srgbRed: 0.0, green: 0.0, blue: 0.0, alpha: 0.36).cgColor)
            ctx.fill(CGRect(x: x + px * 2, y: y + px * 2, width: w - px * 2, height: h - px))
        }

        // Fill stepped interior (missing outer 1-step corner pixels)
        ctx.setFillColor(fill.cgColor)
        ctx.fill(CGRect(x: x + px, y: y, width: w - px * 2, height: h))
        ctx.fill(CGRect(x: x, y: y + px, width: w, height: h - px * 2))

        // Crisp 2px pixel outline (stepped corners)
        ctx.setFillColor(border.cgColor)
        // Top & bottom bars
        ctx.fill(CGRect(x: x + px * 2, y: y, width: w - px * 4, height: px))
        ctx.fill(CGRect(x: x + px * 2, y: y + h - px, width: w - px * 4, height: px))
        // Left & right bars
        ctx.fill(CGRect(x: x, y: y + px * 2, width: px, height: h - px * 4))
        ctx.fill(CGRect(x: x + w - px, y: y + px * 2, width: px, height: h - px * 4))
        // 4 diagonal stepped corner pixels
        ctx.fill(CGRect(x: x + px, y: y + px, width: px, height: px))
        ctx.fill(CGRect(x: x + w - px * 2, y: y + px, width: px, height: px))
        ctx.fill(CGRect(x: x + px, y: y + h - px * 2, width: px, height: px))
        ctx.fill(CGRect(x: x + w - px * 2, y: y + h - px * 2, width: px, height: px))

        // Optional subtle top inner pixel bevel highlight
        if let glow = innerGlow {
            ctx.setFillColor(glow.cgColor)
            ctx.fill(CGRect(x: x + px * 2, y: y + px, width: w - px * 4, height: px))
        }
    }

    private func drawCompactBadge(in ctx: CGContext) {
        let accent = kind.accentColor
        let pulse = (animTick % 6) < 3
        let borderCol = accent.withAlphaComponent(pulse ? 0.96 : 0.72)

        // Outer compact pixel HUD
        let box = CGRect(x: 2, y: 2, width: bounds.width - 6, height: bounds.height - 6)
        drawPixelBox(
            in: ctx,
            rect: box,
            px: 2,
            fill: NSColor(srgbRed: 0.06, green: 0.09, blue: 0.15, alpha: 0.88),
            border: borderCol,
            innerGlow: accent.withAlphaComponent(0.24),
            shadow: true
        )

        // Primary action area (left) & small pixel close button [×] (right)
        let closeW: CGFloat = 24
        primaryRect = CGRect(x: box.minX + 4, y: box.minY + 4, width: box.width - closeW - 8, height: box.height - 8)
        secondaryRect = CGRect(x: box.maxX - closeW - 2, y: box.minY + 4, width: closeW - 2, height: box.height - 8)

        let pHover = (hoveredButton == .primary)
        let pPress = (pressedButton == .primary)
        let pDrawRect = pPress ? primaryRect.offsetBy(dx: 0, dy: 1) : primaryRect

        drawPixelBox(
            in: ctx,
            rect: pDrawRect,
            px: 2,
            fill: pHover ? accent : accent.withAlphaComponent(0.18),
            border: accent.withAlphaComponent(pHover ? 1.0 : 0.78),
            shadow: false
        )

        let caret = pulse ? "▸ " : "  "
        let text = caret + kind.badgeLabel(locale: locale)
        let textCol = pHover ? NSColor(srgbRed: 0.05, green: 0.07, blue: 0.11, alpha: 1.0) : accent
        drawCenteredText(
            text,
            in: pDrawRect,
            font: NSFont.monospacedSystemFont(ofSize: 10.5, weight: .bold),
            color: textCol
        )

        // Small [×] dismiss pixel button
        let sHover = (hoveredButton == .secondary)
        let sPress = (pressedButton == .secondary)
        let sDrawRect = sPress ? secondaryRect.offsetBy(dx: 0, dy: 1) : secondaryRect
        drawPixelBox(
            in: ctx,
            rect: sDrawRect,
            px: 2,
            fill: sHover ? NSColor(white: 0.25, alpha: 0.9) : NSColor(white: 0.12, alpha: 0.6),
            border: NSColor(white: sHover ? 0.78 : 0.42, alpha: 0.7),
            shadow: false
        )
        drawCenteredText(
            "×",
            in: sDrawRect,
            font: NSFont.monospacedSystemFont(ofSize: 11, weight: .bold),
            color: NSColor(white: sHover ? 0.98 : 0.75, alpha: 0.95)
        )
    }

    private func drawConfirmCard(in ctx: CGContext) {
        let accent = kind.accentColor
        let pulse = (animTick % 6) < 3

        let box = CGRect(x: 2, y: 2, width: bounds.width - 6, height: bounds.height - 6)
        drawPixelBox(
            in: ctx,
            rect: box,
            px: 2,
            fill: NSColor(srgbRed: 0.06, green: 0.09, blue: 0.15, alpha: 0.92),
            border: accent.withAlphaComponent(0.92),
            innerGlow: accent.withAlphaComponent(0.28),
            shadow: true
        )

        // Decorative animated pixel corner sparkles inside frame
        let sparkAlpha: CGFloat = pulse ? 0.95 : 0.45
        ctx.setFillColor(accent.withAlphaComponent(sparkAlpha).cgColor)
        ctx.fill(CGRect(x: box.minX + 6, y: box.minY + 6, width: 2, height: 2))
        ctx.fill(CGRect(x: box.maxX - 8, y: box.minY + 6, width: 2, height: 2))
        ctx.fill(CGRect(x: box.minX + 6, y: box.maxY - 8, width: 2, height: 2))
        ctx.fill(CGRect(x: box.maxX - 8, y: box.maxY - 8, width: 2, height: 2))

        // Crisp title & subtitle
        let headerRect = CGRect(x: box.minX + 12, y: box.minY + 12, width: box.width - 24, height: 18)
        drawCenteredText(
            kind.cardHeader(locale: locale),
            in: headerRect,
            font: NSFont.monospacedSystemFont(ofSize: 11.5, weight: .bold),
            color: accent
        )

        let subRect = CGRect(x: box.minX + 12, y: box.minY + 33, width: box.width - 24, height: 16)
        drawCenteredText(
            kind.cardSubtitle(locale: locale),
            in: subRect,
            font: NSFont.systemFont(ofSize: 10.5, weight: .medium),
            color: NSColor(white: 0.88, alpha: 0.92)
        )

        // Subtle pixel divider line
        ctx.setFillColor(accent.withAlphaComponent(0.22).cgColor)
        ctx.fill(CGRect(x: box.minX + 14, y: box.minY + 54, width: box.width - 28, height: 2))

        // Two crisp pixel-art buttons: [ ▸ 立即破壳 / 确认进化 ] and [ 暂缓 ]
        let btnY = box.minY + 62
        let btnH: CGFloat = 26
        let gap: CGFloat = 10
        let primaryW: CGFloat = 128
        let secondaryW: CGFloat = 74
        let totalW = primaryW + gap + secondaryW
        let startX = floor(box.minX + (box.width - totalW) / 2.0)

        primaryRect = CGRect(x: startX, y: btnY, width: primaryW, height: btnH)
        secondaryRect = CGRect(x: startX + primaryW + gap, y: btnY, width: secondaryW, height: btnH)

        // Primary confirm pixel button
        let pHover = (hoveredButton == .primary)
        let pPress = (pressedButton == .primary)
        let pDraw = pPress ? primaryRect.offsetBy(dx: 0, dy: 1) : primaryRect
        drawPixelBox(
            in: ctx,
            rect: pDraw,
            px: 2,
            fill: pHover ? NSColor(white: 0.98, alpha: 1.0) : accent,
            border: pHover ? accent : NSColor(srgbRed: 0.04, green: 0.06, blue: 0.10, alpha: 0.95),
            innerGlow: NSColor(white: 1.0, alpha: 0.35),
            shadow: false
        )
        let caret = pulse ? "▸ " : "  "
        drawCenteredText(
            caret + kind.confirmButtonLabel(locale: locale),
            in: pDraw,
            font: NSFont.monospacedSystemFont(ofSize: 11.0, weight: .bold),
            color: NSColor(srgbRed: 0.05, green: 0.07, blue: 0.12, alpha: 1.0)
        )

        // Secondary defer pixel button
        let sHover = (hoveredButton == .secondary)
        let sPress = (pressedButton == .secondary)
        let sDraw = sPress ? secondaryRect.offsetBy(dx: 0, dy: 1) : secondaryRect
        drawPixelBox(
            in: ctx,
            rect: sDraw,
            px: 2,
            fill: sHover ? NSColor(srgbRed: 0.20, green: 0.26, blue: 0.36, alpha: 0.95) : NSColor(srgbRed: 0.12, green: 0.16, blue: 0.24, alpha: 0.90),
            border: NSColor(white: sHover ? 0.78 : 0.45, alpha: 0.80),
            shadow: false
        )
        drawCenteredText(
            kind.cancelButtonLabel(locale: locale),
            in: sDraw,
            font: NSFont.monospacedSystemFont(ofSize: 10.5, weight: .medium),
            color: NSColor(white: sHover ? 0.98 : 0.80, alpha: 0.95)
        )
    }

    private func drawCenteredText(_ text: String, in rect: CGRect, font: NSFont, color: NSColor) {
        let para = NSMutableParagraphStyle()
        para.alignment = .center
        para.lineBreakMode = .byTruncatingTail
        let attrs: [NSAttributedString.Key: Any] = [
            .font: font,
            .foregroundColor: color,
            .paragraphStyle: para,
        ]
        let ns = text as NSString
        let sz = ns.size(withAttributes: attrs)
        let drawY = floor(rect.minY + (rect.height - sz.height) / 2.0) - 0.5
        let drawRect = CGRect(x: rect.minX + 4, y: drawY, width: max(4, rect.width - 8), height: ceil(sz.height) + 1)
        ns.draw(in: drawRect, withAttributes: attrs)
    }
}

@MainActor
final class PixelCeremonyPanel: NSPanel {
    let ceremonyView: PixelCeremonyView
    private var blinkTimer: Timer?

    override var canBecomeKey: Bool { false }
    override var canBecomeMain: Bool { false }

    init() {
        let initialSize = PixelCeremonyView.size(for: .compactBadge)
        ceremonyView = PixelCeremonyView(frame: NSRect(origin: .zero, size: initialSize))
        super.init(
            contentRect: NSRect(origin: .zero, size: initialSize),
            styleMask: [.borderless, .nonactivatingPanel],
            backing: .buffered,
            defer: false
        )
        isFloatingPanel = true
        level = .floating
        isOpaque = false
        backgroundColor = .clear
        hasShadow = false
        hidesOnDeactivate = false
        ignoresMouseEvents = false
        collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary, .stationary, .ignoresCycle]
        ceremonyView.autoresizingMask = [.width, .height]
        contentView = ceremonyView
    }

    func present(kind: CeremonyKind, stage: CeremonyDisplayStage, locale: UILocale, anchoredTo petFrame: NSRect) {
        let targetSize = PixelCeremonyView.size(for: stage)
        ceremonyView.kind = kind
        ceremonyView.stage = stage
        ceremonyView.locale = locale

        if frame.size != targetSize {
            setContentSize(targetSize)
        }
        reposition(anchoredTo: petFrame)
        if !isVisible {
            orderFrontRegardless()
        }
        startBlinkTimer()
    }

    func reposition(anchoredTo petFrame: NSRect) {
        let size = frame.size
        let centerX = petFrame.midX - size.width / 2.0
        // Sit neatly just below the creature's feet (overlapping the invisible bottom pill reserve cleanly).
        var y = petFrame.minY - size.height + 24

        let screen = NSScreen.screens.first(where: { $0.frame.contains(NSPoint(x: petFrame.midX, y: petFrame.midY)) }) ?? NSScreen.main ?? NSScreen.screens.first
        if let vf = screen?.visibleFrame {
            // If too close to bottom of screen, flip cleanly above the creature!
            if y < vf.minY + 12 {
                y = petFrame.maxY + 4
            }
            let clampedX = floor(min(max(centerX, vf.minX + 12), vf.maxX - size.width - 12))
            let clampedY = floor(min(max(y, vf.minY + 12), vf.maxY - size.height - 12))
            let nextOrigin = NSPoint(x: clampedX, y: clampedY)
            if frame.origin != nextOrigin {
                setFrameOrigin(nextOrigin)
            }
        } else {
            let nextOrigin = NSPoint(x: floor(centerX), y: floor(y))
            if frame.origin != nextOrigin {
                setFrameOrigin(nextOrigin)
            }
        }
    }

    func dismiss() {
        stopBlinkTimer()
        if isVisible {
            orderOut(nil)
        }
    }

    private func startBlinkTimer() {
        if blinkTimer != nil { return }
        let timer = Timer(timeInterval: 0.28, repeats: true) { [weak self] _ in
            Task { @MainActor in
                self?.ceremonyView.animTick &+= 1
            }
        }
        RunLoop.main.add(timer, forMode: .common)
        blinkTimer = timer
    }

    private func stopBlinkTimer() {
        blinkTimer?.invalidate()
        blinkTimer = nil
    }
}
