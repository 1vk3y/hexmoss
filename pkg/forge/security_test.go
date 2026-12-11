package forge

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1vk3y/nyxo/pkg/sprite"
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
