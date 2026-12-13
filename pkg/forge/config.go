package forge

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

var safeKeychainAccountRe = regexp.MustCompile(`^[a-z0-9._:@-]{1,128}$`)

const (
	ForgeConfigVersion        = 1
	EnvForgeConfigPath        = "HEXMOSS_FORGE_CONFIG"
	MaxForgeConfigBytes       = 32 * 1024
	KeychainServiceName       = "dev.hexmoss.forge.apikey"
	KeychainNativeServiceName = "dev.hexmoss.forge.apikey.v2"
	KeychainAccountField      = "default"
)

// LegacyKeychainServiceNames lists older service names (including pre-rebrand
// Nyxo Keychain services) searched in order during crash-safe read/migration.
var LegacyKeychainServiceNames = []string{
	KeychainServiceName,
	"dev.nyxo.forge.apikey.v2",
	"dev.nyxo.forge.apikey",
}

// Supported BYOK AI providers for `hexmoss forge`.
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
	Version                int      `json:"version"`
	Provider               string   `json:"provider"`                             // openai | anthropic | gemini | openrouter | deepseek | ollama | custom
	BaseURL                string   `json:"base_url,omitempty"`                   // optional endpoint override
	BaseURLProvider        string   `json:"base_url_provider,omitempty"`          // provider bound to BaseURL override
	Model                  string   `json:"model,omitempty"`                      // text model ID
	APIKeyEnv              string   `json:"api_key_env,omitempty"`                // env var holding API key
	APIKeyEnvProvider      string   `json:"api_key_env_provider,omitempty"`       // provider bound to APIKeyEnv
	APIKeyEnvOrigin        string   `json:"api_key_env_origin,omitempty"`         // RFC 6454 origin key bound to APIKeyEnv
	DefaultMode            string   `json:"default_mode,omitempty"`               // auto | image | text
	ImageProvider          string   `json:"image_provider,omitempty"`             // gemini | openai | openrouter | custom
	ImageBaseURL           string   `json:"image_base_url,omitempty"`             // optional image endpoint override (e.g. ComfyUI/Flux proxy)
	ImageBaseURLProvider   string   `json:"image_base_url_provider,omitempty"`    // provider bound to ImageBaseURL override
	ImageModel             string   `json:"image_model,omitempty"`                // image model ID (e.g. gemini-2.5-flash-image, gpt-image-1)
	ImageAPIKeyEnv         string   `json:"image_api_key_env,omitempty"`          // optional separate env var for image provider
	ImageAPIKeyEnvProvider string   `json:"image_api_key_env_provider,omitempty"` // provider bound to ImageAPIKeyEnv
	ImageAPIKeyEnvOrigin   string   `json:"image_api_key_env_origin,omitempty"`   // RFC 6454 origin key bound to ImageAPIKeyEnv
	ProxyURL               string   `json:"proxy_url,omitempty"`                  // optional outbound HTTP/SOCKS5 proxy override
	UseKeychain            bool     `json:"use_keychain,omitempty"`               // read key from macOS Keychain
	CreatorHandle          string   `json:"creator_handle,omitempty"`             // e.g. "@1vk3y"
	CreatorTag             string   `json:"creator_tag,omitempty"`                // short signature badge
	DefaultSize            string   `json:"default_size,omitempty"`               // "32x32" | "24x24" | "22x16"
	PoolSources            []string `json:"pool_sources,omitempty"`               // subscribed community egg pool URLs/paths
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

// DefaultForgeConfigPath resolves ~/.config/hexmoss/forge.json.
func DefaultForgeConfigPath() string {
	if env := strings.TrimSpace(os.Getenv(EnvForgeConfigPath)); env != "" {
		return env
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, "hexmoss", "forge.json")
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		return filepath.Join(home, ".config", "hexmoss", "forge.json")
	}
	return filepath.Join(os.TempDir(), "hexmoss-forge.json")
}

// DefaultIdentityKeyPath resolves ~/.config/hexmoss/creator_ed25519.key.
func DefaultIdentityKeyPath() string {
	return filepath.Join(filepath.Dir(DefaultForgeConfigPath()), "creator_ed25519.key")
}

// DefaultUserPacksDir resolves ~/.config/hexmoss/packs where registered species packs live.
func DefaultUserPacksDir() string {
	return filepath.Join(filepath.Dir(DefaultForgeConfigPath()), "packs")
}

// LoadForgeConfig loads ~/.config/hexmoss/forge.json, falling back to defaults if absent.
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

// ValidateMigratedForgeConfigInDir inspects a newly migrated forge.json inside
// dstCfgDir using an ancestor-verified *os.Root, O_NOFOLLOW|O_NONBLOCK, fstat
// identity check, and bounded read so it can NEVER follow symlinks or block on
// FIFOs/devices. Returns nil if forge.json is absent or valid; returns an error
// if forge.json has malformed/sensitive endpoint URLs or fails validation.
func ValidateMigratedForgeConfigInDir(dstCfgDir string) error {
	if strings.TrimSpace(dstCfgDir) == "" {
		return nil
	}
	root, err := openVerifiedDirFromRoot(dstCfgDir)
	if err != nil {
		return err
	}
	if root == nil {
		return nil
	}
	defer root.Close()

	linfo, err := root.Lstat("forge.json")
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to inspect symlinked forge.json")
	}
	if !linfo.Mode().IsRegular() {
		return fmt.Errorf("refusing to inspect non-regular forge.json")
	}
	if linfo.Size() > MaxForgeConfigBytes {
		return fmt.Errorf("forge config exceeds %d bytes", MaxForgeConfigBytes)
	}

	f, err := root.OpenFile("forge.json", os.O_RDONLY|noFollowNonBlockFlags, 0)
	if err != nil {
		if errors.Is(err, syscall.ELOOP) {
			return fmt.Errorf("refusing to inspect symlinked forge.json")
		}
		return err
	}
	defer f.Close()

	finfo, err := f.Stat()
	if err != nil {
		return err
	}
	if !finfo.Mode().IsRegular() || !os.SameFile(linfo, finfo) || finfo.Size() > MaxForgeConfigBytes {
		return fmt.Errorf("forge.json identity or type changed during open")
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxForgeConfigBytes+1))
	if err != nil {
		return err
	}
	if len(data) > MaxForgeConfigBytes {
		return fmt.Errorf("forge config exceeds %d bytes", MaxForgeConfigBytes)
	}
	cfg := DefaultForgeConfig()
	if err := json.Unmarshal(data, &cfg); err != nil {
		return fmt.Errorf("parse forge config: %w", err)
	}
	cfg.Normalize()
	return cfg.Validate()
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
	rawBase := strings.TrimSpace(c.BaseURL)
	if rawBase != "" {
		if _, _, err := ValidateEndpointURL(rawBase); err == nil {
			c.BaseURL = strings.TrimRight(rawBase, "/")
		} else {
			// Preserve non-empty malformed value so validation & credential
			// resolution explicitly reject it instead of falling back to official endpoints.
			c.BaseURL = rawBase
		}
	} else {
		c.BaseURL = ""
	}
	c.BaseURLProvider = normalizeKnownProvider(c.BaseURLProvider)
	if c.BaseURL == "" {
		c.BaseURLProvider = ""
	}
	c.Model = strings.TrimSpace(c.Model)
	c.APIKeyEnv = strings.TrimSpace(c.APIKeyEnv)
	c.APIKeyEnvProvider = normalizeKnownProvider(c.APIKeyEnvProvider)
	c.APIKeyEnvOrigin = strings.TrimSpace(c.APIKeyEnvOrigin)
	if c.APIKeyEnv == "" {
		c.APIKeyEnvProvider = ""
		c.APIKeyEnvOrigin = ""
	}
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
	rawImgBase := strings.TrimSpace(c.ImageBaseURL)
	if rawImgBase != "" {
		if _, _, err := ValidateEndpointURL(rawImgBase); err == nil {
			c.ImageBaseURL = strings.TrimRight(rawImgBase, "/")
		} else {
			c.ImageBaseURL = rawImgBase
		}
	} else {
		c.ImageBaseURL = ""
	}
	c.ImageBaseURLProvider = normalizeKnownImageProvider(c.ImageBaseURLProvider)
	if c.ImageBaseURL == "" {
		c.ImageBaseURLProvider = ""
	}
	c.ImageModel = strings.TrimSpace(c.ImageModel)
	c.ImageAPIKeyEnv = strings.TrimSpace(c.ImageAPIKeyEnv)
	c.ImageAPIKeyEnvProvider = normalizeKnownImageProvider(c.ImageAPIKeyEnvProvider)
	c.ImageAPIKeyEnvOrigin = strings.TrimSpace(c.ImageAPIKeyEnvOrigin)
	if c.ImageAPIKeyEnv == "" {
		c.ImageAPIKeyEnvProvider = ""
		c.ImageAPIKeyEnvOrigin = ""
	}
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

// ValidateRawTextEndpoint validates any configured non-empty BaseURL BEFORE
// provider matching or credential resolution so a malformed or cross-provider
// invalid endpoint in forge.json can never fall back to official accounts.
func (c ForgeConfig) ValidateRawTextEndpoint() error {
	if strings.TrimSpace(c.BaseURL) != "" {
		if _, _, err := ValidateEndpointURL(c.BaseURL); err != nil {
			return fmt.Errorf("invalid base_url %q: %w", RedactEndpointURL(c.BaseURL), err)
		}
	}
	return nil
}

// ValidateRawImageEndpoint validates any configured non-empty ImageBaseURL (and
// any inherited raw BaseURL when ImageProvider follows Provider) BEFORE provider
// matching or credential resolution.
func (c ForgeConfig) ValidateRawImageEndpoint() error {
	if strings.TrimSpace(c.ImageBaseURL) != "" {
		if _, _, err := ValidateEndpointURL(c.ImageBaseURL); err != nil {
			return fmt.Errorf("invalid image_base_url %q: %w", RedactEndpointURL(c.ImageBaseURL), err)
		}
	}
	if c.ImageProvider == "" && strings.TrimSpace(c.BaseURL) != "" && c.EffectiveImageProvider() == c.Provider {
		if _, _, err := ValidateEndpointURL(c.BaseURL); err != nil {
			return fmt.Errorf("invalid inherited base_url %q: %w", RedactEndpointURL(c.BaseURL), err)
		}
	}
	return nil
}

// Validate checks all raw endpoint fields in ForgeConfig before saving or
// performing any Keychain mutation.
func (c ForgeConfig) Validate() error {
	if err := c.ValidateRawTextEndpoint(); err != nil {
		return err
	}
	if strings.TrimSpace(c.ImageBaseURL) != "" {
		if _, _, err := ValidateEndpointURL(c.ImageBaseURL); err != nil {
			return fmt.Errorf("invalid image_base_url %q: %w", RedactEndpointURL(c.ImageBaseURL), err)
		}
	}
	return nil
}

// SaveForgeConfigAtomic writes forge.json atomically with 0600 permissions.
// Any configured custom BaseURL or ImageBaseURL must be a valid absolute HTTP(S)
// URL so malformed endpoints cannot be persisted.
func SaveForgeConfigAtomic(path string, cfg ForgeConfig) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("forge config path is empty")
	}
	cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		return err
	}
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

func normalizeKnownProvider(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case ProviderOpenAI, ProviderAnthropic, ProviderGemini, ProviderOpenRouter, ProviderDeepSeek, ProviderOllama, ProviderCustom:
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return ""
	}
}

func normalizeKnownImageProvider(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case ProviderGemini, ProviderOpenAI, ProviderOpenRouter, ProviderCustom:
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return ""
	}
}

func defaultBaseURLForProvider(provider string) string {
	switch provider {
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

func defaultImageBaseURLForProvider(provider string) string {
	switch provider {
	case ProviderGemini:
		return "https://generativelanguage.googleapis.com/v1beta"
	case ProviderOpenRouter:
		return "https://openrouter.ai/api/v1"
	default:
		return "https://api.openai.com/v1"
	}
}

func knownProviderForHost(host string) string {
	switch strings.ToLower(strings.TrimSpace(host)) {
	case "api.openai.com":
		return ProviderOpenAI
	case "api.anthropic.com":
		return ProviderAnthropic
	case "generativelanguage.googleapis.com", "aiplatform.googleapis.com":
		return ProviderGemini
	case "openrouter.ai":
		return ProviderOpenRouter
	case "api.deepseek.com":
		return ProviderDeepSeek
	default:
		return ""
	}
}

func mismatchedKnownProviderHostName(provider, rawBaseURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawBaseURL))
	if err != nil || u.Hostname() == "" {
		return ""
	}
	hostProv := knownProviderForHost(u.Hostname())
	if hostProv != "" && hostProv != provider {
		return hostProv
	}
	return ""
}

func isMismatchedKnownProviderHost(provider, rawBaseURL string) bool {
	return mismatchedKnownProviderHostName(provider, rawBaseURL) != ""
}

func sameEndpointOrigin(rawA, rawB string) bool {
	ua, errA := url.Parse(strings.TrimSpace(rawA))
	ub, errB := url.Parse(strings.TrimSpace(rawB))
	if errA != nil || errB != nil {
		return false
	}
	return sameOrigin(ua, ub)
}

// RedactEndpointURL returns a safe representation of rawURL with any embedded
// credentials, query parameters, or fragments stripped so secrets in malformed
// or misconfigured endpoint URLs are never echoed into error messages or logs.
func RedactEndpointURL(rawURL string) string {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		if strings.ContainsAny(trimmed, "@?#") {
			return "<redacted-invalid-url>"
		}
		return trimmed
	}
	hadSensitive := u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.ContainsAny(trimmed, "@?#")
	if u.Scheme == "" || u.Host == "" {
		if hadSensitive {
			return "<redacted-invalid-url>"
		}
		return trimmed
	}
	clean := url.URL{
		Scheme: u.Scheme,
		Host:   u.Host,
		Path:   u.Path,
	}
	out := clean.String()
	if hadSensitive {
		out += " (credentials/query redacted)"
	}
	return out
}

func isEndpointResetToken(raw string) bool {
	s := strings.TrimSpace(raw)
	return strings.EqualFold(s, "none") || strings.EqualFold(s, "default") || strings.EqualFold(s, "reset")
}

// ValidateEndpointURL validates that rawURL is a well-formed absolute HTTP(S)
// endpoint URL (scheme + non-empty host + optional valid port 1..65535, no
// embedded userinfo, no query string, and no fragment) and returns its
// canonical RFC 6454 origin string and collision-resistant origin key.
func ValidateEndpointURL(rawURL string) (canonicalOrigin string, originKey string, err error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return "", "", fmt.Errorf("endpoint URL is empty")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", "", fmt.Errorf("malformed endpoint URL")
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "https" && scheme != "http" {
		return "", "", fmt.Errorf("endpoint URL must use http or https scheme (got %q)", u.Scheme)
	}
	if u.User != nil {
		return "", "", fmt.Errorf("endpoint URL must not contain embedded userinfo credentials")
	}
	if u.RawQuery != "" || strings.Contains(trimmed, "?") {
		return "", "", fmt.Errorf("endpoint URL must not contain query parameters; store credentials via environment variable or macOS Keychain")
	}
	if u.Fragment != "" || strings.Contains(trimmed, "#") {
		return "", "", fmt.Errorf("endpoint URL must not contain URL fragments")
	}
	if strings.ContainsAny(u.Host, " \t\r\n") {
		return "", "", fmt.Errorf("endpoint URL host contains whitespace")
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" {
		return "", "", fmt.Errorf("endpoint URL is missing host")
	}
	port := u.Port()
	if port != "" {
		pnum, perr := strconv.Atoi(port)
		if perr != nil || pnum < 1 || pnum > 65535 {
			return "", "", fmt.Errorf("endpoint URL has invalid port %q", port)
		}
		port = strconv.Itoa(pnum)
	} else {
		switch scheme {
		case "https":
			port = "443"
		case "http":
			port = "80"
		}
	}
	canonical := fmt.Sprintf("%s://%s:%s", scheme, host, port)
	sum := sha256.Sum256([]byte(canonical))
	return canonical, "o:" + hex.EncodeToString(sum[:16]), nil
}

// EndpointOriginKey derives a collision-resistant token from the complete RFC 6454
// origin tuple (scheme + lowercase host + effective port) so distinct schemes,
// ports, or long hostnames never share a Keychain account. Returns "" if rawURL
// is not a valid absolute HTTP(S) endpoint URL.
func EndpointOriginKey(rawURL string) string {
	_, key, err := ValidateEndpointURL(rawURL)
	if err != nil {
		return ""
	}
	return key
}

// LegacyEndpointOriginKey reproduces the pre-hash host[:port] origin key used
// by earlier builds (e.g. commit 14590f2) exclusively for explicit user-confirmed
// Keychain migration (`hexmoss forge config --migrate-keychain`).
func LegacyEndpointOriginKey(rawURL string) string {
	if _, _, err := ValidateEndpointURL(rawURL); err != nil {
		return ""
	}
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Hostname() == "" {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if port != "" &&
		!(strings.EqualFold(u.Scheme, "https") && port == "443") &&
		!(strings.EqualFold(u.Scheme, "http") && port == "80") {
		host = host + ":" + port
	}
	var b strings.Builder
	for _, r := range host {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' || r == ':' {
			b.WriteRune(r)
		}
		if b.Len() >= 80 {
			break
		}
	}
	return b.String()
}

// LegacyKeychainAccountForText returns the legacy hostname-based Keychain
// account name for a custom text endpoint (used only during explicit migration).
func (c ForgeConfig) LegacyKeychainAccountForText() (string, error) {
	if err := c.ValidateRawTextEndpoint(); err != nil {
		return "", err
	}
	if !c.HasCustomBaseURL() {
		return "", nil
	}
	if _, _, err := ValidateEndpointURL(c.EffectiveBaseURL()); err != nil {
		return "", fmt.Errorf("invalid custom text base_url %q: %w", RedactEndpointURL(c.EffectiveBaseURL()), err)
	}
	if leg := LegacyEndpointOriginKey(c.EffectiveBaseURL()); leg != "" {
		return c.Provider + "@" + leg, nil
	}
	return "", fmt.Errorf("cannot derive legacy keychain account for %q", RedactEndpointURL(c.EffectiveBaseURL()))
}

// LegacyKeychainAccountForImage returns the legacy hostname-based Keychain
// account name for a custom image endpoint (used only during explicit migration).
func (c ForgeConfig) LegacyKeychainAccountForImage() (string, error) {
	if err := c.ValidateRawImageEndpoint(); err != nil {
		return "", err
	}
	prov := c.EffectiveImageProvider()
	if !c.HasCustomImageBaseURL() {
		return "", nil
	}
	if _, _, err := ValidateEndpointURL(c.EffectiveImageBaseURL()); err != nil {
		return "", fmt.Errorf("invalid custom image_base_url %q: %w", RedactEndpointURL(c.EffectiveImageBaseURL()), err)
	}
	if leg := LegacyEndpointOriginKey(c.EffectiveImageBaseURL()); leg != "" {
		return "image:" + prov + "@" + leg, nil
	}
	return "", fmt.Errorf("cannot derive legacy image keychain account for %q", RedactEndpointURL(c.EffectiveImageBaseURL()))
}

func originMatchesBinding(boundOrigin, curOrigin string, isCustom bool) bool {
	if isCustom {
		// Custom non-default endpoints MUST have an explicit, non-empty, exact origin binding.
		// Legacy configs lacking *_origin fields must never forward official env keys to custom gateways.
		return boundOrigin != "" && curOrigin != "" && boundOrigin == curOrigin
	}
	return boundOrigin == "" || boundOrigin == curOrigin
}

// SetProvider switches the text BYOK provider and clears stale provider-bound
// overrides (BaseURL, Model, APIKeyEnv) when the provider changes so credentials
// for the new provider are never dispatched to an old endpoint. Unknown or
// mistyped provider names return an explicit error without mutating c.
func (c *ForgeConfig) SetProvider(provider string) error {
	c.Normalize()
	prevEffImg := c.EffectiveImageProvider()
	prevImgOrigin := EndpointOriginKey(c.EffectiveImageBaseURL())
	next := normalizeKnownProvider(provider)
	if next == "" {
		return fmt.Errorf("unknown provider %q (supported: openai, anthropic, gemini, openrouter, deepseek, ollama, custom)", strings.TrimSpace(provider))
	}
	if next != c.Provider {
		c.Provider = next
		c.BaseURL = ""
		c.BaseURLProvider = ""
		c.Model = ""
		c.APIKeyEnv = ""
		c.APIKeyEnvProvider = ""
		c.APIKeyEnvOrigin = ""
		if c.ImageProvider == "" && c.EffectiveImageProvider() != prevEffImg {
			c.ImageBaseURL = ""
			c.ImageBaseURLProvider = ""
			c.ImageModel = ""
			c.ImageAPIKeyEnv = ""
			c.ImageAPIKeyEnvProvider = ""
			c.ImageAPIKeyEnvOrigin = ""
		} else if EndpointOriginKey(c.EffectiveImageBaseURL()) != prevImgOrigin {
			c.ImageAPIKeyEnv = ""
			c.ImageAPIKeyEnvProvider = ""
			c.ImageAPIKeyEnvOrigin = ""
		}
	}
	return nil
}

// SetAPIKeyEnv binds or clears a custom text API key env var for the active
// provider AND effective endpoint origin.
func (c *ForgeConfig) SetAPIKeyEnv(envName string) {
	c.Normalize()
	trimmed := strings.TrimSpace(envName)
	if trimmed == "" || strings.EqualFold(trimmed, "none") || strings.EqualFold(trimmed, "default") || strings.EqualFold(trimmed, "reset") {
		c.APIKeyEnv = ""
		c.APIKeyEnvProvider = ""
		c.APIKeyEnvOrigin = ""
		return
	}
	c.APIKeyEnv = trimmed
	c.APIKeyEnvProvider = c.Provider
	c.APIKeyEnvOrigin = EndpointOriginKey(c.EffectiveBaseURL())
}

// SetBaseURL sets or clears the custom text endpoint override, validating that
// any non-empty custom URL is a well-formed absolute HTTP(S) URL, binding it to
// the currently active text provider, and clearing any text or inherited image
// APIKeyEnv bound to a different origin.
func (c *ForgeConfig) SetBaseURL(raw string) error {
	c.Normalize()
	prevOrigin := EndpointOriginKey(c.EffectiveBaseURL())
	prevImgOrigin := EndpointOriginKey(c.EffectiveImageBaseURL())
	rawTrim := strings.TrimSpace(raw)
	if isEndpointResetToken(rawTrim) {
		c.BaseURL = ""
		c.BaseURLProvider = ""
	} else if rawTrim == "" {
		return fmt.Errorf("invalid base_url: endpoint URL is empty (pass \"default\" or \"none\" to reset to official endpoint)")
	} else {
		// Validate RAW input BEFORE stripping trailing slashes so inputs like "///"
		// are explicitly rejected instead of turning into an empty reset!
		if _, _, err := ValidateEndpointURL(rawTrim); err != nil {
			return fmt.Errorf("invalid base_url %q: %w", RedactEndpointURL(rawTrim), err)
		}
		if hostProv := mismatchedKnownProviderHostName(c.Provider, rawTrim); hostProv != "" {
			return fmt.Errorf("base_url %q points to official provider %q, which conflicts with active provider %q (pass --provider %s or use a custom gateway)", RedactEndpointURL(rawTrim), hostProv, c.Provider, hostProv)
		}
		c.BaseURL = strings.TrimRight(rawTrim, "/")
		c.BaseURLProvider = c.Provider
	}
	if nextOrigin := EndpointOriginKey(c.EffectiveBaseURL()); nextOrigin != prevOrigin {
		c.APIKeyEnv = ""
		c.APIKeyEnvProvider = ""
		c.APIKeyEnvOrigin = ""
	}
	if nextImgOrigin := EndpointOriginKey(c.EffectiveImageBaseURL()); nextImgOrigin != prevImgOrigin {
		c.ImageAPIKeyEnv = ""
		c.ImageAPIKeyEnvProvider = ""
		c.ImageAPIKeyEnvOrigin = ""
	}
	return nil
}

// SetImageProvider switches the image BYOK provider and clears stale
// image-provider-bound overrides (ImageBaseURL, ImageModel, ImageAPIKeyEnv).
// Unknown or mistyped image provider names return an explicit error without mutating c.
func (c *ForgeConfig) SetImageProvider(provider string) error {
	c.Normalize()
	prev := c.EffectiveImageProvider()
	next := normalizeKnownImageProvider(provider)
	if next == "" {
		return fmt.Errorf("unknown image provider %q (supported: gemini, openai, openrouter, custom)", strings.TrimSpace(provider))
	}
	if next != prev || (c.ImageProvider != "" && next != c.ImageProvider) {
		c.ImageBaseURL = ""
		c.ImageBaseURLProvider = ""
		c.ImageModel = ""
		c.ImageAPIKeyEnv = ""
		c.ImageAPIKeyEnvProvider = ""
		c.ImageAPIKeyEnvOrigin = ""
	}
	c.ImageProvider = next
	return nil
}

// SetImageAPIKeyEnv binds or clears a custom image API key env var for the
// active image provider AND effective image endpoint origin.
func (c *ForgeConfig) SetImageAPIKeyEnv(envName string) {
	c.Normalize()
	trimmed := strings.TrimSpace(envName)
	if trimmed == "" || strings.EqualFold(trimmed, "none") || strings.EqualFold(trimmed, "default") || strings.EqualFold(trimmed, "reset") {
		c.ImageAPIKeyEnv = ""
		c.ImageAPIKeyEnvProvider = ""
		c.ImageAPIKeyEnvOrigin = ""
		return
	}
	c.ImageAPIKeyEnv = trimmed
	c.ImageAPIKeyEnvProvider = c.EffectiveImageProvider()
	c.ImageAPIKeyEnvOrigin = EndpointOriginKey(c.EffectiveImageBaseURL())
}

// SetImageBaseURL sets or clears the custom image endpoint override, validating
// that any non-empty custom URL is a well-formed absolute HTTP(S) URL, binding
// it to the active image provider, and clearing any ImageAPIKeyEnv bound to a
// different origin.
func (c *ForgeConfig) SetImageBaseURL(raw string) error {
	c.Normalize()
	prevOrigin := EndpointOriginKey(c.EffectiveImageBaseURL())
	rawTrim := strings.TrimSpace(raw)
	if isEndpointResetToken(rawTrim) {
		c.ImageBaseURL = ""
		c.ImageBaseURLProvider = ""
	} else if rawTrim == "" {
		return fmt.Errorf("invalid image_base_url: endpoint URL is empty (pass \"default\" or \"none\" to reset to official endpoint)")
	} else {
		// Validate RAW input BEFORE stripping trailing slashes so inputs like "///"
		// are explicitly rejected instead of turning into an empty reset!
		if _, _, err := ValidateEndpointURL(rawTrim); err != nil {
			return fmt.Errorf("invalid image_base_url %q: %w", RedactEndpointURL(rawTrim), err)
		}
		effImgProv := c.EffectiveImageProvider()
		if hostProv := mismatchedKnownProviderHostName(effImgProv, rawTrim); hostProv != "" {
			return fmt.Errorf("image_base_url %q points to official provider %q, which conflicts with active image provider %q (pass --image-provider %s or use a custom gateway)", RedactEndpointURL(rawTrim), hostProv, effImgProv, hostProv)
		}
		c.ImageBaseURL = strings.TrimRight(rawTrim, "/")
		c.ImageBaseURLProvider = effImgProv
	}
	if nextOrigin := EndpointOriginKey(c.EffectiveImageBaseURL()); nextOrigin != prevOrigin {
		c.ImageAPIKeyEnv = ""
		c.ImageAPIKeyEnvProvider = ""
		c.ImageAPIKeyEnvOrigin = ""
	}
	return nil
}

// EffectiveBaseURL returns the configured or default API endpoint for c.Provider.
// Stale base URLs bound to a different provider or pointing to another known
// provider's official host are ignored to prevent credential leakage.
func (c ForgeConfig) EffectiveBaseURL() string {
	if c.BaseURL != "" {
		if (c.BaseURLProvider == "" || c.BaseURLProvider == c.Provider) && !isMismatchedKnownProviderHost(c.Provider, c.BaseURL) {
			return c.BaseURL
		}
	}
	return defaultBaseURLForProvider(c.Provider)
}

// HasCustomBaseURL reports whether the effective text endpoint differs from
// c.Provider's default official origin.
func (c ForgeConfig) HasCustomBaseURL() bool {
	return !sameEndpointOrigin(c.EffectiveBaseURL(), defaultBaseURLForProvider(c.Provider))
}

// KeychainAccountForText returns the macOS Keychain account identifier scoped
// to c.Provider (and custom endpoint origin when a non-default base_url is active).
// Returns an explicit error if the effective endpoint URL is malformed, NEVER
// falling back to the official provider account when a custom URL is invalid.
func (c ForgeConfig) KeychainAccountForText() (string, error) {
	if err := c.ValidateRawTextEndpoint(); err != nil {
		return "", err
	}
	eff := c.EffectiveBaseURL()
	_, origin, err := ValidateEndpointURL(eff)
	if err != nil {
		return "", fmt.Errorf("invalid text base_url %q: %w", RedactEndpointURL(eff), err)
	}
	if c.HasCustomBaseURL() {
		if origin == "" {
			return "", fmt.Errorf("invalid custom text base_url %q: unable to derive RFC 6454 origin", RedactEndpointURL(eff))
		}
		return c.Provider + "@" + origin, nil
	}
	return c.Provider, nil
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

// EffectiveAPIKeyEnv returns the configured or default environment variable name
// for c.Provider. For a custom non-default gateway origin, official default env
// vars (e.g. OPENAI_API_KEY) are NEVER returned unless explicitly bound to that
// exact origin via SetAPIKeyEnv so official keys cannot leak to custom gateways.
func (c ForgeConfig) EffectiveAPIKeyEnv() string {
	curOrigin := EndpointOriginKey(c.EffectiveBaseURL())
	isCustom := c.HasCustomBaseURL()
	if c.APIKeyEnv != "" &&
		(c.APIKeyEnvProvider == "" || c.APIKeyEnvProvider == c.Provider) &&
		originMatchesBinding(c.APIKeyEnvOrigin, curOrigin, isCustom) {
		return c.APIKeyEnv
	}
	if isCustom {
		return ""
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
		return "HEXMOSS_FORGE_API_KEY"
	}
}

// ResolveAPIKey reads the user's BYOK key from environment or macOS Keychain.
// Returns ("ollama", "local", nil) for Ollama (local, keyless).
// For custom non-default gateway endpoints, ONLY origin-bound Keychain entries
// or an env var explicitly bound to that origin are accepted (never default
// official provider env vars like OPENAI_API_KEY / ANTHROPIC_API_KEY).
func (c ForgeConfig) ResolveAPIKey() (key string, source string, err error) {
	if err := c.ValidateRawTextEndpoint(); err != nil {
		return "", "", err
	}
	if _, _, verr := ValidateEndpointURL(c.EffectiveBaseURL()); verr != nil {
		return "", "", fmt.Errorf("自定义或当前文本端点地址无效 (%s): %w", RedactEndpointURL(c.EffectiveBaseURL()), verr)
	}
	if c.Provider == ProviderOllama {
		if envName := c.EffectiveAPIKeyEnv(); envName != "" {
			if v := strings.TrimSpace(os.Getenv(envName)); v != "" {
				return v, "env:" + envName, nil
			}
		}
		return "ollama", "local", nil
	}
	if c.HasCustomBaseURL() {
		acct, aerr := c.KeychainAccountForText()
		if aerr != nil {
			return "", "", aerr
		}
		if envName := c.EffectiveAPIKeyEnv(); envName != "" {
			if v := strings.TrimSpace(os.Getenv(envName)); v != "" {
				return v, "env:" + envName, nil
			}
		}
		if c.UseKeychain && runtime.GOOS == "darwin" {
			v, kerr := ReadKeychainSecret(acct)
			if kerr == nil && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v), "keychain:" + acct, nil
			}
			if kerr != nil && !errors.Is(kerr, errKeychainItemNotFound) {
				return "", "", kerr
			}
		}
		return "", "", fmt.Errorf("自定义端点 %s 尚未绑定专属凭据（为防止官方 Key 泄漏，不会自动读取官方环境变量）：请运行 `hexmoss forge config --provider %s --base-url %s --save-keychain` 或显式指定 `--api-key-env <ENV_VAR>`", RedactEndpointURL(c.EffectiveBaseURL()), c.Provider, RedactEndpointURL(c.EffectiveBaseURL()))
	}
	if envName := c.EffectiveAPIKeyEnv(); envName != "" {
		if v := strings.TrimSpace(os.Getenv(envName)); v != "" {
			return v, "env:" + envName, nil
		}
	}
	if v := strings.TrimSpace(os.Getenv("HEXMOSS_FORGE_API_KEY")); v != "" {
		return v, "env:HEXMOSS_FORGE_API_KEY", nil
	}
	if c.UseKeychain && runtime.GOOS == "darwin" {
		acct, aerr := c.KeychainAccountForText()
		if aerr != nil {
			return "", "", aerr
		}
		v, kerr := ReadKeychainSecret(acct)
		if kerr == nil && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v), "keychain:" + acct, nil
		}
		if kerr != nil && !errors.Is(kerr, errKeychainItemNotFound) {
			return "", "", kerr
		}
	}
	return "", "", fmt.Errorf("未检测到 %s API Key：请先设置环境变量 %s，或运行 `hexmoss forge config --save-keychain` 安全写入 macOS 钥匙串", c.Provider, c.EffectiveAPIKeyEnv())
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
// Stale base URLs bound to another provider or another known provider's host
// are ignored to prevent sending image credentials to the wrong origin.
func (c ForgeConfig) EffectiveImageBaseURL() string {
	prov := c.EffectiveImageProvider()
	if c.ImageBaseURL != "" {
		if (c.ImageBaseURLProvider == "" || c.ImageBaseURLProvider == prov) && !isMismatchedKnownProviderHost(prov, c.ImageBaseURL) {
			return c.ImageBaseURL
		}
	}
	if c.ImageProvider == "" && c.BaseURL != "" && prov == c.Provider {
		if (c.BaseURLProvider == "" || c.BaseURLProvider == prov) && !isMismatchedKnownProviderHost(prov, c.BaseURL) {
			return c.BaseURL
		}
	}
	return defaultImageBaseURLForProvider(prov)
}

// HasCustomImageBaseURL reports whether the effective image endpoint differs
// from the active image provider's default official origin.
func (c ForgeConfig) HasCustomImageBaseURL() bool {
	prov := c.EffectiveImageProvider()
	return !sameEndpointOrigin(c.EffectiveImageBaseURL(), defaultImageBaseURLForProvider(prov))
}

// KeychainAccountForImage returns the macOS Keychain account identifier scoped
// to the active image provider (and custom origin when a non-default URL is active).
// Returns an explicit error if the effective image endpoint URL is malformed,
// NEVER falling back to the official provider account when a custom URL is invalid.
func (c ForgeConfig) KeychainAccountForImage() (string, error) {
	if err := c.ValidateRawImageEndpoint(); err != nil {
		return "", err
	}
	prov := c.EffectiveImageProvider()
	eff := c.EffectiveImageBaseURL()
	_, origin, err := ValidateEndpointURL(eff)
	if err != nil {
		return "", fmt.Errorf("invalid image_base_url %q: %w", RedactEndpointURL(eff), err)
	}
	if c.HasCustomImageBaseURL() {
		if origin == "" {
			return "", fmt.Errorf("invalid custom image_base_url %q: unable to derive RFC 6454 origin", RedactEndpointURL(eff))
		}
		return "image:" + prov + "@" + origin, nil
	}
	return "image:" + prov, nil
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
// For a custom non-default image gateway origin, official default env vars
// (e.g. GEMINI_API_KEY / OPENAI_API_KEY) are NEVER returned unless explicitly
// bound to that exact origin.
func (c ForgeConfig) EffectiveImageAPIKeyEnv() string {
	prov := c.EffectiveImageProvider()
	curOrigin := EndpointOriginKey(c.EffectiveImageBaseURL())
	isCustom := c.HasCustomImageBaseURL()
	if c.ImageAPIKeyEnv != "" &&
		(c.ImageAPIKeyEnvProvider == "" || c.ImageAPIKeyEnvProvider == prov) &&
		originMatchesBinding(c.ImageAPIKeyEnvOrigin, curOrigin, isCustom) {
		return c.ImageAPIKeyEnv
	}
	if prov == c.Provider &&
		c.APIKeyEnv != "" &&
		(c.APIKeyEnvProvider == "" || c.APIKeyEnvProvider == prov) &&
		sameEndpointOrigin(c.EffectiveImageBaseURL(), c.EffectiveBaseURL()) &&
		originMatchesBinding(c.APIKeyEnvOrigin, curOrigin, isCustom) {
		return c.APIKeyEnv
	}
	if isCustom {
		return ""
	}
	switch prov {
	case ProviderGemini:
		return "GEMINI_API_KEY"
	case ProviderOpenAI:
		return "OPENAI_API_KEY"
	case ProviderOpenRouter:
		return "OPENROUTER_API_KEY"
	default:
		return "HEXMOSS_FORGE_IMAGE_API_KEY"
	}
}

// ResolveImageAPIKey resolves the API key for BYOK image-sheet generation
// from env vars or macOS Keychain (never stored in plaintext JSON).
// For custom non-default image gateway origins, ONLY origin-bound Keychain
// entries or an env var explicitly bound to that origin are accepted.
func (c ForgeConfig) ResolveImageAPIKey() (key string, source string, err error) {
	if err := c.ValidateRawImageEndpoint(); err != nil {
		return "", "", err
	}
	prov := c.EffectiveImageProvider()
	if _, _, verr := ValidateEndpointURL(c.EffectiveImageBaseURL()); verr != nil {
		return "", "", fmt.Errorf("自定义或当前生图端点地址无效 (%s): %w", RedactEndpointURL(c.EffectiveImageBaseURL()), verr)
	}
	if c.HasCustomImageBaseURL() {
		imgAcct, aerr := c.KeychainAccountForImage()
		if aerr != nil {
			return "", "", aerr
		}
		if envName := c.EffectiveImageAPIKeyEnv(); envName != "" {
			if v := strings.TrimSpace(os.Getenv(envName)); v != "" {
				return v, "env:" + envName, nil
			}
		}
		if c.UseKeychain && runtime.GOOS == "darwin" {
			v, kerr := ReadKeychainSecret(imgAcct)
			if kerr == nil && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v), "keychain:" + imgAcct, nil
			}
			if kerr != nil && !errors.Is(kerr, errKeychainItemNotFound) {
				return "", "", kerr
			}
			if prov == c.Provider && sameEndpointOrigin(c.EffectiveImageBaseURL(), c.EffectiveBaseURL()) {
				if textAcct, terr := c.KeychainAccountForText(); terr == nil {
					v, tkerr := ReadKeychainSecret(textAcct)
					if tkerr == nil && strings.TrimSpace(v) != "" {
						return strings.TrimSpace(v), "keychain:" + textAcct, nil
					}
					if tkerr != nil && !errors.Is(tkerr, errKeychainItemNotFound) {
						return "", "", tkerr
					}
				}
			}
		}
		return "", "", fmt.Errorf("自定义生图端点 %s 尚未绑定专属凭据（为防止官方 Key 泄漏，不会自动读取官方环境变量）：请运行 `hexmoss forge config --image-provider %s --image-base-url %s --save-keychain` 或显式指定 `--image-api-key-env <ENV_VAR>`", RedactEndpointURL(c.EffectiveImageBaseURL()), prov, RedactEndpointURL(c.EffectiveImageBaseURL()))
	}
	if envName := c.EffectiveImageAPIKeyEnv(); envName != "" {
		if v := strings.TrimSpace(os.Getenv(envName)); v != "" {
			return v, "env:" + envName, nil
		}
	}
	if v := strings.TrimSpace(os.Getenv("HEXMOSS_FORGE_IMAGE_API_KEY")); v != "" {
		return v, "env:HEXMOSS_FORGE_IMAGE_API_KEY", nil
	}
	if v := strings.TrimSpace(os.Getenv("HEXMOSS_FORGE_API_KEY")); v != "" {
		return v, "env:HEXMOSS_FORGE_API_KEY", nil
	}
	if c.UseKeychain && runtime.GOOS == "darwin" {
		imgAcct, aerr := c.KeychainAccountForImage()
		if aerr != nil {
			return "", "", aerr
		}
		v, kerr := ReadKeychainSecret(imgAcct)
		if kerr == nil && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v), "keychain:" + imgAcct, nil
		}
		if kerr != nil && !errors.Is(kerr, errKeychainItemNotFound) {
			return "", "", kerr
		}
		if prov != c.Provider || c.ValidateRawTextEndpoint() == nil {
			v, pkerr := ReadKeychainSecret(prov)
			if pkerr == nil && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v), "keychain:" + prov, nil
			}
			if pkerr != nil && !errors.Is(pkerr, errKeychainItemNotFound) {
				return "", "", pkerr
			}
		}
	}
	return "", "", fmt.Errorf("未检测到 %s 生图 API Key：请设置环境变量 %s，或运行 `hexmoss forge config --image-provider %s --save-keychain`", prov, c.EffectiveImageAPIKeyEnv(), prov)
}

// ShouldUseImagePipeline decides whether `hexmoss forge "<prompt>"` should route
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

func normalizeKeychainAccount(provider string) (string, error) {
	account := strings.ToLower(strings.TrimSpace(provider))
	if account == "" {
		account = KeychainAccountField
	}
	if !safeKeychainAccountRe.MatchString(account) {
		return "", fmt.Errorf("invalid keychain account name %q", account)
	}
	return account, nil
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
