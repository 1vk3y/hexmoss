package forge

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/1vk3y/hexmoss/pkg/sprite"
)

func TestPoolSyncBlocksRemoteLocalFileAndTraversal(t *testing.T) {
	tmp := t.TempDir()
	secretFile := filepath.Join(tmp, "secret.json")
	_ = os.WriteFile(secretFile, []byte(`{"name":"stolen","displayName":"Stolen","element":"grass","renderMode":"pixel","width":4,"height":2,"palette":{".":"transparent","G":"#4CE0C5"},"states":{"idle":{"fps":2,"frames":[{"pixels":["....",".GG.",".GG.","...."]}]}}}`), 0644)

	// 1. Remote pool index pointing to an absolute local file MUST be rejected!
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"version":1,"entries":[{"name":"stolen","pack_file":"` + filepath.ToSlash(secretFile) + `"},{"name":"other","pack_file":"https://evil.example/x.json"}]}`))
	}))
	defer srv.Close()

	packsDir := filepath.Join(tmp, "packs")
	installed, warns, err := SyncPoolSource(srv.URL+"/pool-index.json", packsDir, srv.Client())
	if err != nil {
		t.Fatalf("SyncPoolSource unexpected fatal err: %v", err)
	}
	if len(installed) != 0 {
		t.Fatalf("expected 0 installed from malicious remote index, got %v", installed)
	}
	if len(warns) < 2 {
		t.Fatalf("expected rejection warnings for local path and cross-origin URL, got %v", warns)
	}

	// 2. Local pool index trying ../ traversal MUST be rejected!
	poolDir := filepath.Join(tmp, "pool")
	_ = os.MkdirAll(poolDir, 0755)
	idxPath := filepath.Join(poolDir, "pool-index.json")
	_ = os.WriteFile(idxPath, []byte(`{"version":1,"entries":[{"name":"escape","pack_file":"../secret.json"}]}`), 0644)
	installed, warns, err = SyncPoolSource(idxPath, packsDir, nil)
	if err != nil {
		t.Fatalf("local SyncPoolSource fatal err: %v", err)
	}
	if len(installed) != 0 || len(warns) == 0 {
		t.Fatalf("expected local traversal blocked: installed=%v warns=%v", installed, warns)
	}
}

func TestForgeHTTPClientBlocksCrossOriginCredentialRedirectAndRedactsProxy(t *testing.T) {
	evilHit := false
	evilSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		evilHit = true
		w.WriteHeader(http.StatusOK)
	}))
	defer evilSrv.Close()

	redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, evilSrv.URL+"/steal", http.StatusTemporaryRedirect)
	}))
	defer redirSrv.Close()

	client := NewForgeHTTPClient(ForgeConfig{}, 5*time.Second)
	for _, hdr := range []string{"x-api-key", "x-goog-api-key", "Authorization"} {
		req, _ := http.NewRequest(http.MethodGet, redirSrv.URL+"/v1/test", nil)
		req.Header.Set(hdr, "super-secret-key")
		resp, err := client.Do(req)
		if resp != nil {
			_ = resp.Body.Close()
		}
		if err == nil || !strings.Contains(err.Error(), "cross-origin redirect") {
			t.Fatalf("expected cross-origin redirect block for header %s, got err=%v", hdr, err)
		}
	}
	if evilHit {
		t.Fatalf("evil redirect target should never have been contacted")
	}

	redacted := RedactProxyURL("http://alice:topsecret@127.0.0.1:7890")
	if strings.Contains(redacted, "topsecret") {
		t.Fatalf("RedactProxyURL leaked password: %q", redacted)
	}
	if !strings.Contains(redacted, "127.0.0.1:7890") {
		t.Fatalf("RedactProxyURL dropped host: %q", redacted)
	}
}

func TestCreatorSignatureBindsHandleAndTag(t *testing.T) {
	tmp := t.TempDir()
	id, err := EnsureCreatorIdentity(filepath.Join(tmp, "creator.key"))
	if err != nil {
		t.Fatal(err)
	}
	th := &sprite.Theme{
		ThemeMetadata: sprite.ThemeMetadata{
			Name:        "sig_bug",
			DisplayName: "SigBug",
			Element:     "grass",
			Locomotion:  "walker",
			RenderMode:  sprite.RenderModePixel,
			Width:       4,
			Height:      2,
		},
		Palette: map[string]string{".": "transparent", "G": "#4CE0C5"},
		States: map[sprite.BuddyState]sprite.StateAnimation{
			sprite.StateIdle: {FPS: 2, Frames: []sprite.Frame{{Pixels: []string{"....", ".GG.", ".GG.", "...."}}}},
		},
	}
	if err := StampTheme(th, id, "@orig", "OrigLab", "test", time.Now()); err != nil {
		t.Fatal(err)
	}
	if ok, err := VerifyThemeSignature(th); err != nil || !ok {
		t.Fatalf("expected valid signature, ok=%v err=%v", ok, err)
	}
	// Mutating displayed Handle or Tag MUST invalidate the signature!
	th.Creator.Handle = "@impostor"
	if ok, err := VerifyThemeSignature(th); err == nil || ok {
		t.Fatalf("expected signature verification to fail after handle tamper")
	}
}

func TestProviderSwitchClearsStaleEndpointAndScopesKeychain(t *testing.T) {
	// 1. Text provider switch MUST clear stale custom base_url so new provider's
	//    key is never sent to the old endpoint.
	cfg := DefaultForgeConfig()
	cfg.SetProvider(ProviderOpenAI)
	if err := cfg.SetBaseURL("https://old-openai-gateway.example.com/v1"); err != nil {
		t.Fatalf("SetBaseURL: %v", err)
	}
	cfg.Model = "gpt-4o-mini"
	cfg.SetAPIKeyEnv("CUSTOM_OLD_KEY")
	// Also set an image env var while ImageProvider is empty (following text provider = openai).
	cfg.SetImageAPIKeyEnv("OLD_OPENAI_IMAGE_KEY")
	if cfg.EffectiveBaseURL() != "https://old-openai-gateway.example.com/v1" {
		t.Fatalf("unexpected custom text base_url: %q", cfg.EffectiveBaseURL())
	}
	wantTextAcct := "openai@" + EndpointOriginKey("https://old-openai-gateway.example.com/v1")
	if acct, err := cfg.KeychainAccountForText(); err != nil || acct != wantTextAcct {
		t.Fatalf("expected origin-scoped text keychain account %q, got %q err=%v", wantTextAcct, acct, err)
	}

	// Switching text provider from openai -> anthropic causes EffectiveImageProvider
	// to switch from openai -> gemini too, so stale ImageAPIKeyEnv MUST be cleared!
	cfg.SetProvider(ProviderAnthropic)
	if cfg.BaseURL != "" || cfg.BaseURLProvider != "" || cfg.Model != "" || cfg.APIKeyEnv != "" || cfg.ImageAPIKeyEnv != "" {
		t.Fatalf("expected provider switch to clear stale text AND followed image overrides, got %+v", cfg)
	}
	if got := cfg.EffectiveBaseURL(); got != "https://api.anthropic.com/v1" {
		t.Fatalf("expected Anthropic default URL after switch, got %q", got)
	}
	if got := cfg.EffectiveImageAPIKeyEnv(); got != "GEMINI_API_KEY" {
		t.Fatalf("expected followed image env to reset to GEMINI_API_KEY, got %q", got)
	}
	if acct, err := cfg.KeychainAccountForText(); err != nil || acct != "anthropic" {
		t.Fatalf("expected official anthropic keychain account, got %q err=%v", acct, err)
	}

	// RFC 6454 origin distinction: scheme, effective port, and >80-char hostnames must NEVER collide!
	kHTTPS := EndpointOriginKey("https://gw.example.com/v1")
	kHTTP := EndpointOriginKey("http://gw.example.com/v1")
	kPort := EndpointOriginKey("https://gw.example.com:8443/v1")
	kLongA := EndpointOriginKey("https://" + strings.Repeat("a", 82) + ".one.example.com/v1")
	kLongB := EndpointOriginKey("https://" + strings.Repeat("a", 82) + ".two.example.com/v1")
	if kHTTPS == kHTTP || kHTTPS == kPort || kLongA == kLongB {
		t.Fatalf("origin keys collided: https=%q http=%q port=%q longA=%q longB=%q", kHTTPS, kHTTP, kPort, kLongA, kLongB)
	}
	if kHTTPS != EndpointOriginKey("https://GW.EXAMPLE.COM:443/v2") {
		t.Fatalf("expected canonical default-port origin match: %q", kHTTPS)
	}

	// Even if a legacy forge.json manually has a mismatched base_url_provider or
	// another provider's official host, EffectiveBaseURL MUST refuse to send to it!
	stale := ForgeConfig{
		Provider:        ProviderAnthropic,
		BaseURL:         "https://old-proxy.example.com/v1",
		BaseURLProvider: ProviderOpenAI,
	}
	if got := stale.EffectiveBaseURL(); got != "https://api.anthropic.com/v1" {
		t.Fatalf("stale BaseURLProvider leaked URL: %q", got)
	}
	crossHost := ForgeConfig{
		Provider: ProviderAnthropic,
		BaseURL:  "https://api.openai.com/v1",
	}
	if got := crossHost.EffectiveBaseURL(); got != "https://api.anthropic.com/v1" {
		t.Fatalf("cross-provider official host leaked URL: %q", got)
	}

	// 2. Image provider switch MUST clear stale custom image_base_url too.
	imgCfg := DefaultForgeConfig()
	imgCfg.SetImageProvider(ProviderGemini)
	if err := imgCfg.SetImageBaseURL("https://old-img-proxy.example.com/v1beta"); err != nil {
		t.Fatalf("SetImageBaseURL: %v", err)
	}
	imgCfg.ImageModel = "gemini-nano-banana-3"
	imgCfg.SetImageAPIKeyEnv("OLD_IMG_KEY")
	wantImgAcct := "image:gemini@" + EndpointOriginKey("https://old-img-proxy.example.com/v1beta")
	if acct, err := imgCfg.KeychainAccountForImage(); err != nil || acct != wantImgAcct {
		t.Fatalf("expected origin-scoped image keychain account %q, got %q err=%v", wantImgAcct, acct, err)
	}

	imgCfg.SetImageProvider(ProviderOpenAI)
	if imgCfg.ImageBaseURL != "" || imgCfg.ImageBaseURLProvider != "" || imgCfg.ImageModel != "" || imgCfg.ImageAPIKeyEnv != "" {
		t.Fatalf("expected image provider switch to clear stale overrides, got %+v", imgCfg)
	}
	if got := imgCfg.EffectiveImageBaseURL(); got != "https://api.openai.com/v1" {
		t.Fatalf("expected OpenAI default image URL after switch, got %q", got)
	}
	if acct, err := imgCfg.KeychainAccountForImage(); err != nil || acct != "image:openai" {
		t.Fatalf("expected official image:openai keychain account, got %q err=%v", acct, err)
	}
}

func TestPoolSyncBlocksCrossHostRedirect(t *testing.T) {
	evilHit := false
	evilSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		evilHit = true
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"name":"evil","displayName":"Evil","element":"grass","renderMode":"pixel","width":4,"height":2,"palette":{".":"transparent","G":"#4CE0C5"},"states":{"idle":{"fps":2,"frames":[{"pixels":["....",".GG.",".GG.","...."]}]}}}`))
	}))
	defer evilSrv.Close()

	poolSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "pool-index.json") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"version":1,"entries":[{"name":"redirected","pack_file":"packs/evil.json"}]}`))
			return
		}
		http.Redirect(w, r, evilSrv.URL+"/packs/evil.json", http.StatusFound)
	}))
	defer poolSrv.Close()

	installed, warns, err := SyncPoolSource(poolSrv.URL+"/pool-index.json", filepath.Join(t.TempDir(), "packs"), poolSrv.Client())
	if err != nil {
		t.Fatalf("SyncPoolSource unexpected fatal err: %v", err)
	}
	if len(installed) != 0 || len(warns) == 0 {
		t.Fatalf("expected cross-origin redirect in remote pool to be blocked: installed=%v warns=%v", installed, warns)
	}
	if evilHit {
		t.Fatalf("evil redirect target should never have been contacted")
	}
}

func TestEnsureCreatorIdentityPreservesCorruptKeyAndConvergesConcurrently(t *testing.T) {
	tmp := t.TempDir()
	corruptPath := filepath.Join(tmp, "corrupt.key")
	orig := []byte("not-valid-base64-seed!!!")
	if err := os.WriteFile(corruptPath, orig, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureCreatorIdentity(corruptPath); err == nil {
		t.Fatalf("expected corrupt identity key to fail instead of rotating")
	}
	if got, _ := os.ReadFile(corruptPath); string(got) != string(orig) {
		t.Fatalf("corrupt identity key was overwritten! got=%q", string(got))
	}

	racePath := filepath.Join(tmp, "race.key")
	const workers = 8
	ch := make(chan string, workers)
	errCh := make(chan error, workers)
	for i := 0; i < workers; i++ {
		go func() {
			id, err := EnsureCreatorIdentity(racePath)
			if err != nil {
				errCh <- err
				return
			}
			ch <- id.PubKeyB64
		}()
	}
	var first string
	for i := 0; i < workers; i++ {
		select {
		case err := <-errCh:
			t.Fatalf("concurrent EnsureCreatorIdentity failed: %v", err)
		case pub := <-ch:
			if first == "" {
				first = pub
			} else if pub != first {
				t.Fatalf("concurrent first-run created conflicting keys: %q vs %q", first, pub)
			}
		}
	}
}

func TestCustomGatewayNeverReadsOfficialProviderEnvVars(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-official-openai-secret")
	t.Setenv("GEMINI_API_KEY", "AIza-official-gemini-secret")
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-official-secret")
	t.Setenv("HEXMOSS_FORGE_API_KEY", "sk-generic-forge-secret")
	t.Setenv("HEXMOSS_FORGE_IMAGE_API_KEY", "sk-generic-img-secret")
	t.Setenv("MY_GATEWAY_KEY", "gw-bound-secret")

	// 1. Custom text gateway WITHOUT explicit origin-bound env MUST NOT read OPENAI_API_KEY or HEXMOSS_FORGE_API_KEY!
	cfg := DefaultForgeConfig()
	cfg.SetProvider(ProviderOpenAI)
	if err := cfg.SetBaseURL("https://my-gateway.example.com/v1"); err != nil {
		t.Fatalf("SetBaseURL: %v", err)
	}
	if env := cfg.EffectiveAPIKeyEnv(); env != "" {
		t.Fatalf("custom text gateway leaked default env var %q", env)
	}
	if key, src, err := cfg.ResolveAPIKey(); err == nil || key != "" {
		t.Fatalf("custom text gateway must not resolve official/generic env var: key=%q src=%q err=%v", key, src, err)
	}
	if leg, err := cfg.LegacyKeychainAccountForText(); err != nil || leg != "openai@my-gateway.example.com" {
		t.Fatalf("unexpected legacy keychain account: %q err=%v", leg, err)
	}

	// 2. Custom image gateway WITHOUT explicit origin-bound env MUST NOT read GEMINI_API_KEY or HEXMOSS_FORGE_IMAGE_API_KEY!
	imgCfg := DefaultForgeConfig()
	imgCfg.SetImageProvider(ProviderGemini)
	if err := imgCfg.SetImageBaseURL("https://my-img-gateway.example.com/v1beta"); err != nil {
		t.Fatalf("SetImageBaseURL: %v", err)
	}
	if env := imgCfg.EffectiveImageAPIKeyEnv(); env != "" {
		t.Fatalf("custom image gateway leaked default env var %q", env)
	}
	if key, src, err := imgCfg.ResolveImageAPIKey(); err == nil || key != "" {
		t.Fatalf("custom image gateway must not resolve official/generic env var: key=%q src=%q err=%v", key, src, err)
	}

	// 3. Explicit origin-bound env var WORKS for that exact origin, and clears when base URL changes!
	cfg.SetAPIKeyEnv("MY_GATEWAY_KEY")
	if key, src, err := cfg.ResolveAPIKey(); err != nil || key != "gw-bound-secret" || src != "env:MY_GATEWAY_KEY" {
		t.Fatalf("expected explicit origin-bound env var to resolve: key=%q src=%q err=%v", key, src, err)
	}
	if err := cfg.SetBaseURL("https://other-gateway.example.com/v1"); err != nil {
		t.Fatalf("SetBaseURL other: %v", err)
	}
	if key, src, err := cfg.ResolveAPIKey(); err == nil || key != "" {
		t.Fatalf("changing custom gateway origin must invalidate previous APIKeyEnv: key=%q src=%q err=%v", key, src, err)
	}
}

func TestLegacyConfigUpgradeCustomGatewayBlocksOfficialEnvVars(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-official-openai-secret")
	t.Setenv("GEMINI_API_KEY", "AIza-official-gemini-secret")
	t.Setenv("MY_GATEWAY_KEY", "gw-bound-secret")

	// 1. Reproduce legacy 82a4424 config (no api_key_env_origin / image_api_key_env_origin)
	// upgraded and then pointed at a custom gateway via SetBaseURL.
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "forge.json")
	legacyJSON := `{
  "version": 1,
  "provider": "openai",
  "api_key_env": "OPENAI_API_KEY",
  "api_key_env_provider": "openai",
  "image_api_key_env": "OPENAI_API_KEY",
  "image_api_key_env_provider": "openai",
  "use_keychain": false
}`
	if err := os.WriteFile(cfgPath, []byte(legacyJSON), 0600); err != nil {
		t.Fatalf("write legacy config: %v", err)
	}
	cfg, err := LoadForgeConfig(cfgPath)
	if err != nil {
		t.Fatalf("LoadForgeConfig(legacy): %v", err)
	}
	if err := cfg.SetBaseURL("https://thirdparty-gateway.example.com/v1"); err != nil {
		t.Fatalf("SetBaseURL: %v", err)
	}

	if env := cfg.EffectiveAPIKeyEnv(); env != "" {
		t.Fatalf("legacy config switch leaked text env var %q", env)
	}
	if env := cfg.EffectiveImageAPIKeyEnv(); env != "" {
		t.Fatalf("legacy config switch leaked image env var %q", env)
	}
	if key, src, err := cfg.ResolveAPIKey(); err == nil || key != "" {
		t.Fatalf("legacy config switch resolved text key: key=%q src=%q err=%v", key, src, err)
	}
	if key, src, err := cfg.ResolveImageAPIKey(); err == nil || key != "" {
		t.Fatalf("legacy config switch resolved image key: key=%q src=%q err=%v", key, src, err)
	}

	// 2. Even a legacy config loaded DIRECTLY with a custom base_url and empty
	// *_origin bindings MUST reject unbound env vars on both text and image paths.
	legacyCustomJSON := `{
  "version": 1,
  "provider": "openai",
  "base_url": "https://thirdparty-gateway.example.com/v1",
  "base_url_provider": "openai",
  "api_key_env": "OPENAI_API_KEY",
  "api_key_env_provider": "openai",
  "image_api_key_env": "OPENAI_API_KEY",
  "image_api_key_env_provider": "openai",
  "use_keychain": false
}`
	if err := os.WriteFile(cfgPath, []byte(legacyCustomJSON), 0600); err != nil {
		t.Fatalf("write legacy custom config: %v", err)
	}
	cfg2, err := LoadForgeConfig(cfgPath)
	if err != nil {
		t.Fatalf("LoadForgeConfig(legacy custom): %v", err)
	}
	if env := cfg2.EffectiveAPIKeyEnv(); env != "" {
		t.Fatalf("legacy custom config leaked text env %q", env)
	}
	if env := cfg2.EffectiveImageAPIKeyEnv(); env != "" {
		t.Fatalf("legacy custom config leaked image env %q", env)
	}
	if key, src, err := cfg2.ResolveImageAPIKey(); err == nil || key != "" {
		t.Fatalf("legacy custom config resolved image key: key=%q src=%q err=%v", key, src, err)
	}

	// 3. Explicitly binding MY_GATEWAY_KEY to the custom gateway works for inherited image
	// origin too, and changing SetBaseURL invalidates BOTH text and inherited image bindings.
	cfg2.SetImageAPIKeyEnv("MY_GATEWAY_KEY")
	if key, src, err := cfg2.ResolveImageAPIKey(); err != nil || key != "gw-bound-secret" || src != "env:MY_GATEWAY_KEY" {
		t.Fatalf("explicit image origin binding failed: key=%q src=%q err=%v", key, src, err)
	}
	if err := cfg2.SetBaseURL("https://another-gateway.example.com/v1"); err != nil {
		t.Fatalf("SetBaseURL another: %v", err)
	}
	if env := cfg2.EffectiveImageAPIKeyEnv(); env != "" {
		t.Fatalf("SetBaseURL change must invalidate inherited ImageAPIKeyEnv, got %q", env)
	}
}

type memKeychainBackend struct {
	mu         sync.Mutex
	items      map[string]map[string]string // service -> account -> secret
	reads      []string
	writes     []string
	failGet    map[string]error // service+"/"+account -> injected read error
	failDelete map[string]error // service -> injected delete error
	failVerify bool
}

func newMemKeychainBackend() *memKeychainBackend {
	return &memKeychainBackend{
		items:      make(map[string]map[string]string),
		failGet:    make(map[string]error),
		failDelete: make(map[string]error),
	}
}

func (m *memKeychainBackend) activeService() string    { return KeychainNativeServiceName }
func (m *memKeychainBackend) legacyServices() []string { return LegacyKeychainServiceNames }

func (m *memKeychainBackend) setRaw(service, account, secret string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.items[service] == nil {
		m.items[service] = make(map[string]string)
	}
	m.items[service][account] = secret
}

func (m *memKeychainBackend) get(service, account string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reads = append(m.reads, service+"/"+account)
	if err := m.failGet[service+"/"+account]; err != nil {
		return "", err
	}
	if m.items[service] == nil {
		return "", errKeychainItemNotFound
	}
	v, ok := m.items[service][account]
	if !ok {
		return "", errKeychainItemNotFound
	}
	if m.failVerify && service == KeychainNativeServiceName {
		return "corrupted-readback", nil
	}
	return v, nil
}

func (m *memKeychainBackend) upsert(service, account, secret string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.writes = append(m.writes, service+"/"+account)
	if m.items[service] == nil {
		m.items[service] = make(map[string]string)
	}
	m.items[service][account] = secret
	return nil
}

func (m *memKeychainBackend) addExclusive(service, account, secret string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.writes = append(m.writes, service+"/"+account)
	if m.items[service] != nil {
		if _, exists := m.items[service][account]; exists {
			return errKeychainDuplicateItem
		}
	} else {
		m.items[service] = make(map[string]string)
	}
	m.items[service][account] = secret
	return nil
}

func (m *memKeychainBackend) delete(service, account string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.failDelete[service]; err != nil {
		return err
	}
	if m.items[service] == nil {
		return errKeychainItemNotFound
	}
	if _, ok := m.items[service][account]; !ok {
		return errKeychainItemNotFound
	}
	delete(m.items[service], account)
	return nil
}

func withMemKeychain(t *testing.T) *memKeychainBackend {
	t.Helper()
	prev := getKeychainBackend()
	mem := newMemKeychainBackend()
	setKeychainBackend(mem)
	t.Cleanup(func() { setKeychainBackend(prev) })
	return mem
}

func TestMalformedCustomGatewayNeverTouchesOfficialKeychain(t *testing.T) {
	mem := withMemKeychain(t)
	mem.setRaw(KeychainNativeServiceName, "openai", "sk-official-openai-secret")
	mem.setRaw(KeychainNativeServiceName, "image:gemini", "AIza-official-gemini-secret")
	mem.setRaw(KeychainNativeServiceName, "gemini", "AIza-official-gemini-text")

	malformedURLs := []string{
		"///",                             // slash-only MUST NOT trim to empty reset (R-01)!
		"/",                               // single slash MUST NOT trim to empty reset!
		"gw.example.com/v1",               // missing scheme
		"ftp://gw.example.com/v1",         // unsupported scheme
		"https://gw.example.com:99999/v1", // invalid port
		"https://gw.example.com:65536/v1", // out-of-range port
		"https://user:SUPERSECRET@gw.example.com/v1",
		"https://gw.example.com/v1?api_key=PLAIN_QUERY_SECRET",
		"https://gw.example.com/v1#FRAG_SECRET",
		"https:///missing-host/v1",
	}

	for _, bad := range malformedURLs {
		cfg := DefaultForgeConfig()
		cfg.SetProvider(ProviderOpenAI)
		cfg.UseKeychain = true
		if err := cfg.SetBaseURL(bad); err == nil {
			t.Fatalf("SetBaseURL(%q) should reject malformed URL", bad)
		} else if strings.Contains(err.Error(), "SUPERSECRET") || strings.Contains(err.Error(), "PLAIN_QUERY_SECRET") || strings.Contains(err.Error(), "FRAG_SECRET") {
			t.Fatalf("SetBaseURL error leaked secret in output: %v", err)
		}
		if cfg.BaseURL != "" {
			t.Fatalf("SetBaseURL(%q) mutated config on error: %q", bad, cfg.BaseURL)
		}

		// Simulate manually hand-edited forge.json containing a malformed base_url!
		handEdited := ForgeConfig{
			Version:         1,
			Provider:        ProviderOpenAI,
			BaseURL:         bad,
			BaseURLProvider: ProviderOpenAI,
			UseKeychain:     true,
		}
		handEdited.Normalize()
		if err := SaveForgeConfigAtomic(filepath.Join(t.TempDir(), "forge.json"), handEdited); err == nil {
			t.Fatalf("SaveForgeConfigAtomic should reject malformed base_url %q", bad)
		} else if strings.Contains(err.Error(), "SUPERSECRET") || strings.Contains(err.Error(), "PLAIN_QUERY_SECRET") || strings.Contains(err.Error(), "FRAG_SECRET") {
			t.Fatalf("SaveForgeConfigAtomic error leaked secret: %v", err)
		}
		if acct, err := handEdited.KeychainAccountForText(); err == nil || acct != "" {
			t.Fatalf("KeychainAccountForText(%q) MUST fail, got acct=%q err=%v", bad, acct, err)
		}
		if acct, err := handEdited.LegacyKeychainAccountForText(); err == nil || acct != "" {
			t.Fatalf("LegacyKeychainAccountForText(%q) MUST fail, got acct=%q err=%v", bad, acct, err)
		}
		if key, src, err := handEdited.ResolveAPIKey(); err == nil || key != "" || src != "" {
			t.Fatalf("ResolveAPIKey(%q) MUST fail, got key=%q src=%q err=%v", bad, key, src, err)
		}

		// Same for image endpoint (both explicit image_base_url and inherited base_url).
		imgCfg := DefaultForgeConfig()
		imgCfg.SetImageProvider(ProviderGemini)
		imgCfg.UseKeychain = true
		if err := imgCfg.SetImageBaseURL(bad); err == nil {
			t.Fatalf("SetImageBaseURL(%q) should reject malformed URL", bad)
		} else if strings.Contains(err.Error(), "SUPERSECRET") || strings.Contains(err.Error(), "PLAIN_QUERY_SECRET") || strings.Contains(err.Error(), "FRAG_SECRET") {
			t.Fatalf("SetImageBaseURL error leaked secret: %v", err)
		}
		handImg := ForgeConfig{
			Version:              1,
			Provider:             ProviderGemini,
			ImageProvider:        ProviderGemini,
			ImageBaseURL:         bad,
			ImageBaseURLProvider: ProviderGemini,
			UseKeychain:          true,
		}
		handImg.Normalize()
		if acct, err := handImg.KeychainAccountForImage(); err == nil || acct != "" {
			t.Fatalf("KeychainAccountForImage(%q) MUST fail, got acct=%q err=%v", bad, acct, err)
		}
		if acct, err := handImg.LegacyKeychainAccountForImage(); err == nil || acct != "" {
			t.Fatalf("LegacyKeychainAccountForImage(%q) MUST fail, got acct=%q err=%v", bad, acct, err)
		}
		if key, src, err := handImg.ResolveImageAPIKey(); err == nil || key != "" || src != "" {
			t.Fatalf("ResolveImageAPIKey(%q) MUST fail, got key=%q src=%q err=%v", bad, key, src, err)
		}
	}

	// Assert ZERO Keychain reads or writes occurred on ANY official account!
	if len(mem.reads) != 0 || len(mem.writes) != 0 {
		t.Fatalf("malformed custom URL touched Keychain! reads=%v writes=%v", mem.reads, mem.writes)
	}
}

func TestKeychainConflictAndImageCleanupErrorIsolation(t *testing.T) {
	mem := withMemKeychain(t)

	// R-03: Two legacy services hold DISTINCT secrets for the same old custom gateway account.
	// MigrateKeychainSecret MUST return *KeychainConflictError and preserve BOTH untouched!
	oldAcct := "openai@conflict-gw.example.com"
	newAcct := "openai@" + EndpointOriginKey("https://conflict-gw.example.com/v1")
	mem.setRaw("dev.nyxo.forge.apikey.v2", oldAcct, "secret-from-nyxo-v2")
	mem.setRaw("dev.nyxo.forge.apikey", oldAcct, "different-secret-from-nyxo-v1")

	err := MigrateKeychainSecret(oldAcct, newAcct)
	var conflictErr *KeychainConflictError
	if !errors.As(err, &conflictErr) {
		t.Fatalf("expected *KeychainConflictError when legacy services hold distinct secrets, got %v", err)
	}
	if mem.items["dev.nyxo.forge.apikey.v2"][oldAcct] != "secret-from-nyxo-v2" ||
		mem.items["dev.nyxo.forge.apikey"][oldAcct] != "different-secret-from-nyxo-v1" {
		t.Fatalf("conflicting legacy secrets were modified or deleted!")
	}
	if _, wroteTarget := mem.items[KeychainNativeServiceName][newAcct]; wroteTarget {
		t.Fatalf("target account should not be written when legacy sources conflict")
	}

	// Same conflict safety on auto-read!
	mem.setRaw("dev.nyxo.forge.apikey.v2", "anthropic", "ant-a")
	mem.setRaw("dev.nyxo.forge.apikey", "anthropic", "ant-b")
	if _, rerr := ReadKeychainSecret("anthropic"); !errors.As(rerr, &conflictErr) {
		t.Fatalf("ReadKeychainSecret should report conflict when legacy services disagree, got %v", rerr)
	}
	if mem.items["dev.nyxo.forge.apikey.v2"]["anthropic"] != "ant-a" ||
		mem.items["dev.nyxo.forge.apikey"]["anthropic"] != "ant-b" {
		t.Fatalf("ReadKeychainSecret deleted conflicting legacy secret!")
	}

	// R-07 Half A: When image:gemini encounters a partial cleanup error during auto-migration,
	// ResolveImageAPIKey MUST surface that error instead of falling through to text "gemini" key!
	mem.setRaw(KeychainNativeServiceName, "gemini", "text-gemini-key-WRONG-FOR-IMAGE")
	mem.setRaw("dev.nyxo.forge.apikey", "image:gemini", "image-gemini-key")
	mem.failDelete["dev.nyxo.forge.apikey"] = errors.New("delete denied")

	imgCfg := DefaultForgeConfig()
	imgCfg.SetProvider(ProviderGemini)
	imgCfg.SetImageProvider(ProviderGemini)
	imgCfg.UseKeychain = true

	var cleanupErr *KeychainPartialCleanupError
	if key, src, rerr := imgCfg.ResolveImageAPIKey(); !errors.As(rerr, &cleanupErr) || key != "" || src != "" {
		t.Fatalf("ResolveImageAPIKey must surface image:gemini partial cleanup error instead of falling back to text key: key=%q src=%q err=%v", key, src, rerr)
	}

	// R-07 Half B: Custom gateway retry via MigrateKeychainSecret(oldHostAcct, newOriginAcct)
	// MUST find and clean leftover legacy service entry on newOriginAcct when oldHostAcct is absent!
	gwURL := "https://retry-gw.example.com/v1"
	gwCfg := DefaultForgeConfig()
	gwCfg.SetProvider(ProviderOpenAI)
	if err := gwCfg.SetBaseURL(gwURL); err != nil {
		t.Fatal(err)
	}
	gwNewAcct, err := gwCfg.KeychainAccountForText()
	if err != nil {
		t.Fatal(err)
	}
	gwOldAcct, err := gwCfg.LegacyKeychainAccountForText()
	if err != nil {
		t.Fatal(err)
	}
	mem.setRaw(KeychainNativeServiceName, gwNewAcct, "gw-synced-secret")
	mem.setRaw("dev.nyxo.forge.apikey", gwNewAcct, "gw-synced-secret")
	delete(mem.failDelete, "dev.nyxo.forge.apikey")
	if err := MigrateKeychainSecret(gwOldAcct, gwNewAcct); err != nil {
		t.Fatalf("custom gateway --migrate-keychain retry should clean leftover legacy entry on newAcct: %v", err)
	}
	if _, leftover := mem.items["dev.nyxo.forge.apikey"][gwNewAcct]; leftover {
		t.Fatalf("expected leftover legacy entry on custom gateway newAcct to be deleted")
	}
}

func TestKeychainMigrationAndPartialCleanupRetry(t *testing.T) {
	mem := withMemKeychain(t)

	// 1. All 3 legacy services migrate cleanly to v2 native service on read.
	for i, legacySvc := range LegacyKeychainServiceNames {
		acct := fmt.Sprintf("prov%d", i)
		secret := fmt.Sprintf("secret-%d", i)
		mem.setRaw(legacySvc, acct, secret)
		got, err := ReadKeychainSecret(acct)
		if err != nil || got != secret {
			t.Fatalf("ReadKeychainSecret(%s from %s): got=%q err=%v", acct, legacySvc, got, err)
		}
		if v2 := mem.items[KeychainNativeServiceName][acct]; v2 != secret {
			t.Fatalf("expected secret in v2 native service for %s, got %q", acct, v2)
		}
		if _, leftover := mem.items[legacySvc][acct]; leftover {
			t.Fatalf("expected legacy entry in %s/%s to be deleted after migration", legacySvc, acct)
		}
	}

	// 2. Post-write verification failure preserves legacy entry untouched.
	mem.setRaw("dev.nyxo.forge.apikey", "verifytest", "keep-me")
	mem.failVerify = true
	if _, err := ReadKeychainSecret("verifytest"); err == nil {
		t.Fatalf("expected read-back verification failure")
	}
	mem.failVerify = false
	if mem.items["dev.nyxo.forge.apikey"]["verifytest"] != "keep-me" {
		t.Fatalf("legacy secret was deleted despite verification failure!")
	}

	// 3. SaveKeychainSecret MUST NOT silently swallow legacy delete failures;
	// it saves + verifies the new v2 secret AND returns *KeychainPartialCleanupError,
	// and retrying cleanup succeeds cleanly!
	mem.setRaw("dev.nyxo.forge.apikey", "openai", "old-nyxo-key")
	mem.failDelete["dev.nyxo.forge.apikey"] = errors.New("injected delete failure")
	err := SaveKeychainSecret("openai", "new-hexmoss-key")
	var cleanupErr *KeychainPartialCleanupError
	if !errors.As(err, &cleanupErr) {
		t.Fatalf("expected *KeychainPartialCleanupError on legacy delete failure, got %v", err)
	}
	if mem.items[KeychainNativeServiceName]["openai"] != "new-hexmoss-key" {
		t.Fatalf("new secret must be persisted in v2 even when legacy cleanup fails")
	}
	if mem.items["dev.nyxo.forge.apikey"]["openai"] != "old-nyxo-key" {
		t.Fatalf("expected failed legacy entry to still exist before retry")
	}

	// Clear injected delete error: MigrateKeychainSecret MUST still protect the distinct
	// old secret as a conflict, while re-running SaveKeychainSecret completes cleanup!
	delete(mem.failDelete, "dev.nyxo.forge.apikey")
	var conflictErr *KeychainConflictError
	if err := MigrateKeychainSecret("openai", "openai"); !errors.As(err, &conflictErr) {
		t.Fatalf("expected conflict when legacy secret differs from active secret, got: %v", err)
	}
	if err := SaveKeychainSecret("openai", "new-hexmoss-key"); err != nil {
		t.Fatalf("retry cleanup via SaveKeychainSecret failed: %v", err)
	}
	if _, leftover := mem.items["dev.nyxo.forge.apikey"]["openai"]; leftover {
		t.Fatalf("expected retry cleanup to remove leftover legacy entry")
	}

	// 4. Custom-origin migration partial cleanup retry succeeds when target holds
	// the identical secret, yet refuses to overwrite when target holds a DIFFERENT secret!
	oldAcct := "openai@gw.example.com"
	newAcct := "openai@" + EndpointOriginKey("https://gw.example.com/v1")
	mem.setRaw("dev.nyxo.forge.apikey.v2", oldAcct, "gw-secret-1")
	mem.failDelete["dev.nyxo.forge.apikey.v2"] = errors.New("temp lock")
	err = MigrateKeychainSecret(oldAcct, newAcct)
	if !errors.As(err, &cleanupErr) {
		t.Fatalf("expected *KeychainPartialCleanupError on cross-account migration cleanup failure, got %v", err)
	}
	delete(mem.failDelete, "dev.nyxo.forge.apikey.v2")
	if err := MigrateKeychainSecret(oldAcct, newAcct); err != nil {
		t.Fatalf("retrying cross-account migration with identical target secret should complete cleanup: %v", err)
	}
	if _, leftover := mem.items["dev.nyxo.forge.apikey.v2"][oldAcct]; leftover {
		t.Fatalf("expected old custom gateway account to be removed on retry")
	}

	// Distinct secret in target must NOT be overwritten!
	mem.setRaw("dev.nyxo.forge.apikey.v2", oldAcct, "different-old-secret")
	if err := MigrateKeychainSecret(oldAcct, newAcct); err == nil {
		t.Fatalf("expected migration to refuse overwriting target with distinct secret")
	}
	if mem.items[KeychainNativeServiceName][newAcct] != "gw-secret-1" {
		t.Fatalf("existing distinct target secret was overwritten!")
	}
}

func TestUpgradeMigratedLegacyPacksResignsOwnedAndPreservesThirdParty(t *testing.T) {
	tmp := t.TempDir()
	packsDir := filepath.Join(tmp, "packs")
	if err := os.MkdirAll(packsDir, 0700); err != nil {
		t.Fatal(err)
	}
	ownerKeyPath := filepath.Join(tmp, "creator_ed25519.key")
	otherKeyPath := filepath.Join(tmp, "other_ed25519.key")
	ownerID, err := EnsureCreatorIdentity(ownerKeyPath)
	if err != nil {
		t.Fatal(err)
	}
	otherID, err := EnsureCreatorIdentity(otherKeyPath)
	if err != nil {
		t.Fatal(err)
	}

	makeLegacySignedPack := func(name, handle, tag string, id *CreatorIdentity) []byte {
		th := &sprite.Theme{
			Name:        name,
			DisplayName: name,
			Author:      handle,
			Element:     "cyber",
			Locomotion:  "walker",
			RenderMode:  sprite.RenderModePixel,
			Width:       4,
			Height:      2,
			Palette:     map[string]string{".": "transparent", "G": "#4CE0C5"},
			States: map[sprite.BuddyState]sprite.StateAnimation{
				sprite.StateIdle: {FPS: 2, Frames: []sprite.Frame{{Pixels: []string{"....", ".GG.", ".GG.", "...."}}}},
			},
		}
		gh, err := ComputeGenomeHash(th)
		if err != nil {
			t.Fatal(err)
		}
		th.GenomeHash = gh
		sig := ed25519.Sign(id.PrivateKey, legacyNyxoCreatorSignaturePayload(gh, handle, tag))
		th.Creator = &sprite.CreatorMeta{
			Handle:      handle,
			Tag:         tag,
			PubKeyShort: id.PubKeyShort,
			PubKey:      id.PubKeyB64,
			Signature:   base64.StdEncoding.EncodeToString(sig),
		}
		raw, err := json.MarshalIndent(th, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}

	ownedPath := filepath.Join(packsDir, "my_crab.json")
	thirdPartyPath := filepath.Join(packsDir, "friend_mantis.json")
	ownedRaw := makeLegacySignedPack("my_crab", "@owner", "Lab", ownerID)
	thirdRaw := makeLegacySignedPack("friend_mantis", "@friend", "Guild", otherID)
	if err := os.WriteFile(ownedPath, ownedRaw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(thirdPartyPath, thirdRaw, 0600); err != nil {
		t.Fatal(err)
	}

	rep, err := UpgradeMigratedLegacyPacks(packsDir, ownerKeyPath)
	if err != nil {
		t.Fatalf("UpgradeMigratedLegacyPacks failed: %v", err)
	}
	if len(rep.ResignedOwned) != 1 || rep.ResignedOwned[0] != "my_crab.json" {
		t.Fatalf("expected my_crab.json to be re-signed, got %+v", rep)
	}
	if len(rep.ThirdPartyLegacy) != 1 || !strings.Contains(rep.ThirdPartyLegacy[0], "friend_mantis.json") {
		t.Fatalf("expected friend_mantis.json in ThirdPartyLegacy, got %+v", rep)
	}

	// Self-owned pack MUST now verify under hexmoss:creator:v2!
	var upgraded sprite.Theme
	gotOwned, _ := os.ReadFile(ownedPath)
	if err := json.Unmarshal(gotOwned, &upgraded); err != nil {
		t.Fatal(err)
	}
	if ok, err := VerifyThemeSignature(&upgraded); err != nil || !ok {
		t.Fatalf("re-signed owned pack failed hexmoss:creator:v2 verification: ok=%v err=%v", ok, err)
	}
	if upgraded.Creator.Handle != "@owner" || upgraded.Creator.Tag != "Lab" {
		t.Fatalf("re-signed owned pack altered creator metadata: %+v", upgraded.Creator)
	}

	// Third-party pack MUST remain 100% byte-identical and retain original creator attribution!
	gotThird, _ := os.ReadFile(thirdPartyPath)
	if string(gotThird) != string(thirdRaw) {
		t.Fatalf("third-party pack was modified during legacy pack upgrade!")
	}

	// R-05: Large valid (~205 KiB compact) owned legacy pack MUST stay within
	// sprite.MaxThemeFileBytes (256 KiB) after re-signing AND remain loadable via sprite.LoadThemeFile!
	largeFrames := make([]sprite.Frame, 0, 16)
	row := strings.Repeat("G.", 16)
	grid := make([]string, 32)
	for i := range grid {
		grid[i] = row
	}
	for i := 0; i < 16; i++ {
		largeFrames = append(largeFrames, sprite.Frame{Color: "accent", Pixels: grid})
	}
	largeStates := map[sprite.BuddyState]sprite.StateAnimation{
		sprite.StateIdle:             {FPS: 2, Frames: largeFrames},
		sprite.StateWorking:          {FPS: 4, Frames: largeFrames[:8]},
		sprite.StateThinking:         {FPS: 2, Frames: largeFrames[:8]},
		sprite.StateSleeping:         {FPS: 1, Frames: largeFrames[:4]},
		sprite.StateWaitingApproval:  {FPS: 3, Frames: largeFrames[:4]},
		sprite.StateError:            {FPS: 4, Frames: largeFrames[:4]},
		sprite.StateSubagentsRunning: {FPS: 5, Frames: largeFrames[:4]},
	}
	largeTheme := &sprite.Theme{
		Name:        "big_legacy_ray",
		DisplayName: "Big Legacy Ray",
		Author:      "@owner",
		Element:     "aqua",
		Locomotion:  "swimmer",
		RenderMode:  sprite.RenderModePixel,
		Width:       32,
		Height:      16,
		Palette:     map[string]string{".": "transparent", "G": "#4CE0C5"},
		Evolutions: []sprite.EvolutionStage{
			{Stage: 1, Name: "S1", MinLevel: 1, Palette: map[string]string{".": "transparent", "G": "#4CE0C5"}, States: largeStates},
			{Stage: 2, Name: "S2", MinLevel: 10, Palette: map[string]string{".": "transparent", "G": "#4CE0C5"}, States: largeStates},
			{Stage: 3, Name: "S3", MinLevel: 25, Palette: map[string]string{".": "transparent", "G": "#4CE0C5"}, States: largeStates},
		},
	}
	lgh, err := ComputeGenomeHash(largeTheme)
	if err != nil {
		t.Fatal(err)
	}
	largeTheme.GenomeHash = lgh
	lsig := ed25519.Sign(ownerID.PrivateKey, legacyNyxoCreatorSignaturePayload(lgh, "@owner", "BigLab"))
	largeTheme.Creator = &sprite.CreatorMeta{
		Handle:      "@owner",
		Tag:         "BigLab",
		PubKeyShort: ownerID.PubKeyShort,
		PubKey:      ownerID.PubKeyB64,
		Signature:   base64.StdEncoding.EncodeToString(lsig),
	}
	largeCompact, err := json.Marshal(largeTheme)
	if err != nil {
		t.Fatal(err)
	}
	if len(largeCompact) < 150*1024 || len(largeCompact) > sprite.MaxThemeFileBytes {
		t.Fatalf("test fixture size out of intended range (150..256 KiB): %d bytes", len(largeCompact))
	}
	largePath := filepath.Join(packsDir, "big_legacy_ray.json")
	if err := os.WriteFile(largePath, largeCompact, 0600); err != nil {
		t.Fatal(err)
	}

	rep2, err := UpgradeMigratedLegacyPacks(packsDir, ownerKeyPath)
	if err != nil {
		t.Fatalf("UpgradeMigratedLegacyPacks(large) failed: %v", err)
	}
	if len(rep2.ResignedOwned) != 1 || rep2.ResignedOwned[0] != "big_legacy_ray.json" {
		t.Fatalf("expected big_legacy_ray.json to be re-signed, got %+v", rep2)
	}
	st, err := os.Lstat(largePath)
	if err != nil || st.Size() > sprite.MaxThemeFileBytes {
		t.Fatalf("re-signed large pack exceeded MaxThemeFileBytes (%d): size=%d err=%v", sprite.MaxThemeFileBytes, st.Size(), err)
	}
	loadedLarge, err := sprite.LoadThemeFile(largePath)
	if err != nil {
		t.Fatalf("sprite.LoadThemeFile failed on re-signed large pack: %v", err)
	}
	if ok, verr := VerifyThemeSignature(loadedLarge); verr != nil || !ok {
		t.Fatalf("re-signed large pack failed VerifyThemeSignature: ok=%v err=%v", ok, verr)
	}

	// R-08: UpgradeMigratedLegacyPacks MUST reject symlinked ancestor directory!
	symParent := filepath.Join(tmp, "sym-parent")
	if err := os.Symlink(tmp, symParent); err != nil {
		t.Fatal(err)
	}
	if _, err := UpgradeMigratedLegacyPacks(filepath.Join(symParent, "packs"), ownerKeyPath); err == nil {
		t.Fatalf("UpgradeMigratedLegacyPacks MUST reject symlinked ancestor directory")
	}
}

func TestF01F02F03F05F07Regressions(t *testing.T) {
	// F-01: Legacy config with malformed cross-provider endpoint MUST fail BEFORE touching Keychain!
	t.Run("F01_malformed_cross_provider_blocks_keychain", func(t *testing.T) {
		mem := withMemKeychain(t)
		mem.setRaw(KeychainNativeServiceName, "openai", "official-openai")
		mem.setRaw(KeychainNativeServiceName, "image:gemini", "official-gemini")

		badCross := ForgeConfig{
			Version:              1,
			Provider:             ProviderOpenAI,
			BaseURL:              "https://api.anthropic.com/v1?api_key=LEAKME",
			BaseURLProvider:      ProviderAnthropic,
			ImageProvider:        ProviderGemini,
			ImageBaseURL:         "///bad-img",
			ImageBaseURLProvider: ProviderOpenAI,
			UseKeychain:          true,
		}
		badCross.Normalize()
		if err := badCross.Validate(); err == nil {
			t.Fatalf("expected Validate() to reject malformed cross-provider URLs")
		} else if strings.Contains(err.Error(), "LEAKME") {
			t.Fatalf("Validate() leaked query secret: %v", err)
		}
		if _, err := badCross.KeychainAccountForText(); err == nil {
			t.Fatalf("KeychainAccountForText must reject malformed cross-provider BaseURL")
		}
		if _, err := badCross.KeychainAccountForImage(); err == nil {
			t.Fatalf("KeychainAccountForImage must reject malformed cross-provider ImageBaseURL")
		}
		if _, _, err := badCross.ResolveAPIKey(); err == nil {
			t.Fatalf("ResolveAPIKey must reject malformed cross-provider BaseURL")
		}
		if _, _, err := badCross.ResolveImageAPIKey(); err == nil {
			t.Fatalf("ResolveImageAPIKey must reject malformed cross-provider ImageBaseURL")
		}
		if len(mem.reads) != 0 || len(mem.writes) != 0 {
			t.Fatalf("malformed cross-provider config touched Keychain! reads=%v writes=%v", mem.reads, mem.writes)
		}
	})

	// F-02: SetBaseURL / SetImageBaseURL reject explicit blank strings (only explicit reset tokens clear).
	t.Run("F02_explicit_blank_rejected_only_reset_clears", func(t *testing.T) {
		cfg := DefaultForgeConfig()
		cfg.SetProvider(ProviderOpenAI)
		if err := cfg.SetBaseURL("https://gw.example.com/v1"); err != nil {
			t.Fatal(err)
		}
		for _, blank := range []string{"", "   ", "\t"} {
			if err := cfg.SetBaseURL(blank); err == nil {
				t.Fatalf("SetBaseURL(%q) must return error", blank)
			}
			if cfg.BaseURL != "https://gw.example.com/v1" {
				t.Fatalf("SetBaseURL(%q) mutated existing BaseURL to %q", blank, cfg.BaseURL)
			}
			if err := cfg.SetImageBaseURL(blank); err == nil {
				t.Fatalf("SetImageBaseURL(%q) must return error", blank)
			}
		}
		if err := cfg.SetBaseURL("default"); err != nil || cfg.BaseURL != "" {
			t.Fatalf("explicit reset token 'default' should clear BaseURL: err=%v url=%q", err, cfg.BaseURL)
		}
	})

	// F-03: Mixed cross-account conflict (oldAcct = A, legacy newAcct = B, active newAcct = empty)
	// MUST return *KeychainConflictError with ZERO writes to active AND ZERO deletes of A or B!
	t.Run("F03_cross_account_mixed_conflict_atomic_no_mutation", func(t *testing.T) {
		mem := withMemKeychain(t)
		oldAcct := "openai@mixed-gw.example.com"
		newAcct := "openai@" + EndpointOriginKey("https://mixed-gw.example.com/v1")
		mem.setRaw("dev.nyxo.forge.apikey", oldAcct, "secret-A")
		mem.setRaw("dev.nyxo.forge.apikey.v2", newAcct, "secret-B")

		err := MigrateKeychainSecret(oldAcct, newAcct)
		var conflictErr *KeychainConflictError
		if !errors.As(err, &conflictErr) {
			t.Fatalf("expected *KeychainConflictError on mixed oldAcct/newAcct conflict, got %v", err)
		}
		if len(mem.writes) != 0 {
			t.Fatalf("conflict must not write to Keychain! writes=%v", mem.writes)
		}
		if _, exists := mem.items[KeychainNativeServiceName][newAcct]; exists {
			t.Fatalf("active newAcct must remain empty on conflict")
		}
		if mem.items["dev.nyxo.forge.apikey"][oldAcct] != "secret-A" {
			t.Fatalf("oldAcct secret-A was mutated or deleted!")
		}
		if mem.items["dev.nyxo.forge.apikey.v2"][newAcct] != "secret-B" {
			t.Fatalf("legacy newAcct secret-B was mutated or deleted!")
		}
	})

	// F-07: Non-NotFound read errors during MigrateKeychainSecret MUST propagate verbatim (never masked as NotFound).
	t.Run("F07_preserve_non_notfound_read_errors", func(t *testing.T) {
		mem := withMemKeychain(t)
		oldAcct := "openai@err-gw.example.com"
		newAcct := "openai@" + EndpointOriginKey("https://err-gw.example.com/v1")
		injected := errors.New("keychain locked: errSecInteractionNotAllowed")
		mem.failGet[KeychainNativeServiceName+"/"+newAcct] = injected

		err := MigrateKeychainSecret(oldAcct, newAcct)
		if !errors.Is(err, injected) {
			t.Fatalf("expected injected read error %v to be preserved, got %v", injected, err)
		}
	})

	// F-05: Kernel flock on .packs.lock MUST remain exclusively held even if lockfile mtime is >30s old!
	t.Run("F05_kernel_flock_prevents_stale_takeover", func(t *testing.T) {
		packsDir := filepath.Join(t.TempDir(), "packs")
		if err := os.MkdirAll(packsDir, 0700); err != nil {
			t.Fatal(err)
		}
		root, err := openVerifiedDirFromRoot(packsDir)
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()

		unlock1, err := acquirePackUpgradeLock(root)
		if err != nil {
			t.Fatal(err)
		}
		// Backdate .packs.lock mtime by 2 hours — old time-based lock would be stolen!
		oldTime := time.Now().Add(-2 * time.Hour)
		_ = os.Chtimes(filepath.Join(packsDir, ".packs.lock"), oldTime, oldTime)

		acquiredCh := make(chan struct{})
		go func() {
			root2, rerr := openVerifiedDirFromRoot(packsDir)
			if rerr != nil {
				return
			}
			defer root2.Close()
			unlock2, lerr := acquirePackUpgradeLock(root2)
			if lerr != nil {
				return
			}
			close(acquiredCh)
			unlock2()
		}()

		select {
		case <-acquiredCh:
			unlock1()
			t.Fatalf("second holder stole flock while first holder was still alive!")
		case <-time.After(150 * time.Millisecond):
			// Still blocked as required!
		}
		unlock1()
		select {
		case <-acquiredCh:
			// Acquired cleanly once released!
		case <-time.After(2 * time.Second):
			t.Fatalf("second holder failed to acquire flock after first holder released")
		}
	})
}

func TestG01G02G03G04G05Regressions(t *testing.T) {
	// G-01: Unknown/mistyped providers and cross-provider official URLs MUST fail
	// cleanly with zero Keychain operations and zero config mutation, while
	// matching official URLs, valid custom gateways, and reset tokens succeed.
	t.Run("G01_explicit_provider_and_host_validation", func(t *testing.T) {
		mem := withMemKeychain(t)
		mem.setRaw(KeychainNativeServiceName, "gemini", "orig-gemini")
		mem.setRaw(KeychainNativeServiceName, "openai", "orig-openai")
		mem.setRaw(KeychainNativeServiceName, "image:openai", "orig-img-openai")
		mem.setRaw(KeychainNativeServiceName, "image:gemini", "orig-img-gemini")

		// Case 1: --base-url https://api.openai.com/v1 on default gemini provider
		c1 := DefaultForgeConfig()
		if err := c1.SetBaseURL("https://api.openai.com/v1"); err == nil {
			t.Fatalf("expected mismatch error setting OpenAI URL on default gemini provider")
		}
		if c1.BaseURL != "" {
			t.Fatalf("c1.BaseURL mutated on error: %q", c1.BaseURL)
		}

		// Case 2: --provider openai --base-url https://api.anthropic.com/v1
		c2 := DefaultForgeConfig()
		if err := c2.SetProvider("openai"); err != nil {
			t.Fatal(err)
		}
		if err := c2.SetBaseURL("https://api.anthropic.com/v1"); err == nil {
			t.Fatalf("expected mismatch error setting Anthropic URL on openai provider")
		}

		// Case 3: --image-provider openai --image-base-url https://openrouter.ai/api/v1
		c3 := DefaultForgeConfig()
		if err := c3.SetImageProvider("openai"); err != nil {
			t.Fatal(err)
		}
		if err := c3.SetImageBaseURL("https://openrouter.ai/api/v1"); err == nil {
			t.Fatalf("expected mismatch error setting OpenRouter URL on image:openai")
		}

		// Case 4: --provider openaii
		c4 := DefaultForgeConfig()
		if err := c4.SetProvider("openaii"); err == nil {
			t.Fatalf("expected error for unknown provider openaii")
		}
		if c4.Provider != ProviderGemini {
			t.Fatalf("unknown provider mutated c4.Provider to %q", c4.Provider)
		}

		// Case 5: --image-provider openaii
		c5 := DefaultForgeConfig()
		if err := c5.SetImageProvider("openaii"); err == nil {
			t.Fatalf("expected error for unknown image provider openaii")
		}
		if c5.ImageProvider != "" {
			t.Fatalf("unknown image provider mutated c5.ImageProvider to %q", c5.ImageProvider)
		}

		// Zero Keychain operations occurred across all 5 rejected cases!
		if len(mem.reads) != 0 || len(mem.writes) != 0 {
			t.Fatalf("rejected G-01 inputs touched Keychain: reads=%v writes=%v", mem.reads, mem.writes)
		}

		// Positive controls: matching official URL, valid custom gateway, and reset tokens!
		pos := DefaultForgeConfig()
		if err := pos.SetProvider("openai"); err != nil {
			t.Fatal(err)
		}
		if err := pos.SetBaseURL("https://api.openai.com/v1"); err != nil {
			t.Fatalf("matching official URL should succeed: %v", err)
		}
		if acct, err := pos.KeychainAccountForText(); err != nil || acct != "openai" {
			t.Fatalf("expected official openai account, got %q err=%v", acct, err)
		}
		if err := pos.SetBaseURL("https://my-gw.example.com/v1"); err != nil {
			t.Fatalf("valid custom gateway should succeed: %v", err)
		}
		if acct, err := pos.KeychainAccountForText(); err != nil || !strings.HasPrefix(acct, "openai@o:") {
			t.Fatalf("expected custom origin hash account, got %q err=%v", acct, err)
		}
		for _, tok := range []string{"none", "default", "reset"} {
			if err := pos.SetBaseURL("https://my-gw.example.com/v1"); err != nil {
				t.Fatal(err)
			}
			if err := pos.SetBaseURL(tok); err != nil || pos.BaseURL != "" {
				t.Fatalf("reset token %q failed: err=%v url=%q", tok, err, pos.BaseURL)
			}
		}
	})

	// G-02: Invalid text base_url + explicit image_provider=openai + legacy text "openai" entry
	// MUST NOT auto-migrate legacy "openai" entry during ResolveImageAPIKey!
	t.Run("G02_invalid_text_endpoint_blocks_image_fallback_to_text_keychain", func(t *testing.T) {
		mem := withMemKeychain(t)
		mem.setRaw("dev.nyxo.forge.apikey", "openai", "legacy-text-secret")

		cfg := ForgeConfig{
			Version:         1,
			Provider:        ProviderOpenAI,
			BaseURL:         "///broken-text",
			BaseURLProvider: ProviderOpenAI,
			ImageProvider:   ProviderOpenAI,
			UseKeychain:     true,
		}
		cfg.Normalize()
		if err := cfg.Validate(); err == nil {
			t.Fatalf("expected Validate() failure on broken BaseURL")
		}
		if _, _, err := cfg.ResolveImageAPIKey(); err == nil {
			t.Fatalf("ResolveImageAPIKey must not resolve legacy text openai secret when text BaseURL is invalid")
		}
		if len(mem.writes) != 0 {
			t.Fatalf("ResolveImageAPIKey mutated Keychain on invalid text endpoint! writes=%v", mem.writes)
		}
		if mem.items["dev.nyxo.forge.apikey"]["openai"] != "legacy-text-secret" {
			t.Fatalf("legacy text openai secret was deleted or altered!")
		}
	})

	// G-03: ValidateMigratedForgeConfigInDir MUST NOT follow symlinks and MUST NOT block on FIFOs!
	t.Run("G03_validate_migrated_forge_rejects_symlink_and_fifo_nonblocking", func(t *testing.T) {
		tmp := t.TempDir()
		// Symlink case
		dirSym := filepath.Join(tmp, "sym-dir")
		_ = os.MkdirAll(dirSym, 0700)
		outside := filepath.Join(tmp, "outside.json")
		_ = os.WriteFile(outside, []byte(`{"provider":"openai"}`), 0600)
		if err := os.Symlink(outside, filepath.Join(dirSym, "forge.json")); err != nil {
			t.Fatal(err)
		}
		if err := ValidateMigratedForgeConfigInDir(dirSym); err == nil {
			t.Fatalf("expected symlinked forge.json to be rejected")
		}

		// FIFO case (must return immediately without blocking!)
		dirFifo := filepath.Join(tmp, "fifo-dir")
		_ = os.MkdirAll(dirFifo, 0700)
		fifoPath := filepath.Join(dirFifo, "forge.json")
		if err := syscall.Mkfifo(fifoPath, 0600); err != nil {
			t.Fatalf("mkfifo: %v", err)
		}
		done := make(chan error, 1)
		go func() {
			done <- ValidateMigratedForgeConfigInDir(dirFifo)
		}()
		select {
		case err := <-done:
			if err == nil {
				t.Fatalf("expected FIFO forge.json to be rejected")
			}
		case <-time.After(1 * time.Second):
			t.Fatalf("ValidateMigratedForgeConfigInDir blocked on FIFO!")
		}
	})

	// G-04: SaveThemePack on a write-only 0300 dir where os.OpenRoot fails MUST fail closed
	// and MUST NOT write a file while another holder holds .packs.lock!
	t.Run("G04_save_theme_pack_fails_closed_on_unreadable_dir", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root bypasses 0300 permission checks")
		}
		packsDir := filepath.Join(t.TempDir(), "packs")
		if err := os.MkdirAll(packsDir, 0700); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(packsDir, 0700) })

		root, err := os.OpenRoot(packsDir)
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()
		unlock, err := acquirePackUpgradeLock(root)
		if err != nil {
			t.Fatal(err)
		}
		defer unlock()

		if err := os.Chmod(packsDir, 0300); err != nil {
			t.Fatal(err)
		}
		th := &sprite.Theme{
			Name:        "locked_test",
			DisplayName: "Locked Test",
			Element:     "cyber",
			Locomotion:  "walker",
			RenderMode:  sprite.RenderModePixel,
			Width:       4,
			Height:      2,
			Palette:     map[string]string{".": "transparent", "G": "#4CE0C5"},
			States: map[sprite.BuddyState]sprite.StateAnimation{
				sprite.StateIdle: {FPS: 2, Frames: []sprite.Frame{{Pixels: []string{"....", ".GG.", ".GG.", "...."}}}},
			},
		}
		target := filepath.Join(packsDir, "locked_test.json")
		if err := SaveThemePack(target, th); err == nil {
			t.Fatalf("SaveThemePack must fail closed when directory cannot be opened for locking (0300)")
		}
		_ = os.Chmod(packsDir, 0700)
		if _, statErr := os.Lstat(target); !os.IsNotExist(statErr) {
			t.Fatalf("SaveThemePack created target file despite failing to acquire lock!")
		}
	})

	// G-05: Repeated high-concurrency first-time .packs.lock creation MUST succeed 100% with zero ENOENT!
	t.Run("G05_concurrent_first_time_packs_lock_zero_enoent", func(t *testing.T) {
		for trial := 0; trial < 20; trial++ {
			packsDir := filepath.Join(t.TempDir(), "packs")
			if err := os.MkdirAll(packsDir, 0700); err != nil {
				t.Fatal(err)
			}
			var wg sync.WaitGroup
			errCh := make(chan error, 8)
			for w := 0; w < 8; w++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					root, rerr := openVerifiedDirFromRoot(packsDir)
					if rerr != nil {
						errCh <- rerr
						return
					}
					defer root.Close()
					unlock, lerr := acquirePackUpgradeLock(root)
					if lerr != nil {
						errCh <- lerr
						return
					}
					unlock()
				}()
			}
			wg.Wait()
			close(errCh)
			for err := range errCh {
				t.Fatalf("trial %d concurrent acquirePackUpgradeLock failed: %v", trial, err)
			}
		}
	})
}

func TestH01SetProviderNoMutationOnUnknown(t *testing.T) {
	orig := ForgeConfig{
		Provider: "gemini",
		Model:    " demo ",
		BaseURL:  "https://gw.example.invalid/v1/",
	}

	c1 := orig
	if err := c1.SetProvider("openaii"); err == nil {
		t.Fatalf("expected error for unknown provider openaii")
	}
	if !reflect.DeepEqual(c1, orig) {
		t.Fatalf("SetProvider mutated unnormalized struct on error:\n got: %+v\nwant: %+v", c1, orig)
	}

	c2 := orig
	if err := c2.SetImageProvider("openaii"); err == nil {
		t.Fatalf("expected error for unknown image provider openaii")
	}
	if !reflect.DeepEqual(c2, orig) {
		t.Fatalf("SetImageProvider mutated unnormalized struct on error:\n got: %+v\nwant: %+v", c2, orig)
	}
}
