import AppKit
import CoreGraphics
import Foundation

// MARK: - 2D Terminal Text Terrain Map (Zero Screen-Recording Permission)

/// A horizontal run on top of a terminal text line where a Walker can run/jump
/// or a Flier can briefly perch, guaranteed to have clear headroom above it so
/// the creature never covers underlying characters.
struct TextLedge: Equatable, Sendable {
    let row: Int
    let startCol: Int
    let endCol: Int
    /// Pane-local AppKit X bounds where panel origin.x can safely stand on this ledge.
    let minOriginX: CGFloat
    let maxOriginX: CGFloat
    /// Pane-local AppKit X coordinate of the right cliff edge of the text line.
    let cliffRightX: CGFloat
    /// Pane-local AppKit Y coordinate for panel origin.y so creature feet rest right on top of `row`.
    let surfaceOriginY: CGFloat
}

/// A clear rectangular region inside the terminal pane containing no visible text,
/// used by Fliers, Swimmers, and Phasers to cruise, swim, or blink-teleport safely.
struct VoidPocket: Equatable, Sendable {
    /// Pane-local AppKit rect of safe panel origin points `(x, y)` inside this pocket.
    let safeOriginRect: NSRect
    let area: CGFloat

    var centerOrigin: NSPoint {
        NSPoint(x: safeOriginRect.midX, y: safeOriginRect.midY)
    }
}

/// Complete 2D habitat map parsed in-memory from visible iTerm2 screen rows.
struct TextTerrainMap: Equatable, Sendable {
    let cols: Int
    let rows: Int
    let paneSize: CGSize
    let petSize: CGSize
    let charW: CGFloat
    let charH: CGFloat
    let topChrome: CGFloat
    let lineStarts: [Int]
    let lineWidths: [Int]
    let ledges: [TextLedge]
    let voidPockets: [VoidPocket]
    let rootAnchorOrigin: NSPoint
    let isFullScreenDense: Bool
    let scannedAt: Date

    /// Tests whether placing the panel at pane-local `origin` collides with any visible text row.
    func collidesWithText(origin: NSPoint) -> Bool {
        let usableTop = paneSize.height - topChrome
        // Creature pixel body spans [origin.y + 26, origin.y + petSize.height - 10]
        let bodyBottomY = origin.y + 26
        let bodyTopY = origin.y + max(32, petSize.height - 10)

        let topRow = max(0, min(rows - 1, Int(floor((usableTop - bodyTopY) / charH))))
        let botRow = max(0, min(rows - 1, Int(floor((usableTop - bodyBottomY) / charH))))
        guard topRow <= botRow else { return false }

        let leftCol = max(0, Int(floor((origin.x + 12) / charW)))
        let rightCol = min(cols - 1, Int(ceil((origin.x + petSize.width - 12) / charW)))
        guard leftCol <= rightCol else { return false }

        for r in topRow...botRow where r < lineWidths.count {
            let w = lineWidths[r]
            let s = lineStarts[r]
            if w > s && leftCol < w && rightCol >= s {
                return true
            }
        }
        return false
    }

    static func parse(
        visibleLines: [Substring],
        cols: Int,
        rows: Int,
        paneSize: CGSize,
        petSize: CGSize,
        preferredRightInset: CGFloat,
        preferredBottomInset: CGFloat
    ) -> TextTerrainMap {
        let topChrome: CGFloat = 46
        let bottomPad: CGFloat = 14
        let innerH = max(120, paneSize.height - topChrome - bottomPad)
        let charW = max(5.0, paneSize.width / CGFloat(max(1, cols)))
        let charH = max(10.0, innerH / CGFloat(max(1, rows)))

        var starts: [Int] = []
        var widths: [Int] = []
        starts.reserveCapacity(visibleLines.count)
        widths.reserveCapacity(visibleLines.count)
        for line in visibleLines {
            let (s, w) = measureLineSpan(line)
            starts.append(s)
            widths.append(w)
        }

        let spriteBodyH = max(40, petSize.height - 40)
        let spriteBodyW = max(44, petSize.width - 24)
        let headroomRows = max(3, Int(ceil((spriteBodyH + 8) / charH)))
        let petCols = max(6, Int(ceil(spriteBodyW / charW)) + 1)

        let usableTop = paneSize.height - topChrome
        let minOriginX: CGFloat = 12
        let maxOriginX = max(minOriginX, paneSize.width - petSize.width - 10)
        let minOriginY: CGFloat = max(72, bottomPad + 54)
        let maxOriginY = max(minOriginY, paneSize.height - petSize.height - 38)

        func rowTopLocalY(_ r: Int) -> CGFloat {
            usableTop - CGFloat(r) * charH
        }

        func isBoxClear(topRow: Int, botRow: Int, colStart: Int, colEnd: Int) -> Bool {
            let r0 = max(0, topRow)
            let r1 = min(widths.count - 1, botRow)
            guard r0 <= r1 else { return true }
            for r in r0...r1 {
                let w = widths[r]
                let s = starts[r]
                if w > s && colStart < w && colEnd > s {
                    return false
                }
            }
            return true
        }

        // 1. Extract walkable TextLedges (substantial text rows with clean headroom above them).
        var ledges: [TextLedge] = []
        let minLedgeRow = max(headroomRows + 1, 4)
        let maxLedgeRow = min(widths.count - 1, rows - 7)
        if minLedgeRow <= maxLedgeRow {
            for r in minLedgeRow...maxLedgeRow {
                let w = widths[r]
                let s = starts[r]
                guard w - s >= max(10, petCols / 2) else { continue }
                // Skip full-width separator lines near the bottom prompt box.
                if r >= rows - 10 && w >= cols - 6 { continue }

                // Find the widest clear headroom span directly above row r.
                var bestStartCol = -1
                var bestEndCol = -1
                var curStart = -1
                let scanMax = min(cols - 2, w)
                if s < scanMax {
                    for c in s...scanMax {
                        let colClear = isBoxClear(topRow: r - headroomRows, botRow: r - 1, colStart: c, colEnd: c + 1)
                        if colClear {
                            if curStart < 0 { curStart = c }
                        } else if curStart >= 0 {
                            if (c - curStart) > (bestEndCol - bestStartCol) {
                                bestStartCol = curStart
                                bestEndCol = c
                            }
                            curStart = -1
                        }
                    }
                    if curStart >= 0 && (scanMax + 1 - curStart) > (bestEndCol - bestStartCol) {
                        bestStartCol = curStart
                        bestEndCol = scanMax + 1
                    }
                }

                // Require at least petCols of clear headroom on top of this text line.
                if bestEndCol - bestStartCol >= petCols {
                    let surfaceY = rowTopLocalY(r) - 26 // feet at origin.y + 28 sit 2pt above row r top!
                    guard surfaceY >= minOriginY && surfaceY <= maxOriginY else { continue }
                    let rawMinX = CGFloat(bestStartCol) * charW - 10
                    let rawMaxX = CGFloat(bestEndCol) * charW - petSize.width + 10
                    let clampedMinX = min(max(rawMinX, minOriginX), maxOriginX)
                    let clampedMaxX = min(max(rawMaxX, clampedMinX), maxOriginX)
                    let cliffX = min(paneSize.width - 14, CGFloat(w) * charW)
                    ledges.append(TextLedge(
                        row: r,
                        startCol: bestStartCol,
                        endCol: bestEndCol,
                        minOriginX: floor(clampedMinX),
                        maxOriginX: floor(clampedMaxX),
                        cliffRightX: floor(cliffX),
                        surfaceOriginY: floor(surfaceY)
                    ))
                }
            }
        }

        // Deduplicate closely stacked ledges (keep at least ~2 rows vertical separation).
        var filteredLedges: [TextLedge] = []
        for ledge in ledges {
            if let last = filteredLedges.last, abs(ledge.row - last.row) < 3 {
                if (ledge.maxOriginX - ledge.minOriginX) > (last.maxOriginX - last.minOriginX) {
                    filteredLedges[filteredLedges.count - 1] = ledge
                }
            } else {
                filteredLedges.append(ledge)
            }
        }

        // 2. Extract clear VoidPockets across the terminal viewport (horizontal right-hand + full-pane pockets).
        var pockets: [VoidPocket] = []
        let bandStep = max(2, headroomRows / 2)
        let maxScanRow = max(2, rows - 7 - headroomRows)
        var r = 2
        while r <= maxScanRow {
            // Find the rightmost occupied column in this vertical band.
            var maxOccupied = 0
            for rr in r..<min(widths.count, r + headroomRows) {
                if widths[rr] > maxOccupied { maxOccupied = widths[rr] }
            }
            let freeCols = cols - maxOccupied - 1
            if freeCols >= petCols {
                let x0 = max(minOriginX, CGFloat(maxOccupied + 1) * charW)
                let x1 = max(x0, maxOriginX)
                let bandTopY = rowTopLocalY(r) - petSize.height + 10
                let bandBotY = rowTopLocalY(r + headroomRows) - 26
                let y0 = min(max(bandBotY, minOriginY), maxOriginY)
                let y1 = min(max(max(y0, bandTopY), minOriginY), maxOriginY)
                let rect = NSRect(x: floor(x0), y: floor(y0), width: max(8, floor(x1 - x0)), height: max(8, floor(y1 - y0)))
                let area = rect.width * rect.height + CGFloat(freeCols) * 40
                pockets.append(VoidPocket(safeOriginRect: rect, area: area))
            }
            r += bandStep
        }
        pockets.sort { $0.area > $1.area }

        // 3. Pick cleanest window-edge RootAnchor for rooted plants.
        let rightEdgeX = max(minOriginX, paneSize.width - petSize.width - 14)
        var rootOrigin = NSPoint(
            x: floor(min(max(paneSize.width - petSize.width - preferredRightInset, minOriginX), maxOriginX)),
            y: floor(min(max(preferredBottomInset, minOriginY), maxOriginY))
        )
        // Prefer the lowest clear pocket along the right window edge so rooted plants anchor naturally at bottom-right.
        let rightEdgePockets = pockets.sorted { $0.safeOriginRect.minY < $1.safeOriginRect.minY }
        if let lowPocket = rightEdgePockets.first {
            rootOrigin = NSPoint(
                x: floor(min(max(rightEdgeX, lowPocket.safeOriginRect.minX), maxOriginX)),
                y: floor(lowPocket.safeOriginRect.minY)
            )
        }

        let fullDense = filteredLedges.isEmpty && pockets.isEmpty
        return TextTerrainMap(
            cols: cols,
            rows: rows,
            paneSize: paneSize,
            petSize: petSize,
            charW: charW,
            charH: charH,
            topChrome: topChrome,
            lineStarts: starts,
            lineWidths: widths,
            ledges: filteredLedges,
            voidPockets: pockets,
            rootAnchorOrigin: rootOrigin,
            isFullScreenDense: fullDense,
            scannedAt: Date()
        )
    }

    private static func measureLineSpan(_ line: Substring) -> (startCol: Int, endCol: Int) {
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
        if end == line.startIndex { return (0, 0) }

        var col = 0
        var startCol = -1
        for scalar in line[..<end].unicodeScalars {
            let v = scalar.value
            if v < 0x20 || v == 0x7F { continue }
            let w: Int
            if v == 0x09 {
                w = 4
            } else if (v >= 0x1100 && v <= 0x115F) ||
                (v >= 0x2E80 && v <= 0xA4CF) ||
                (v >= 0xAC00 && v <= 0xD7A3) ||
                (v >= 0xF900 && v <= 0xFAFF) ||
                (v >= 0xFE10 && v <= 0xFE6F) ||
                (v >= 0xFF00 && v <= 0xFF60) ||
                (v >= 0x1F300 && v <= 0x1FAFF) {
                w = 2
            } else {
                w = 1
            }
            if scalar != " " && scalar != "\t" && startCol < 0 {
                startCol = col
            }
            col += w
        }
        return (max(0, startCol), col)
    }
}

// MARK: - Visual Habitat Action & Pixel Particle FX

enum HabitatFX: Equatable {
    case none
    case bubbles(phase: Double)
    case glitchScan(intensity: CGFloat, phase: Double)
    case rootsAndBloom(vitality: Int, blooming: Bool, phase: Double)
    case ledgeGrip(phase: Double)
}

enum HabitatAction: Equatable {
    case resting
    case walking
    case running
    case hopping
    case ledgeHanging
    case ledgeDropping
    case flying
    case perching
    case swimming
    case phasingOut
    case phasingIn
    case cloaked
    case rootedGrowing

    func badge(for locale: UILocale) -> String {
        switch (self, locale) {
        case (.resting, .zh): return "栖息"
        case (.walking, .zh): return "文字漫步"
        case (.running, .zh): return "踩字奔跑"
        case (.hopping, .zh): return "文字跳跃"
        case (.ledgeHanging, .zh): return "行尾挂壁"
        case (.ledgeDropping, .zh): return "末端跳落"
        case (.flying, .zh): return "空中滑翔"
        case (.perching, .zh): return "字顶短歇"
        case (.swimming, .zh): return "视窗畅游"
        case (.phasingOut, .zh), (.phasingIn, .zh): return "量子瞬移"
        case (.cloaked, .zh): return "相位隐蔽"
        case (.rootedGrowing, .zh): return "窗沿扎根生长"
        case (.resting, .en): return "Resting"
        case (.walking, .en): return "Walking on Text"
        case (.running, .en): return "Running on Text"
        case (.hopping, .en): return "Hopping"
        case (.ledgeHanging, .en): return "Ledge Hanging"
        case (.ledgeDropping, .en): return "Ledge Drop"
        case (.flying, .en): return "Gliding"
        case (.perching, .en): return "Perched on Text"
        case (.swimming, .en): return "Swimming"
        case (.phasingOut, .en), (.phasingIn, .en): return "Blink Teleport"
        case (.cloaked, .en): return "Phase Cloak"
        case (.rootedGrowing, .en): return "Rooted & Growing"
        }
    }
}

struct HabitatFramePose: Equatable {
    let localOrigin: NSPoint // relative to anchorFrame.origin
    let alpha: CGFloat
    let flipX: Bool
    let tiltDegrees: CGFloat
    let bobOffsetY: CGFloat
    let scaleMultiplier: CGFloat
    let squashX: CGFloat
    let squashY: CGFloat
    let action: HabitatAction
    let fx: HabitatFX
    let ghostFade: Bool
    let hyperAura: Bool

    init(
        localOrigin: NSPoint,
        alpha: CGFloat,
        flipX: Bool,
        tiltDegrees: CGFloat,
        bobOffsetY: CGFloat,
        scaleMultiplier: CGFloat,
        squashX: CGFloat = 1.0,
        squashY: CGFloat = 1.0,
        action: HabitatAction,
        fx: HabitatFX,
        ghostFade: Bool,
        hyperAura: Bool = false
    ) {
        self.localOrigin = localOrigin
        self.alpha = alpha
        self.flipX = flipX
        self.tiltDegrees = tiltDegrees
        self.bobOffsetY = bobOffsetY
        self.scaleMultiplier = scaleMultiplier
        self.squashX = squashX
        self.squashY = squashY
        self.action = action
        self.fx = fx
        self.ghostFade = ghostFade
        self.hyperAura = hyperAura
    }
}

// MARK: - 5-Mode Habitat Physics Engine

@MainActor
final class HabitatPhysicsEngine {
    private var mode: LocomotionKind = .walker
    private var terrain: TextTerrainMap?
    private var paneSize: CGSize = CGSize(width: 900, height: 600)
    private var petSize: CGSize = CGSize(width: 168, height: 122)

    private var pos: NSPoint = NSPoint(x: 680, y: 80)
    private var vel: CGVector = .zero
    private var initialized: Bool = false
    var isInitialized: Bool { initialized }

    private var flipX: Bool = false
    private var action: HabitatAction = .resting
    private var actionTimer: TimeInterval = 0
    private var stateDuration: TimeInterval = 2.0
    private var simTime: TimeInterval = 0

    // Walker ledge tracking
    private var activeLedgeIndex: Int?
    private var patrolDir: CGFloat = -1 // -1 = left, +1 = right
    private var landingSquashTimer: TimeInterval = 0
    private var userPlacedHoldTimer: TimeInterval = 0

    // Flier / Swimmer waypoint tracking
    private var waypoint: NSPoint?
    private var perchTarget: NSPoint?

    // Phaser teleport state
    private var phaseTarget: NSPoint?
    private var phaseProgress: CGFloat = 0

    // Orthogonal M6 Personality state
    private var personality: PersonalityKind = .calm
    private var playfulFleeTimer: TimeInterval = 0

    func triggerPlayfulScamper() {
        playfulFleeTimer = 1.15
        waypoint = nil
        perchTarget = nil
    }

    private func dwell(_ base: Double) -> Double {
        base * personality.dwellMultiplier
    }

    private func moveRate(_ base: CGFloat, isHyper: Bool) -> CGFloat {
        base * personality.speedMultiplier * (isHyper ? 1.24 : 1.0)
    }

    private var rngState: UInt64 = 0x9E3779B97F4A7C15

    private func nextRandomUnit() -> CGFloat {
        rngState = rngState &* 6364136223846793005 &+ 1442695040888963407
        let val = Double((rngState >> 33) & 0x7FFFFFFF) / Double(0x7FFFFFFF)
        return CGFloat(val)
    }

    func reset(toLocalOrigin origin: NSPoint, paneSize: CGSize, petSize: CGSize, holdSeconds: TimeInterval = 0) {
        self.pos = clampLocal(origin, paneSize: paneSize, petSize: petSize)
        self.vel = .zero
        self.paneSize = paneSize
        self.petSize = petSize
        self.initialized = true
        self.activeLedgeIndex = nil
        self.waypoint = nil
        self.perchTarget = nil
        self.phaseTarget = nil
        self.actionTimer = 0
        self.action = .resting
        self.userPlacedHoldTimer = max(0, holdSeconds)
    }

    func setMode(_ nextMode: LocomotionKind) {
        guard mode != nextMode else { return }
        mode = nextMode
        vel = .zero
        activeLedgeIndex = nil
        waypoint = nil
        perchTarget = nil
        phaseTarget = nil
        actionTimer = 0
        action = .resting
    }

    func updateTerrain(_ map: TextTerrainMap?) {
        terrain = map
        if let m = map {
            paneSize = m.paneSize
            petSize = m.petSize
        }
    }

    func step(
        dt: TimeInterval,
        paneSize: CGSize,
        petSize: CGSize,
        preferredRightInset: CGFloat,
        preferredBottomInset: CGFloat,
        buddyState: BuddyState,
        speciesLevel: Int,
        stageNum: Int,
        personality: PersonalityKind = .calm,
        cursorLocalPos: NSPoint? = nil
    ) -> HabitatFramePose {
        let clampedDT = min(0.08, max(0.004, dt))
        self.paneSize = paneSize
        self.petSize = petSize
        self.personality = personality
        simTime += clampedDT
        if playfulFleeTimer > 0 {
            playfulFleeTimer = max(0, playfulFleeTimer - clampedDT)
        }
        let isHyperDriven = (personality == .driven) && (buddyState == .working || buddyState == .subagentsRunning || buddyState == .thinking)

        let homeOrigin = clampLocal(
            NSPoint(x: paneSize.width - petSize.width - preferredRightInset, y: preferredBottomInset),
            paneSize: paneSize,
            petSize: petSize
        )
        if !initialized {
            pos = homeOrigin
            initialized = true
        }

        // After the user manually drags the creature to a spot, stay gently put there
        // briefly before resuming autonomous habitat exploration.
        if userPlacedHoldTimer > 0 {
            userPlacedHoldTimer = max(0, userPlacedHoldTimer - clampedDT)
            pos = clampLocal(pos, paneSize: paneSize, petSize: petSize)
            return HabitatFramePose(
                localOrigin: floorPoint(pos),
                alpha: 1.0,
                flipX: flipX,
                tiltDegrees: 0,
                bobOffsetY: 0,
                scaleMultiplier: 1.0,
                action: .resting,
                fx: .none,
                ghostFade: false
            )
        }

        // Urgent states (approval / error) or sleeping stay calm and clearly readable.
        if buddyState.isUrgent {
            let safeTarget = terrain?.voidPockets.first?.centerOrigin ?? homeOrigin
            pos = lerpPoint(pos, safeTarget, min(1, CGFloat(clampedDT * 6.0)))
            return HabitatFramePose(
                localOrigin: floorPoint(pos),
                alpha: 1.0,
                flipX: false,
                tiltDegrees: 0,
                bobOffsetY: 0,
                scaleMultiplier: 1.0,
                action: .resting,
                fx: .none,
                ghostFade: false
            )
        }

        // Dense full-screen fallback: ghost fade + temporary click-through so text stays readable.
        if let t = terrain, t.isFullScreenDense, mode != .rooted {
            let edgePos = clampLocal(homeOrigin, paneSize: paneSize, petSize: petSize)
            pos = lerpPoint(pos, edgePos, min(1, CGFloat(clampedDT * 4.0)))
            let fx: HabitatFX = (mode == .phaser) ? .glitchScan(intensity: 0.35, phase: simTime) : .none
            return HabitatFramePose(
                localOrigin: floorPoint(pos),
                alpha: mode == .phaser ? 0.22 : 0.18,
                flipX: flipX,
                tiltDegrees: 0,
                bobOffsetY: sin(simTime * 2.0) * 2.0,
                scaleMultiplier: 1.0,
                action: mode == .phaser ? .cloaked : .resting,
                fx: fx,
                ghostFade: true
            )
        }

        let basePose: HabitatFramePose
        switch mode {
        case .walker:
            basePose = stepWalker(dt: clampedDT, home: homeOrigin, buddyState: buddyState, isHyper: isHyperDriven)
        case .flier:
            basePose = stepFlier(dt: clampedDT, home: homeOrigin, buddyState: buddyState, isHyper: isHyperDriven)
        case .swimmer:
            basePose = stepSwimmer(dt: clampedDT, home: homeOrigin, buddyState: buddyState, isHyper: isHyperDriven)
        case .phaser:
            basePose = stepPhaser(dt: clampedDT, home: homeOrigin, buddyState: buddyState)
        case .rooted:
            basePose = stepRooted(dt: clampedDT, home: homeOrigin, buddyState: buddyState, level: speciesLevel, stageNum: stageNum)
        }

        return applyPersonalityOverlay(
            pose: basePose,
            dt: clampedDT,
            home: homeOrigin,
            buddyState: buddyState,
            isHyper: isHyperDriven,
            cursorLocalPos: cursorLocalPos
        )
    }

    private func applyPersonalityOverlay(
        pose: HabitatFramePose,
        dt: TimeInterval,
        home: NSPoint,
        buddyState: BuddyState,
        isHyper: Bool,
        cursorLocalPos: NSPoint?
    ) -> HabitatFramePose {
        // 1. Driven Hyper-Drive: energize bounce + blazing pixel aura when AI is busy!
        if isHyper {
            let hypeBob = pose.bobOffsetY + CGFloat(abs(sin(simTime * 6.2))) * 2.2
            let hypeTilt = pose.tiltDegrees + CGFloat(sin(simTime * 7.4)) * 2.0
            return HabitatFramePose(
                localOrigin: pose.localOrigin,
                alpha: pose.alpha,
                flipX: pose.flipX,
                tiltDegrees: hypeTilt,
                bobOffsetY: hypeBob,
                scaleMultiplier: pose.scaleMultiplier,
                squashX: pose.squashX,
                squashY: pose.squashY,
                action: pose.action,
                fx: pose.fx,
                ghostFade: pose.ghostFade,
                hyperAura: true
            )
        }

        // 2. Playful: gentle cursor curiosity & polite scamper-away when user gets close!
        if personality == .playful && mode != .rooted && !buddyState.isUrgent && buddyState != .sleeping && !pose.ghostFade {
            if let cursor = cursorLocalPos,
               cursor.x >= 0, cursor.x <= paneSize.width,
               cursor.y >= 0, cursor.y <= paneSize.height {
                let cx = pos.x + petSize.width * 0.5
                let cy = pos.y + petSize.height * 0.5
                let dx = cursor.x - cx
                let dy = cursor.y - cy
                let dist = hypot(dx, dy)

                // Too close -> politely scamper away so it never blocks typing/clicks!
                if dist < 56 || playfulFleeTimer > 0 {
                    if dist < 56 {
                        playfulFleeTimer = max(playfulFleeTimer, 0.95)
                    }
                    let awayX = dist > 1 ? (-dx / dist) : (cx > paneSize.width * 0.5 ? -1 : 1)
                    let awayY = dist > 1 ? (-dy / dist) : 0.4
                    let fleeStep: CGFloat = 78.0 * CGFloat(dt)
                    let next = clampLocal(
                        NSPoint(x: pos.x + awayX * fleeStep, y: pos.y + awayY * fleeStep),
                        paneSize: paneSize,
                        petSize: petSize
                    )
                    pos = next
                    flipX = (awayX < 0)
                    return HabitatFramePose(
                        localOrigin: floorPoint(pos),
                        alpha: pose.alpha,
                        flipX: flipX,
                        tiltDegrees: awayX * -5.0,
                        bobOffsetY: CGFloat(abs(sin(simTime * 11.0))) * 3.0,
                        scaleMultiplier: pose.scaleMultiplier,
                        squashX: 0.96,
                        squashY: 1.05,
                        action: pose.action,
                        fx: pose.fx,
                        ghostFade: false,
                        hyperAura: false
                    )
                }

                // Curiosity band (72..245pt): gently turn toward mouse and drift softly closer (stopping >= 68pt away)
                if dist > 72 && dist < 245 && (action == .resting || action == .perching) {
                    let towardX = dx / dist
                    let towardY = dy / dist
                    let peekStep: CGFloat = 24.0 * CGFloat(dt)
                    let candidate = clampLocal(
                        NSPoint(
                            x: pos.x + towardX * peekStep,
                            y: (mode == .walker) ? pos.y : (pos.y + towardY * peekStep)
                        ),
                        paneSize: paneSize,
                        petSize: petSize
                    )
                    // Polite guardrail: only drift if not colliding deeply into dense text
                    if terrain?.collidesWithText(origin: candidate) != true {
                        pos = candidate
                    }
                    flipX = (dx < 0)
                    return HabitatFramePose(
                        localOrigin: floorPoint(pos),
                        alpha: pose.alpha,
                        flipX: flipX,
                        tiltDegrees: (dx < 0 ? -3.8 : 3.8),
                        bobOffsetY: pose.bobOffsetY,
                        scaleMultiplier: pose.scaleMultiplier,
                        squashX: pose.squashX,
                        squashY: pose.squashY,
                        action: pose.action,
                        fx: pose.fx,
                        ghostFade: false,
                        hyperAura: false
                    )
                }
            }
        }

        return pose
    }

    // MARK: - 1. WALKER (Walk / Run / Jump on Text Ledges, Cliff Hang & Drop!)

    private func stepWalker(dt: TimeInterval, home: NSPoint, buddyState: BuddyState, isHyper: Bool) -> HabitatFramePose {
        let isEnergetic = (buddyState == .working || buddyState == .subagentsRunning)
        let isSleeping = (buddyState == .sleeping)
        let floorY = max(72, min(home.y, paneSize.height - petSize.height - 40))
        let ledges = terrain?.ledges ?? []

        if landingSquashTimer > 0 {
            landingSquashTimer = max(0, landingSquashTimer - dt)
        }

        if isSleeping {
            action = .resting
            let settle = currentLedge(from: ledges).map { NSPoint(x: pos.x, y: $0.surfaceOriginY) } ?? NSPoint(x: pos.x, y: floorY)
            pos = lerpPoint(pos, clampLocal(settle, paneSize: paneSize, petSize: petSize), min(1, CGFloat(dt * 4)))
            return HabitatFramePose(
                localOrigin: floorPoint(pos),
                alpha: 1.0,
                flipX: flipX,
                tiltDegrees: 0,
                bobOffsetY: 0,
                scaleMultiplier: 1.0,
                action: .resting,
                fx: .none,
                ghostFade: false
            )
        }

        // Handle active airborne jump or cliff drop with real gravity!
        if action == .hopping || action == .ledgeDropping {
            vel.dy -= 540.0 * CGFloat(dt) // gravity pulls downward (AppKit Y decreases)
            pos.x += vel.dx * CGFloat(dt)
            pos.y += vel.dy * CGFloat(dt)
            pos.x = min(max(pos.x, 12), max(12, paneSize.width - petSize.width - 10))

            // Check landing on any lower ledge when descending.
            if vel.dy < 0 {
                if let landed = findLandingLedge(ledges: ledges, x: pos.x, prevY: pos.y - vel.dy * CGFloat(dt), curY: pos.y) {
                    pos.y = landed.surfaceOriginY
                    activeLedgeIndex = ledges.firstIndex(of: landed)
                    vel = .zero
                    action = isEnergetic ? .running : .walking
                    actionTimer = 0
                    stateDuration = 2.6 + Double(nextRandomUnit()) * 2.4
                    landingSquashTimer = 0.22
                } else if pos.y <= floorY {
                    pos.y = floorY
                    activeLedgeIndex = nil
                    vel = .zero
                    action = .walking
                    actionTimer = 0
                    stateDuration = 2.0 + Double(nextRandomUnit()) * 2.0
                    landingSquashTimer = 0.22
                }
            }

            let tilt: CGFloat = (vel.dy > 0) ? (flipX ? 8 : -8) : (flipX ? -10 : 10)
            let airStretch: CGFloat = min(0.14, abs(vel.dy) / 1400.0)
            return HabitatFramePose(
                localOrigin: floorPoint(pos),
                alpha: 1.0,
                flipX: flipX,
                tiltDegrees: tilt,
                bobOffsetY: 0,
                scaleMultiplier: 1.0,
                squashX: 1.0 - airStretch * 0.85,
                squashY: 1.0 + airStretch,
                action: action,
                fx: .none,
                ghostFade: false
            )
        }

        // Handle dramatic right-edge cliff hang!
        if action == .ledgeHanging {
            actionTimer += dt
            let kickTilt = 13.0 + sin(simTime * 14.0) * 3.5
            let kickBob = sin(simTime * 10.0) * 2.0
            if actionTimer >= stateDuration {
                // Launch off the right end of the text line into a parabolic cliff drop!
                action = .ledgeDropping
                actionTimer = 0
                vel = CGVector(dx: 58.0, dy: 135.0)
                flipX = false
                activeLedgeIndex = nil
            }
            return HabitatFramePose(
                localOrigin: floorPoint(pos),
                alpha: 1.0,
                flipX: false,
                tiltDegrees: kickTilt,
                bobOffsetY: kickBob,
                scaleMultiplier: 1.0,
                action: .ledgeHanging,
                fx: .ledgeGrip(phase: simTime),
                ghostFade: false
            )
        }

        // Select or validate a walkable TextLedge!
        var ledge: TextLedge?
        if let idx = activeLedgeIndex, idx >= 0, idx < ledges.count {
            ledge = ledges[idx]
        } else if !ledges.isEmpty {
            // Pick a spacious ledge near current Y (preferring upper/middle long lines!).
            let ranked = ledges.enumerated().sorted { a, b in
                let spanA = a.element.maxOriginX - a.element.minOriginX
                let spanB = b.element.maxOriginX - b.element.minOriginX
                return spanA > spanB
            }
            if let topChoice = ranked.first {
                activeLedgeIndex = topChoice.offset
                ledge = topChoice.element
                // Hop gracefully onto the chosen text ledge!
                let targetX = min(max(pos.x, topChoice.element.minOriginX), topChoice.element.maxOriginX)
                pos = lerpPoint(pos, NSPoint(x: targetX, y: topChoice.element.surfaceOriginY), min(1, CGFloat(dt * 8.0)))
            }
        }

        actionTimer += dt

        if let ld = ledge {
            // Smoothly snap vertical position to the text ledge surface.
            pos.y = lerpScalar(pos.y, ld.surfaceOriginY, min(1, CGFloat(dt * 12.0)))

            if action == .resting {
                if actionTimer >= stateDuration {
                    action = isEnergetic ? .running : .walking
                    actionTimer = 0
                    stateDuration = 2.8 + Double(nextRandomUnit()) * 3.0
                    patrolDir = (pos.x > (ld.minOriginX + ld.maxOriginX) * 0.5) ? -1 : 1
                }
            } else {
                let speedPt: CGFloat = moveRate(isEnergetic ? 56.0 : 32.0, isHyper: isHyper)
                action = isEnergetic ? .running : .walking
                pos.x += patrolDir * speedPt * CGFloat(dt)
                flipX = (patrolDir < 0)

                // Reached left edge of text line -> turn right!
                if pos.x <= ld.minOriginX {
                    pos.x = ld.minOriginX
                    patrolDir = 1
                    flipX = false
                }
                // Reached right cliff end of text line -> cliff hang OR leap off!
                let rightEdgeStop = min(ld.maxOriginX, max(ld.minOriginX, ld.cliffRightX - petSize.width * 0.42))
                if pos.x >= rightEdgeStop && patrolDir > 0 {
                    let roll = nextRandomUnit()
                    if ld.surfaceOriginY > floorY + 55 && roll < 0.48 {
                        // Dramatic ledge hang on the right cliff edge of the text!
                        pos.x = min(paneSize.width - petSize.width - 10, rightEdgeStop + 12)
                        pos.y = max(floorY, ld.surfaceOriginY - 14)
                        action = .ledgeHanging
                        actionTimer = 0
                        stateDuration = 1.15 + Double(nextRandomUnit()) * 0.55
                    } else if ld.surfaceOriginY > floorY + 55 && roll < 0.78 {
                        // Joyful leap right off the end of the text line!
                        action = .ledgeDropping
                        actionTimer = 0
                        vel = CGVector(dx: 72.0, dy: 165.0)
                        activeLedgeIndex = nil
                    } else {
                        pos.x = rightEdgeStop
                        patrolDir = -1
                        flipX = true
                    }
                } else if actionTimer >= stateDuration {
                    let roll = nextRandomUnit()
                    let jumpChance: CGFloat = (personality == .calm) ? 0.06 : 0.18
                    if roll < jumpChance {
                        // Occasional cheerful mid-line jump
                        action = .hopping
                        vel = CGVector(dx: patrolDir * 44.0, dy: 165.0)
                        actionTimer = 0
                    } else {
                        action = .resting
                        actionTimer = 0
                        stateDuration = dwell(isEnergetic ? (3.0 + Double(nextRandomUnit()) * 2.5) : (5.5 + Double(nextRandomUnit()) * 5.0))
                    }
                }
            }
        } else {
            // Open-floor patrol above the prompt box when screen has no elevated ledges yet.
            pos.y = lerpScalar(pos.y, floorY, min(1, CGFloat(dt * 6.0)))
            let minX = max(16, paneSize.width * 0.45)
            let maxX = max(minX, paneSize.width - petSize.width - 18)
            if action == .resting {
                if actionTimer >= stateDuration {
                    action = isEnergetic ? .running : .walking
                    actionTimer = 0
                    stateDuration = 2.0 + Double(nextRandomUnit()) * 1.8
                    patrolDir = (pos.x > (minX + maxX) * 0.5) ? -1 : 1
                }
            } else {
                let speedPt: CGFloat = moveRate(isEnergetic ? 50.0 : 28.0, isHyper: isHyper)
                pos.x += patrolDir * speedPt * CGFloat(dt)
                flipX = (patrolDir < 0)
                if pos.x <= minX { pos.x = minX; patrolDir = 1; flipX = false }
                if pos.x >= maxX { pos.x = maxX; patrolDir = -1; flipX = true }
                if actionTimer >= stateDuration {
                    action = .resting
                    actionTimer = 0
                    stateDuration = dwell(isEnergetic ? (3.5 + Double(nextRandomUnit()) * 2.5) : (6.0 + Double(nextRandomUnit()) * 5.0))
                }
            }
        }

        let strideFreq: Double = (action == .running) ? 12.0 : 7.5
        let isMoving = (action == .walking || action == .running)
        let strideSin = isMoving ? CGFloat(sin(simTime * strideFreq)) : 0
        // Grounded waddle stride (subtle footstep + gentle left-right rock) — no kangaroo hopping while walking!
        let bob: CGFloat = isMoving ? abs(strideSin) * ((action == .running) ? 1.5 : 0.8) : 0
        let waddleTilt: CGFloat = isMoving ? strideSin * ((action == .running) ? 4.2 : 2.8) : 0
        var sqX: CGFloat = 1.0 - abs(strideSin) * 0.025
        var sqY: CGFloat = 1.0 + abs(strideSin) * 0.025
        if landingSquashTimer > 0 {
            let k = CGFloat(min(1.0, landingSquashTimer / 0.22))
            sqX = 1.0 + 0.16 * k
            sqY = 1.0 - 0.14 * k
        }
        return HabitatFramePose(
            localOrigin: floorPoint(clampLocal(pos, paneSize: paneSize, petSize: petSize)),
            alpha: 1.0,
            flipX: flipX,
            tiltDegrees: waddleTilt,
            bobOffsetY: bob,
            scaleMultiplier: 1.0,
            squashX: sqX,
            squashY: sqY,
            action: action,
            fx: .none,
            ghostFade: false
        )
    }

    private func currentLedge(from ledges: [TextLedge]) -> TextLedge? {
        guard let idx = activeLedgeIndex, idx >= 0, idx < ledges.count else { return nil }
        return ledges[idx]
    }

    private func findLandingLedge(ledges: [TextLedge], x: CGFloat, prevY: CGFloat, curY: CGFloat) -> TextLedge? {
        for ld in ledges {
            if prevY >= ld.surfaceOriginY - 4 && curY <= ld.surfaceOriginY + 6 {
                if x >= ld.minOriginX - 18 && x <= ld.maxOriginX + 24 {
                    return ld
                }
            }
        }
        return nil
    }

    // MARK: - 2. FLIER (Serene Hovering / Aerial Glide + Calm Dwell & Text Perch)

    private func stepFlier(dt: TimeInterval, home: NSPoint, buddyState: BuddyState, isHyper: Bool) -> HabitatFramePose {
        let isEnergetic = (buddyState == .working || buddyState == .subagentsRunning)
        let pockets = terrain?.voidPockets ?? []
        let ledges = terrain?.ledges ?? []
        actionTimer += dt

        // 1. Calm perch on top of a text ledge for 5-9s (evades immediately if text encroaches).
        if action == .perching, let pt = perchTarget {
            pos = lerpPoint(pos, pt, min(1, CGFloat(dt * 5.0)))
            if actionTimer >= stateDuration || (terrain?.collidesWithText(origin: pos) == true) {
                action = .flying
                actionTimer = 0
                stateDuration = 6.0 + Double(nextRandomUnit()) * 4.0
                perchTarget = nil
                waypoint = pickClearWaypoint(pockets: pockets, fallback: home, avoidNear: pos)
            }
            return HabitatFramePose(
                localOrigin: floorPoint(clampLocal(pos, paneSize: paneSize, petSize: petSize)),
                alpha: 1.0,
                flipX: flipX,
                tiltDegrees: 0,
                bobOffsetY: 0,
                scaleMultiplier: 1.0,
                action: .perching,
                fx: .none,
                ghostFade: false
            )
        }

        // 2. Peaceful hover-dwell at a clear spot for 7-13s so it never distracts peripheral vision!
        if action == .resting {
            let encroached = terrain?.collidesWithText(origin: pos) == true
            if encroached || actionTimer >= stateDuration {
                action = .flying
                actionTimer = 0
                if !encroached && !isEnergetic && !ledges.isEmpty && nextRandomUnit() < 0.35 {
                    let idx = Int(nextRandomUnit() * CGFloat(ledges.count)) % ledges.count
                    let ld = ledges[idx]
                    let px = ld.minOriginX + (ld.maxOriginX - ld.minOriginX) * (0.25 + nextRandomUnit() * 0.5)
                    perchTarget = NSPoint(x: px, y: ld.surfaceOriginY)
                    action = .perching
                    stateDuration = 5.5 + Double(nextRandomUnit()) * 4.0
                } else {
                    waypoint = pickClearWaypoint(pockets: pockets, fallback: home, avoidNear: pos)
                }
            }
            let gentleHover = sin(simTime * (isEnergetic ? 2.6 : 1.7)) * 2.4
            return HabitatFramePose(
                localOrigin: floorPoint(clampLocal(pos, paneSize: paneSize, petSize: petSize)),
                alpha: 1.0,
                flipX: flipX,
                tiltDegrees: 0,
                bobOffsetY: gentleHover,
                scaleMultiplier: 1.0,
                action: .resting,
                fx: .none,
                ghostFade: false
            )
        }

        // 3. Gentle drift to the next clear hovering pocket (slow, soothing glide).
        action = .flying
        if waypoint == nil || (terrain?.collidesWithText(origin: waypoint!) == true) {
            waypoint = pickClearWaypoint(pockets: pockets, fallback: home, avoidNear: pos)
        }
        if let wp = waypoint, hypot(wp.x - pos.x, wp.y - pos.y) < 16 {
            vel = .zero
            action = .resting
            actionTimer = 0
            stateDuration = dwell(isEnergetic ? (4.5 + Double(nextRandomUnit()) * 3.5) : (7.5 + Double(nextRandomUnit()) * 6.0))
            return HabitatFramePose(
                localOrigin: floorPoint(clampLocal(pos, paneSize: paneSize, petSize: petSize)),
                alpha: 1.0,
                flipX: flipX,
                tiltDegrees: 0,
                bobOffsetY: sin(simTime * 1.7) * 2.4,
                scaleMultiplier: 1.0,
                action: .resting,
                fx: .none,
                ghostFade: false
            )
        }

        let target = waypoint ?? home
        let dx = target.x - pos.x
        let dy = target.y - pos.y
        let dist = max(1, hypot(dx, dy))
        let cruiseSpeed: CGFloat = moveRate(isEnergetic ? 46.0 : 28.0, isHyper: isHyper)
        let desiredVX = (dx / dist) * cruiseSpeed
        let desiredVY = (dy / dist) * cruiseSpeed
        vel.dx = lerpScalar(vel.dx, desiredVX, min(1, CGFloat(dt * 2.6)))
        vel.dy = lerpScalar(vel.dy, desiredVY, min(1, CGFloat(dt * 2.6)))
        pos.x += vel.dx * CGFloat(dt)
        pos.y += vel.dy * CGFloat(dt)
        pos = clampLocal(pos, paneSize: paneSize, petSize: petSize)

        if abs(vel.dx) > 5 { flipX = (vel.dx < 0) }
        let bank = min(6, max(-6, -vel.dx * 0.10))
        let wingBob = sin(simTime * (isEnergetic ? 3.2 : 2.1)) * 2.8

        return HabitatFramePose(
            localOrigin: floorPoint(pos),
            alpha: 1.0,
            flipX: flipX,
            tiltDegrees: bank,
            bobOffsetY: wingBob,
            scaleMultiplier: 1.0,
            action: .flying,
            fx: .none,
            ghostFade: false
        )
    }

    // MARK: - 3. SWIMMER (Terminal as Ocean / River — Serene Aquatic Cruise + Calm Float)

    private func stepSwimmer(dt: TimeInterval, home: NSPoint, buddyState: BuddyState, isHyper: Bool) -> HabitatFramePose {
        let isEnergetic = (buddyState == .working || buddyState == .subagentsRunning)
        let pockets = terrain?.voidPockets ?? []
        actionTimer += dt

        if action == .resting {
            let encroached = terrain?.collidesWithText(origin: pos) == true
            if encroached || actionTimer >= stateDuration {
                action = .swimming
                actionTimer = 0
                waypoint = pickClearWaypoint(pockets: pockets, fallback: home, avoidNear: pos)
            }
            return HabitatFramePose(
                localOrigin: floorPoint(clampLocal(pos, paneSize: paneSize, petSize: petSize)),
                alpha: 0.96,
                flipX: flipX,
                tiltDegrees: 0,
                bobOffsetY: sin(simTime * 1.5) * 3.0,
                scaleMultiplier: 1.0,
                action: .resting,
                fx: .bubbles(phase: simTime * 0.6),
                ghostFade: false
            )
        }

        action = .swimming
        if waypoint == nil || (terrain?.collidesWithText(origin: waypoint!) == true) {
            waypoint = pickClearWaypoint(pockets: pockets, fallback: home, avoidNear: pos)
        }
        if let wp = waypoint, hypot(wp.x - pos.x, wp.y - pos.y) < 20 {
            vel = .zero
            action = .resting
            actionTimer = 0
            stateDuration = dwell(isEnergetic ? (4.0 + Double(nextRandomUnit()) * 3.0) : (6.5 + Double(nextRandomUnit()) * 5.0))
        }

        let target = waypoint ?? home
        let dx = target.x - pos.x
        let dy = target.y - pos.y
        let dist = max(1, hypot(dx, dy))
        let swimSpeed: CGFloat = moveRate(isEnergetic ? 44.0 : 24.0, isHyper: isHyper)
        let desiredVX = (dx / dist) * swimSpeed
        let desiredVY = (dy / dist) * swimSpeed + CGFloat(cos(simTime * 1.5)) * 7.0
        vel.dx = lerpScalar(vel.dx, desiredVX, min(1, CGFloat(dt * 2.0)))
        vel.dy = lerpScalar(vel.dy, desiredVY, min(1, CGFloat(dt * 2.0)))
        pos.x += vel.dx * CGFloat(dt)
        pos.y += vel.dy * CGFloat(dt)
        pos = clampLocal(pos, paneSize: paneSize, petSize: petSize)

        if abs(vel.dx) > 4 { flipX = (vel.dx < 0) }
        let pitch = min(8, max(-8, vel.dy * 0.14 * (flipX ? -1 : 1)))
        let waveBob = sin(simTime * 1.7) * 3.5

        return HabitatFramePose(
            localOrigin: floorPoint(pos),
            alpha: 0.96,
            flipX: flipX,
            tiltDegrees: pitch,
            bobOffsetY: waveBob,
            scaleMultiplier: 1.0,
            action: .swimming,
            fx: .bubbles(phase: simTime * 0.7),
            ghostFade: false
        )
    }

    // MARK: - 4. PHASER (Ghost / Psychic / Cyber Blink Teleport & Phase Cloak!)

    private func stepPhaser(dt: TimeInterval, home: NSPoint, buddyState: BuddyState) -> HabitatFramePose {
        let isEnergetic = (buddyState == .working || buddyState == .subagentsRunning)
        let pockets = terrain?.voidPockets ?? []
        actionTimer += dt

        let collidingNow = terrain?.collidesWithText(origin: pos) == true

        if action == .phasingOut {
            phaseProgress = min(1.0, phaseProgress + CGFloat(dt / 0.36))
            let alpha = max(0.04, 1.0 - phaseProgress)
            if phaseProgress >= 1.0 {
                if let dest = phaseTarget {
                    pos = clampLocal(dest, paneSize: paneSize, petSize: petSize)
                }
                phaseProgress = 0
                action = .phasingIn
            }
            return HabitatFramePose(
                localOrigin: floorPoint(pos),
                alpha: alpha,
                flipX: flipX,
                tiltDegrees: 0,
                bobOffsetY: sin(simTime * 5.0) * 3.0,
                scaleMultiplier: 1.0,
                action: .phasingOut,
                fx: .glitchScan(intensity: 1.0 - alpha + 0.3, phase: simTime),
                ghostFade: false
            )
        }

        if action == .phasingIn {
            phaseProgress = min(1.0, phaseProgress + CGFloat(dt / 0.36))
            let alpha = min(1.0, max(0.08, phaseProgress))
            if phaseProgress >= 1.0 {
                phaseProgress = 0
                action = .resting
                actionTimer = 0
                stateDuration = dwell(isEnergetic ? (6.5 + Double(nextRandomUnit()) * 4.5) : (10.5 + Double(nextRandomUnit()) * 6.0))
            }
            return HabitatFramePose(
                localOrigin: floorPoint(pos),
                alpha: alpha,
                flipX: flipX,
                tiltDegrees: 0,
                bobOffsetY: sin(simTime * 2.6) * 2.5,
                scaleMultiplier: 1.0,
                action: .phasingIn,
                fx: .glitchScan(intensity: 1.0 - alpha + 0.2, phase: simTime),
                ghostFade: false
            )
        }

        // Trigger blink teleport if text encroaches OR periodic cyber-phase patrol timer fires!
        if collidingNow || actionTimer >= stateDuration {
            let dest = pickClearWaypoint(pockets: pockets, fallback: home, avoidNear: pos)
            if hypot(dest.x - pos.x, dest.y - pos.y) > 28 || collidingNow {
                phaseTarget = dest
                phaseProgress = 0
                action = .phasingOut
                flipX = (dest.x < pos.x)
            } else {
                actionTimer = 0
                stateDuration = 9.0 + Double(nextRandomUnit()) * 5.0
            }
        }

        let levitate = sin(simTime * 1.6) * 3.0
        let shimmerAlpha: CGFloat = collidingNow ? 0.28 : (0.90 + CGFloat(sin(simTime * 1.9)) * 0.10)
        return HabitatFramePose(
            localOrigin: floorPoint(clampLocal(pos, paneSize: paneSize, petSize: petSize)),
            alpha: shimmerAlpha,
            flipX: flipX,
            tiltDegrees: 0,
            bobOffsetY: levitate,
            scaleMultiplier: 1.0,
            action: collidingNow ? .cloaked : .resting,
            fx: collidingNow ? .glitchScan(intensity: 0.45, phase: simTime) : .none,
            ghostFade: collidingNow
        )
    }

    // MARK: - 5. ROOTED (Non-Walking Plant Anchoring & Growing Along Terminal Edge!)

    private func stepRooted(
        dt: TimeInterval,
        home: NSPoint,
        buddyState: BuddyState,
        level: Int,
        stageNum: Int
    ) -> HabitatFramePose {
        action = .rootedGrowing
        let anchor = terrain?.rootAnchorOrigin ?? NSPoint(x: max(12, paneSize.width - petSize.width - 14), y: home.y)
        pos = lerpPoint(pos, clampLocal(anchor, paneSize: paneSize, petSize: petSize), min(1, CGFloat(dt * 4.5)))

        let isBlooming = (buddyState == .working || buddyState == .subagentsRunning || buddyState == .thinking)
        let vitality = min(5, max(1, stageNum + (level >= 15 ? 2 : (level >= 5 ? 1 : 0))))
        let sway = sin(simTime * (isBlooming ? 2.6 : 1.5)) * (isBlooming ? 3.5 : 2.0)
        // Grows visibly fuller with stage/level & live coding energy!
        let baseGrowth: CGFloat = 0.94 + CGFloat(vitality - 1) * 0.045
        let bloomPulse: CGFloat = isBlooming ? CGFloat(sin(simTime * 3.8)) * 0.03 : 0

        return HabitatFramePose(
            localOrigin: floorPoint(pos),
            alpha: 1.0,
            flipX: false,
            tiltDegrees: sway,
            bobOffsetY: 0,
            scaleMultiplier: min(1.16, baseGrowth + bloomPulse),
            action: .rootedGrowing,
            fx: .rootsAndBloom(vitality: vitality, blooming: isBlooming, phase: simTime),
            ghostFade: false
        )
    }

    // MARK: - Geometry Helpers

    private func pickClearWaypoint(pockets: [VoidPocket], fallback: NSPoint, avoidNear: NSPoint) -> NSPoint {
        guard !pockets.isEmpty else {
            let minX = max(16, paneSize.width * 0.35)
            let maxX = max(minX, paneSize.width - petSize.width - 16)
            let minY: CGFloat = 80
            let maxY = max(minY, paneSize.height - petSize.height - 48)
            return NSPoint(
                x: minX + (maxX - minX) * nextRandomUnit(),
                y: minY + (maxY - minY) * nextRandomUnit()
            )
        }
        // Pick among the top 6 roomiest clear pockets, preferring one further from current position for lively motion.
        let topN = min(pockets.count, 6)
        var bestPt = pockets[0].centerOrigin
        var bestScore: CGFloat = -1
        for i in 0..<topN {
            let rect = pockets[i].safeOriginRect
            let candidate = NSPoint(
                x: rect.minX + rect.width * (0.15 + nextRandomUnit() * 0.7),
                y: rect.minY + rect.height * (0.15 + nextRandomUnit() * 0.7)
            )
            let dist = hypot(candidate.x - avoidNear.x, candidate.y - avoidNear.y)
            let score = dist + pockets[i].area * 0.02 + nextRandomUnit() * 80
            if score > bestScore {
                bestScore = score
                bestPt = candidate
            }
        }
        return clampLocal(bestPt, paneSize: paneSize, petSize: petSize)
    }

    private func clampLocal(_ pt: NSPoint, paneSize: CGSize, petSize: CGSize) -> NSPoint {
        let minX: CGFloat = 12
        let maxX = max(minX, paneSize.width - petSize.width - 8)
        let minY: CGFloat = 20
        let maxY = max(minY, paneSize.height - petSize.height - 34)
        return NSPoint(
            x: min(max(pt.x, minX), maxX),
            y: min(max(pt.y, minY), maxY)
        )
    }

    private func lerpScalar(_ a: CGFloat, _ b: CGFloat, _ t: CGFloat) -> CGFloat {
        a + (b - a) * t
    }

    private func lerpPoint(_ a: NSPoint, _ b: NSPoint, _ t: CGFloat) -> NSPoint {
        NSPoint(x: lerpScalar(a.x, b.x, t), y: lerpScalar(a.y, b.y, t))
    }

    private func floorPoint(_ p: NSPoint) -> NSPoint {
        NSPoint(x: floor(p.x), y: floor(p.y))
    }
}
