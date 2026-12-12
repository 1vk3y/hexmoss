package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/1vk3y/hexmoss/pkg/config"
	"github.com/1vk3y/hexmoss/pkg/growth"
)

func runConfigCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("config", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		configFile string
		asJSON     bool
	)
	fs.StringVar(&configFile, "config-file", config.DefaultConfigPath(), "Config JSON path (default ~/.config/hexmoss/config.json)")
	fs.BoolVar(&asJSON, "json", false, "Output raw config JSON")
	if err := fs.Parse(movePositionalAfterFlags(args)); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	pos := fs.Args()
	action := ""
	if len(pos) > 0 {
		action = strings.ToLower(strings.TrimSpace(pos[0]))
	}

	// Interactive TUI by default when user runs bare `hexmoss config` in a TTY!
	if action == "" {
		if !asJSON && isWriterTTY(stdout) {
			return runConfigInteractive(configFile, stdout, stderr)
		}
		action = "list"
	}

	switch action {
	case "tui", "edit", "ui":
		return runConfigInteractive(configFile, stdout, stderr)

	case "list", "ls", "show":
		cfg, err := config.Load(configFile)
		if err != nil {
			fmt.Fprintf(stderr, "warning: %v (using defaults)\n", err)
		}
		if asJSON {
			enc := json.NewEncoder(stdout)
			enc.SetIndent("", "  ")
			if err := enc.Encode(cfg); err != nil {
				fmt.Fprintf(stderr, "error encoding config: %v\n", err)
				return 1
			}
			return 0
		}
		renderConfigTable(stdout, configFile, cfg)
		return 0

	case "get":
		if len(pos) < 2 {
			fmt.Fprintln(stderr, "usage: hexmoss config get <key>")
			return 2
		}
		cfg, _ := config.Load(configFile)
		val, err := cfg.Get(pos[1])
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 2
		}
		fmt.Fprintln(stdout, val)
		return 0

	case "set":
		if len(pos) < 3 {
			fmt.Fprintln(stderr, "usage: hexmoss config set <key> <value>")
			return 2
		}
		cfg, _ := config.Load(configFile)
		if err := cfg.Set(pos[1], pos[2]); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 2
		}
		if err := config.SaveAtomic(configFile, cfg); err != nil {
			fmt.Fprintf(stderr, "error saving config: %v\n", err)
			return 1
		}
		if strings.EqualFold(strings.TrimSpace(pos[1]), "active_species") && configFile == config.DefaultConfigPath() {
			profPath := growth.DefaultProfilePath()
			_, _ = growth.MigrateLegacyProfileIfNeeded(profPath)
			_, _ = growth.UpdateProfileAtomic(profPath, func(prof *growth.Profile) (bool, error) {
				prof.ActiveSpecies = cfg.ActiveSpecies
				prof.EnsureSpecies(cfg.ActiveSpecies)
				return true, nil
			})
		}
		val, _ := cfg.Get(pos[1])
		r := newUIRenderer(stdout)
		ok := r.NewStyle().Foreground(lipgloss.Color("#4CE0C5")).Bold(true).Render("✓")
		fmt.Fprintf(stdout, "%s Updated %s = %s  (%s)\n", ok, pos[1], val, configFile)
		return 0

	case "reset":
		def := config.DefaultConfig()
		if err := config.SaveAtomic(configFile, def); err != nil {
			fmt.Fprintf(stderr, "error resetting config: %v\n", err)
			return 1
		}
		r := newUIRenderer(stdout)
		ok := r.NewStyle().Foreground(lipgloss.Color("#4CE0C5")).Bold(true).Render("✓")
		fmt.Fprintf(stdout, "%s Reset configuration to defaults (%s)\n", ok, configFile)
		return 0

	default:
		fmt.Fprintf(stderr, "error: unknown config subcommand %q (expected list, edit, get, set, or reset)\n", action)
		return 2
	}
}

func runConfigInteractive(configFile string, stdout, stderr io.Writer) int {
	cfg, _ := config.Load(configFile)
	reg, _ := loadRegistry("")
	var species []string
	for _, th := range reg.ListSpecies() {
		species = append(species, th.Name)
	}
	m := newConfigTUIModel(configFile, cfg, species, stdout)
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithOutput(stdout))
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(stderr, "config tui error: %v\n", err)
		return 1
	}
	return 0
}

func renderConfigTable(stdout io.Writer, configFile string, cfg config.Config) {
	r := newUIRenderer(stdout)
	fmt.Fprintln(stdout, renderBrandHeader(r, "配置总览 / Configuration"))
	fmt.Fprintln(stdout, r.NewStyle().Foreground(lipgloss.Color("#6E82A6")).Render("  "+configFile))
	fmt.Fprintln(stdout)

	onBadge := r.NewStyle().Foreground(lipgloss.Color("#0B1410")).Background(lipgloss.Color("#4CE0C5")).Bold(true).Padding(0, 1)
	offBadge := r.NewStyle().Foreground(lipgloss.Color("#9AA9C2")).Background(lipgloss.Color("#232B3A")).Padding(0, 1)
	valBadge := r.NewStyle().Foreground(lipgloss.Color("#FFE066")).Background(lipgloss.Color("#282518")).Bold(true).Padding(0, 1)
	keyStyle := r.NewStyle().Foreground(lipgloss.Color("#D8E4F8")).Bold(true)
	defStyle := r.NewStyle().Foreground(lipgloss.Color("#637491"))
	descStyle := r.NewStyle().Foreground(lipgloss.Color("#9FB4D6"))
	modStyle := r.NewStyle().Foreground(lipgloss.Color("#FFD166")).Bold(true)

	var lines []string
	for _, spec := range config.AllKeySpecs() {
		val, _ := cfg.Get(spec.Key)
		mark := " "
		if val != spec.Default {
			mark = modStyle.Render("*")
		}
		var badge string
		switch val {
		case "true":
			badge = onBadge.Render("● ON     ")
		case "false":
			badge = offBadge.Render("○ OFF    ")
		default:
			badge = valBadge.Render(padRightDisplay(val, 9))
		}
		line := fmt.Sprintf("%s %s  %s  %s  %s",
			mark,
			keyStyle.Render(padRightDisplay(spec.Key, 20)),
			badge,
			defStyle.Render(padRightDisplay("默认:"+spec.Default, 14)),
			descStyle.Render(spec.Description),
		)
		lines = append(lines, line)
	}

	box := r.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("#2E4466")).
		Padding(0, 1).
		Render(strings.Join(lines, "\n"))
	fmt.Fprintln(stdout, box)
	fmt.Fprintln(stdout, defStyle.Render("  Tip: 直接运行 `hexmoss config` 进入交互式开关面板 · 或 `hexmoss config set <key> <value>`"))
}
