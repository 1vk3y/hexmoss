package forge

import (
	"context"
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
		tr.Proxy = http.ProxyURL(proxyURL)
	}
	return &http.Client{
		Transport: tr,
		Timeout:   timeout,
	}
}

// ResolveEffectiveProxyURL determines the active outbound proxy URL and its source.
func ResolveEffectiveProxyURL(cfg ForgeConfig) (*url.URL, string) {
	// 1. Explicit user-configured Forge proxy URL
	if raw := strings.TrimSpace(cfg.ProxyURL); raw != "" {
		if u := parseFlexibleProxyURL(raw); u != nil {
			return u, "config:" + u.String()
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

	// 3. macOS system proxy settings (essential for GUI / launchd-started Nyxo.app)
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
			return u, "macos-https:" + u.String()
		}
	}
	if kv["HTTPEnable"] == "1" && kv["HTTPProxy"] != "" && kv["HTTPPort"] != "" {
		if u := parseFlexibleProxyURL("http://" + kv["HTTPProxy"] + ":" + kv["HTTPPort"]); u != nil {
			return u, "macos-http:" + u.String()
		}
	}
	if kv["SOCKSEnable"] == "1" && kv["SOCKSProxy"] != "" && kv["SOCKSPort"] != "" {
		if u := parseFlexibleProxyURL("socks5://" + kv["SOCKSProxy"] + ":" + kv["SOCKSPort"]); u != nil {
			return u, "macos-socks:" + u.String()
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
						return u, "macos-pac:" + u.String()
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
