package forge

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"
)

var (
	pacProxyRe  = regexp.MustCompile(`(?i)\bPROXY\s+([A-Za-z0-9.\-\[\]:]+:\d+)`)
	pacSocks5Re = regexp.MustCompile(`(?i)\bSOCKS5?\s+([A-Za-z0-9.\-\[\]:]+:\d+)`)
)

// NewForgeHTTPClient constructs an *http.Client that automatically honors:
//  1. Explicit cfg.ProxyURL (if configured by the user)
//  2. Standard HTTPS_PROXY / HTTP_PROXY / ALL_PROXY environment variables
//  3. macOS System Proxy / local PAC auto-proxy settings (so GUI apps launched
//     via launchd work seamlessly behind Clash / Surge / V2Ray / PAC proxies!).
func NewForgeHTTPClient(cfg ForgeConfig, timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	tr := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   20 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          16,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   20 * time.Second,
		ExpectContinueTimeout: 2 * time.Second,
	}
	if proxyURL, _ := ResolveEffectiveProxyURL(cfg); proxyURL != nil {
		tr.Proxy = func(req *http.Request) (*url.URL, error) {
			if req != nil && req.URL != nil && isLoopbackHost(req.URL.Hostname()) {
				return nil, nil
			}
			return proxyURL, nil
		}
	}
	return &http.Client{
		Transport:     tr,
		Timeout:       timeout,
		CheckRedirect: safeForgeCheckRedirect,
	}
}

func sameOrigin(a, b *url.URL) bool {
	if a == nil || b == nil {
		return false
	}
	if !strings.EqualFold(a.Scheme, b.Scheme) {
		return false
	}
	if !strings.EqualFold(a.Hostname(), b.Hostname()) {
		return false
	}
	portOf := func(u *url.URL) string {
		if p := u.Port(); p != "" {
			return p
		}
		if strings.EqualFold(u.Scheme, "https") {
			return "443"
		}
		if strings.EqualFold(u.Scheme, "http") {
			return "80"
		}
		return ""
	}
	return portOf(a) == portOf(b)
}

func hasSensitiveAuthHeaders(h http.Header) bool {
	return h.Get("Authorization") != "" || h.Get("x-api-key") != "" || h.Get("x-goog-api-key") != ""
}

// safeForgeCheckRedirect prevents custom BYOK API keys (Authorization, x-api-key,
// x-goog-api-key) from being leaked to another origin or downgraded from HTTPS to HTTP.
func safeForgeCheckRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 3 {
		return fmt.Errorf("stopped after 3 redirects")
	}
	if len(via) == 0 {
		return nil
	}
	orig := via[0]
	// Never allow HTTPS -> HTTP downgrade.
	if strings.EqualFold(orig.URL.Scheme, "https") && !strings.EqualFold(req.URL.Scheme, "https") {
		return fmt.Errorf("refusing insecure https->%s redirect", req.URL.Scheme)
	}
	if hasSensitiveAuthHeaders(orig.Header) || hasSensitiveAuthHeaders(req.Header) {
		if !sameOrigin(orig.URL, req.URL) {
			return fmt.Errorf("refusing cross-origin redirect for authenticated API request (%s -> %s)", orig.URL.Host, req.URL.Host)
		}
	}
	return nil
}

// RedactProxyURL strips embedded username/password credentials from a proxy URL string
// before displaying or logging diagnostic output.
func RedactProxyURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if u := parseFlexibleProxyURL(s); u != nil {
		return u.Redacted()
	}
	return "[redacted]"
}

// ResolveEffectiveProxyURL determines the active outbound proxy URL and its source.
func ResolveEffectiveProxyURL(cfg ForgeConfig) (*url.URL, string) {
	// 1. Explicit user-configured Forge proxy URL
	if raw := strings.TrimSpace(cfg.ProxyURL); raw != "" {
		if u := parseFlexibleProxyURL(raw); u != nil {
			return u, "config:" + u.Redacted()
		}
	}

	// 2. Standard environment variables (including lowercase variants)
	for _, key := range []string{"HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy", "HTTP_PROXY", "http_proxy"} {
		if raw := strings.TrimSpace(os.Getenv(key)); raw != "" {
			if u := parseFlexibleProxyURL(raw); u != nil {
				return u, "env:" + key
			}
		}
	}

	// 3. macOS system proxy settings (essential for GUI / launchd-started Hexmoss.app)
	if runtime.GOOS == "darwin" {
		if u, src := detectMacOSSystemProxy(); u != nil {
			return u, src
		}
	}
	return nil, "direct"
}

func parseFlexibleProxyURL(raw string) *url.URL {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return nil
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "http", "https", "socks5", "socks5h":
		if scheme == "socks5h" {
			u.Scheme = "socks5"
		}
		return u
	default:
		return nil
	}
}

func detectMacOSSystemProxy() (*url.URL, string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/sbin/scutil", "--proxy").Output()
	if err != nil {
		return nil, ""
	}
	kv := parseScutilProxyOutput(string(out))

	if kv["HTTPSEnable"] == "1" && kv["HTTPSProxy"] != "" && kv["HTTPSPort"] != "" {
		if u := parseFlexibleProxyURL("http://" + kv["HTTPSProxy"] + ":" + kv["HTTPSPort"]); u != nil {
			return u, "macos-https:" + u.Redacted()
		}
	}
	if kv["HTTPEnable"] == "1" && kv["HTTPProxy"] != "" && kv["HTTPPort"] != "" {
		if u := parseFlexibleProxyURL("http://" + kv["HTTPProxy"] + ":" + kv["HTTPPort"]); u != nil {
			return u, "macos-http:" + u.Redacted()
		}
	}
	if kv["SOCKSEnable"] == "1" && kv["SOCKSProxy"] != "" && kv["SOCKSPort"] != "" {
		if u := parseFlexibleProxyURL("socks5://" + kv["SOCKSProxy"] + ":" + kv["SOCKSPort"]); u != nil {
			return u, "macos-socks:" + u.Redacted()
		}
	}
	if kv["ProxyAutoConfigEnable"] == "1" && kv["ProxyAutoConfigURLString"] != "" {
		pacURL, perr := url.Parse(kv["ProxyAutoConfigURLString"])
		if perr == nil && isLoopbackHost(pacURL.Hostname()) {
			pacClient := &http.Client{
				Timeout: 1500 * time.Millisecond,
				Transport: &http.Transport{
					Proxy: nil, // never proxy loopback PAC fetch
				},
			}
			req, rerr := http.NewRequestWithContext(ctx, http.MethodGet, pacURL.String(), nil)
			if rerr == nil {
				resp, derr := pacClient.Do(req)
				if derr == nil {
					body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
					_ = resp.Body.Close()
					if u, ok := ParsePACProxyDirective(string(body)); ok {
						return u, "macos-pac:" + u.Redacted()
					}
				}
			}
		}
	}
	return nil, ""
}

func parseScutilProxyOutput(text string) map[string]string {
	res := make(map[string]string)
	for _, line := range strings.Split(text, "\n") {
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}
		k := strings.TrimSpace(parts[0])
		v := strings.TrimSpace(parts[1])
		if k != "" && v != "" {
			res[k] = v
		}
	}
	return res
}

func isLoopbackHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	return h == "localhost" || h == "127.0.0.1" || h == "::1"
}

// ParsePACProxyDirective extracts the first concrete HTTP or SOCKS5 proxy
// endpoint declared inside a standard local proxy.pac script.
func ParsePACProxyDirective(pacText string) (*url.URL, bool) {
	// Prefer HTTP PROXY if present; otherwise use SOCKS5/SOCKS.
	if m := pacProxyRe.FindStringSubmatch(pacText); len(m) == 2 {
		if u := parseFlexibleProxyURL("http://" + m[1]); u != nil {
			return u, true
		}
	}
	if m := pacSocks5Re.FindStringSubmatch(pacText); len(m) == 2 {
		if u := parseFlexibleProxyURL("socks5://" + m[1]); u != nil {
			return u, true
		}
	}
	return nil, false
}
