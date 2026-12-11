package forge

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

var safeKeychainAccountRe = regexp.MustCompile(`^[a-z0-9._:-]{1,64}$`)

const (
	ForgeConfigVersion   = 1
	EnvForgeConfigPath   = "NYXO_FORGE_CONFIG"
	MaxForgeConfigBytes  = 32 * 1024
	KeychainServiceName  = "dev.nyxo.forge.apikey"
	KeychainAccountField = "default"
)

// Supported BYOK AI providers for `nyxo forge`.
const (
	ProviderOpenAI     = "openai"
	ProviderAnthropic  = "anthropic"
	ProviderGemini     = "gemini"
	ProviderOpenRouter = "openrouter"
	ProviderDeepSeek   = "deepseek"
	ProviderOllama     = "ollama"
	ProviderCustom     = "custom"
)

// ForgeConfig stores the user's BYOK AI slot and Creator Tag metadata.
// API keys are NEVER written in plaintext to this file: they are resolved from
// an environment variable or the macOS Keychain.
type ForgeConfig struct {
	Version        int      `json:"version"`
	Provider       string   `json:"provider"`                    // openai | anthropic | gemini | openrouter | deepseek | ollama | custom
	BaseURL        string   `json:"base_url,omitempty"`          // optional endpoint override
	Model          string   `json:"model,omitempty"`             // text model ID
	APIKeyEnv      string   `json:"api_key_env,omitempty"`       // env var holding API key
	DefaultMode    string   `json:"default_mode,omitempty"`      // auto | image | text
	ImageProvider  string   `json:"image_provider,omitempty"`    // gemini | openai | openrouter | custom
	ImageBaseURL   string   `json:"image_base_url,omitempty"`    // optional image endpoint override (e.g. ComfyUI/Flux proxy)
	ImageModel     string   `json:"image_model,omitempty"`       // image model ID (e.g. gemini-2.5-flash-image, gpt-image-1)
	ImageAPIKeyEnv string   `json:"image_api_key_env,omitempty"` // optional separate env var for image provider
	ProxyURL       string   `json:"proxy_url,omitempty"`         // optional outbound HTTP/SOCKS5 proxy override
	UseKeychain    bool     `json:"use_keychain,omitempty"`      // read key from macOS Keychain
	CreatorHandle  string   `json:"creator_handle,omitempty"`    // e.g. "@1vk3y"
	CreatorTag     string   `json:"creator_tag,omitempty"`       // short signature badge
	DefaultSize    string   `json:"default_size,omitempty"`      // "32x32" | "24x24" | "22x16"
	PoolSources    []string `json:"pool_sources,omitempty"`      // subscribed community egg pool URLs/paths
}

// DefaultForgeConfig returns sensible defaults ready for BYOK configuration.
func DefaultForgeConfig() ForgeConfig {
	return ForgeConfig{
		Version:     ForgeConfigVersion,
		Provider:    ProviderGemini,
		DefaultMode: "auto",
		DefaultSize: "32x32",
	}
}

// DefaultForgeConfigPath resolves ~/.config/nyxo/forge.json.
func DefaultForgeConfigPath() string {
	if env := strings.TrimSpace(os.Getenv(EnvForgeConfigPath)); env != "" {
		return env
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, "nyxo", "forge.json")
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		return filepath.Join(home, ".config", "nyxo", "forge.json")
	}
	return filepath.Join(os.TempDir(), "nyxo-forge.json")
}

// DefaultIdentityKeyPath resolves ~/.config/nyxo/creator_ed25519.key.
func DefaultIdentityKeyPath() string {
	return filepath.Join(filepath.Dir(DefaultForgeConfigPath()), "creator_ed25519.key")
}

// DefaultUserPacksDir resolves ~/.config/nyxo/packs where registered species packs live.
func DefaultUserPacksDir() string {
	return filepath.Join(filepath.Dir(DefaultForgeConfigPath()), "packs")
}

// LoadForgeConfig loads ~/.config/nyxo/forge.json, falling back to defaults if absent.
func LoadForgeConfig(path string) (ForgeConfig, error) {
	cfg := DefaultForgeConfig()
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

	data, err := io.ReadAll(io.LimitReader(f, MaxForgeConfigBytes+1))
	if err != nil {
		return cfg, err
	}
	if len(data) > MaxForgeConfigBytes {
		return cfg, fmt.Errorf("forge config exceeds %d bytes", MaxForgeConfigBytes)
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return DefaultForgeConfig(), fmt.Errorf("parse forge config: %w", err)
	}
	cfg.Normalize()
	return cfg, nil
}

// Normalize clamps and cleans fields in ForgeConfig.
func (c *ForgeConfig) Normalize() {
	if c.Version <= 0 {
		c.Version = ForgeConfigVersion
	}
	p := strings.ToLower(strings.TrimSpace(c.Provider))
	switch p {
	case ProviderOpenAI, ProviderAnthropic, ProviderGemini, ProviderOpenRouter, ProviderDeepSeek, ProviderOllama, ProviderCustom:
		c.Provider = p
	default:
		c.Provider = ProviderOpenAI
	}
	c.BaseURL = strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	c.Model = strings.TrimSpace(c.Model)
	c.APIKeyEnv = strings.TrimSpace(c.APIKeyEnv)
	switch strings.ToLower(strings.TrimSpace(c.DefaultMode)) {
	case "image", "text", "auto":
		c.DefaultMode = strings.ToLower(strings.TrimSpace(c.DefaultMode))
	default:
		c.DefaultMode = "auto"
	}
	ip := strings.ToLower(strings.TrimSpace(c.ImageProvider))
	switch ip {
	case ProviderGemini, ProviderOpenAI, ProviderOpenRouter, ProviderCustom:
		c.ImageProvider = ip
	default:
		c.ImageProvider = ""
	}
	c.ImageBaseURL = strings.TrimRight(strings.TrimSpace(c.ImageBaseURL), "/")
	c.ImageModel = strings.TrimSpace(c.ImageModel)
	c.ImageAPIKeyEnv = strings.TrimSpace(c.ImageAPIKeyEnv)
	c.ProxyURL = strings.TrimSpace(c.ProxyURL)
	c.CreatorHandle = sanitizeCreatorHandle(c.CreatorHandle)
	c.CreatorTag = strings.TrimSpace(c.CreatorTag)
	if len([]rune(c.CreatorTag)) > 24 {
		c.CreatorTag = string([]rune(c.CreatorTag)[:24])
	}
	switch strings.ToLower(strings.TrimSpace(c.DefaultSize)) {
	case "22x16", "24x24", "32x32":
		c.DefaultSize = strings.ToLower(strings.TrimSpace(c.DefaultSize))
	default:
		c.DefaultSize = "32x32"
	}
}

// SaveForgeConfigAtomic writes forge.json atomically with 0600 permissions.
func SaveForgeConfigAtomic(path string, cfg ForgeConfig) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("forge config path is empty")
	}
	cfg.Normalize()
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create forge config dir: %w", err)
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, ".forge-cfg-*.tmp")
	if err != nil {
		return err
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

// EffectiveBaseURL returns the configured or default API endpoint for c.Provider.
func (c ForgeConfig) EffectiveBaseURL() string {
	if c.BaseURL != "" {
		return c.BaseURL
	}
	switch c.Provider {
	case ProviderOpenAI:
		return "https://api.openai.com/v1"
	case ProviderAnthropic:
		return "https://api.anthropic.com/v1"
	case ProviderGemini:
		return "https://generativelanguage.googleapis.com/v1beta"
	case ProviderOpenRouter:
		return "https://openrouter.ai/api/v1"
	case ProviderDeepSeek:
		return "https://api.deepseek.com/v1"
	case ProviderOllama:
		return "http://127.0.0.1:11434/v1"
	default:
		return "https://api.openai.com/v1"
	}
}

// EffectiveModel returns the configured or recommended default model for c.Provider.
func (c ForgeConfig) EffectiveModel() string {
	if c.Model != "" {
		return c.Model
	}
	switch c.Provider {
	case ProviderOpenAI:
		return "gpt-4o-mini"
	case ProviderAnthropic:
		return "claude-sonnet-4-20250514"
	case ProviderGemini:
		return "gemini-3.5-flash-lite"
	case ProviderOpenRouter:
		return "openai/gpt-4o-mini"
	case ProviderDeepSeek:
		return "deepseek-chat"
	case ProviderOllama:
		return "qwen2.5-coder:7b"
	default:
		return "gpt-4o-mini"
	}
}

// EffectiveAPIKeyEnv returns the default environment variable name for c.Provider.
func (c ForgeConfig) EffectiveAPIKeyEnv() string {
	if c.APIKeyEnv != "" {
		return c.APIKeyEnv
	}
	switch c.Provider {
	case ProviderOpenAI:
		return "OPENAI_API_KEY"
	case ProviderAnthropic:
		return "ANTHROPIC_API_KEY"
	case ProviderGemini:
		return "GEMINI_API_KEY"
	case ProviderOpenRouter:
		return "OPENROUTER_API_KEY"
	case ProviderDeepSeek:
		return "DEEPSEEK_API_KEY"
	case ProviderOllama:
		return ""
	default:
		return "NYXO_FORGE_API_KEY"
	}
}

// ResolveAPIKey reads the user's BYOK key from environment or macOS Keychain.
// Returns ("", "none", nil) for Ollama (local, keyless).
func (c ForgeConfig) ResolveAPIKey() (key string, source string, err error) {
	if c.Provider == ProviderOllama {
		if envName := c.APIKeyEnv; envName != "" {
			if v := strings.TrimSpace(os.Getenv(envName)); v != "" {
				return v, "env:" + envName, nil
			}
		}
		return "ollama", "local", nil
	}
	if envName := c.EffectiveAPIKeyEnv(); envName != "" {
		if v := strings.TrimSpace(os.Getenv(envName)); v != "" {
			return v, "env:" + envName, nil
		}
	}
	if v := strings.TrimSpace(os.Getenv("NYXO_FORGE_API_KEY")); v != "" {
		return v, "env:NYXO_FORGE_API_KEY", nil
	}
	if c.UseKeychain && runtime.GOOS == "darwin" {
		v, kerr := ReadKeychainSecret(c.Provider)
		if kerr == nil && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v), "keychain:" + c.Provider, nil
		}
	}
	return "", "", fmt.Errorf("未检测到 %s API Key：请先设置环境变量 %s，或运行 `nyxo forge config --save-keychain` 安全写入 macOS 钥匙串", c.Provider, c.EffectiveAPIKeyEnv())
}

// EffectiveImageProvider returns the active BYOK image-generation provider.
// Falls back to c.Provider when it supports native image generation.
func (c ForgeConfig) EffectiveImageProvider() string {
	if c.ImageProvider != "" {
		return c.ImageProvider
	}
	switch c.Provider {
	case ProviderGemini, ProviderOpenAI, ProviderOpenRouter, ProviderCustom:
		return c.Provider
	default:
		return ProviderGemini
	}
}

// EffectiveImageBaseURL returns the endpoint base URL for image generation.
func (c ForgeConfig) EffectiveImageBaseURL() string {
	if c.ImageBaseURL != "" {
		return c.ImageBaseURL
	}
	prov := c.EffectiveImageProvider()
	if c.ImageProvider == "" && c.BaseURL != "" && prov == c.Provider {
		return c.BaseURL
	}
	switch prov {
	case ProviderGemini:
		return "https://generativelanguage.googleapis.com/v1beta"
	case ProviderOpenRouter:
		return "https://openrouter.ai/api/v1"
	default:
		return "https://api.openai.com/v1"
	}
}

// EffectiveImageModel returns the configured or default image generation model.
func (c ForgeConfig) EffectiveImageModel() string {
	if c.ImageModel != "" {
		return c.ImageModel
	}
	switch c.EffectiveImageProvider() {
	case ProviderGemini:
		return "gemini-nano-banana-3"
	case ProviderOpenRouter:
		return "google/gemini-2.5-flash-image"
	default:
		return "gpt-image-1"
	}
}

// SupportsNativeTransparentBG reports whether the provider+model natively emits
// true RGBA transparent-background PNGs via imageConfig.background="transparent".
func SupportsNativeTransparentBG(provider, model string) bool {
	if strings.ToLower(strings.TrimSpace(provider)) != ProviderGemini {
		return false
	}
	return strings.Contains(strings.ToLower(strings.TrimSpace(model)), "nano-banana-3")
}

// EffectiveImageAPIKeyEnv returns the env var name used for image generation.
func (c ForgeConfig) EffectiveImageAPIKeyEnv() string {
	if c.ImageAPIKeyEnv != "" {
		return c.ImageAPIKeyEnv
	}
	prov := c.EffectiveImageProvider()
	if prov == c.Provider && c.APIKeyEnv != "" {
		return c.APIKeyEnv
	}
	switch prov {
	case ProviderGemini:
		return "GEMINI_API_KEY"
	case ProviderOpenAI:
		return "OPENAI_API_KEY"
	case ProviderOpenRouter:
		return "OPENROUTER_API_KEY"
	default:
		return "NYXO_FORGE_IMAGE_API_KEY"
	}
}

// ResolveImageAPIKey resolves the API key for BYOK image-sheet generation
// from env vars or macOS Keychain (never stored in plaintext JSON).
func (c ForgeConfig) ResolveImageAPIKey() (key string, source string, err error) {
	prov := c.EffectiveImageProvider()
	if envName := c.EffectiveImageAPIKeyEnv(); envName != "" {
		if v := strings.TrimSpace(os.Getenv(envName)); v != "" {
			return v, "env:" + envName, nil
		}
	}
	if v := strings.TrimSpace(os.Getenv("NYXO_FORGE_IMAGE_API_KEY")); v != "" {
		return v, "env:NYXO_FORGE_IMAGE_API_KEY", nil
	}
	if v := strings.TrimSpace(os.Getenv("NYXO_FORGE_API_KEY")); v != "" {
		return v, "env:NYXO_FORGE_API_KEY", nil
	}
	if c.UseKeychain && runtime.GOOS == "darwin" {
		if v, kerr := ReadKeychainSecret("image:" + prov); kerr == nil && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v), "keychain:image:" + prov, nil
		}
		if v, kerr := ReadKeychainSecret(prov); kerr == nil && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v), "keychain:" + prov, nil
		}
	}
	return "", "", fmt.Errorf("未检测到 %s 生图 API Key：请设置环境变量 %s，或运行 `nyxo forge config --image-provider %s --save-keychain`", prov, c.EffectiveImageAPIKeyEnv(), prov)
}

// ShouldUseImagePipeline decides whether `nyxo forge "<prompt>"` should route
// through the Image-API -> 4-frame PNG slicer pipeline instead of text-ASCII JSON.
func (c ForgeConfig) ShouldUseImagePipeline(requestedMode string) bool {
	switch strings.ToLower(strings.TrimSpace(requestedMode)) {
	case "image", "img", "sheet", "sprite":
		return true
	case "text", "llm", "ascii":
		return false
	}
	switch c.DefaultMode {
	case "image":
		return true
	case "text":
		return false
	default:
		// Auto mode: prefer Image pipeline whenever an explicit image model/provider is set,
		// OR when the configured provider is natively image-capable (gemini / openai / openrouter).
		if c.ImageProvider != "" || c.ImageModel != "" {
			return true
		}
		switch c.Provider {
		case ProviderGemini, ProviderOpenAI, ProviderOpenRouter:
			return true
		default:
			return false
		}
	}
}

// SaveKeychainSecret stores an API key securely inside the macOS login Keychain
// by feeding a hex-encoded payload over stdin to `/usr/bin/security -i` so the
// secret NEVER appears in process command-line arguments (`ps`).
func SaveKeychainSecret(provider, secret string) error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("macOS Keychain is only supported on darwin")
	}
	account := strings.ToLower(strings.TrimSpace(provider))
	if account == "" {
		account = KeychainAccountField
	}
	if !safeKeychainAccountRe.MatchString(account) {
		return fmt.Errorf("invalid keychain account name %q", account)
	}
	cleanSecret := strings.TrimSpace(secret)
	if cleanSecret == "" {
		return fmt.Errorf("secret must not be empty")
	}
	hexSecret := hex.EncodeToString([]byte(cleanSecret))
	cmd := exec.Command("/usr/bin/security", "-i")
	cmd.Stdin = strings.NewReader(fmt.Sprintf("add-generic-password -U -s %s -a %s -X %s\n", KeychainServiceName, account, hexSecret))
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("keychain save failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// ReadKeychainSecret retrieves an API key from the macOS login Keychain.
func ReadKeychainSecret(provider string) (string, error) {
	if runtime.GOOS != "darwin" {
		return "", fmt.Errorf("macOS Keychain is only supported on darwin")
	}
	account := strings.ToLower(strings.TrimSpace(provider))
	if account == "" {
		account = KeychainAccountField
	}
	cmd := exec.Command("/usr/bin/security", "find-generic-password", "-s", KeychainServiceName, "-a", account, "-w")
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func sanitizeCreatorHandle(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if !strings.HasPrefix(s, "@") {
		s = "@" + s
	}
	var b strings.Builder
	b.WriteByte('@')
	for _, r := range s[1:] {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.' {
			b.WriteRune(r)
		}
		if b.Len() >= 24 {
			break
		}
	}
	if b.Len() <= 1 {
		return ""
	}
	return b.String()
}
