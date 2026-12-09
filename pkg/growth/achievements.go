package growth

import "time"

// AchievementDef describes a declarative coding milestone achievement.
type AchievementDef struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Title         string `json:"title"`
	Description   string `json:"description"`
	RewardXP      int    `json:"reward_xp"`
	RewardSpecies string `json:"reward_species,omitempty"`
}

// AllAchievements returns all built-in achievements in canonical display order.
func AllAchievements() []AchievementDef {
	return []AchievementDef{
		{
			ID:          "first_spark",
			Name:        "First Spark",
			Title:       "初遇火花",
			Description: "Complete your first AI coding turn.",
			RewardXP:    20,
		},
		{
			ID:          "ten_turns",
			Name:        "In The Flow",
			Title:       "渐入佳境",
			Description: "Complete 10 AI coding turns.",
			RewardXP:    30,
		},
		{
			ID:          "century_coder",
			Name:        "Century Coder",
			Title:       "百战码神",
			Description: "Complete 100 AI coding turns.",
			RewardXP:    60,
		},
		{
			ID:          "tool_smith",
			Name:        "Tool Smith",
			Title:       "工具匠人",
			Description: "Trigger 50 tool executions with your AI companion.",
			RewardXP:    30,
		},
		{
			ID:          "swarm_rookie",
			Name:        "Swarm Rookie",
			Title:       "蜂群初现",
			Description: "Launch your first parallel subagent workflow.",
			RewardXP:    25,
		},
		{
			ID:          "swarm_commander",
			Name:        "Swarm Commander",
			Title:       "蜂群指挥官",
			Description: "Run 20 subagent workflows or 3+ subagents simultaneously.",
			RewardXP:    50,
		},
		{
			ID:          "trust_and_verify",
			Name:        "Trust & Verify",
			Title:       "审慎之眼",
			Description: "Respond to 15 tool approval prompts.",
			RewardXP:    35,
		},
		{
			ID:          "bug_slayer",
			Name:        "Bug Slayer",
			Title:       "逆境翻盘",
			Description: "Recover from an error state and finish cleanly 5 times.",
			RewardXP:    40,
		},
		{
			ID:          "night_owl",
			Name:        "Night Owl",
			Title:       "深夜码农",
			Description: "Complete a coding turn between 00:00 and 05:00 local time.",
			RewardXP:    35,
		},
		{
			ID:          "polyglot_trainer",
			Name:        "Polyglot Trainer",
			Title:       "多栖训练家",
			Description: "Collaborate across 2 or more distinct AI CLIs.",
			RewardXP:    40,
		},
		{
			ID:          "streak_3",
			Name:        "3-Day Streak",
			Title:       "三日连击",
			Description: "Code with your companion for 3 consecutive days.",
			RewardXP:    40,
		},
		{
			ID:          "first_evolution",
			Name:        "First Evolution",
			Title:       "初次进化",
			Description: "Evolve any species to Stage 2 (Lv.10).",
			RewardXP:    50,
		},
		{
			ID:          "apex_form",
			Name:        "Apex Form",
			Title:       "终极形态",
			Description: "Evolve any species to Stage 3 (Lv.25).",
			RewardXP:    60,
		},
		{
			ID:          "egg_keeper",
			Name:        "Egg Keeper",
			Title:       "孵蛋守护者",
			Description: "Incubate and hatch your first mystery egg.",
			RewardXP:    30,
		},
		{
			ID:          "balanced_diet",
			Name:        "Balanced Diet",
			Title:       "五维均衡",
			Description: "Accumulate at least 20 points across all 5 AI feeding nutrients.",
			RewardXP:    45,
		},
		{
			ID:          "trio_collector",
			Name:        "Trio Collector",
			Title:       "三栖伙伴",
			Description: "Adopt or train 3 distinct species in your Atlas.",
			RewardXP:    60,
		},
		{
			ID:          "first_trade",
			Name:        "Quantum Handshake",
			Title:       "量子握手",
			Description: "Complete your first cryptographically signed creature trade.",
			RewardXP:    40,
		},
		{
			ID:          "chroma_spark",
			Name:        "Chroma Resonance",
			Title:       "棱彩异变",
			Description: "Awaken a rare Chroma hue mutation during a signed trade.",
			RewardXP:    80,
		},
	}
}

func achievementSatisfied(id string, p *Profile, turnCompleted bool, now time.Time) bool {
	if p == nil {
		return false
	}
	switch id {
	case "first_spark":
		return p.TotalTurns >= 1
	case "ten_turns":
		return p.TotalTurns >= 10
	case "century_coder":
		return p.TotalTurns >= 100
	case "tool_smith":
		return p.TotalTools >= 50
	case "swarm_rookie":
		return p.TotalSubagentRuns >= 1
	case "swarm_commander":
		return p.TotalSubagentRuns >= 20 || p.MaxParallelSubagents >= 3
	case "trust_and_verify":
		return p.TotalApprovals >= 15
	case "bug_slayer":
		return p.TotalRecoveries >= 5
	case "night_owl":
		if !turnCompleted {
			return false
		}
		h := now.Local().Hour()
		return h >= 0 && h < 5
	case "polyglot_trainer":
		activeCLIs := 0
		for k, v := range p.CLICounts {
			if k != "" && k != "generic" && v > 0 {
				activeCLIs++
			}
		}
		return activeCLIs >= 2
	case "streak_3":
		return p.StreakDays >= 3
	case "first_evolution":
		return p.HighestStageAcrossSpecies() >= 2
	case "apex_form":
		return p.HighestStageAcrossSpecies() >= 3
	case "egg_keeper":
		return p.TotalHatched >= 1
	case "balanced_diet":
		return p.Nutrients.AllAtLeast(20)
	case "trio_collector":
		return p.OwnedSpeciesCount() >= 3
	case "first_trade":
		return p.TotalTrades >= 1
	case "chroma_spark":
		for _, sp := range p.Species {
			if sp != nil && sp.Chroma {
				return true
			}
		}
		return false
	default:
		return false
	}
}
