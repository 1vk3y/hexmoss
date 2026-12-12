package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/1vk3y/hexmoss/pkg/config"
	"github.com/1vk3y/hexmoss/pkg/sprite"
)

func runDLCCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return runDLCListCmd(nil, stdout, stderr)
	}
	sub := strings.ToLower(strings.TrimSpace(args[0]))
	rest := args[1:]

	switch sub {
	case "list", "ls":
		return runDLCListCmd(rest, stdout, stderr)
	case "install", "add":
		return runDLCInstallCmd(rest, stdout, stderr)
	case "enable":
		return runDLCToggleCmd(rest, true, stdout, stderr)
	case "disable":
		return runDLCToggleCmd(rest, false, stdout, stderr)
	case "remove", "uninstall", "rm":
		return runDLCRemoveCmd(rest, stdout, stderr)
	case "pack", "build":
		return runDLCPackCmd(rest, stdout, stderr)
	case "help", "-h", "--help":
		printDLCUsage(stdout)
		return 0
	default:
		if strings.HasPrefix(sub, "-") {
			return runDLCListCmd(args, stdout, stderr)
		}
		fmt.Fprintf(stderr, "error: unknown dlc subcommand %q\n\n", args[0])
		printDLCUsage(stderr)
		return 2
	}
}

func printDLCUsage(w io.Writer) {
	fmt.Fprint(w, `hexmoss dlc — 主题资料片扩展管理 / Pluggable Expansion Pack Manager

Usage:
  hexmoss dlc list [--json]
  hexmoss dlc install <bundle.hexmossdlc.zip | dlc-dir>
  hexmoss dlc enable <dlc-id>
  hexmoss dlc disable <dlc-id>
  hexmoss dlc remove <dlc-id>
  hexmoss dlc pack <src-dir> [--out <bundle.hexmossdlc.zip>]

Notes:
  • DLC bundles live in ~/.config/hexmoss/dlc/<id>/ (override via HEXMOSS_DLC_DIR).
  • All .hexmossdlc.zip archives are extracted in a strict sandbox (blocks Zip Slip,
    symlinks, executables, and invalid JSON packs) before atomic commit.
  • Removing or disabling a DLC NEVER erases your XP, levels, or profile history.
  • Switch progression rank skin via: hexmoss config set progression_theme auto|default|<dlc-id>
`)
}

func runDLCListCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("dlc list", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		dlcDir     string
		configFile string
		asJSON     bool
	)
	fs.StringVar(&dlcDir, "dlc-dir", sprite.DefaultDLCDir(), "DLC installation directory")
	fs.StringVar(&configFile, "config-file", config.DefaultConfigPath(), "Config JSON path")
	fs.BoolVar(&asJSON, "json", false, "Output discovered DLC list as JSON")
	if err := fs.Parse(movePositionalAfterFlags(args)); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	cfg, _ := config.Load(configFile)
	dlcs, warnings := sprite.DiscoverDLCs(dlcDir, cfg.DisabledDLCs)

	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(dlcs); err != nil {
			fmt.Fprintf(stderr, "error encoding dlc JSON: %v\n", err)
			return 1
		}
		for _, w := range warnings {
			fmt.Fprintf(stderr, "warning: %s\n", w.String())
		}
		return 0
	}

	r := newUIRenderer(stdout)
	fmt.Fprintln(stdout, renderBrandHeader(r, "资料片扩展 / DLC Expansions"))
	fmt.Fprintf(stdout, "  %s %s   %s %s\n\n",
		r.NewStyle().Foreground(lipgloss.Color("#7D95BD")).Render("DLC Dir:"),
		r.NewStyle().Foreground(lipgloss.Color("#D5E2F5")).Render(dlcDir),
		r.NewStyle().Foreground(lipgloss.Color("#7D95BD")).Render("Progression Skin:"),
		r.NewStyle().Foreground(lipgloss.Color("#4CE0C5")).Bold(true).Render(cfg.ProgressionTheme),
	)

	if len(dlcs) == 0 {
		fmt.Fprintln(stdout, r.NewStyle().Foreground(lipgloss.Color("#8EA3C4")).
			Render("  暂未安装任何资料片 / No DLC expansion packs installed yet."))
		fmt.Fprintln(stdout, r.NewStyle().Foreground(lipgloss.Color("#637491")).
			Render("  安装示例: hexmoss dlc install ./examples/dlc/insect_micro"))
	} else {
		for _, inst := range dlcs {
			statusBadge := r.NewStyle().Foreground(lipgloss.Color("#0B1410")).Background(lipgloss.Color("#4CE0C5")).Bold(true).Padding(0, 1).Render("● 已启用 ON")
			borderCol := lipgloss.Color("#2E4466")
			if !inst.Enabled {
				statusBadge = r.NewStyle().Foreground(lipgloss.Color("#A0AEC0")).Background(lipgloss.Color("#1E2636")).Padding(0, 1).Render("○ 已停用 OFF")
				borderCol = lipgloss.Color("#2B3240")
			}

			header := r.NewStyle().Foreground(lipgloss.Color("#F0F6FF")).Bold(true).Render("📦 "+inst.Manifest.EffectiveTitle()) +
				"  " + r.NewStyle().Foreground(lipgloss.Color("#7D95BD")).Render("("+inst.Manifest.ID+" · v"+inst.Manifest.Version+")") +
				"  " + statusBadge
			lines := []string{header}
			if inst.Manifest.Description != "" {
				lines = append(lines, r.NewStyle().Foreground(lipgloss.Color("#8EA3C4")).Render(inst.Manifest.Description))
			}

			spSummary := fmt.Sprintf("物种 Species (%d)", len(inst.Species))
			if len(inst.Species) > 0 {
				spSummary += ": " + strings.Join(inst.Species, ", ")
			}
			metaLine := r.NewStyle().Foreground(lipgloss.Color("#9FB4D6")).Render(spSummary)
			if len(inst.Eggs) > 0 {
				metaLine += "   " + r.NewStyle().Foreground(lipgloss.Color("#FFD166")).Render(fmt.Sprintf("🥚 Eggs (%d): %s", len(inst.Eggs), strings.Join(inst.Eggs, ", ")))
			}
			lines = append(lines, metaLine)

			if pt := inst.Manifest.ProgressionTheme; pt != nil {
				ptLabel := pt.DisplayName
				if ptLabel == "" {
					ptLabel = pt.ID
				}
				lines = append(lines, r.NewStyle().Foreground(lipgloss.Color("#C29BFF")).Render(
					fmt.Sprintf("✦ 成长换肤 / Progression Theme: %s (%d tiers)", ptLabel, len(pt.Tiers)),
				))
			}
			if inst.Manifest.Author != "" || inst.Manifest.License != "" {
				var foot []string
				if inst.Manifest.Author != "" {
					foot = append(foot, "Author: "+inst.Manifest.Author)
				}
				if inst.Manifest.License != "" {
					foot = append(foot, "License: "+inst.Manifest.License)
				}
				lines = append(lines, r.NewStyle().Foreground(lipgloss.Color("#637491")).Render(strings.Join(foot, " · ")))
			}

			card := r.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(borderCol).
				Padding(0, 2).
				Render(strings.Join(lines, "\n"))
			fmt.Fprintln(stdout, card)
		}
	}

	for _, w := range warnings {
		fmt.Fprintf(stderr, "warning: %s\n", w.String())
	}
	return 0
}

func runDLCInstallCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("dlc install", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		dlcDir     string
		configFile string
	)
	fs.StringVar(&dlcDir, "dlc-dir", sprite.DefaultDLCDir(), "DLC installation directory")
	fs.StringVar(&configFile, "config-file", config.DefaultConfigPath(), "Config JSON path")
	if err := fs.Parse(movePositionalAfterFlags(args)); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() < 1 {
		fmt.Fprintf(stderr, "error: specify a .hexmossdlc.zip archive or unpacked DLC directory\n")
		printDLCUsage(stderr)
		return 2
	}

	srcPath := strings.TrimSpace(fs.Arg(0))
	inst, err := sprite.InstallDLCBundle(srcPath, dlcDir)
	if err != nil {
		fmt.Fprintf(stderr, "error installing dlc: %v\n", err)
		return 1
	}

	if cfg, err := config.Load(configFile); err == nil {
		if cfg.IsDLCDisabled(inst.Manifest.ID) {
			cfg.SetDLCEnabled(inst.Manifest.ID, true)
			_ = config.SaveAtomic(configFile, cfg)
		}
	}

	fmt.Fprintf(stdout, "✓ 资料片已安装 / DLC Installed: %s (%s v%s)\n", inst.Manifest.EffectiveTitle(), inst.Manifest.ID, inst.Manifest.Version)
	fmt.Fprintf(stdout, "  • 路径 Path:    %s\n", inst.Dir)
	if len(inst.Species) > 0 {
		fmt.Fprintf(stdout, "  • 物种 Species: %s\n", strings.Join(inst.Species, ", "))
	}
	if len(inst.Eggs) > 0 {
		fmt.Fprintf(stdout, "  • 神秘蛋 Eggs:  %s\n", strings.Join(inst.Eggs, ", "))
	}
	if pt := inst.Manifest.ProgressionTheme; pt != nil {
		fmt.Fprintf(stdout, "  • 成长皮肤 Skin: %s (%d tiers)\n", pt.DisplayName, len(pt.Tiers))
	}
	fmt.Fprintf(stdout, "  Tip: 运行 `hexmoss atlas --dlc %s` 查看图鉴", inst.Manifest.ID)
	if len(inst.Species) > 0 {
		fmt.Fprintf(stdout, " · `hexmoss lock --species %s --select` 立即设为伙伴", inst.Species[0])
	}
	fmt.Fprintln(stdout)
	return 0
}

func runDLCToggleCmd(args []string, enable bool, stdout, stderr io.Writer) int {
	verb := "disable"
	if enable {
		verb = "enable"
	}
	fs := flag.NewFlagSet("dlc "+verb, flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		dlcDir     string
		configFile string
	)
	fs.StringVar(&dlcDir, "dlc-dir", sprite.DefaultDLCDir(), "DLC installation directory")
	fs.StringVar(&configFile, "config-file", config.DefaultConfigPath(), "Config JSON path")
	if err := fs.Parse(movePositionalAfterFlags(args)); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() < 1 {
		fmt.Fprintf(stderr, "error: specify a dlc id to %s\n", verb)
		return 2
	}

	id := strings.ToLower(strings.TrimSpace(fs.Arg(0)))
	if err := sprite.ValidateThemeName(id); err != nil {
		fmt.Fprintf(stderr, "error: invalid dlc id %q: %v\n", id, err)
		return 2
	}

	cfg, err := config.Load(configFile)
	if err != nil {
		fmt.Fprintf(stderr, "error loading config: %v\n", err)
		return 1
	}
	dlcs, _ := sprite.DiscoverDLCs(dlcDir, cfg.DisabledDLCs)
	found := false
	for _, d := range dlcs {
		if d.Manifest != nil && d.Manifest.ID == id {
			found = true
			break
		}
	}
	if !found {
		fmt.Fprintf(stderr, "error: dlc %q is not installed in %s\n", id, dlcDir)
		return 1
	}

	cfg.SetDLCEnabled(id, enable)
	if err := config.SaveAtomic(configFile, cfg); err != nil {
		fmt.Fprintf(stderr, "error saving config: %v\n", err)
		return 1
	}

	if enable {
		fmt.Fprintf(stdout, "✓ 已启用资料片 / Enabled DLC %q (已同步至 Hexmoss.app)\n", id)
	} else {
		fmt.Fprintf(stdout, "✓ 已停用资料片 / Disabled DLC %q (你的等级与 XP 存档不受任何影响)\n", id)
	}
	return 0
}

func runDLCRemoveCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("dlc remove", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		dlcDir     string
		configFile string
	)
	fs.StringVar(&dlcDir, "dlc-dir", sprite.DefaultDLCDir(), "DLC installation directory")
	fs.StringVar(&configFile, "config-file", config.DefaultConfigPath(), "Config JSON path")
	if err := fs.Parse(movePositionalAfterFlags(args)); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() < 1 {
		fmt.Fprintf(stderr, "error: specify a dlc id to remove\n")
		return 2
	}

	id := strings.ToLower(strings.TrimSpace(fs.Arg(0)))
	if err := sprite.RemoveDLC(dlcDir, id); err != nil {
		fmt.Fprintf(stderr, "error removing dlc: %v\n", err)
		return 1
	}

	if cfg, err := config.Load(configFile); err == nil {
		changed := false
		if cfg.IsDLCDisabled(id) {
			cfg.SetDLCEnabled(id, true)
			changed = true
		}
		if strings.EqualFold(cfg.ProgressionTheme, id) {
			cfg.ProgressionTheme = "auto"
			changed = true
		}
		if changed {
			_ = config.SaveAtomic(configFile, cfg)
		}
	}

	fmt.Fprintf(stdout, "✓ 已卸载资料片 / Removed DLC %q (所有物种 XP 与等级存档均已完整保留)\n", id)
	return 0
}

func runDLCPackCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("dlc pack", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		outPath string
		force   bool
	)
	fs.StringVar(&outPath, "out", "", "Output .hexmossdlc.zip archive path (defaults to <id>-<version>.hexmossdlc.zip)")
	fs.BoolVar(&force, "force", false, "Allow overwriting an existing output archive file")
	if err := fs.Parse(movePositionalAfterFlags(args)); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() < 1 {
		fmt.Fprintf(stderr, "error: specify source DLC directory containing dlc-manifest.json\n")
		return 2
	}

	srcDir := strings.TrimSpace(fs.Arg(0))
	if strings.TrimSpace(outPath) == "" {
		m, err := sprite.LoadDLCManifestFile(filepath.Join(srcDir, sprite.DLCManifestFilename))
		if err != nil {
			fmt.Fprintf(stderr, "error reading dlc manifest: %v\n", err)
			return 1
		}
		cleanVer := strings.TrimPrefix(strings.TrimSpace(m.Version), "v")
		outPath = filepath.Base(fmt.Sprintf("%s-%s.hexmossdlc.zip", m.ID, cleanVer))
	}

	manifest, err := sprite.PackageDLCDirToZipWithOptions(srcDir, outPath, force)
	if err != nil {
		fmt.Fprintf(stderr, "error packaging dlc: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "✓ 已打包资料片 / Packaged DLC: %s (%s v%s) → %s\n",
		manifest.EffectiveTitle(), manifest.ID, manifest.Version, outPath)
	return 0
}
