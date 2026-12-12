import AppKit
import Foundation
import UniformTypeIdentifiers

// MARK: - Drag-and-Drop Image Zone

@MainActor
private final class ForgeDropZoneView: NSView {
    var onFilePicked: ((URL) -> Void)?
    var placeholderText: String = "拖入 PNG / JPG 图片或 1×4 横向精灵表到这里\n或点击选择本地文件" {
        didSet { label.stringValue = placeholderText }
    }

    private var isDragHighlight = false {
        didSet { needsDisplay = true }
    }
    private let thumbView = NSImageView()
    private let label = NSTextField(wrappingLabelWithString: "")
    private let subLabel = NSTextField(labelWithString: "")
    private(set) var selectedURL: URL?

    override init(frame frameRect: NSRect) {
        super.init(frame: frameRect)
        wantsLayer = true
        registerForDraggedTypes([.fileURL])

        thumbView.imageScaling = .scaleProportionallyUpOrDown
        thumbView.imageAlignment = .alignCenter
        thumbView.translatesAutoresizingMaskIntoConstraints = false
        thumbView.isHidden = true

        label.alignment = .center
        label.font = NSFont.systemFont(ofSize: 12.5, weight: .medium)
        label.textColor = NSColor(srgbRed: 0.78, green: 0.87, blue: 0.96, alpha: 0.95)
        label.translatesAutoresizingMaskIntoConstraints = false

        subLabel.alignment = .center
        subLabel.font = NSFont.monospacedSystemFont(ofSize: 10.5, weight: .regular)
        subLabel.textColor = NSColor(srgbRed: 0.45, green: 0.86, blue: 0.78, alpha: 0.90)
        subLabel.translatesAutoresizingMaskIntoConstraints = false
        subLabel.isHidden = true

        addSubview(thumbView)
        addSubview(label)
        addSubview(subLabel)

        NSLayoutConstraint.activate([
            thumbView.topAnchor.constraint(equalTo: topAnchor, constant: 10),
            thumbView.centerXAnchor.constraint(equalTo: centerXAnchor),
            thumbView.widthAnchor.constraint(lessThanOrEqualTo: widthAnchor, constant: -24),
            thumbView.heightAnchor.constraint(equalToConstant: 74),

            label.centerXAnchor.constraint(equalTo: centerXAnchor),
            label.centerYAnchor.constraint(equalTo: centerYAnchor),
            label.widthAnchor.constraint(lessThanOrEqualTo: widthAnchor, constant: -28),

            subLabel.bottomAnchor.constraint(equalTo: bottomAnchor, constant: -8),
            subLabel.centerXAnchor.constraint(equalTo: centerXAnchor),
            subLabel.widthAnchor.constraint(lessThanOrEqualTo: widthAnchor, constant: -24),
        ])
    }

    required init?(coder: NSCoder) { fatalError() }

    func setFile(_ url: URL?) {
        selectedURL = url
        if let u = url, let img = NSImage(contentsOf: u) {
            thumbView.image = img
            thumbView.isHidden = false
            label.isHidden = true
            let w = Int(img.size.width)
            let h = Int(img.size.height)
            subLabel.stringValue = "✓ \(u.lastPathComponent)  (\(w)×\(h))"
            subLabel.isHidden = false
        } else {
            thumbView.image = nil
            thumbView.isHidden = true
            label.isHidden = false
            subLabel.isHidden = true
        }
        needsDisplay = true
    }

    override func draw(_ dirtyRect: NSRect) {
        guard let ctx = NSGraphicsContext.current?.cgContext else { return }
        let rect = bounds.insetBy(dx: 2, dy: 2)
        let path = NSBezierPath(roundedRect: rect, xRadius: 10, yRadius: 10)
        let bg = isDragHighlight
            ? NSColor(srgbRed: 0.10, green: 0.24, blue: 0.26, alpha: 0.92)
            : NSColor(srgbRed: 0.08, green: 0.11, blue: 0.17, alpha: 0.92)
        bg.setFill()
        path.fill()

        let stroke = isDragHighlight
            ? NSColor(srgbRed: 0.30, green: 0.92, blue: 0.80, alpha: 1.0)
            : (selectedURL != nil
                ? NSColor(srgbRed: 0.30, green: 0.85, blue: 0.74, alpha: 0.85)
                : NSColor(srgbRed: 0.32, green: 0.45, blue: 0.64, alpha: 0.75))
        stroke.setStroke()
        path.lineWidth = isDragHighlight ? 2.2 : 1.5
        let dash: [CGFloat] = [6, 4]
        path.setLineDash(dash, count: 2, phase: 0)
        path.stroke()
        _ = ctx
    }

    override func mouseUp(with event: NSEvent) {
        let panel = NSOpenPanel()
        panel.canChooseFiles = true
        panel.canChooseDirectories = false
        panel.allowsMultipleSelection = false
        panel.allowedContentTypes = [.png, .jpeg, .webP]
        if panel.runModal() == .OK, let url = panel.url {
            setFile(url)
            onFilePicked?(url)
        }
    }

    override func draggingEntered(_ sender: NSDraggingInfo) -> NSDragOperation {
        if extractImageURL(from: sender) != nil {
            isDragHighlight = true
            return .copy
        }
        return []
    }

    override func draggingExited(_ sender: NSDraggingInfo?) {
        isDragHighlight = false
    }

    override func performDragOperation(_ sender: NSDraggingInfo) -> Bool {
        isDragHighlight = false
        guard let url = extractImageURL(from: sender) else { return false }
        setFile(url)
        onFilePicked?(url)
        return true
    }

    private func extractImageURL(from info: NSDraggingInfo) -> URL? {
        guard let items = info.draggingPasteboard.readObjects(forClasses: [NSURL.self], options: [
            .urlReadingFileURLsOnly: true
        ]) as? [URL] else { return nil }
        for u in items {
            let ext = u.pathExtension.lowercased()
            if ["png", "jpg", "jpeg", "webp"].contains(ext) {
                return u
            }
        }
        return nil
    }
}

// MARK: - Native macOS Forge Workshop Window

@MainActor
final class ForgeWorkshopWindowController: NSWindowController {
    var onForgeCompleted: ((String, Bool) -> Void)?
    private var uiLocale: UILocale = .zh
    private var isRunning = false

    // Shared header & tabs
    private let tabControl = NSSegmentedControl(labels: ["🖼 拖图 / 精灵表铸造", "✨ BYOK AI 一句话造兽"], trackingMode: .selectOne, target: nil, action: nil)
    private let pngContainer = NSView()
    private let aiContainer = NSView()

    // Tab 1: Drop PNG controls
    private let dropZone = ForgeDropZoneView()
    private let stage2Btn = NSButton(title: "+ Stage 2 进化图 (可选)", target: nil, action: nil)
    private let stage3Btn = NSButton(title: "+ Stage 3 究极图 (可选)", target: nil, action: nil)
    private var stage2URL: URL?
    private var stage3URL: URL?

    private let pngTitleField = NSTextField(string: "")
    private let pngSlugField = NSTextField(string: "")
    private let pngElementPop = NSPopUpButton()
    private let pngLocoPop = NSPopUpButton()
    private let pngFramesPop = NSPopUpButton()
    private let pngSizePop = NSPopUpButton()
    private let pngForgeEquipBtn = NSButton(title: "⚡ 铸造并设为伴侣", target: nil, action: nil)
    private let pngForgeOnlyBtn = NSButton(title: "📦 仅登记图鉴", target: nil, action: nil)

    // Tab 2: BYOK AI Forge controls
    private let aiStatusLabel = NSTextField(wrappingLabelWithString: "正在读取 BYOK 配置...")
    private let aiProviderPop = NSPopUpButton()
    private let aiModelField = NSTextField(string: "gemini-nano-banana-3")
    private let aiHandleField = NSTextField(string: "")
    private let aiKeyField = NSSecureTextField(string: "")
    private let aiSaveBYOKBtn = NSButton(title: "🔐 保存配置 & 钥匙串", target: nil, action: nil)

    private let aiPromptField = NSTextField(string: "")
    private let aiTitleField = NSTextField(string: "")
    private let aiElementPop = NSPopUpButton()
    private let aiLocoPop = NSPopUpButton()
    private let aiModePop = NSPopUpButton()
    private let aiStagesPop = NSPopUpButton()
    private let aiForgeBtn = NSButton(title: "✨ AI 铸造 4 帧并装备", target: nil, action: nil)

    // Shared footer progress & log
    private let spinner = NSProgressIndicator()
    private let logView = NSTextView()

    private let elementOptions: [(slug: String, label: String)] = [
        ("cosmic", "星 / Cosmic"),
        ("flame", "火 / Flame"),
        ("grass", "草 / Grass"),
        ("aqua", "水 / Aqua"),
        ("volt", "电 / Volt"),
        ("cyber", "机 / Cyber"),
        ("shadow", "暗 / Shadow"),
        ("light", "光 / Light"),
    ]
    private let locoOptions: [(slug: String, label: String)] = [
        ("walker", "🐾 陆行 / Walker"),
        ("flier", "🪽 飞行 / Flier"),
        ("swimmer", "🫧 游弋 / Swimmer"),
        ("phaser", "⚡ 跃迁 / Phaser"),
        ("rooted", "🌿 扎根 / Rooted"),
    ]
    private let providerOptions: [(slug: String, defaultModel: String, label: String)] = [
        ("gemini", "gemini-nano-banana-3", "Gemini (推荐 · Nano Banana 3 真透明底)"),
        ("openai", "gpt-image-1", "OpenAI (gpt-image-1)"),
        ("openrouter", "google/gemini-2.5-flash-image", "OpenRouter (多模型聚合)"),
        ("custom", "gpt-image-1", "Custom / Flux OpenAI 兼容网关"),
    ]

    init(locale: UILocale) {
        self.uiLocale = locale
        let win = NSWindow(
            contentRect: NSRect(x: 0, y: 0, width: 540, height: 630),
            styleMask: [.titled, .closable, .miniaturizable],
            backing: .buffered,
            defer: false
        )
        win.title = locale == .en ? "Hexmoss Forge Workshop" : "✦ Hexmoss 创意工坊 — 拖图铸造 & BYOK AI 造兽"
        win.appearance = NSAppearance(named: .darkAqua)
        win.backgroundColor = NSColor(srgbRed: 0.055, green: 0.075, blue: 0.115, alpha: 1.0)
        win.isReleasedWhenClosed = false
        win.center()
        super.init(window: win)
        buildUI()
        refreshBYOKStatus()
    }

    required init?(coder: NSCoder) { fatalError() }

    func showWorkshop(locale: UILocale) {
        uiLocale = locale
        window?.title = locale == .en ? "Hexmoss Forge Workshop" : "✦ Hexmoss 创意工坊 — 拖图铸造 & BYOK AI 造兽"
        refreshBYOKStatus()
        NSApp.activate(ignoringOtherApps: true)
        window?.makeKeyAndOrderFront(nil)
    }

    private func t(_ zh: String, _ en: String) -> String {
        uiLocale == .en ? en : zh
    }

    private func buildUI() {
        guard let root = window?.contentView else { return }

        let header = NSTextField(labelWithString: "✦ HEXMOSS FORGE  │  32×32 像素创意工坊")
        header.font = NSFont.monospacedSystemFont(ofSize: 13.5, weight: .bold)
        header.textColor = NSColor(srgbRed: 0.30, green: 0.90, blue: 0.78, alpha: 1.0)
        header.translatesAutoresizingMaskIntoConstraints = false

        tabControl.selectedSegment = 0
        tabControl.target = self
        tabControl.action = #selector(tabChanged)
        tabControl.translatesAutoresizingMaskIntoConstraints = false

        pngContainer.translatesAutoresizingMaskIntoConstraints = false
        aiContainer.translatesAutoresizingMaskIntoConstraints = false
        aiContainer.isHidden = true

        // Footer log box
        spinner.style = .spinning
        spinner.controlSize = .small
        spinner.isDisplayedWhenStopped = false
        spinner.translatesAutoresizingMaskIntoConstraints = false

        let logScroll = NSScrollView()
        logScroll.hasVerticalScroller = true
        logScroll.borderType = .bezelBorder
        logScroll.drawsBackground = true
        logScroll.backgroundColor = NSColor(srgbRed: 0.04, green: 0.055, blue: 0.09, alpha: 1.0)
        logScroll.translatesAutoresizingMaskIntoConstraints = false

        logView.isEditable = false
        logView.isSelectable = true
        logView.font = NSFont.monospacedSystemFont(ofSize: 10.5, weight: .regular)
        logView.textColor = NSColor(srgbRed: 0.74, green: 0.85, blue: 0.94, alpha: 0.95)
        logView.backgroundColor = NSColor(srgbRed: 0.04, green: 0.055, blue: 0.09, alpha: 1.0)
        logView.string = "▸ 就绪：拖入任意 PNG/JPG 图片或 1×4 精灵表，或切到 BYOK 标签用自己的 API-KEY 一句话造兽。\n"
        logScroll.documentView = logView

        root.addSubview(header)
        root.addSubview(tabControl)
        root.addSubview(pngContainer)
        root.addSubview(aiContainer)
        root.addSubview(spinner)
        root.addSubview(logScroll)

        NSLayoutConstraint.activate([
            header.topAnchor.constraint(equalTo: root.topAnchor, constant: 14),
            header.leadingAnchor.constraint(equalTo: root.leadingAnchor, constant: 18),

            tabControl.topAnchor.constraint(equalTo: header.bottomAnchor, constant: 10),
            tabControl.leadingAnchor.constraint(equalTo: root.leadingAnchor, constant: 18),
            tabControl.trailingAnchor.constraint(equalTo: root.trailingAnchor, constant: -18),

            pngContainer.topAnchor.constraint(equalTo: tabControl.bottomAnchor, constant: 12),
            pngContainer.leadingAnchor.constraint(equalTo: root.leadingAnchor, constant: 18),
            pngContainer.trailingAnchor.constraint(equalTo: root.trailingAnchor, constant: -18),
            pngContainer.bottomAnchor.constraint(equalTo: logScroll.topAnchor, constant: -12),

            aiContainer.topAnchor.constraint(equalTo: tabControl.bottomAnchor, constant: 12),
            aiContainer.leadingAnchor.constraint(equalTo: root.leadingAnchor, constant: 18),
            aiContainer.trailingAnchor.constraint(equalTo: root.trailingAnchor, constant: -18),
            aiContainer.bottomAnchor.constraint(equalTo: logScroll.topAnchor, constant: -12),

            spinner.trailingAnchor.constraint(equalTo: root.trailingAnchor, constant: -18),
            spinner.centerYAnchor.constraint(equalTo: header.centerYAnchor),

            logScroll.leadingAnchor.constraint(equalTo: root.leadingAnchor, constant: 18),
            logScroll.trailingAnchor.constraint(equalTo: root.trailingAnchor, constant: -18),
            logScroll.bottomAnchor.constraint(equalTo: root.bottomAnchor, constant: -14),
            logScroll.heightAnchor.constraint(equalToConstant: 112),
        ])

        buildPNGTab()
        buildAITab()
    }

    private func buildPNGTab() {
        dropZone.translatesAutoresizingMaskIntoConstraints = false
        dropZone.placeholderText = "拖入 PNG / JPG 图片或 1×4 横向像素精灵表到这里\n（或点击选择文件 · 自动识别 4 帧精灵表与去背）"
        dropZone.onFilePicked = { [weak self] url in
            guard let self = self else { return }
            let stem = url.deletingPathExtension().lastPathComponent
            if self.pngSlugField.stringValue.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                self.pngSlugField.stringValue = Self.cleanSlug(stem)
            }
            if self.pngTitleField.stringValue.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                self.pngTitleField.stringValue = stem
            }
            // Auto-detect 1x4 horizontal sprite strip by aspect ratio!
            if let img = NSImage(contentsOf: url), img.size.height > 0 {
                let ratio = img.size.width / img.size.height
                if ratio >= 1.65 {
                    self.pngFramesPop.selectItem(at: 0) // 4-frame strip
                    self.appendLog("▸ 检测到宽画幅 (\(Int(img.size.width))×\(Int(img.size.height)))，已自动选为「4 帧横向精灵表」。")
                } else {
                    self.pngFramesPop.selectItem(at: 1) // single static image
                }
            }
        }

        stage2Btn.bezelStyle = .rounded
        stage2Btn.target = self
        stage2Btn.action = #selector(pickStage2Image)
        stage3Btn.bezelStyle = .rounded
        stage3Btn.target = self
        stage3Btn.action = #selector(pickStage3Image)

        let stageRow = NSStackView(views: [stage2Btn, stage3Btn])
        stageRow.orientation = .horizontal
        stageRow.distribution = .fillEqually
        stageRow.spacing = 10
        stageRow.translatesAutoresizingMaskIntoConstraints = false

        pngTitleField.placeholderString = "展示名称（如：霓虹纸鹤 / CyberCrane）"
        pngSlugField.placeholderString = "英文代号（如：cyber_crane，留空自动生成）"

        for e in elementOptions { pngElementPop.addItem(withTitle: e.label) }
        for l in locoOptions { pngLocoPop.addItem(withTitle: l.label) }
        pngFramesPop.addItems(withTitles: ["4 帧横向精灵表 (--frames 4)", "单张静态图片 (--frames 1)"])
        pngSizePop.addItems(withTitles: ["32×32 px (推荐高清 Q 版)", "24×24 px (经典小巧)"])

        let formGrid = NSGridView(views: [
            [makeLabel("名称 Name"), pngTitleField],
            [makeLabel("代号 Slug"), pngSlugField],
            [makeLabel("属性 Element"), pngElementPop],
            [makeLabel("生态 Habitat"), pngLocoPop],
            [makeLabel("帧切分 Frames"), pngFramesPop],
            [makeLabel("画幅 Canvas"), pngSizePop],
        ])
        formGrid.rowSpacing = 8
        formGrid.columnSpacing = 10
        formGrid.column(at: 0).xPlacement = .trailing
        formGrid.translatesAutoresizingMaskIntoConstraints = false

        pngForgeEquipBtn.bezelStyle = .rounded
        pngForgeEquipBtn.keyEquivalent = "\r"
        pngForgeEquipBtn.contentTintColor = NSColor(srgbRed: 0.25, green: 0.88, blue: 0.76, alpha: 1.0)
        pngForgeEquipBtn.target = self
        pngForgeEquipBtn.action = #selector(runPNGForgeAndEquip)

        pngForgeOnlyBtn.bezelStyle = .rounded
        pngForgeOnlyBtn.target = self
        pngForgeOnlyBtn.action = #selector(runPNGForgeOnly)

        let btnRow = NSStackView(views: [pngForgeOnlyBtn, pngForgeEquipBtn])
        btnRow.orientation = .horizontal
        btnRow.distribution = .fillEqually
        btnRow.spacing = 10
        btnRow.translatesAutoresizingMaskIntoConstraints = false

        pngContainer.addSubview(dropZone)
        pngContainer.addSubview(stageRow)
        pngContainer.addSubview(formGrid)
        pngContainer.addSubview(btnRow)

        NSLayoutConstraint.activate([
            dropZone.topAnchor.constraint(equalTo: pngContainer.topAnchor),
            dropZone.leadingAnchor.constraint(equalTo: pngContainer.leadingAnchor),
            dropZone.trailingAnchor.constraint(equalTo: pngContainer.trailingAnchor),
            dropZone.heightAnchor.constraint(equalToConstant: 118),

            stageRow.topAnchor.constraint(equalTo: dropZone.bottomAnchor, constant: 8),
            stageRow.leadingAnchor.constraint(equalTo: pngContainer.leadingAnchor),
            stageRow.trailingAnchor.constraint(equalTo: pngContainer.trailingAnchor),

            formGrid.topAnchor.constraint(equalTo: stageRow.bottomAnchor, constant: 12),
            formGrid.leadingAnchor.constraint(equalTo: pngContainer.leadingAnchor),
            formGrid.trailingAnchor.constraint(equalTo: pngContainer.trailingAnchor),

            btnRow.bottomAnchor.constraint(equalTo: pngContainer.bottomAnchor),
            btnRow.leadingAnchor.constraint(equalTo: pngContainer.leadingAnchor),
            btnRow.trailingAnchor.constraint(equalTo: pngContainer.trailingAnchor),
            btnRow.heightAnchor.constraint(equalToConstant: 32),
        ])
    }

    private func buildAITab() {
        aiStatusLabel.font = NSFont.monospacedSystemFont(ofSize: 10.5, weight: .medium)
        aiStatusLabel.textColor = NSColor(srgbRed: 0.56, green: 0.90, blue: 0.82, alpha: 0.95)
        aiStatusLabel.translatesAutoresizingMaskIntoConstraints = false

        for p in providerOptions { aiProviderPop.addItem(withTitle: p.label) }
        aiProviderPop.target = self
        aiProviderPop.action = #selector(aiProviderChanged)

        aiModelField.placeholderString = "例如 gemini-nano-banana-3 / gemini-3.1-flash-image / gpt-image-1"
        aiHandleField.placeholderString = "创作者署名（如 @yourname）"
        aiKeyField.placeholderString = "粘贴 API-KEY（安全存入 macOS 钥匙串，不写明文）"

        aiSaveBYOKBtn.bezelStyle = .rounded
        aiSaveBYOKBtn.target = self
        aiSaveBYOKBtn.action = #selector(saveBYOKConfigAction)

        let byokGrid = NSGridView(views: [
            [makeLabel("生图服务 Provider"), aiProviderPop],
            [makeLabel("生图模型 Model"), aiModelField],
            [makeLabel("创作者 Handle"), aiHandleField],
            [makeLabel("API Key (钥匙串)"), aiKeyField],
        ])
        byokGrid.rowSpacing = 6
        byokGrid.columnSpacing = 10
        byokGrid.column(at: 0).xPlacement = .trailing
        byokGrid.translatesAutoresizingMaskIntoConstraints = false

        aiSaveBYOKBtn.translatesAutoresizingMaskIntoConstraints = false

        let divider = NSBox()
        divider.boxType = .separator
        divider.translatesAutoresizingMaskIntoConstraints = false

        aiPromptField.placeholderString = "一句创意描述（如：一只背着发光星云壳的水晶寄居蟹，赛博Q版）"
        aiTitleField.placeholderString = "物种名称（可选，如：星壳蟹）"
        for e in elementOptions { aiElementPop.addItem(withTitle: e.label) }
        for l in locoOptions { aiLocoPop.addItem(withTitle: l.label) }
        aiModePop.addItems(withTitles: ["🎨 生图 4 帧精灵表直连 (推荐)", "📝 纯文本 LLM 像素矩阵"])
        aiStagesPop.addItems(withTitles: ["1 阶独立物种（快速）", "3 阶完整进化链（耗时较长）"])

        let promptGrid = NSGridView(views: [
            [makeLabel("创意描述 Prompt"), aiPromptField],
            [makeLabel("展示名称 Title"), aiTitleField],
            [makeLabel("属性 Element"), aiElementPop],
            [makeLabel("生态 Habitat"), aiLocoPop],
            [makeLabel("生成模式 Mode"), aiModePop],
            [makeLabel("进化阶数 Stages"), aiStagesPop],
        ])
        promptGrid.rowSpacing = 7
        promptGrid.columnSpacing = 10
        promptGrid.column(at: 0).xPlacement = .trailing
        promptGrid.translatesAutoresizingMaskIntoConstraints = false

        aiForgeBtn.bezelStyle = .rounded
        aiForgeBtn.contentTintColor = NSColor(srgbRed: 0.98, green: 0.78, blue: 0.32, alpha: 1.0)
        aiForgeBtn.target = self
        aiForgeBtn.action = #selector(runAIForgeAction)
        aiForgeBtn.translatesAutoresizingMaskIntoConstraints = false

        aiContainer.addSubview(aiStatusLabel)
        aiContainer.addSubview(byokGrid)
        aiContainer.addSubview(aiSaveBYOKBtn)
        aiContainer.addSubview(divider)
        aiContainer.addSubview(promptGrid)
        aiContainer.addSubview(aiForgeBtn)

        NSLayoutConstraint.activate([
            aiStatusLabel.topAnchor.constraint(equalTo: aiContainer.topAnchor),
            aiStatusLabel.leadingAnchor.constraint(equalTo: aiContainer.leadingAnchor),
            aiStatusLabel.trailingAnchor.constraint(equalTo: aiContainer.trailingAnchor),

            byokGrid.topAnchor.constraint(equalTo: aiStatusLabel.bottomAnchor, constant: 6),
            byokGrid.leadingAnchor.constraint(equalTo: aiContainer.leadingAnchor),
            byokGrid.trailingAnchor.constraint(equalTo: aiContainer.trailingAnchor),

            aiSaveBYOKBtn.topAnchor.constraint(equalTo: byokGrid.bottomAnchor, constant: 6),
            aiSaveBYOKBtn.trailingAnchor.constraint(equalTo: aiContainer.trailingAnchor),

            divider.topAnchor.constraint(equalTo: aiSaveBYOKBtn.bottomAnchor, constant: 8),
            divider.leadingAnchor.constraint(equalTo: aiContainer.leadingAnchor),
            divider.trailingAnchor.constraint(equalTo: aiContainer.trailingAnchor),

            promptGrid.topAnchor.constraint(equalTo: divider.bottomAnchor, constant: 8),
            promptGrid.leadingAnchor.constraint(equalTo: aiContainer.leadingAnchor),
            promptGrid.trailingAnchor.constraint(equalTo: aiContainer.trailingAnchor),

            aiForgeBtn.bottomAnchor.constraint(equalTo: aiContainer.bottomAnchor),
            aiForgeBtn.leadingAnchor.constraint(equalTo: aiContainer.leadingAnchor),
            aiForgeBtn.trailingAnchor.constraint(equalTo: aiContainer.trailingAnchor),
            aiForgeBtn.heightAnchor.constraint(equalToConstant: 32),
        ])
    }

    private func makeLabel(_ text: String) -> NSTextField {
        let l = NSTextField(labelWithString: text)
        l.font = NSFont.systemFont(ofSize: 11.5, weight: .medium)
        l.textColor = NSColor(srgbRed: 0.68, green: 0.77, blue: 0.89, alpha: 0.95)
        l.alignment = .right
        return l
    }

    @objc private func tabChanged() {
        let isPNG = (tabControl.selectedSegment == 0)
        pngContainer.isHidden = !isPNG
        aiContainer.isHidden = isPNG
        if !isPNG {
            refreshBYOKStatus()
        }
    }

    @objc private func aiProviderChanged() {
        let idx = max(0, min(providerOptions.count - 1, aiProviderPop.indexOfSelectedItem))
        aiModelField.stringValue = providerOptions[idx].defaultModel
    }

    @objc private func pickStage2Image() {
        if let u = pickOptionalImage() {
            stage2URL = u
            stage2Btn.title = "✓ S2: \(u.lastPathComponent)"
        }
    }

    @objc private func pickStage3Image() {
        if let u = pickOptionalImage() {
            stage3URL = u
            stage3Btn.title = "✓ S3: \(u.lastPathComponent)"
        }
    }

    private func pickOptionalImage() -> URL? {
        let p = NSOpenPanel()
        p.canChooseFiles = true
        p.canChooseDirectories = false
        p.allowedContentTypes = [.png, .jpeg, .webP]
        return p.runModal() == .OK ? p.url : nil
    }

    private func refreshBYOKStatus() {
        runCLIProcess(args: ["forge", "config", "--json"], stdinText: nil) { [weak self] code, out, _ in
            guard let self = self, code == 0,
                  let data = out.data(using: .utf8),
                  let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else {
                self?.aiStatusLabel.stringValue = "⚠ 未找到 hexmoss CLI，请先运行 make install"
                return
            }
            let prov = (obj["image_provider"] as? String) ?? "gemini"
            let model = (obj["image_model"] as? String) ?? "gemini-nano-banana-3"
            let ready = (obj["image_api_key_ready"] as? Bool) ?? false
            let src = (obj["image_key_source"] as? String) ?? ""
            let envName = (obj["image_api_key_env"] as? String) ?? "GEMINI_API_KEY"
            let handle = (obj["creator_handle"] as? String) ?? ""
            let proxySrc = (obj["proxy_source"] as? String) ?? "direct"

            if let pIdx = self.providerOptions.firstIndex(where: { $0.slug == prov }) {
                self.aiProviderPop.selectItem(at: pIdx)
            }
            self.aiModelField.stringValue = model
            if !handle.isEmpty {
                self.aiHandleField.stringValue = handle
            }
            if ready {
                self.aiStatusLabel.stringValue = "✓ BYOK 就绪：\(prov) / \(model) [\(src)] · 网络：\(proxySrc)"
                self.aiStatusLabel.textColor = NSColor(srgbRed: 0.30, green: 0.90, blue: 0.78, alpha: 1.0)
            } else {
                self.aiStatusLabel.stringValue = "⚠ 尚未检测到 \(prov) 密钥（可填下方存入钥匙串，或设置环境变量 \(envName)） · 网络：\(proxySrc)"
                self.aiStatusLabel.textColor = NSColor(srgbRed: 1.0, green: 0.82, blue: 0.40, alpha: 1.0)
            }
        }
    }

    @objc private func saveBYOKConfigAction() {
        guard !isRunning else { return }
        let idx = max(0, min(providerOptions.count - 1, aiProviderPop.indexOfSelectedItem))
        let prov = providerOptions[idx].slug
        let model = aiModelField.stringValue.trimmingCharacters(in: .whitespacesAndNewlines)
        let handle = aiHandleField.stringValue.trimmingCharacters(in: .whitespacesAndNewlines)
        let secret = aiKeyField.stringValue.trimmingCharacters(in: .whitespacesAndNewlines)

        var args = ["forge", "config", "--mode", "image", "--image-provider", prov]
        if !model.isEmpty { args += ["--image-model", model] }
        if !handle.isEmpty { args += ["--handle", handle] }
        var stdinPayload: String? = nil
        if !secret.isEmpty {
            args.append("--save-keychain")
            stdinPayload = secret + "\n"
        }

        setBusy(true)
        appendLog("▸ 正在保存 BYOK 工坊配置 (\(prov))...")
        runCLIProcess(args: args, stdinText: stdinPayload) { [weak self] code, out, err in
            guard let self = self else { return }
            self.setBusy(false)
            if code == 0 {
                self.aiKeyField.stringValue = ""
                self.appendLog("✓ BYOK 配置已保存！（API Key 已加密写入 macOS 钥匙串）")
                self.refreshBYOKStatus()
            } else {
                self.appendLog("✕ 保存失败：\((err.isEmpty ? out : err).trimmingCharacters(in: .whitespacesAndNewlines))")
            }
        }
    }

    @objc private func runPNGForgeAndEquip() { executePNGForge(equip: true) }
    @objc private func runPNGForgeOnly() { executePNGForge(equip: false) }

    private func executePNGForge(equip: Bool) {
        guard !isRunning else { return }
        guard let srcURL = dropZone.selectedURL else {
            appendLog("⚠ 请先拖入或选择一张 PNG/JPG 图片或 1×4 精灵表。")
            return
        }
        let elem = elementOptions[max(0, pngElementPop.indexOfSelectedItem)].slug
        let loco = locoOptions[max(0, pngLocoPop.indexOfSelectedItem)].slug
        let frames = (pngFramesPop.indexOfSelectedItem == 0) ? "4" : "1"
        let size = (pngSizePop.indexOfSelectedItem == 0) ? "32x32" : "24x24"
        let title = pngTitleField.stringValue.trimmingCharacters(in: .whitespacesAndNewlines)
        let rawSlug = pngSlugField.stringValue.trimmingCharacters(in: .whitespacesAndNewlines)
        let slug = rawSlug.isEmpty ? Self.cleanSlug(srcURL.deletingPathExtension().lastPathComponent) : Self.cleanSlug(rawSlug)

        let outFile = FileManager.default.temporaryDirectory.appendingPathComponent("hexmoss-forge-\(slug).json").path
        var args = [
            "forge",
            "--from-png", srcURL.path,
            "--frames", frames,
            "--size", size,
            "--name", slug,
            "--element", elem,
            "--locomotion", loco,
            "--out", outFile,
            equip ? "--equip" : "--register",
        ]
        if !title.isEmpty { args += ["--title", title] }
        if let s2 = stage2URL { args += ["--stage2", s2.path] }
        if let s3 = stage3URL { args += ["--stage3", s3.path] }

        setBusy(true)
        appendLog("▸ 正在铸造 \(slug) (\(frames) 帧 · \(size) · \(elem) · \(loco))...")
        runCLIProcess(args: args, stdinText: nil) { [weak self] code, out, err in
            guard let self = self else { return }
            self.setBusy(false)
            if code == 0 {
                self.appendLog("✓ 铸造成功并已登记入 ~/.config/hexmoss/packs/\(slug).json！")
                if equip {
                    self.appendLog("✦ 已设为当前伴侣，正在热同步到桌面...")
                }
                self.onForgeCompleted?(slug, equip)
            } else {
                let msg = (err.isEmpty ? out : err).trimmingCharacters(in: .whitespacesAndNewlines)
                self.appendLog("✕ 铸造失败：\(msg)")
            }
        }
    }

    @objc private func runAIForgeAction() {
        guard !isRunning else { return }
        let prompt = aiPromptField.stringValue.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !prompt.isEmpty else {
            appendLog("⚠ 请输入一句小怪兽创意描述。")
            return
        }
        let elem = elementOptions[max(0, aiElementPop.indexOfSelectedItem)].slug
        let loco = locoOptions[max(0, aiLocoPop.indexOfSelectedItem)].slug
        let mode = (aiModePop.indexOfSelectedItem == 0) ? "image" : "text"
        let stages = (aiStagesPop.indexOfSelectedItem == 1) ? "3" : "1"
        let title = aiTitleField.stringValue.trimmingCharacters(in: .whitespacesAndNewlines)
        let provIdx = max(0, min(providerOptions.count - 1, aiProviderPop.indexOfSelectedItem))
        let prov = providerOptions[provIdx].slug
        let model = aiModelField.stringValue.trimmingCharacters(in: .whitespacesAndNewlines)

        let outFile = FileManager.default.temporaryDirectory.appendingPathComponent("hexmoss-ai-forge-\(Int(Date().timeIntervalSince1970)).json").path
        var args = [
            "forge",
            "--mode", mode,
            "--element", elem,
            "--locomotion", loco,
            "--size", "32x32",
            "--stages", stages,
            "--out", outFile,
            "--equip=true",
        ]
        if mode == "image" {
            args += ["--image-provider", prov]
            if !model.isEmpty { args += ["--image-model", model] }
        }
        if !title.isEmpty { args += ["--title", title] }
        args += ["--", prompt]

        setBusy(true)
        logView.string = ""
        appendLog("▸ 启动 AI 造兽流水线 (\(mode) · \(prov) / \(model) · \(stages) 阶 · \(elem) · \(loco))...")
        runCLIProcess(args: args, stdinText: nil, onStreamLine: { [weak self] line in
            let trimmed = line.trimmingCharacters(in: .whitespacesAndNewlines)
            if trimmed.hasPrefix("▸") || trimmed.hasPrefix("✓") || trimmed.hasPrefix("🛡") || trimmed.hasPrefix("⚠") || trimmed.hasPrefix("ℹ") {
                self?.appendLog(trimmed)
            }
        }) { [weak self] code, out, err in
            guard let self = self else { return }
            self.setBusy(false)
            if code == 0 {
                // Parse actual forged slug from output JSON
                var forgedSlug = ""
                if let data = try? Data(contentsOf: URL(fileURLWithPath: outFile)),
                   let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
                   let nm = obj["name"] as? String {
                    forgedSlug = nm
                }
                self.appendLog("✓ AI 铸造完成！（代号：\(forgedSlug.isEmpty ? "已登记" : forgedSlug)）已自动同步至图鉴并切换为当前伴侣！")
                self.onForgeCompleted?(forgedSlug, true)
            } else {
                let msg = (err.isEmpty ? out : err).trimmingCharacters(in: .whitespacesAndNewlines)
                self.appendLog("✕ AI 铸造失败：\(msg)")
            }
        }
    }

    private func setBusy(_ busy: Bool) {
        isRunning = busy
        pngForgeEquipBtn.isEnabled = !busy
        pngForgeOnlyBtn.isEnabled = !busy
        aiForgeBtn.isEnabled = !busy
        aiSaveBYOKBtn.isEnabled = !busy
        if busy {
            spinner.startAnimation(nil)
        } else {
            spinner.stopAnimation(nil)
        }
    }

    private func appendLog(_ line: String) {
        logView.string += line + "\n"
        logView.scrollToEndOfDocument(nil)
    }

    private func runCLIProcess(
        args: [String],
        stdinText: String?,
        onStreamLine: (@MainActor (String) -> Void)? = nil,
        completion: @escaping @MainActor (Int32, String, String) -> Void
    ) {
        let home = FileManager.default.homeDirectoryForCurrentUser.path
        var candidates: [String] = []
        // Always prefer the signed bundled CLI inside Hexmoss.app first so BYOK secrets
        // are never handed to an untrusted PATH/user-writable binary.
        if let bundled = Bundle.main.resourceURL?.appendingPathComponent("bin/hexmoss").path {
            candidates.append(bundled)
        }
        candidates.append(contentsOf: [
            "\(home)/.local/bin/hexmoss",
            "/opt/homebrew/bin/hexmoss",
            "/usr/local/bin/hexmoss",
        ])
        guard let binPath = candidates.first(where: { FileManager.default.isExecutableFile(atPath: $0) }) else {
            completion(127, "", "hexmoss binary not found in ~/.local/bin/hexmoss, Homebrew, or Hexmoss.app/Contents/Resources/bin/hexmoss")
            return
        }
        DispatchQueue.global(qos: .userInitiated).async {
            let proc = Process()
            proc.executableURL = URL(fileURLWithPath: binPath)
            proc.arguments = args
            let outPipe = Pipe()
            let errPipe = Pipe()
            proc.standardOutput = outPipe
            proc.standardError = errPipe
            if let text = stdinText, let data = text.data(using: .utf8) {
                let inPipe = Pipe()
                proc.standardInput = inPipe
                inPipe.fileHandleForWriting.write(data)
                try? inPipe.fileHandleForWriting.close()
            }

            final class StreamBuffer: @unchecked Sendable {
                private let lock = NSLock()
                private var outData = Data()
                private var errData = Data()
                private var lineBuf = ""

                func appendOut(_ chunk: Data) -> [String] {
                    lock.lock()
                    defer { lock.unlock() }
                    outData.append(chunk)
                    var completed: [String] = []
                    if let s = String(data: chunk, encoding: .utf8) {
                        lineBuf += s
                        while let nl = lineBuf.firstIndex(of: "\n") {
                            completed.append(String(lineBuf[..<nl]))
                            lineBuf = String(lineBuf[lineBuf.index(after: nl)...])
                        }
                    }
                    return completed
                }

                func appendErr(_ chunk: Data) {
                    lock.lock()
                    errData.append(chunk)
                    lock.unlock()
                }

                func finalize(tailOut: Data, tailErr: Data) -> (String, String) {
                    lock.lock()
                    defer { lock.unlock() }
                    outData.append(tailOut)
                    errData.append(tailErr)
                    return (
                        String(data: outData, encoding: .utf8) ?? "",
                        String(data: errData, encoding: .utf8) ?? ""
                    )
                }
            }

            let streamBuf = StreamBuffer()
            outPipe.fileHandleForReading.readabilityHandler = { handle in
                let chunk = handle.availableData
                guard !chunk.isEmpty else { return }
                let lines = streamBuf.appendOut(chunk)
                if let cb = onStreamLine, !lines.isEmpty {
                    DispatchQueue.main.async {
                        for line in lines { cb(line) }
                    }
                }
            }
            errPipe.fileHandleForReading.readabilityHandler = { handle in
                let chunk = handle.availableData
                guard !chunk.isEmpty else { return }
                streamBuf.appendErr(chunk)
            }

            var code: Int32 = -1
            do {
                try proc.run()
                proc.waitUntilExit()
                code = proc.terminationStatus
            } catch {
                outPipe.fileHandleForReading.readabilityHandler = nil
                errPipe.fileHandleForReading.readabilityHandler = nil
                DispatchQueue.main.async {
                    completion(-1, "", error.localizedDescription)
                }
                return
            }

            outPipe.fileHandleForReading.readabilityHandler = nil
            errPipe.fileHandleForReading.readabilityHandler = nil
            let tailOut = outPipe.fileHandleForReading.readDataToEndOfFile()
            let tailErr = errPipe.fileHandleForReading.readDataToEndOfFile()
            let (outStr, errStr) = streamBuf.finalize(tailOut: tailOut, tailErr: tailErr)

            DispatchQueue.main.async {
                completion(code, outStr, errStr)
            }
        }
    }

    private static func cleanSlug(_ raw: String) -> String {
        var out = ""
        var lastUnder = false
        for ch in raw.lowercased() {
            if (ch >= "a" && ch <= "z") || (ch >= "0" && ch <= "9") {
                out.append(ch)
                lastUnder = false
            } else if !lastUnder && !out.isEmpty {
                out.append("_")
                lastUnder = true
            }
            if out.count >= 20 { break }
        }
        let trimmed = out.trimmingCharacters(in: CharacterSet(charactersIn: "_"))
        return trimmed.count >= 2 ? trimmed : "custom_\(Int(Date().timeIntervalSince1970) % 10000)"
    }
}
