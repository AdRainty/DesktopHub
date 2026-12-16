// Package favicon loads only icons for saved website shortcuts. It has no
// browser session, external icon service or HTML discovery step.
package favicon

import (
	"bytes"
	"context"
	"crypto/sha256"
	"desktophub/internal/config"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

const maxBytes = 1 << 20
const lifetime = 7 * 24 * time.Hour

// Address discards a bookmark's path, query and fragment. Only an explicitly
// specified image may supply a path or query. Credentials are always rejected.
func Address(bookmark, override string) string {
	raw := bookmark
	if override != "" {
		raw = override
	}
	if strings.ContainsAny(raw, "\\\x00\r\n ") {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || !validSite(u) {
		return ""
	}
	u.Host = strings.ToLower(u.Hostname())
	if strings.Contains(u.Host, ":") {
		u.Host = "[" + u.Host + "]"
	}
	if override == "" {
		u.Path, u.RawPath, u.RawQuery, u.ForceQuery = "/favicon.ico", "", "", false
	}
	u.Fragment, u.RawFragment = "", ""
	return u.String()
}

func validSite(u *url.URL) bool {
	if u.User != nil || u.Opaque != "" || (u.Scheme != "https" && u.Scheme != "http") {
		return false
	}
	if port := u.Port(); port != "" && !(u.Scheme == "https" && port == "443" || u.Scheme == "http" && port == "80") {
		return false
	}
	label := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if ip, err := netip.ParseAddr(label); err == nil {
		return publicIP(ip)
	}
	return len(label) <= 253 && strings.Contains(label, ".") && !strings.HasSuffix(label, ".local") && !strings.HasSuffix(label, ".localhost") && !strings.HasSuffix(label, ".internal")
}

var (
	sharedNetwork    = netip.MustParsePrefix("100.64.0.0/10")
	benchmarkNetwork = netip.MustParsePrefix("198.18.0.0/15")
)

func publicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && ip.Zone() == "" &&
		!sharedNetwork.Contains(ip) && !benchmarkNetwork.Contains(ip)
}

// ControlContext sees the actual numeric peer after resolution, including
// every retry. No DNS re-lookup, proxy, or redirect may select a local endpoint.
func checkPeer(_ context.Context, _, addr string, _ syscall.RawConn) error {
	peer, err := netip.ParseAddrPort(addr)
	// Some system DNS proxies synthesize benchmark addresses for public names.
	// Only allow that mapping with TLS hostname verification. Literal benchmark
	// addresses are still rejected by validSite before opening the connection.
	if err == nil && peer.Port() == 443 && benchmarkNetwork.Contains(peer.Addr().Unmap()) {
		return nil
	}
	if err != nil || !publicIP(peer.Addr()) {
		return errors.New("non-public icon address")
	}
	return nil
}

var client = &http.Client{
	Timeout: 5 * time.Second,
	Transport: &http.Transport{
		DialContext:            (&net.Dialer{Timeout: 3 * time.Second, ControlContext: checkPeer}).DialContext,
		TLSHandshakeTimeout:    3 * time.Second,
		ResponseHeaderTimeout:  3 * time.Second,
		MaxResponseHeaderBytes: 32 << 10,
		DisableKeepAlives:      true,
	},
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > 2 || !validSite(req.URL) || !strings.EqualFold(req.URL.Hostname(), via[0].URL.Hostname()) ||
			req.URL.EscapedPath() != via[0].URL.EscapedPath() || req.URL.RawQuery != via[0].URL.RawQuery ||
			via[len(via)-1].URL.Scheme == "https" && req.URL.Scheme != "https" {
			return http.ErrUseLastResponse
		}
		return nil
	},
}

func fetch(ctx context.Context, c *http.Client, addr string) image.Image {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
	if err != nil || !validSite(req.URL) {
		return nil
	}
	req.Header.Set("Accept", "image/png,image/x-icon,image/vnd.microsoft.icon,image/*;q=0.8")
	req.Header.Set("User-Agent", "DesktopHub/1")
	resp, err := c.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.ContentLength > maxBytes {
		return nil
	}
	return decodeReader(resp.Body)
}

func decodeReader(r io.Reader) image.Image {
	data, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil || len(data) > maxBytes {
		return nil
	}
	return decode(data)
}

func ReadFile(path string) image.Image {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	return decodeReader(f)
}

// Cache only sanitized PNGs, never HTTP responses, URLs or headers. A stale
// image is still useful offline. One website worker serializes cache changes.
func Load(ctx context.Context, dir, addr string, online bool) image.Image {
	return load(ctx, client, dir, addr, online)
}

func load(ctx context.Context, c *http.Client, dir, addr string, online bool) image.Image {
	if addr == "" || ctx.Err() != nil {
		return nil
	}
	var old image.Image
	path := filepath.Join(dir, fmt.Sprintf("%x.png", sha256.Sum256([]byte(addr))))
	if dir != "" {
		if fi, err := os.Lstat(path); err == nil && fi.Mode().IsRegular() && fi.Size() <= maxBytes {
			old = ReadFile(path)
			if old != nil && time.Since(fi.ModTime()) < lifetime {
				return old
			}
		}
	}
	if !online {
		return old
	}
	result := fetch(ctx, c, addr)
	if result == nil {
		return old
	}
	if dir != "" && ctx.Err() == nil && os.MkdirAll(dir, 0700) == nil {
		var b bytes.Buffer
		if png.Encode(&b, result) == nil && config.Atomic(path, b.Bytes()) == nil {
			prune(dir)
		}
	}
	return result
}

func prune(dir string) {
	entries, _ := os.ReadDir(dir)
	if len(entries) <= 128 {
		return
	}
	var files []os.FileInfo
	for _, e := range entries {
		name := e.Name()
		if len(name) != 68 || !strings.HasSuffix(name, ".png") || strings.Trim(name[:64], "abcdef0123456789") != "" {
			continue
		}
		if f, err := e.Info(); err == nil && f.Mode().IsRegular() {
			files = append(files, f)
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].ModTime().After(files[j].ModTime()) })
	for i := 128; i < len(files); i++ {
		_ = os.Remove(filepath.Join(dir, files[i].Name()))
	}
}
