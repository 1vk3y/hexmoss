package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"

	"github.com/1vk3y/nyxo/pkg/config"
	"github.com/1vk3y/nyxo/pkg/growth"
	"github.com/1vk3y/nyxo/pkg/sprite"
)

func runStatsCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("stats", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		profileFile string
		customDir   string
		asJSON      bool
	)
	fs.StringVar(&profileFile, "profile-file", growth.DefaultProfilePath(), "Growth profile JSON path")
	fs.StringVar(&customDir, "custom-dir", "", "Optional extra directory for custom JSON species packs")
	fs.BoolVar(&asJSON, "json", false, "Output raw growth profile JSON")
	if err := fs.Parse(movePositionalAfterFlags(args)); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	if profileFile == growth.DefaultProfilePath() {
		_, _ = growth.MigrateLegacyProfileIfNeeded(profileFile)
	}
	prof, _ := growth.LoadProfile(profileFile)
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(prof); err != nil {
			fmt.Fprintf(stderr, "error encoding profile: %v\n", err)
			return 1
		}
		return 0
	}

	reg, _ := loadRegistry(customDir)
	sp := prof.EnsureSpecies(prof.ActiveSpecies)
	th, _ := reg.Get(sp.Species)

	stageTitle := sp.Species
	dexTag := ""
	elemTag := ""
	if th != nil {
		elemTag = sprite.ElementLabel(th.Element)
		if st := th.StageFor(sp.EffectiveDisplayStage()); st != nil {
			if st.Title != "" {
				stageTitle = fmt.Sprintf("%s (%s)", st.Title, st.Name)
			} else if st.Name != "" {
				stageTitle = st.Name
			}
			if st.DexNumber > 0 {
				dexTag = fmt.Sprintf("#%03d ", st.DexNumber)
			}
		}
	}

	needXP := growth.XPForNextLevel(sp.Level)
	pct := 100
	if sp.Level < growth.MaxLevel && needXP > 0 {
		pct = (sp.XP * 100) / needXP
	}
	bar := renderProgressBar(pct, 16)

	unlockedAtlas, totalAtlas := countAtlasProgress(reg, prof)
	allAch := growth.AllAchievements()

	fmt.Fprintf(stdout, "nyxo %s — 成长档案 / Growth Profile\n", Version)
	fmt.Fprintln(stdout, strings.Repeat("─", 66))
	fmt.Fprintf(stdout, "  当前伙伴 / Partner:     %s%s  [%s · %s · Stage %d", dexTag, stageTitle, sp.Species, elemTag, sp.EffectiveDisplayStage())
	if sp.Locked {
		fmt.Fprint(stdout, " · 定形锁 Lock ON")
	}
	fmt.Fprintln(stdout, "]")
	if sp.Level >= growth.MaxLevel {
		fmt.Fprintf(stdout, "  等级 / Level:           Lv.%d MAX  (Total XP: %d)\n", sp.Level, sp.TotalXP)
	} else {
		fmt.Fprintf(stdout, "  等级 / Level:           Lv.%d  [%s] %d/%d XP (%d%%)\n", sp.Level, bar, sp.XP, needXP, pct)
	}
	fmt.Fprintf(stdout, "  图鉴 / Atlas:           %d / %d 形态已解锁 (forms unlocked)\n", unlockedAtlas, totalAtlas)
	fmt.Fprintf(stdout, "  成就 / Achievements:    %d / %d 已达成 (unlocked)\n", len(prof.Achievements), len(allAch))
	fmt.Fprintf(stdout, "  连续活跃 / Streak:      %d 天 (day(s))\n", prof.StreakDays)
	fmt.Fprintln(stdout, strings.Repeat("─", 66))
	fmt.Fprintf(stdout, "  轮次 Turns: %-4d  工具 Tools: %-4d  协作 Swarm: %-3d  审批 Approvals: %-3d  修复 Recoveries: %d\n",
		prof.TotalTurns, prof.TotalTools, prof.TotalSubagentRuns, prof.TotalApprovals, prof.TotalRecoveries)

	if len(prof.CLICounts) > 0 {
		keys := make([]string, 0, len(prof.CLICounts))
		for k := range prof.CLICounts {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, fmt.Sprintf("%s:%d", k, prof.CLICounts[k]))
		}
		fmt.Fprintf(stdout, "  AI CLIs:                %s\n", strings.Join(parts, "  "))
	}

	if len(prof.Achievements) > 0 {
		fmt.Fprintln(stdout, "\n  已解锁成就 / Unlocked Achievements:")
		for _, a := range allAch {
			if ts, ok := prof.Achievements[a.ID]; ok {
				fmt.Fprintf(stdout, "    ★ %-10s %-18s (+%d XP · %s)\n", a.Title, a.Name, a.RewardXP, ts.Local().Format("2006-01-02"))
			}
		}
	}
	return 0
}

func runAtlasCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("atlas", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		profileFile string
		customDir   string
	)
	fs.StringVar(&profileFile, "profile-file", growth.DefaultProfilePath(), "Growth profile JSON path")
	fs.StringVar(&customDir, "custom-dir", "", "Optional extra directory for custom JSON species packs")
	if err := fs.Parse(movePositionalAfterFlags(args)); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	if profileFile == growth.DefaultProfilePath() {
		_, _ = growth.MigrateLegacyProfileIfNeeded(profileFile)
	}
	prof, _ := growth.LoadProfile(profileFile)
	reg, _ := loadRegistry(customDir)
	unlockedAtlas, totalAtlas := countAtlasProgress(reg, prof)

	fmt.Fprintf(stdout, "nyxo %s — 图鉴 / Atlas (%d / %d 已解锁)\n", Version, unlockedAtlas, totalAtlas)
	fmt.Fprintln(stdout, strings.Repeat("─", 78))

	for _, th := range reg.List() {
		sp := prof.EnsureSpecies(th.Name)
		for _, entry := range th.AtlasEntries() {
			unlocked := sp.HasUnlockedStage(entry.Stage)
			mark := "[ ]"
			if unlocked {
				mark = "[★]"
			}
			dexStr := "---"
			if entry.DexNumber > 0 {
				dexStr = fmt.Sprintf("#%03d", entry.DexNumber)
			}
			label := entry.Name
			if entry.Title != "" {
				label = fmt.Sprintf("%s (%s)", entry.Title, entry.Name)
			}
			fmt.Fprintf(stdout, "  %s %-5s %-18s  species=%-7s stage=%d  Lv.%-2d+  [%s]\n",
				mark, dexStr, label, entry.Species, entry.Stage, entry.MinLevel, sprite.ElementLabel(entry.Element))
		}
	}
	return 0
}

func runLockCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("lock", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		profileFile string
		configFile  string
		customDir   string
		speciesFlag string
		lockFlag    string
		stageFlag   string
		selectFlag  bool
	)
	fs.StringVar(&profileFile, "profile-file", growth.DefaultProfilePath(), "Growth profile JSON path")
	fs.StringVar(&configFile, "config-file", config.DefaultConfigPath(), "Config JSON path")
	fs.StringVar(&customDir, "custom-dir", "", "Optional extra directory for custom JSON species packs")
	fs.StringVar(&speciesFlag, "species", "", "Species slug to configure (defaults to active partner)")
	fs.StringVar(&lockFlag, "lock", "", "Toggle form lock (定形锁, prevent evolution): on or off")
	fs.StringVar(&stageFlag, "stage", "", "Override displayed evolution form: 1, 2, 3, or auto")
	fs.BoolVar(&selectFlag, "select", false, "Set --species as your active partner")
	if err := fs.Parse(movePositionalAfterFlags(args)); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	if profileFile == growth.DefaultProfilePath() {
		_, _ = growth.MigrateLegacyProfileIfNeeded(profileFile)
	}
	prof, _ := growth.LoadProfile(profileFile)
	reg, _ := loadRegistry(customDir)

	target := strings.ToLower(strings.TrimSpace(speciesFlag))
	if target == "" {
		target = prof.ActiveSpecies
	}
	th, ok := reg.Get(target)
	if !ok {
		fmt.Fprintf(stderr, "error: %s\n", sprite.FormatUnknownThemeMessage(target, reg.Suggest(target, 3)))
		return 1
	}

	if selectFlag {
		prof.ActiveSpecies = th.Name
		if cfg, err := config.Load(configFile); err == nil {
			cfg.ActiveSpecies = th.Name
			_ = config.SaveAtomic(configFile, cfg)
		}
	}
	sp := prof.EnsureSpecies(th.Name)

	if strings.TrimSpace(lockFlag) != "" {
		switch strings.ToLower(strings.TrimSpace(lockFlag)) {
		case "on", "true", "1", "yes":
			sp.Locked = true
		case "off", "false", "0", "no":
			sp.Locked = false
		default:
			fmt.Fprintf(stderr, "error: invalid --lock %q (expected on or off)\n", lockFlag)
			return 2
		}
	}

	if strings.TrimSpace(stageFlag) != "" {
		sf := strings.ToLower(strings.TrimSpace(stageFlag))
		if sf == "auto" || sf == "0" {
			sp.DisplayStageOverride = 0
		} else {
			n, err := strconv.Atoi(sf)
			if err != nil || n < 1 || n > th.StageCount() {
				fmt.Fprintf(stderr, "error: invalid --stage %q (expected 1..%d or auto)\n", stageFlag, th.StageCount())
				return 2
			}
			if !sp.HasUnlockedStage(n) {
				minLv := 1
				if st := th.StageFor(n); st != nil {
					minLv = st.MinLevel
				}
				fmt.Fprintf(stderr, "error: stage %d for %q is locked (requires Lv.%d; current Lv.%d)\n", n, th.Name, minLv, sp.Level)
				return 1
			}
			sp.DisplayStageOverride = n
		}
	}

	if err := growth.SaveProfileAtomic(profileFile, prof); err != nil {
		fmt.Fprintf(stderr, "error saving profile: %v\n", err)
		return 1
	}

	fmt.Fprintf(stdout, "Updated %s: Lv.%d, Stage %d (display=%d, lock=%v, active=%v)\n",
		sp.Species, sp.Level, sp.Stage, sp.EffectiveDisplayStage(), sp.Locked, prof.ActiveSpecies == sp.Species)
	return 0
}

func countAtlasProgress(reg *sprite.Registry, prof *growth.Profile) (unlocked int, total int) {
	if reg == nil {
		return 0, 0
	}
	for _, th := range reg.List() {
		sp := prof.EnsureSpecies(th.Name)
		for _, entry := range th.AtlasEntries() {
			total++
			if sp.HasUnlockedStage(entry.Stage) {
				unlocked++
			}
		}
	}
	return unlocked, total
}

func renderProgressBar(pct, width int) string {
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	filled := (pct * width) / 100
	if filled > width {
		filled = width
	}
	return strings.Repeat("█", filled) + strings.Repeat("░", width-filled)
}
