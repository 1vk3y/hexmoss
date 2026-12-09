import AppKit
import CoreGraphics

@MainActor
final class PixelCanvasView: NSView {
    static let sidePadding: CGFloat = 14
    static let topPadding: CGFloat = 12
    static let bottomPillReserve: CGFloat = 30

    var theme: CompiledTheme? {
        didSet { needsDisplay = true }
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
        didSet { needsDisplay = true }
    }
    var alwaysShowPill: Bool = false {
        didSet { needsDisplay = true }
    }

    var onDragMoved: ((NSPoint) -> Void)?
    var onDragEnded: ((NSPoint) -> Void)?
    var dragBoundsProvider: (() -> NSRect?)?
    var onDoubleClick: (() -> Void)?
    var onUrgentClick: (() -> Void)?
    var contextMenuProvider: (() -> NSMenu)?

    private var isHovered: Bool = false {
        didSet {
            if oldValue != isHovered {
                needsDisplay = true
            }
        }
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
        let width = max(168, pxW * scale + sidePadding * 2)
        let height = pxH * scale + topPadding + bottomPillReserve
        return NSSize(width: width, height: height)
    }

    override func updateTrackingAreas() {
        super.updateTrackingAreas()
        if let existing = trackingArea {
            removeTrackingArea(existing)
        }
        let area = NSTrackingArea(
            rect: bounds,
            options: [.mouseEnteredAndExited, .activeAlways, .inVisibleRect],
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
        } else if event.clickCount >= 2 {
            onDoubleClick?()
        } else if effectiveState.isUrgent {
            onUrgentClick?()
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

        let spriteW = CGFloat(theme.pixelWidth) * pixelScale
        let spriteH = CGFloat(theme.pixelHeight) * pixelScale
        let originX = floor((bounds.width - spriteW) / 2.0)
        let originY = Self.topPadding

        ctx.saveGState()
        ctx.setShouldAntialias(false)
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
            let y = originY + CGFloat(rIdx) * pixelScale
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
                let x = originX + CGFloat(cIdx) * pixelScale
                let runW = CGFloat(runEnd - cIdx) * pixelScale
                ctx.setFillColor(flashSilhouette ? flashColor : color)
                ctx.fill(CGRect(x: x, y: y, width: runW, height: pixelScale))
                cIdx = runEnd
            }
        }

        ctx.endTransparencyLayer()
        ctx.restoreGState()

        let hasToast = !(toastText ?? "").isEmpty
        let showPill = hasToast || isHovered || alwaysShowPill || effectiveState.isUrgent
        if showPill {
            drawStatusPill(in: ctx, belowY: originY + spriteH + 4, hasToast: hasToast)
        }
    }

    private func drawStatusPill(in ctx: CGContext, belowY: CGFloat, hasToast: Bool) {
        let text: String
        let accent: NSColor
        let highlightText: Bool
        if hasToast, let tt = toastText {
            text = tt
            accent = toastAccent ?? NSColor(hex: "#FFD166")!
            highlightText = true
        } else {
            text = caption.isEmpty ? "\(effectiveState.icon) \(effectiveState.shortLabel)" : caption
            accent = effectiveState.accentColor
            highlightText = effectiveState.isUrgent
        }

        let font = NSFont.monospacedSystemFont(ofSize: 10.5, weight: .medium)
        let attrs: [NSAttributedString.Key: Any] = [
            .font: font,
            .foregroundColor: highlightText ? accent : NSColor(white: 0.94, alpha: 0.96),
        ]
        let nsStr = text as NSString
        let textSize = nsStr.size(withAttributes: attrs)

        let padH: CGFloat = 9
        let padV: CGFloat = 3.5
        let maxPillW = bounds.width - 4
        let pillW = min(maxPillW, ceil(textSize.width) + padH * 2)
        let pillH = ceil(textSize.height) + padV * 2
        let pillX = floor((bounds.width - pillW) / 2.0)
        let pillY = floor(belowY)
        let pillRect = CGRect(x: pillX, y: pillY, width: pillW, height: pillH)
        let radius = pillH / 2.0

        ctx.saveGState()
        ctx.setShouldAntialias(true)
        let path = CGPath(roundedRect: pillRect, cornerWidth: radius, cornerHeight: radius, transform: nil)
        ctx.addPath(path)
        ctx.setFillColor(NSColor(srgbRed: 0.07, green: 0.08, blue: 0.12, alpha: 0.88).cgColor)
        ctx.fillPath()

        ctx.addPath(path)
        let borderAlpha: CGFloat = highlightText ? 0.85 : 0.34
        ctx.setStrokeColor(accent.withAlphaComponent(borderAlpha).cgColor)
        ctx.setLineWidth(1.0)
        ctx.strokePath()
        ctx.restoreGState()

        let drawRect = CGRect(
            x: pillX + padH,
            y: pillY + padV - 0.5,
            width: pillW - padH * 2,
            height: pillH - padV * 2 + 1
        )
        nsStr.draw(in: drawRect, withAttributes: attrs)
    }
}
