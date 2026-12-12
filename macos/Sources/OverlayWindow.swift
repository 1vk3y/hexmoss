import AppKit

@MainActor
final class OverlayPanel: NSPanel {
    override var canBecomeKey: Bool { false }
    override var canBecomeMain: Bool { false }

    init(contentRect: NSRect) {
        super.init(
            contentRect: contentRect,
            styleMask: [.borderless, .nonactivatingPanel],
            backing: .buffered,
            defer: false
        )
        isFloatingPanel = false
        level = .normal
        isOpaque = false
        backgroundColor = .clear
        hasShadow = false
        hidesOnDeactivate = false
        isMovableByWindowBackground = false
        collectionBehavior = [.fullScreenAuxiliary, .ignoresCycle]
    }

    func applyPlacementMode(_ mode: PlacementMode, forceFloating: Bool = false) {
        let wantFloating = (mode == .floating || forceFloating)
        let desiredLevel: NSWindow.Level = wantFloating ? .floating : .normal
        let desiredBehavior: NSWindow.CollectionBehavior = wantFloating
            ? [.canJoinAllSpaces, .fullScreenAuxiliary, .stationary, .ignoresCycle]
            : [.moveToActiveSpace, .fullScreenAuxiliary, .ignoresCycle]

        if isFloatingPanel != wantFloating {
            isFloatingPanel = wantFloating
        }
        if level != desiredLevel {
            level = desiredLevel
        }
        if collectionBehavior != desiredBehavior {
            collectionBehavior = desiredBehavior
        }
    }

    func position(at corner: ScreenCorner, inset: CGFloat = 28) -> NSPoint {
        let screen = NSScreen.main ?? NSScreen.screens.first
        guard let vf = screen?.visibleFrame else { return NSPoint(x: 100, y: 100) }
        switch corner {
        case .bottomRight:
            return NSPoint(x: vf.maxX - frame.width - inset, y: vf.minY + inset)
        case .topRight:
            return NSPoint(x: vf.maxX - frame.width - inset, y: vf.maxY - frame.height - inset)
        case .bottomLeft:
            return NSPoint(x: vf.minX + inset, y: vf.minY + inset)
        case .topLeft:
            return NSPoint(x: vf.minX + inset, y: vf.maxY - frame.height - inset)
        }
    }

    func restoreFloatingOriginOrDefault(savedX: Double?, savedY: Double?) {
        if let x = savedX, let y = savedY {
            let candidate = NSRect(origin: NSPoint(x: x, y: y), size: frame.size)
            let visible = NSScreen.screens.contains { $0.visibleFrame.intersects(candidate) }
            if visible {
                setFrameOrigin(candidate.origin)
                return
            }
        }
        setFrameOrigin(position(at: .bottomRight))
    }

    func anchoredOrigin(inside targetFrame: NSRect, insetRight: CGFloat, insetBottom: CGFloat) -> NSPoint {
        let minX = targetFrame.minX + 12
        let maxX = max(minX, targetFrame.maxX - frame.width - 8)
        let minY = targetFrame.minY + 18
        let maxY = max(minY, targetFrame.maxY - frame.height - 34)

        let rawX = targetFrame.maxX - frame.width - insetRight
        let rawY = targetFrame.minY + insetBottom
        return NSPoint(
            x: floor(min(max(rawX, minX), maxX)),
            y: floor(min(max(rawY, minY), maxY))
        )
    }
}
