import AppKit
import CoreGraphics

@MainActor
final class PixelCanvasView: NSView {
    static let sidePadding: CGFloat = 14
    static let topPadding: CGFloat = 12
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
    var habitatFX: HabitatFX = .none {
        didSet { if oldValue != habitatFX { needsDisplay = true } }
    }

    var onDragStarted: (() -> Void)?
    var onDragMoved: ((NSPoint) -> Void)?
    var onDragEnded: ((NSPoint) -> Void)?
    var onMouseInteractionEnded: (() -> Void)?
    var dragBoundsProvider: (() -> NSRect?)?
    var onDoubleClick: (() -> Void)?
    var onPrimaryClick: (() -> Void)?
    var onUrgentClick: (() -> Void)?
    var contextMenuProvider: (() -> NSMenu)?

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
        let width = max(168, pxW * effScale + sidePadding * 2)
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
        NSMenu.popUpContextMenu(menu, with: event, for: self)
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
        let anim = stageObj.animation(for: effectiveState)
        guard !anim.frames.isEmpty else { return }
        let frame = anim.frames[frameIndex % anim.frames.count]
        let palette = stageObj.palette

        let effScale = renderPixelScale
        let spriteW = CGFloat(theme.pixelWidth) * effScale
        let spriteH = CGFloat(theme.pixelHeight) * effScale
        let originX = floor((bounds.width - spriteW) / 2.0)
        let originY = Self.topPadding - bobOffsetY

        // Ambient root tendrils drawn cleanly behind rooted plants
        if case let .rootsAndBloom(vitality, blooming, phase) = habitatFX {
            drawRootedHabitatFX(in: ctx, originX: originX, originY: originY, spriteW: spriteW, spriteH: spriteH, vitality: vitality, blooming: blooming, phase: phase)
        }

        ctx.saveGState()
        ctx.setShouldAntialias(false)

        // Apply crisp center-pivoted horizontal flip, tilt rotation, and growth/landing scale
        let centerX = originX + spriteW * 0.5
        let centerY = originY + spriteH * 0.5
        let needsTransform = flipHorizontal || abs(tiltDegrees) > 0.1 || abs(scaleMultiplier - 1.0) > 0.005
        if needsTransform {
            ctx.translateBy(x: centerX, y: centerY)
            if abs(tiltDegrees) > 0.1 {
                ctx.rotate(by: tiltDegrees * .pi / 180.0)
            }
            let sx: CGFloat = (flipHorizontal ? -1.0 : 1.0) * scaleMultiplier
            let sy: CGFloat = scaleMultiplier
            ctx.scaleBy(x: sx, y: sy)
            ctx.translateBy(x: -centerX, y: -centerY)
        }

        if flashSilhouette {
            ctx.setShadow(
                offset: .zero,
                blur: 10.0,
                color: NSColor(srgbRed: 1.0, green: 0.94, blue: 0.65, alpha: 0.95).cgColor
            )
        } else {
            ctx.setShadow(
                offset: CGSize(width: 0, height: 2),
                blur: 5.5,
                color: NSColor.black.withAlphaComponent(0.45).cgColor
            )
        }
        ctx.beginTransparencyLayer(auxiliaryInfo: nil)

        let flashColor = NSColor(srgbRed: 1.0, green: 0.97, blue: 0.85, alpha: 1.0).cgColor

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
                ctx.setFillColor(flashSilhouette ? flashColor : color)
                ctx.fill(CGRect(x: x, y: y, width: runW, height: effScale))
                cIdx = runEnd
            }
        }

        ctx.endTransparencyLayer()
        ctx.restoreGState()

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

        let hasToast = !(toastText ?? "").isEmpty
        let isEffectivelyHovered = isHovered || externalHovered
        let showPill = hasToast || (showPillOnHover && isEffectivelyHovered)
        if showPill {
            drawStatusPill(in: ctx, belowY: Self.topPadding + spriteH + 4, hasToast: hasToast)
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

    private func drawLedgeGripFX(in ctx: CGContext, originX: CGFloat, originY: CGFloat, spriteW: CGFloat, spriteH: CGFloat, phase: Double) {
        ctx.saveGState()
        ctx.setShouldAntialias(false)
        let sparkAlpha = CGFloat(0.55 + 0.45 * abs(sin(phase * 12.0)))
        ctx.setFillColor(NSColor(srgbRed: 1.0, green: 0.86, blue: 0.40, alpha: sparkAlpha).cgColor)
        ctx.fill(CGRect(x: floor(originX - 2), y: floor(originY + 8), width: 3, height: 3))
        ctx.fill(CGRect(x: floor(originX - 6), y: floor(originY + 13), width: 2, height: 2))
        ctx.restoreGState()
    }

    private func drawStatusPill(in ctx: CGContext, belowY: CGFloat, hasToast: Bool) {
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
        // Borderless, high-transparency frosted tint (zero stroke).
        let bgAlpha: CGFloat = hasToast ? 0.56 : 0.40
        ctx.setFillColor(NSColor(srgbRed: 0.05, green: 0.07, blue: 0.11, alpha: bgAlpha).cgColor)
        ctx.fillPath()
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
