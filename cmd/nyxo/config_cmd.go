package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/1vk3y/nyxo/pkg/config"
	"github.com/1vk3y/nyxo/pkg/growth"
)

func runConfigCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("config", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		configFile string
		asJSON     bool
	)
	fs.StringVar(&configFile, "config-file", config.DefaultConfigPath(), "Config JSON path (default ~/.config/nyxo/config.json)")
	fs.BoolVar(&asJSON, "json", false, "Output raw config JSON")
	if err := fs.Parse(movePositionalAfterFlags(args)); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	pos := fs.Args()
	action := "list"
	if len(pos) > 0 {
		action = strings.ToLower(strings.TrimSpace(pos[0]))
	}

	switch action {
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
		fmt.Fprintf(stdout, "nyxo %s — Configuration (%s)\n", Version, configFile)
		fmt.Fprintln(stdout, strings.Repeat("─", 86))
		for _, spec := range config.AllKeySpecs() {
			val, _ := cfg.Get(spec.Key)
			mark := " "
			if val != spec.Default {
				mark = "*"
			}
			fmt.Fprintf(stdout, " %s %-20s = %-11s (default: %-9s)  %s\n", mark, spec.Key, val, spec.Default, spec.Description)
		}
		fmt.Fprintln(stdout, "\nUsage: nyxo config set <key> <value>  |  nyxo config get <key>  |  nyxo config reset")
		return 0

	case "get":
		if len(pos) < 2 {
			fmt.Fprintln(stderr, "usage: nyxo config get <key>")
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
			fmt.Fprintln(stderr, "usage: nyxo config set <key> <value>")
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
			if prof, err := growth.LoadProfile(profPath); err == nil && prof != nil {
				prof.ActiveSpecies = cfg.ActiveSpecies
				prof.EnsureSpecies(cfg.ActiveSpecies)
				_ = growth.SaveProfileAtomic(profPath, prof)
			}
		}
		val, _ := cfg.Get(pos[1])
		fmt.Fprintf(stdout, "Updated %s = %s (%s)\n", pos[1], val, configFile)
		return 0

	case "reset":
		def := config.DefaultConfig()
		if err := config.SaveAtomic(configFile, def); err != nil {
			fmt.Fprintf(stderr, "error resetting config: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "Reset configuration to defaults (%s)\n", configFile)
		return 0

	default:
		fmt.Fprintf(stderr, "error: unknown config subcommand %q (expected list, get, set, or reset)\n", action)
		return 2
	}
}
