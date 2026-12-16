package favicon

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestBookmarkAddress(t *testing.T) {
	if got := Address("https://Example.ORG:443/private/abc?secret=private#fragment", ""); got != "https://example.org/favicon.ico" {
		t.Fatal(got)
	}
	if got := Address("https://example.org/", "https://static.example.org/img/icon.png?v=2#x"); got != "https://static.example.org/img/icon.png?v=2" {
		t.Fatal(got)
	}
	for _, bad := range []string{"https://user:pass@example.org", "file:///C:/config", "http://localhost/", "http://intranet/", "http://169.254.169.254/", "http://[::1]/", "http://192.168.0.1/", "https://example.org:8080/", "http://127.0.0.1/", "http://[::ffff:10.0.0.1]/"} {
		if Address(bad, "") != "" || Address("https://example.org", bad) != "" {
			t.Errorf("accepted %q", bad)
		}
	}
	for _, peer := range []string{"[::1]:80", "127.0.0.1:443", "192.168.0.1:80", "[::ffff:10.1.2.3]:80", "host:80", "100.72.1.1:443", "169.254.169.254:80"} {
		if checkPeer(t.Context(), "tcp", peer, nil) == nil {
			t.Errorf("accepted %q", peer)
		}
	}
	if err := checkPeer(t.Context(), "tcp", "1.1.1.1:443", nil); err != nil {
		t.Fatal(err)
	}
	first, _ := http.NewRequest("GET", "https://example.org/favicon.ico", nil)
	for _, addr := range []string{"https://other.org/favicon.ico", "http://example.org/favicon.ico", "https://example.org:4433/icon", "https://example.org/", "https://example.org/favicon.ico?visit=123"} {
		req, _ := http.NewRequest("GET", addr, nil)
		if client.CheckRedirect(req, []*http.Request{first}) == nil {
			t.Error(addr)
		}
	}
}

func TestPruneOnlyGeneratedIcons(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	for i := 0; i < 129; i++ {
		name := fmt.Sprintf("%064x.png", i)
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("test"), 0600); err != nil {
			t.Fatal(err)
		}
		at := now.Add(time.Duration(i) * time.Minute)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	other := filepath.Join(dir, "user.png")
	if err := os.WriteFile(other, []byte("retained"), 0600); err != nil {
		t.Fatal(err)
	}
	prune(dir)
	if _, err := os.Stat(other); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, strings.Repeat("0", 64)+".png")); !os.IsNotExist(err) {
		t.Fatal("oldest file not evicted")
	}
	if f, err := os.ReadDir(dir); err != nil || len(f) != 129 {
		t.Fatal("unexpected cache size")
	}
}

func fixturePNG(t *testing.T) []byte {
	t.Helper()
	im := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	im.SetNRGBA(2, 1, color.NRGBA{R: 229, G: 135, B: 52, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, im); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestWebsiteCache(t *testing.T) {
	dir := t.TempDir()
	data := fixturePNG(t)
	addr := Address("https://example.org/secret?key=value", "")
	calls := 0
	c := &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.String() != addr || req.Method != "GET" || req.Header.Get("Cookie") != "" || req.Header.Get("Referer") != "" {
			t.Fatal(req)
		}
		if calls > 1 {
			return nil, errors.New("offline")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data))}, nil
	})}
	if load(t.Context(), c, dir, addr, false) != nil || calls != 0 {
		t.Fatal("offline miss made a request")
	}
	for _, online := range []bool{true, true, false} {
		if img := load(t.Context(), c, dir, addr, online); img == nil || img.Bounds().Dx() != 32 {
			t.Fatal("missing icon")
		}
	}
	if calls != 1 {
		t.Fatal("cache missed", calls)
	}
	all, _ := os.ReadDir(dir)
	if len(all) != 1 || strings.Contains(all[0].Name(), "example") {
		t.Fatal("bad disk cache")
	}
	last := time.Now().Add(-2 * lifetime)
	if err := os.Chtimes(filepath.Join(dir, all[0].Name()), last, last); err != nil {
		t.Fatal(err)
	}
	if load(t.Context(), c, dir, addr, true) == nil || calls != 2 {
		t.Fatal("offline refresh lost old image")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if load(ctx, c, dir, addr, true) != nil || calls != 2 {
		t.Fatal("canceled request")
	}
}

func TestNotFoundNeverRequestsHome(t *testing.T) {
	addr := Address("https://chatgpt.com/", "")
	for _, status := range []int{404, 200} {
		calls := 0
		c := &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
			calls++
			if req.URL.Path != "/favicon.ico" {
				t.Fatal("unexpected site discovery")
			}
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("<html><link rel='icon' href='/another.png'></html>"))}, nil
		})}
		if load(t.Context(), c, t.TempDir(), addr, true) != nil || calls != 1 {
			t.Fatal("expected a single fallback")
		}
	}
}

func TestIconFormats(t *testing.T) {
	le := binary.LittleEndian
	icon := func(b []byte, size byte) []byte {
		base := make([]byte, 22)
		base[2], base[4], base[6], base[7] = 1, 1, size, size
		le.PutUint32(base[14:], uint32(len(b)))
		le.PutUint32(base[18:], 22)
		return append(base, b...)
	}
	if i := decode(icon(fixturePNG(t), 32)); i == nil || i.Bounds().Dx() != 32 {
		t.Fatal("PNG in ICO")
	}
	for _, depth := range []byte{1, 4, 8, 24, 32} {
		n := 0
		if depth <= 8 {
			n = 1 << depth
		}
		b := make([]byte, 40+n*4+8)
		b[0], b[4], b[8], b[12], b[14] = 40, 1, 2, 1, depth
		b[40], b[41], b[42] = 1, 2, 255
		im := decode(icon(b, 1))
		if im == nil {
			t.Fatalf("DIB %d", depth)
		}
		r, _, _, a := im.At(0, 0).RGBA()
		if r != 65535 || a != 65535 {
			t.Errorf("DIB %d color incorrect", depth)
		}
		b[len(b)-4] = 0x80
		_, _, _, a = decode(icon(b, 1)).At(0, 0).RGBA()
		if a != 0 {
			t.Fatal("mask ignored")
		}
		for i := 0; i < len(b); i++ {
			decode(icon(b[:i], 1))
		}
	}
	var out bytes.Buffer
	png.Encode(&out, image.NewRGBA(image.Rect(0, 0, maxEdge+1, 1)))
	if decode(out.Bytes()) != nil || decodeReader(bytes.NewReader(append(fixturePNG(t), make([]byte, maxBytes)...))) != nil {
		t.Fatal("oversize image accepted")
	}
	if got := ReadFile(filepath.Join("..", "..", "build", "windows", "hub.ico")); got == nil {
		t.Fatal("project ICO failed")
	}
}

func TestPublicIcon(t *testing.T) {
	addr := os.Getenv("HUB_PUBLIC_ICON")
	if addr == "" {
		t.Skip("explicit public image test")
	}
	u, err := url.Parse(addr)
	if err != nil || u.Hostname() != "chatgpt.com" || u.Scheme != "https" {
		t.Fatal("unexpected fixture origin")
	}
	dir := t.TempDir()
	if Load(t.Context(), dir, Address("", addr), true) == nil || Load(t.Context(), dir, Address("", addr), false) == nil {
		t.Fatal("public image fetch or offline read failed")
	}
}
