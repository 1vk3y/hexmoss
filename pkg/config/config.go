package config

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	ConfigVersion  = 1
	EnvConfigPath  = "HEXMOSS_CONFIG"
	MaxConfigBytes = 32 * 1024
)

// Config defines the unified behavior switches shared bidirectionally between
// the `hexmoss` CLI and `Hexmoss.app` (macOS overlay). Every switch has a sane default.
type Config struct {
	Version           int      `json:"version"`
	ActiveSpecies     string   `json:"active_species"`
	Placement         string   `json:"placement"`                   // attached | floating
	TerminalOnly      bool     `json:"terminal_only"`               // true: show only on active Agent CLI windows/tabs
	OcclusionSync     bool     `json:"occlusion_sync"`              // true: share normal z-order so other apps cover cleanly
	ITermAutomation   bool     `json:"iterm_automation"`            // false: opt-in iTerm2 AppleScript bridge (split panes & text reading)
	AvoidText         bool     `json:"avoid_text"`                  // true: enable text avoidance / habitat terrain interaction
	TextInteraction   string   `json:"text_interaction"`            // terrain | dodge | off
	ClickThrough      bool     `json:"click_through"`               // false: allow hover pill & drag fine-tuning
	PopOutUrgent      bool     `json:"pop_out_urgent"`              // false: keep menu-bar alert without popping over other apps
	ShowPillOnHover   bool     `json:"show_pill_on_hover"`          // true: hidden at rest; reveal translucent #ID+name+status bottom pill on hover
	Scale             string   `json:"scale"`                       // small | medium | large
	Speed             string   `json:"speed"`                       // fast | medium | slow | off
	Locale            string   `json:"locale"`                      // zh | en
	ProgressionTheme  string   `json:"progression_theme,omitempty"` // auto | default | <dlc-id>
	DisabledDLCs      []string `json:"disabled_dlcs,omitempty"`     // disabled DLC pack IDs
	AnchorInsetRight  float64  `json:"anchor_inset_right"`          // right margin inside terminal window/pane (pt)
	AnchorInsetBottom float64  `json:"anchor_inset_bottom"`         // bottom inset above statusLine/prompt (pt)
	FloatingX         *float64 `json:"floating_x,omitempty"`
	FloatingY         *float64 `json:"floating_y,omitempty"`
}

// KeySpec documents one user-configurable key for `hexmoss config list`.
type KeySpec struct {
	Key         string
	Default     string
	Allowed     string
	Description string
}

// DefaultConfig returns Hexmoss's recommended default configuration.
func DefaultConfig() Config {
	return Config{
		Version:           ConfigVersion,
		ActiveSpecies:     "astra",
		Placement:         "attached",
		TerminalOnly:      true,
		OcclusionSync:     true,
		ITermAutomation:   false,
		AvoidText:         true,
		TextInteraction:   "terrain",
		ClickThrough:      false,
		PopOutUrgent:      false,
		ShowPillOnHover:   true,
		Scale:             "medium",
		Speed:             "medium",
		Locale:            "zh",
		ProgressionTheme:  "auto",
		AnchorInsetRight:  24,
		AnchorInsetBottom: 78,
	}
}

// AllKeySpecs returns canonical documentation for all user-facing config keys.
func AllKeySpecs() []KeySpec {
	return []KeySpec{
		{Key: "active_species", Default: "astra", Allowed: "<species slug>", Description: "当前陪伴物种 / Active partner species"},
		{Key: "placement", Default: "attached", Allowed: "attached | floating", Description: "贴附终端窗口或全局悬浮 / Dock to terminal or float globally"},
		{Key: "terminal_only", Default: "true", Allowed: "true | false", Description: "仅在开启 Agent CLI 的窗口显示 / Only show on Agent CLI windows"},
		{Key: "occlusion_sync", Default: "true", Allowed: "true | false", Description: "同层级自然遮挡（不盖住其他应用）/ Match terminal z-order"},
		{Key: "iterm_automation", Default: "false", Allowed: "true | false", Description: "iTerm2 增强联动（分屏精准定位与读屏踩字，需 macOS 自动化权限）/ Opt-in iTerm2 AppleScript pane & text bridge"},
		{Key: "avoid_text", Default: "true", Allowed: "true | false", Description: "开启文字避让与生态互动总开关 / Enable terminal text avoidance"},
		{Key: "text_interaction", Default: "terrain", Allowed: "terrain | dodge | off", Description: "终端文字互动模式（生态地形/轻量避让/关闭）/ Text habitat mode"},
		{Key: "click_through", Default: "false", Allowed: "true | false", Description: "常驻点击穿透 / Always pass mouse clicks through"},
		{Key: "pop_out_urgent", Default: "false", Allowed: "true | false", Description: "审批或报错时突破遮挡置顶提醒 / Float above apps on approval/error"},
		{Key: "show_pill_on_hover", Default: "true", Allowed: "true | false", Description: "静置隐藏胶囊，鼠标移上时在底部显示无边框透明 #编号/名称与状态胶囊 / Reveal translucent bottom pill on hover"},
		{Key: "scale", Default: "medium", Allowed: "small | medium | large", Description: "像素尺寸 / Sprite display scale"},
		{Key: "speed", Default: "medium", Allowed: "fast | medium | slow | off", Description: "动画速度 / Animation cadence (off = reduced motion)"},
		{Key: "locale", Default: "zh", Allowed: "zh | en", Description: "菜单界面语言 / Menu UI language"},
		{Key: "progression_theme", Default: "auto", Allowed: "auto | default | <dlc-id>", Description: "境界/称号展示皮肤（跟随当前资料片或全局指定）/ Pluggable DLC rank skin"},
		{Key: "anchor_inset_right", Default: "24", Allowed: "0..2000", Description: "贴附右边距 (pt) / Right inset inside terminal"},
		{Key: "anchor_inset_bottom", Default: "78", Allowed: "0..2000", Description: "贴附底边距 (pt) / Bottom inset above statusLine"},
	}
}

// DefaultConfigPath resolves ~/.config/hexmoss/config.json (respecting HEXMOSS_CONFIG & XDG_CONFIG_HOME).
func DefaultConfigPath() string {
	if env := strings.TrimSpace(os.Getenv(EnvConfigPath)); env != "" {
		return env
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, "hexmoss", "config.json")
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		return filepath.Join(home, ".config", "hexmoss", "config.json")
	}
	return filepath.Join(os.TempDir(), "hexmoss-config.json")
}

// Load reads Config from path on top of DefaultConfig() so omitted fields keep
// their recommended defaults. Missing files cleanly return DefaultConfig().
func Load(path string) (Config, error) {
	cfg := DefaultConfig()
	if strings.TrimSpace(path) == "" {
		return cfg, nil
	}
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, err
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, MaxConfigBytes+1))
	if err != nil {
		return cfg, err
	}
	if len(data) > MaxConfigBytes {
		return cfg, fmt.Errorf("config file exceeds %d bytes", MaxConfigBytes)
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return DefaultConfig(), fmt.Errorf("parse config: %w", err)
	}
	cfg.Normalize()
	return cfg, nil
}

// Normalize clamps out-of-range values back to safe defaults.
func (c *Config) Normalize() {
	def := DefaultConfig()
	if c.Version <= 0 {
		c.Version = ConfigVersion
	}
	c.ActiveSpecies = strings.ToLower(strings.TrimSpace(c.ActiveSpecies))
	if c.ActiveSpecies == "" {
		c.ActiveSpecies = def.ActiveSpecies
	}
	switch strings.ToLower(strings.TrimSpace(c.Placement)) {
	case "attached", "floating":
		c.Placement = strings.ToLower(strings.TrimSpace(c.Placement))
	default:
		c.Placement = def.Placement
	}
	switch strings.ToLower(strings.TrimSpace(c.Scale)) {
	case "small", "medium", "large":
		c.Scale = strings.ToLower(strings.TrimSpace(c.Scale))
	default:
		c.Scale = def.Scale
	}
	switch strings.ToLower(strings.TrimSpace(c.Speed)) {
	case "fast", "medium", "slow", "off":
		c.Speed = strings.ToLower(strings.TrimSpace(c.Speed))
	default:
		c.Speed = def.Speed
	}
	switch strings.ToLower(strings.TrimSpace(c.TextInteraction)) {
	case "terrain", "dodge", "off":
		c.TextInteraction = strings.ToLower(strings.TrimSpace(c.TextInteraction))
	default:
		if !c.AvoidText {
			c.TextInteraction = "off"
		} else {
			c.TextInteraction = def.TextInteraction
		}
	}
	if !c.AvoidText && c.TextInteraction != "off" {
		c.TextInteraction = "off"
	} else if c.TextInteraction == "off" {
		c.AvoidText = false
	}
	switch strings.ToLower(strings.TrimSpace(c.Locale)) {
	case "zh", "en":
		c.Locale = strings.ToLower(strings.TrimSpace(c.Locale))
	default:
		c.Locale = def.Locale
	}
	c.ProgressionTheme = strings.ToLower(strings.TrimSpace(c.ProgressionTheme))
	if c.ProgressionTheme == "" {
		c.ProgressionTheme = def.ProgressionTheme
	}
	if len(c.DisabledDLCs) > 0 {
		seen := make(map[string]bool, len(c.DisabledDLCs))
		clean := make([]string, 0, len(c.DisabledDLCs))
		for _, id := range c.DisabledDLCs {
			s := strings.ToLower(strings.TrimSpace(id))
			if s != "" && !seen[s] {
				seen[s] = true
				clean = append(clean, s)
			}
		}
		c.DisabledDLCs = clean
	}
	if c.AnchorInsetRight < 0 || c.AnchorInsetRight > 2000 {
		c.AnchorInsetRight = def.AnchorInsetRight
	}
	if c.AnchorInsetBottom < 0 || c.AnchorInsetBottom > 2000 {
		c.AnchorInsetBottom = def.AnchorInsetBottom
	}
}

// Get returns the string representation of a single config key.
func (c Config) Get(key string) (string, error) {
	switch normalizeKey(key) {
	case "active_species":
		return c.ActiveSpecies, nil
	case "placement":
		return c.Placement, nil
	case "terminal_only":
		return strconv.FormatBool(c.TerminalOnly), nil
	case "occlusion_sync":
		return strconv.FormatBool(c.OcclusionSync), nil
	case "iterm_automation":
		return strconv.FormatBool(c.ITermAutomation), nil
	case "avoid_text":
		return strconv.FormatBool(c.AvoidText), nil
	case "text_interaction":
		return c.TextInteraction, nil
	case "click_through":
		return strconv.FormatBool(c.ClickThrough), nil
	case "pop_out_urgent":
		return strconv.FormatBool(c.PopOutUrgent), nil
	case "show_pill_on_hover", "hover_pill", "show_nameplate", "nameplate", "always_show_pill":
		return strconv.FormatBool(c.ShowPillOnHover), nil
	case "scale":
		return c.Scale, nil
	case "speed":
		return c.Speed, nil
	case "locale":
		return c.Locale, nil
	case "progression_theme":
		if strings.TrimSpace(c.ProgressionTheme) == "" {
			return "auto", nil
		}
		return c.ProgressionTheme, nil
	case "anchor_inset_right":
		return strconv.FormatFloat(c.AnchorInsetRight, 'f', -1, 64), nil
	case "anchor_inset_bottom":
		return strconv.FormatFloat(c.AnchorInsetBottom, 'f', -1, 64), nil
	default:
		return "", fmt.Errorf("unknown config key %q", key)
	}
}

// Set validates and updates a single config key.
func (c *Config) Set(key, rawValue string) error {
	val := strings.TrimSpace(rawValue)
	switch normalizeKey(key) {
	case "active_species":
		s := strings.ToLower(val)
		if s == "" {
			return fmt.Errorf("active_species cannot be empty")
		}
		c.ActiveSpecies = s
	case "placement":
		s := strings.ToLower(val)
		if s != "attached" && s != "floating" {
			return fmt.Errorf("invalid placement %q (expected attached or floating)", rawValue)
		}
		c.Placement = s
	case "terminal_only":
		b, err := parseBoolFlexible(val)
		if err != nil {
			return err
		}
		c.TerminalOnly = b
	case "occlusion_sync":
		b, err := parseBoolFlexible(val)
		if err != nil {
			return err
		}
		c.OcclusionSync = b
	case "iterm_automation":
		b, err := parseBoolFlexible(val)
		if err != nil {
			return err
		}
		c.ITermAutomation = b
	case "avoid_text":
		b, err := parseBoolFlexible(val)
		if err != nil {
			return err
		}
		c.AvoidText = b
		if !b {
			c.TextInteraction = "off"
		} else if c.TextInteraction == "" || c.TextInteraction == "off" {
			c.TextInteraction = "terrain"
		}
	case "text_interaction":
		s := strings.ToLower(val)
		if s != "terrain" && s != "dodge" && s != "off" {
			return fmt.Errorf("invalid text_interaction %q (expected terrain, dodge, or off)", rawValue)
		}
		c.TextInteraction = s
		c.AvoidText = (s != "off")
	case "click_through":
		b, err := parseBoolFlexible(val)
		if err != nil {
			return err
		}
		c.ClickThrough = b
	case "pop_out_urgent":
		b, err := parseBoolFlexible(val)
		if err != nil {
			return err
		}
		c.PopOutUrgent = b
	case "show_pill_on_hover", "hover_pill", "show_nameplate", "nameplate", "always_show_pill":
		b, err := parseBoolFlexible(val)
		if err != nil {
			return err
		}
		c.ShowPillOnHover = b
	case "scale":
		s := strings.ToLower(val)
		if s != "small" && s != "medium" && s != "large" {
			return fmt.Errorf("invalid scale %q (expected small, medium, or large)", rawValue)
		}
		c.Scale = s
	case "speed":
		s := strings.ToLower(val)
		if s != "fast" && s != "medium" && s != "slow" && s != "off" {
			return fmt.Errorf("invalid speed %q (expected fast, medium, slow, or off)", rawValue)
		}
		c.Speed = s
	case "locale":
		s := strings.ToLower(val)
		if s == "bilingual" {
			s = "zh"
		}
		if s != "zh" && s != "en" {
			return fmt.Errorf("invalid locale %q (expected zh or en)", rawValue)
		}
		c.Locale = s
	case "progression_theme":
		s := strings.ToLower(val)
		if s == "" {
			s = "auto"
		}
		c.ProgressionTheme = s
	case "anchor_inset_right":
		n, err := strconv.ParseFloat(val, 64)
		if err != nil || n < 0 || n > 2000 {
			return fmt.Errorf("invalid anchor_inset_right %q (expected 0..2000)", rawValue)
		}
		c.AnchorInsetRight = n
	case "anchor_inset_bottom":
		n, err := strconv.ParseFloat(val, 64)
		if err != nil || n < 0 || n > 2000 {
			return fmt.Errorf("invalid anchor_inset_bottom %q (expected 0..2000)", rawValue)
		}
		c.AnchorInsetBottom = n
	default:
		return fmt.Errorf("unknown config key %q (run `hexmoss config list` to view all keys)", key)
	}
	return nil
}

// SaveAtomic writes cfg atomically with 0600 permissions so Hexmoss.app hot-reloads cleanly.
func SaveAtomic(path string, cfg Config) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("config path is empty")
	}
	cfg.Normalize()
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp config: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }

	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		cleanup()
		return err
	}
	return nil
}

func normalizeKey(k string) string {
	s := strings.ToLower(strings.TrimSpace(k))
	return strings.ReplaceAll(s, "-", "_")
}

// IsDLCDisabled reports whether dlcID is currently disabled in user config.
func (c Config) IsDLCDisabled(dlcID string) bool {
	target := strings.ToLower(strings.TrimSpace(dlcID))
	for _, id := range c.DisabledDLCs {
		if strings.EqualFold(strings.TrimSpace(id), target) {
			return true
		}
	}
	return false
}

// SetDLCEnabled toggles dlcID in DisabledDLCs cleanly.
func (c *Config) SetDLCEnabled(dlcID string, enabled bool) {
	target := strings.ToLower(strings.TrimSpace(dlcID))
	if target == "" {
		return
	}
	filtered := make([]string, 0, len(c.DisabledDLCs))
	for _, id := range c.DisabledDLCs {
		if !strings.EqualFold(strings.TrimSpace(id), target) {
			filtered = append(filtered, strings.ToLower(strings.TrimSpace(id)))
		}
	}
	if !enabled {
		filtered = append(filtered, target)
	}
	c.DisabledDLCs = filtered
}

func parseBoolFlexible(raw string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "true", "on", "yes", "1":
		return true, nil
	case "false", "off", "no", "0":
		return false, nil
	default:
		return false, fmt.Errorf("invalid boolean %q (expected true/false or on/off)", raw)
	}
}
