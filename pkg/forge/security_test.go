package forge

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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
	cfg.SetBaseURL("https://old-openai-gateway.example.com/v1")
	cfg.Model = "gpt-4o-mini"
	cfg.SetAPIKeyEnv("CUSTOM_OLD_KEY")
	// Also set an image env var while ImageProvider is empty (following text provider = openai).
	cfg.SetImageAPIKeyEnv("OLD_OPENAI_IMAGE_KEY")
	if cfg.EffectiveBaseURL() != "https://old-openai-gateway.example.com/v1" {
		t.Fatalf("unexpected custom text base_url: %q", cfg.EffectiveBaseURL())
	}
	wantTextAcct := "openai@" + EndpointOriginKey("https://old-openai-gateway.example.com/v1")
	if acct := cfg.KeychainAccountForText(); acct != wantTextAcct {
		t.Fatalf("expected origin-scoped text keychain account %q, got %q", wantTextAcct, acct)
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
	if acct := cfg.KeychainAccountForText(); acct != "anthropic" {
		t.Fatalf("expected official anthropic keychain account, got %q", acct)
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
	imgCfg.SetImageBaseURL("https://old-img-proxy.example.com/v1beta")
	imgCfg.ImageModel = "gemini-nano-banana-3"
	imgCfg.SetImageAPIKeyEnv("OLD_IMG_KEY")
	wantImgAcct := "image:gemini@" + EndpointOriginKey("https://old-img-proxy.example.com/v1beta")
	if acct := imgCfg.KeychainAccountForImage(); acct != wantImgAcct {
		t.Fatalf("expected origin-scoped image keychain account %q, got %q", wantImgAcct, acct)
	}

	imgCfg.SetImageProvider(ProviderOpenAI)
	if imgCfg.ImageBaseURL != "" || imgCfg.ImageBaseURLProvider != "" || imgCfg.ImageModel != "" || imgCfg.ImageAPIKeyEnv != "" {
		t.Fatalf("expected image provider switch to clear stale overrides, got %+v", imgCfg)
	}
	if got := imgCfg.EffectiveImageBaseURL(); got != "https://api.openai.com/v1" {
		t.Fatalf("expected OpenAI default image URL after switch, got %q", got)
	}
	if acct := imgCfg.KeychainAccountForImage(); acct != "image:openai" {
		t.Fatalf("expected official image:openai keychain account, got %q", acct)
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
	cfg.SetBaseURL("https://my-gateway.example.com/v1")
	if env := cfg.EffectiveAPIKeyEnv(); env != "" {
		t.Fatalf("custom text gateway leaked default env var %q", env)
	}
	if key, src, err := cfg.ResolveAPIKey(); err == nil || key != "" {
		t.Fatalf("custom text gateway must not resolve official/generic env var: key=%q src=%q err=%v", key, src, err)
	}
	if leg := cfg.LegacyKeychainAccountForText(); leg != "openai@my-gateway.example.com" {
		t.Fatalf("unexpected legacy keychain account: %q", leg)
	}

	// 2. Custom image gateway WITHOUT explicit origin-bound env MUST NOT read GEMINI_API_KEY or HEXMOSS_FORGE_IMAGE_API_KEY!
	imgCfg := DefaultForgeConfig()
	imgCfg.SetImageProvider(ProviderGemini)
	imgCfg.SetImageBaseURL("https://my-img-gateway.example.com/v1beta")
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
	cfg.SetBaseURL("https://other-gateway.example.com/v1")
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
	cfg.SetBaseURL("https://thirdparty-gateway.example.com/v1")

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
	cfg2.SetBaseURL("https://another-gateway.example.com/v1")
	if env := cfg2.EffectiveImageAPIKeyEnv(); env != "" {
		t.Fatalf("SetBaseURL change must invalidate inherited ImageAPIKeyEnv, got %q", env)
	}
}
