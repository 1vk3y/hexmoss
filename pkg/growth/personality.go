package growth

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"strings"
	"time"
)

// Personality defines an orthogonal individual temperament trait that layers
// distinct behavioral quirks and visual reactions atop any species & locomotion.
type Personality string

const (
	PersonalityCalm    Personality = "calm"
	PersonalityDriven  Personality = "driven"
	PersonalityPlayful Personality = "playful"
	PersonalityFeisty  Personality = "feisty"
)

// PersonalityInfo holds bilingual labels, badge icon, and concise behavior copy.
type PersonalityInfo struct {
	ID      Personality `json:"id"`
	Icon    string      `json:"icon"`
	TitleZh string      `json:"title_zh"`
	TitleEn string      `json:"title_en"`
	DescZh  string      `json:"desc_zh"`
	DescEn  string      `json:"desc_en"`
}

// AllPersonalities returns the canonical ordered list of Nyxo personalities.
func AllPersonalities() []PersonalityInfo {
	return []PersonalityInfo{
		{
			ID:      PersonalityCalm,
			Icon:    "🌙",
			TitleZh: "安静",
			TitleEn: "Calm",
			DescZh:  "偏爱安静停留陪伴，移动极轻缓，零干扰感拉满；轻戳会冒出温柔爱心。",
			DescEn:  "Serene & low-distraction — lingers peacefully and responds to pokes with a gentle heart.",
		},
		{
			ID:      PersonalityDriven,
			Icon:    "🔥",
			TitleZh: "进取",
			TitleEn: "Driven",
			DescZh:  "AI / 终端繁忙时自动进入「超燃」气场状态，燃起像素能量焰为你编码助威。",
			DescEn:  "Ignites a blazing Hyper-Drive pixel aura whenever AI coding enters high gear.",
		},
		{
			ID:      PersonalityPlayful,
			Icon:    "😸",
			TitleZh: "调皮",
			TitleEn: "Playful",
			DescZh:  "好奇张望并轻度跟随鼠标，偶尔在安全边界内探头玩闹，一靠近就嬉皮笑脸溜走。",
			DescEn:  "Curious & cheeky — gently tracks your cursor and peeks playfully while staying out of your way.",
		},
		{
			ID:      PersonalityFeisty,
			Icon:    "💢",
			TitleZh: "暴躁",
			TitleEn: "Feisty",
			DescZh:  "平时高冷自带小脾气，主动点击或戳它会仿佛受冒犯一般原地炸毛暴跳如雷。",
			DescEn:  "Proud & fiery — click or poke it and it throws an adorable pixel tantrum before huffing off.",
		},
	}
}

// NormalizePersonality validates and canonicalizes a raw personality string.
func NormalizePersonality(raw string) (Personality, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "calm", "安静", "quiet":
		return PersonalityCalm, true
	case "driven", "进取", "passionate", "燃":
		return PersonalityDriven, true
	case "playful", "调皮", "cheeky", "mischievous":
		return PersonalityPlayful, true
	case "feisty", "暴躁", "grumpy", "fiery":
		return PersonalityFeisty, true
	default:
		return "", false
	}
}

// PersonalityMetadata returns bilingual info for id (falling back to Calm).
func PersonalityMetadata(raw string) PersonalityInfo {
	p, ok := NormalizePersonality(raw)
	if !ok {
		p = PersonalityCalm
	}
	for _, info := range AllPersonalities() {
		if info.ID == p {
			return info
		}
	}
	return AllPersonalities()[0]
}

// PersonalityLabel returns a compact bilingual badge such as "🔥 进取 / Driven".
func PersonalityLabel(raw string) string {
	info := PersonalityMetadata(raw)
	return fmt.Sprintf("%s %s / %s", info.Icon, info.TitleZh, info.TitleEn)
}

// DefaultPersonalityForSpecies picks a deterministic, varied starting personality
// for newly adopted or legacy migrated species so every partner feels distinct.
func DefaultPersonalityForSpecies(species string, seedTime time.Time) Personality {
	slug := strings.ToLower(strings.TrimSpace(species))
	if seedTime.IsZero() {
		// Deterministic distinct defaults for legacy profiles lacking AdoptedAt.
		switch slug {
		case "astra":
			return PersonalityPlayful
		case "pyro":
			return PersonalityDriven
		case "sylva":
			return PersonalityCalm
		case "lotus":
			return PersonalityCalm
		}
	}
	h := sha256.Sum256([]byte(fmt.Sprintf("nyxo:personality:%s:%d", slug, seedTime.UTC().UnixNano())))
	all := []Personality{PersonalityCalm, PersonalityDriven, PersonalityPlayful, PersonalityFeisty}
	return all[int(binary.BigEndian.Uint16(h[:2]))%len(all)]
}

// ResolveHatchPersonality derives an egg's hatched personality influenced by the
// user's incubation nutrients (with a deterministic tie-breaker from egg timing).
func ResolveHatchPersonality(nut Nutrients, eggID string, startedAt time.Time, heat int) Personality {
	if nut.Total() > 0 {
		dom, _ := nut.Dominant()
		switch dom {
		case "swarm", "compute":
			return PersonalityDriven
		case "grit":
			return PersonalityFeisty
		case "craft":
			return PersonalityPlayful
		case "night":
			return PersonalityCalm
		}
	}
	h := sha256.Sum256([]byte(fmt.Sprintf("nyxo:egg-personality:%s:%d:%d",
		strings.ToLower(strings.TrimSpace(eggID)), startedAt.UTC().Unix(), heat)))
	all := []Personality{PersonalityCalm, PersonalityDriven, PersonalityPlayful, PersonalityFeisty}
	return all[int(binary.BigEndian.Uint16(h[:2]))%len(all)]
}
