package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/1vk3y/hexmoss/pkg/config"
	"github.com/1vk3y/hexmoss/pkg/forge"
	"github.com/1vk3y/hexmoss/pkg/growth"
	"github.com/1vk3y/hexmoss/pkg/sprite"
	"github.com/1vk3y/hexmoss/pkg/trade"
)

func runTradeCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printTradeUsage(stdout)
		return 0
	}
	sub := strings.ToLower(strings.TrimSpace(args[0]))
	rest := args[1:]

	switch sub {
	case "offer":
		return runTradeOfferCmd(rest, stdout, stderr)
	case "accept":
		return runTradeAcceptCmd(rest, stdout, stderr)
	case "complete":
		return runTradeCompleteCmd(rest, stdout, stderr)
	case "finish":
		return runTradeFinishCmd(rest, stdout, stderr)
	case "inspect":
		return runTradeInspectCmd(rest, stdout, stderr)
	case "code":
		return runTradeCodeCmd(rest, stdout, stderr)
	case "host":
		return runTradeHostCmd(rest, stdout, stderr)
	case "join":
		return runTradeJoinCmd(rest, stdout, stderr)
	case "demo":
		return runTradeDemoCmd(rest, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "error: unknown trade subcommand %q\n\n", args[0])
		printTradeUsage(stderr)
		return 2
	}
}

func printTradeUsage(w io.Writer) {
	fmt.Fprintf(w, `hexmoss trade — 端到端加密签名交换与防作弊棱彩异变 (M5)

零服务器 Commit-Reveal 密码学交换：双方各自持有 Ed25519 私钥，提交承诺值后再揭晓随机因子，
任何一方都无法篡改异变种子。交换必定触发通信共鸣 (+%d XP)，并有概率觉醒稀有 ✦ 棱彩异变 (Chroma)！

Usage:
  离线三步签名码交换（发微信 / 飞书 / Discord 即可跨网完成）:
    1) Alice 发起:   hexmoss trade offer [--species astra] [--handle @alice]     -> 生成 HMO1 发起码
    2) Bob 应答:     hexmoss trade accept <HMO1...> [--species pyro]            -> 生成 HMA1 应答码
    3) Alice 敲定:   hexmoss trade complete <HMA1...> [--resume <TRADE_ID>] -> 收到 Bob 伙伴，生成 HMF1 确认码
    4) Bob 验签收货: hexmoss trade finish <HMF1...>                             -> 校验承诺防作弊并收到 Alice 伙伴

  局域网一键直连交换（同一 Wi-Fi / 办公室免复制粘贴）:
    Host (Alice):    hexmoss trade host [--species astra] [--port 0] [--resume <TRADE_ID>]
    Join (Bob):      hexmoss trade join <ip:port> --code <TOKEN> [--species pyro]

  辅助、断线取码与单人体验:
    hexmoss trade code <TRADE_ID>                 按交易编号取回已结算但对方未收到的 HMF1 确认码（不重复计账）
    hexmoss trade inspect <CODE>                  验签并预览任意 HMO1/HMA1/HMF1 交换码内容
    hexmoss trade demo [--chroma] [--apply]       与虚拟实验室 @hexmoss-lab 执行真实签名交换（默认预览，--apply 写入档案并触发桌面光球演出）
`, trade.TradeLinkBonusXP)
}

func resolveTradeIdentityAndHandle(handleOverride string) (*forge.CreatorIdentity, string, error) {
	id, err := forge.EnsureCreatorIdentity(forge.DefaultIdentityKeyPath())
	if err != nil {
		return nil, "", err
	}
	handle := strings.TrimSpace(handleOverride)
	if handle == "" {
		if fcfg, ferr := forge.LoadForgeConfig(forge.DefaultForgeConfigPath()); ferr == nil && fcfg.CreatorHandle != "" {
			handle = fcfg.CreatorHandle
		}
	}
	if handle == "" {
		if u := strings.TrimSpace(os.Getenv("USER")); u != "" {
			handle = "@" + u
		} else {
			handle = "@trainer"
		}
	}
	return id, handle, nil
}

func runTradeOfferCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("trade offer", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		species     string
		handle      string
		profileFile string
		tradesDir   string
		customDir   string
	)
	fs.StringVar(&species, "species", "", "Species slug to offer (defaults to active species)")
	fs.StringVar(&handle, "handle", "", "Trainer handle (e.g. @alice)")
	fs.StringVar(&profileFile, "profile-file", growth.DefaultProfilePath(), "Growth profile JSON path")
	fs.StringVar(&tradesDir, "trades-dir", trade.DefaultTradesDir(), "Pending trade sessions directory")
	fs.StringVar(&customDir, "custom-dir", "", "Optional extra custom packs directory")
	if err := fs.Parse(movePositionalAfterFlags(args)); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "error: unexpected positional argument %q (use `--species %s` to select a species)\n", fs.Arg(0), fs.Arg(0))
		return 2
	}

	prof, err := growth.LoadProfile(profileFile)
	if err != nil {
		fmt.Fprintf(stderr, "error loading profile (preserving existing file): %v\n", err)
		return 1
	}
	reg, _ := loadRegistry(customDir)
	if strings.TrimSpace(species) == "" {
		species = prof.ActiveSpecies
	}
	theme, ok := reg.Get(species)
	if !ok {
		fmt.Fprintf(stderr, "error: unknown species %q\n", species)
		return 1
	}
	id, resolvedHandle, err := resolveTradeIdentityAndHandle(handle)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	code, sess, err := trade.CreateOffer(prof, theme.EffectiveSlug(), theme, id, resolvedHandle, tradesDir, time.Now().UTC())
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	r := newUIRenderer(stdout)
	fmt.Fprintln(stdout, renderBrandHeader(r, "发起签名交换 / Trade Offer (Step 1/3)"))
	fmt.Fprintln(stdout)
	fmt.Fprintf(stdout, "  交易编号 Trade ID : %s\n", sess.TradeID)
	fmt.Fprintf(stdout, "  出战伙伴 Offering : %s (%s) · Lv.%d Stage %d\n", theme.DisplayName, theme.EffectiveSlug(), sess.MyCreature.Level, sess.MyCreature.Stage)
	fmt.Fprintf(stdout, "  训练家签名 Signer : %s (Ed25519 %s)\n", resolvedHandle, id.PubKeyShort)
	fmt.Fprintf(stdout, "  防作弊承诺 Commit : %s…\n\n", sess.CommitA[:16])
	fmt.Fprintln(stdout, r.NewStyle().Foreground(lipgloss.Color("#4CE0C5")).Bold(true).Render("  请将下方 HMO1 交换码发送给对方（对方运行 `hexmoss trade accept <CODE>`）："))
	fmt.Fprintln(stdout)
	fmt.Fprintln(stdout, code)
	fmt.Fprintln(stdout)
	return 0
}

func runTradeAcceptCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("trade accept", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		species     string
		handle      string
		profileFile string
		tradesDir   string
		customDir   string
	)
	fs.StringVar(&species, "species", "", "Your species slug to trade (defaults to active species)")
	fs.StringVar(&handle, "handle", "", "Your trainer handle (e.g. @bob)")
	fs.StringVar(&profileFile, "profile-file", growth.DefaultProfilePath(), "Growth profile JSON path")
	fs.StringVar(&tradesDir, "trades-dir", trade.DefaultTradesDir(), "Pending trade sessions directory")
	fs.StringVar(&customDir, "custom-dir", "", "Optional extra custom packs directory")
	if err := fs.Parse(movePositionalAfterFlags(args)); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, "error: expected exactly 1 HMO1 offer code: usage `hexmoss trade accept <HMO1_CODE> [--species pyro]`")
		return 2
	}
	offerCode := fs.Arg(0)

	prof, err := growth.LoadProfile(profileFile)
	if err != nil {
		fmt.Fprintf(stderr, "error loading profile (preserving existing file): %v\n", err)
		return 1
	}
	reg, _ := loadRegistry(customDir)
	if strings.TrimSpace(species) == "" {
		species = prof.ActiveSpecies
	}
	theme, ok := reg.Get(species)
	if !ok {
		fmt.Fprintf(stderr, "error: unknown species %q\n", species)
		return 1
	}
	id, resolvedHandle, err := resolveTradeIdentityAndHandle(handle)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	acceptCode, offer, sess, err := trade.AcceptOffer(offerCode, prof, theme.EffectiveSlug(), theme, id, resolvedHandle, tradesDir, time.Now().UTC())
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	r := newUIRenderer(stdout)
	fmt.Fprintln(stdout, renderBrandHeader(r, "应答签名交换 / Trade Accept (Step 2/3)"))
	fmt.Fprintln(stdout)
	fmt.Fprintf(stdout, "  交易编号 Trade ID : %s\n", sess.TradeID)
	fmt.Fprintf(stdout, "  对方提供 Peer     : %s · %s (%s) Lv.%d S%d  [✓ Ed25519 验签通过]\n",
		offer.FromHandle, offer.Creature.DisplayName, offer.Creature.Species, offer.Creature.Level, offer.Creature.Stage)
	fmt.Fprintf(stdout, "  我方交换 Yours    : %s · %s (%s) Lv.%d S%d\n\n",
		resolvedHandle, theme.DisplayName, theme.EffectiveSlug(), sess.MyCreature.Level, sess.MyCreature.Stage)
	fmt.Fprintln(stdout, r.NewStyle().Foreground(lipgloss.Color("#FFD166")).Bold(true).Render("  请将下方 HMA1 应答码发回给发起方（对方运行 `hexmoss trade complete <CODE>`）："))
	fmt.Fprintln(stdout)
	fmt.Fprintln(stdout, acceptCode)
	fmt.Fprintln(stdout)
	return 0
}

func runTradeCompleteCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("trade complete", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		profileFile string
		tradesDir   string
		packsDir    string
		customDir   string
		resumeID    string
	)
	fs.StringVar(&profileFile, "profile-file", growth.DefaultProfilePath(), "Growth profile JSON path")
	fs.StringVar(&tradesDir, "trades-dir", trade.DefaultTradesDir(), "Pending trade sessions directory")
	fs.StringVar(&packsDir, "packs-dir", forge.DefaultUserPacksDir(), "Directory for installed custom traded packs")
	fs.StringVar(&customDir, "custom-dir", "", "Optional extra custom packs directory")
	fs.StringVar(&resumeID, "resume", "", "Resume a settling initiator trade by trade_id using its persisted verified accept code")
	if err := fs.Parse(movePositionalAfterFlags(args)); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if strings.TrimSpace(resumeID) != "" {
		if fs.NArg() != 0 {
			fmt.Fprintln(stderr, "error: do not pass an accept code alongside --resume: usage `hexmoss trade complete --resume <TRADE_ID>`")
			return 2
		}
	} else if fs.NArg() != 1 {
		fmt.Fprintln(stderr, "error: expected exactly 1 HMA1 accept code: usage `hexmoss trade complete <HMA1_CODE>` (or `--resume <TRADE_ID>`)")
		return 2
	}

	reg, _ := loadRegistry(customDir)
	id, _, err := resolveTradeIdentityAndHandle("")
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	var (
		finCode string
		res     *trade.TradeResult
		prof    *growth.Profile
	)
	if strings.TrimSpace(resumeID) != "" {
		finCode, res, prof, err = trade.ResumeSettlingTradeToProfile(resumeID, profileFile, reg, packsDir, id, tradesDir, time.Now().UTC())
	} else {
		finCode, res, prof, err = trade.CompleteTradeToProfile(fs.Arg(0), profileFile, reg, packsDir, id, tradesDir, time.Now().UTC())
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	syncActiveSpeciesConfigAfterTrade(profileFile, res)

	printTradeOutcomeCard(stdout, reg, prof, res, "交换完成 / Trade Completed (Step 3/3)")
	r := newUIRenderer(stdout)
	fmt.Fprintln(stdout, r.NewStyle().Foreground(lipgloss.Color("#4CE0C5")).Bold(true).Render("  最后一步：请将下方 HMF1 确认码发给对方，供其验签并领取你的伙伴（`hexmoss trade finish <CODE>`）："))
	fmt.Fprintln(stdout)
	fmt.Fprintln(stdout, finCode)
	fmt.Fprintln(stdout)
	return 0
}

func runTradeFinishCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("trade finish", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		profileFile string
		tradesDir   string
		packsDir    string
		customDir   string
	)
	fs.StringVar(&profileFile, "profile-file", growth.DefaultProfilePath(), "Growth profile JSON path")
	fs.StringVar(&tradesDir, "trades-dir", trade.DefaultTradesDir(), "Pending trade sessions directory")
	fs.StringVar(&packsDir, "packs-dir", forge.DefaultUserPacksDir(), "Directory for installed custom traded packs")
	fs.StringVar(&customDir, "custom-dir", "", "Optional extra custom packs directory")
	if err := fs.Parse(movePositionalAfterFlags(args)); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, "error: expected exactly 1 HMF1 finalize code: usage `hexmoss trade finish <HMF1_CODE>`")
		return 2
	}

	reg, _ := loadRegistry(customDir)

	res, prof, err := trade.FinishTradeToProfile(fs.Arg(0), profileFile, reg, packsDir, tradesDir, time.Now().UTC())
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	syncActiveSpeciesConfigAfterTrade(profileFile, res)

	printTradeOutcomeCard(stdout, reg, prof, res, "验签成功 · 通信收货完成 / Trade Finalized")
	return 0
}

func runTradeInspectCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, "error: usage `hexmoss trade inspect <HMO1|HMA1|HMF1>`")
		return 2
	}
	kind, summary, err := trade.InspectCode(args[0], time.Now().UTC())
	if err != nil {
		fmt.Fprintf(stderr, "✕ 交换码校验失败 / invalid trade code: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "✓ Ed25519 验签通过 [%s]\n  %s\n", strings.ToUpper(kind), summary)
	return 0
}

func runTradeCodeCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("trade code", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var tradesDir string
	fs.StringVar(&tradesDir, "trades-dir", trade.DefaultTradesDir(), "Trade session directory")
	if err := fs.Parse(movePositionalAfterFlags(args)); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, "error: usage `hexmoss trade code <TRADE_ID>`")
		return 2
	}
	finCode, sess, err := trade.GetFinalizeCode(tradesDir, fs.Arg(0))
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	statusLabel := "已结算 · 待对方送达 (delivery pending)"
	if sess.DeliveryConfirmed {
		statusLabel = "已送达确认 (delivery confirmed)"
	}
	fmt.Fprintf(stdout, "交易编号 Trade ID : %s\n", sess.TradeID)
	fmt.Fprintf(stdout, "送达状态 Delivery : %s\n", statusLabel)
	fmt.Fprintf(stdout, "对方训练家 Peer   : %s\n\n", sess.PeerHandle)
	fmt.Fprintln(stdout, finCode)
	fmt.Fprintln(stdout)
	return 0
}

func runTradeHostCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("trade host", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		species       string
		handle        string
		resumeTradeID string
		port          int
		timeout       time.Duration
		profileFile   string
		tradesDir     string
		packsDir      string
		customDir     string
	)
	fs.StringVar(&species, "species", "", "Species slug to trade (defaults to active species)")
	fs.StringVar(&handle, "handle", "", "Your trainer handle")
	fs.StringVar(&resumeTradeID, "resume", "", "Resume LAN delivery room for an already-settled trade_id whose peer missed ACK")
	fs.IntVar(&port, "port", 0, "TCP port to listen on (0 = auto ephemeral port)")
	fs.DurationVar(&timeout, "timeout", 5*time.Minute, "Maximum wait time for a peer to join")
	fs.StringVar(&profileFile, "profile-file", growth.DefaultProfilePath(), "Growth profile JSON path")
	fs.StringVar(&tradesDir, "trades-dir", trade.DefaultTradesDir(), "Trade session directory")
	fs.StringVar(&packsDir, "packs-dir", forge.DefaultUserPacksDir(), "Custom packs directory")
	fs.StringVar(&customDir, "custom-dir", "", "Optional extra custom packs directory")
	if err := fs.Parse(movePositionalAfterFlags(args)); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "error: unexpected positional argument %q (use `--species %s` to select a species)\n", fs.Arg(0), fs.Arg(0))
		return 2
	}

	prof, err := growth.LoadProfile(profileFile)
	if err != nil {
		fmt.Fprintf(stderr, "error loading profile (preserving existing file): %v\n", err)
		return 1
	}
	reg, _ := loadRegistry(customDir)
	id, resolvedHandle, err := resolveTradeIdentityAndHandle(handle)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	r := newUIRenderer(stdout)
	res, err := trade.HostLANTrade(ctx, trade.LANHostOptions{
		ListenAddr:    fmt.Sprintf(":%d", port),
		Profile:       prof,
		ProfilePath:   profileFile,
		ResumeTradeID: resumeTradeID,
		Registry:      reg,
		Species:       species,
		Identity:      id,
		Handle:        resolvedHandle,
		PacksDir:      packsDir,
		TradesDir:     tradesDir,
		Timeout:       timeout,
		OnReady: func(connectAddr, roomToken, tradeID string) {
			title := "局域网直连交换房间 / LAN Direct Trade Room"
			if strings.TrimSpace(resumeTradeID) != "" {
				title = "局域网确认码补发房间 / LAN Delivery Resume Room"
			}
			fmt.Fprintln(stdout, renderBrandHeader(r, title))
			fmt.Fprintln(stdout)
			fmt.Fprintf(stdout, "  交易编号 Trade ID : %s\n", tradeID)
			fmt.Fprintf(stdout, "  房主签名 Host     : %s\n", resolvedHandle)
			fmt.Fprintf(stdout, "  等待对方加入命令  :\n\n    %s\n\n",
				r.NewStyle().Foreground(lipgloss.Color("#4CE0C5")).Bold(true).
					Render(fmt.Sprintf("hexmoss trade join %s --code %s", connectAddr, roomToken)))
			fmt.Fprintln(stdout, "  等待连接与对方落盘确认（TLS 1.3 加密 · 证书指纹绑定，按 Ctrl+C 取消）...")
		},
	})
	if err != nil {
		var pendingErr *trade.DeliveryPendingError
		if errors.As(err, &pendingErr) {
			syncActiveSpeciesConfigAfterTrade(profileFile, pendingErr.Result)
			fmt.Fprintf(stderr, "⚠ 交易 %s 已在本机完成结算，但尚未收到对方落盘确认（状态：已结算·待送达）！\n", pendingErr.TradeID)
			fmt.Fprintf(stderr, "  不会重复计账。请将下方 HMF1 确认码发给对方执行 `hexmoss trade finish <CODE>`，\n")
			fmt.Fprintf(stderr, "  或运行 `hexmoss trade host --resume %s` 重新开放补发房间，也可随时用 `hexmoss trade code %s` 取回：\n\n", pendingErr.TradeID, pendingErr.TradeID)
			fmt.Fprintln(stdout, pendingErr.FinalCode)
			return 1
		}
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	syncActiveSpeciesConfigAfterTrade(profileFile, res)
	printTradeOutcomeCard(stdout, reg, prof, res, "局域网直连交换成功（双方落盘已确认）/ LAN Trade Completed")
	return 0
}

func runTradeJoinCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("trade join", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		roomCode    string
		species     string
		handle      string
		profileFile string
		tradesDir   string
		packsDir    string
		customDir   string
	)
	fs.StringVar(&roomCode, "code", "", "6-character LAN room token shown by host")
	fs.StringVar(&species, "species", "", "Your species slug to trade (defaults to active species)")
	fs.StringVar(&handle, "handle", "", "Your trainer handle")
	fs.StringVar(&profileFile, "profile-file", growth.DefaultProfilePath(), "Growth profile JSON path")
	fs.StringVar(&tradesDir, "trades-dir", trade.DefaultTradesDir(), "Trade session directory")
	fs.StringVar(&packsDir, "packs-dir", forge.DefaultUserPacksDir(), "Custom packs directory")
	fs.StringVar(&customDir, "custom-dir", "", "Optional extra custom packs directory")
	if err := fs.Parse(movePositionalAfterFlags(args)); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() != 1 || strings.TrimSpace(roomCode) == "" {
		fmt.Fprintln(stderr, "error: usage `hexmoss trade join <ip:port> --code <TOKEN> [--species pyro]`")
		return 2
	}

	prof, err := growth.LoadProfile(profileFile)
	if err != nil {
		fmt.Fprintf(stderr, "error loading profile (preserving existing file): %v\n", err)
		return 1
	}
	reg, _ := loadRegistry(customDir)
	id, resolvedHandle, err := resolveTradeIdentityAndHandle(handle)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	res, err := trade.JoinLANTrade(ctx, trade.LANJoinOptions{
		PeerAddr:    fs.Arg(0),
		RoomToken:   roomCode,
		Profile:     prof,
		ProfilePath: profileFile,
		Registry:    reg,
		Species:     species,
		Identity:    id,
		Handle:      resolvedHandle,
		PacksDir:    packsDir,
		TradesDir:   tradesDir,
	})
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	syncActiveSpeciesConfigAfterTrade(profileFile, res)
	printTradeOutcomeCard(stdout, reg, prof, res, "局域网直连交换成功 / LAN Trade Completed")
	return 0
}

func runTradeDemoCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("trade demo", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		species     string
		peerSpecies string
		forceChroma bool
		apply       bool
		profileFile string
		packsDir    string
		tradesDir   string
		customDir   string
	)
	fs.StringVar(&species, "species", "", "Your offered species (defaults to active species)")
	fs.StringVar(&peerSpecies, "peer", "", "Virtual peer @hexmoss-lab species (defaults to a cross-element starter)")
	fs.BoolVar(&forceChroma, "chroma", false, "Force a Chroma hue-shift mutation so you can preview Chroma colors immediately")
	fs.BoolVar(&apply, "apply", false, "Apply the virtual trade to your live profile & trigger the Hexmoss.app Cyber-Orb animation")
	fs.StringVar(&profileFile, "profile-file", growth.DefaultProfilePath(), "Growth profile JSON path")
	fs.StringVar(&packsDir, "packs-dir", forge.DefaultUserPacksDir(), "Custom packs directory")
	fs.StringVar(&tradesDir, "trades-dir", trade.DefaultTradesDir(), "Trade sessions directory")
	fs.StringVar(&customDir, "custom-dir", "", "Optional extra custom packs directory")
	if err := fs.Parse(movePositionalAfterFlags(args)); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "error: unexpected positional argument %q (use `--species %s` to select a species)\n", fs.Arg(0), fs.Arg(0))
		return 2
	}

	prof, err := growth.LoadProfile(profileFile)
	if err != nil {
		fmt.Fprintf(stderr, "error loading profile (preserving existing file): %v\n", err)
		return 1
	}
	reg, _ := loadRegistry(customDir)
	id, resolvedHandle, err := resolveTradeIdentityAndHandle("")
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	if apply {
		var res *trade.TradeResult
		prof, err = growth.UpdateProfileAtomic(profileFile, func(p *growth.Profile) (bool, error) {
			r, derr := trade.RunDemoTrade(p, reg, species, peerSpecies, forceChroma, id, resolvedHandle, true, packsDir, tradesDir, time.Now().UTC())
			if derr != nil {
				return false, derr
			}
			res = r
			return true, nil
		})
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		syncActiveSpeciesConfigAfterTrade(profileFile, res)
		printTradeOutcomeCard(stdout, reg, prof, res, "量子实验室通信交换已生效 / Live Demo Trade Applied")
		return 0
	}

	res, err := trade.RunDemoTrade(prof, reg, species, peerSpecies, forceChroma, id, resolvedHandle, false, packsDir, tradesDir, time.Now().UTC())
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	printTradeOutcomeCard(stdout, reg, prof, res, "量子实验室 Commit-Reveal 演练（仅预览，未修改存档）")
	fmt.Fprintln(stdout, "  提示：追加 `--apply` 可实际写入存档并触发桌面 Hexmoss.app 通信光球演出；追加 `--chroma` 可预览棱彩配色。")
	return 0
}

func syncActiveSpeciesConfigAfterTrade(profileFile string, res *trade.TradeResult) {
	if res != nil && res.ReceivedSpecies != "" && profileFile == growth.DefaultProfilePath() {
		cfgPath := config.DefaultConfigPath()
		cfg, _ := config.Load(cfgPath)
		cfg.ActiveSpecies = res.ReceivedSpecies
		_ = config.SaveAtomic(cfgPath, cfg)
	}
}

func printTradeOutcomeCard(w io.Writer, reg *sprite.Registry, prof *growth.Profile, res *trade.TradeResult, header string) {
	r := newUIRenderer(w)
	useColor := os.Getenv("NO_COLOR") == ""
	scheme := sprite.ColorSchemeDark

	fmt.Fprintln(w, renderBrandHeader(r, header))
	fmt.Fprintln(w)

	th, _ := reg.Get(res.ReceivedSpecies)
	hue := 0
	if res.Mutation.ChromaTriggered || (prof != nil && prof.EnsureSpecies(res.ReceivedSpecies).Chroma) {
		hue = res.Mutation.ChromaHueShift
		if hue == 0 && prof != nil {
			hue = prof.EnsureSpecies(res.ReceivedSpecies).ChromaHueShift
		}
	}

	var portraitCard string
	if th != nil {
		lines := renderSpriteLinesChroma(th, 1, sprite.StateIdle, scheme, useColor, hue)
		border := lipgloss.Color("#4CE0C5")
		if hue != 0 {
			border = lipgloss.Color("#E879F9")
		}
		caption := res.ReceivedName
		if hue != 0 {
			caption = fmt.Sprintf("✦ 棱彩 %s (+%d°)", res.ReceivedName, hue)
		}
		portraitCard = r.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(border).
			Padding(1, 2).
			Render(strings.Join(lines, "\n") + "\n\n" + r.NewStyle().Foreground(border).Bold(true).Render(caption))
	}

	var info []string
	info = append(info, r.NewStyle().Foreground(lipgloss.Color("#F0F6FF")).Bold(true).
		Render(fmt.Sprintf("⇄ %s  ↔  %s (%s)", res.SentSpecies, res.ReceivedName, res.ReceivedSpecies)))
	info = append(info, "")
	info = append(info, fmt.Sprintf("交易编号 Trade ID  : %s", res.TradeID))
	info = append(info, fmt.Sprintf("通信种子 Seed      : %s… (Commit-Reveal ✓)", res.Mutation.TradeSeedHex))
	info = append(info, fmt.Sprintf("原始训练家 OT      : %s  (通信伙伴: %s)", res.OriginalTrainer, res.PeerHandle))
	info = append(info, fmt.Sprintf("通信共鸣 Bonus     : +%d XP  →  Lv.%d", res.Mutation.BonusXP, res.NewLevel))

	rollDesc := fmt.Sprintf("异变检定 Roll      : %d / 1000  (阈值 <%d‰", res.Mutation.RollPermille, res.Mutation.ThresholdPermille)
	if res.Mutation.CrossElementBonus {
		rollDesc += "，含跨属性加成 +80‰"
	}
	rollDesc += ")"
	info = append(info, rollDesc)

	if res.Mutation.ChromaTriggered {
		info = append(info, r.NewStyle().Foreground(lipgloss.Color("#0B101A")).Background(lipgloss.Color("#E879F9")).Bold(true).Padding(0, 1).
			Render(fmt.Sprintf("✦ 棱彩异变觉醒！Chroma Hue +%d°", res.Mutation.ChromaHueShift)))
	} else {
		info = append(info, r.NewStyle().Foreground(lipgloss.Color("#4CE0C5")).Bold(true).Render(res.Mutation.MutationTag))
	}
	if res.PendingEvolution > 1 {
		info = append(info, r.NewStyle().Foreground(lipgloss.Color("#FFD166")).Bold(true).
			Render(fmt.Sprintf("✨ 达到 Stage %d 进化门槛！运行 `hexmoss evolve` 或点击桌面像素弹窗确认进化！", res.PendingEvolution)))
	}
	if res.InstalledPack != "" {
		info = append(info, fmt.Sprintf("📦 已自动校验并安装工坊物种包: %s", res.InstalledPack))
	}
	for _, ach := range res.NewAchievements {
		info = append(info, r.NewStyle().Foreground(lipgloss.Color("#FFD166")).Bold(true).
			Render(fmt.Sprintf("🏆 解锁新成就：%s (%s) +%d XP", ach.Title, ach.Name, ach.RewardXP)))
	}

	infoCard := r.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("#2E4466")).
		Padding(1, 2).
		Render(strings.Join(info, "\n"))

	if portraitCard != "" {
		fmt.Fprintln(w, lipgloss.JoinHorizontal(lipgloss.Top, portraitCard, "  ", infoCard))
	} else {
		fmt.Fprintln(w, infoCard)
	}
	fmt.Fprintln(w)
}
