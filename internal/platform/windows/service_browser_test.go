//go:build windows && e2e

package platform

import (
	"desktophub/internal/connection"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-ole/go-ole"
	"github.com/lxn/win"
)

func pumpService(t *testing.T, condition func() bool, timeout time.Duration) {
	t.Helper()
	var m win.MSG
	var pin runtime.Pinner
	pin.Pin(&m)
	defer pin.Unpin()
	deadline := time.Now().Add(timeout)
	for !condition() {
		for win.PeekMessage(&m, 0, 0, 0, win.PM_REMOVE) {
			win.TranslateMessage(&m)
			win.DispatchMessage(&m)
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for test WebView2")
		}
		time.Sleep(time.Millisecond * 5)
	}
}

// Exercise the *real* browser with a fresh profile and an HttpOnly test
// session on loopback. No live service or personal browser is accessed.
func TestServiceBrowser(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := initSTA(); err != nil {
		t.Fatal(err)
	}
	defer ole.CoUninitialize()
	var logged, posts, unexpected atomic.Int32
	var redirect atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.RequestURI() {
		case "/login/":
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "synthetic", HttpOnly: true, Path: "/"})
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, "<title>测试登录</title>仅限本机模拟登录测试")
			logged.Add(1)
		case "/api/list", "/api/save":
			if r.Method != "POST" || r.Header.Get("x-example-token") != "" || r.Header.Get("Content-Type") == "" {
				t.Error("wrong request headers")
			}
			w.Header().Set("Content-Type", "application/json")
			if redirect.Load() {
				http.Redirect(w, r, "/blocked", 307)
				return
			}
			if _, err := r.Cookie("session"); err != nil {
				w.WriteHeader(401)
				fmt.Fprint(w, `{"code":401}`)
				return
			}
			if r.URL.RequestURI() == "/api/save" {
				posts.Add(1)
				body, _ := io.ReadAll(r.Body)
				if string(body) != `{"description":"</script>正常显示"}` {
					t.Error("incorrect registration body")
				}
				fmt.Fprint(w, `{"code":200,"result":true}`)
			} else {
				fmt.Fprint(w, `{"code":200,"result":[]}`)
			}
		case "/favicon.ico":
			w.WriteHeader(204)
		default:
			unexpected.Add(1)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	b := &serviceBrowser{root: filepath.Join(t.TempDir(), "test-service")}
	defer b.destroy()
	run := func(action string) connection.WebResponse {
		t.Helper()
		j := serviceCall{req: connection.WebRequest{Profile: "ABCDEFGHIJKLMNOPQRSTUVWXYZ", Site: server.URL, Action: action, Body: json.RawMessage(`{"description":"</script>正常显示"}`)}, answer: make(chan connection.WebResponse, 1)}
		j.req.LoginPath = "/login/"
		if action == "list" || action == "record" {
			j.req.Action = "request"
			j.req.Path = "/api/list"
			if action == "record" {
				j.req.Path = "/api/save"
			}
		}
		b.start(j)
		if action == "login" && b.job != nil {
			pumpService(t, func() bool { return logged.Load() > 0 }, 6*time.Second)
			until := time.Now().Add(180 * time.Millisecond)
			pumpService(t, func() bool { return time.Now().After(until) }, time.Second)
			win.SendMessage(b.h, win.WM_COMMAND, loginButtonID, uintptr(b.button))
		}
		pumpService(t, func() bool { return len(j.answer) > 0 }, 25*time.Second)
		v := <-j.answer
		t.Logf("loopback %s -> %s HTTP %d", action, v.Kind, v.HTTP)
		return v
	}
	if v := run("list"); v.HTTP != 401 {
		t.Fatal("expected session to start empty")
	}
	if serviceMemoryTarget(b.web, true) {
		if !serviceMemoryTarget(b.web, false) {
			t.Fatal("could not restore active memory target")
		}
		t.Log("WebView2 inactive/normal target supported")
	}
	if v := run("login"); v.Kind != "closed" {
		t.Fatal("login not validated")
	}
	if v := run("list"); v.HTTP != 200 || !strings.Contains(string(v.Body), "result") {
		t.Fatal("session not reused")
	}
	if v := run("record"); v.HTTP != 200 || posts.Load() != 1 {
		t.Fatal("registration not delivered exactly once")
	}
	redirect.Store(true)
	if v := run("list"); v.Kind != "redirect" || unexpected.Load() != 0 {
		t.Fatal("followed redirect or loaded remote marker")
	}
	redirect.Store(false)
	if v := run("clear"); v.Kind != "cleared" {
		t.Fatal("could not clear test cookies")
	}
	if v := run("list"); v.HTTP != 401 {
		t.Fatal("cookie still present")
	}
	if posts.Load() != 1 || unexpected.Load() != 0 {
		t.Fatal("unexpected network calls")
	}
}
