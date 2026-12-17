package connection

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

type memoryStore struct {
	value Data
	fail  bool
}

func (m *memoryStore) Load() (Data, error) { return m.value, nil }
func (m *memoryStore) Save(d Data) error {
	if m.fail {
		return errors.New("save failed")
	}
	m.value = d
	return nil
}

type testWeb struct {
	requests []WebRequest
}

func (w *testWeb) Do(_ context.Context, r WebRequest) WebResponse {
	w.requests = append(w.requests, r)
	if r.Action == "clear" {
		return WebResponse{Kind: "cleared"}
	}
	return WebResponse{HTTP: 200, Kind: "json", Body: json.RawMessage(`{"ok":true}`)}
}

func samplePolicy() Policy {
	return Policy{TokenHeader: "x-test-token", Routes: []Route{
		{Name: "detail", Channel: "api", Method: "GET", Path: "/items/{id}"},
		{Name: "edit", Channel: "api", Method: "PUT", Path: "/items/{id}"},
		{Name: "post", Channel: "web", Method: "POST", Path: "/service/record?encoding=utf-8"},
	}}
}
func setup() Request {
	return Request{Op: "configure", Approved: true, Token: "test-secret-value",
		Config: Settings{Site: "https://WEB.EXAMPLE:443/", LoginPath: "/app/", API: "https://api.example/v1/", Account: "org/user", Remember: true}}
}
func testService(t *testing.T, store Store, browser WebSession, client *http.Client, digest string) *Service {
	t.Helper()
	s, err := Open(samplePolicy(), digest, store, browser, client)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func TestApprovalAndSecretScope(t *testing.T) {
	ctx := context.Background()
	store, browser := &memoryStore{}, &testWeb{}
	s := testService(t, store, browser, nil, "original")
	var untrusted Request
	if err := json.Unmarshal([]byte(`{"op":"configure","config":{"site":"https://app.example","api":"https://api.example","account":"user"},"approved":true,"token":"untrusted"}`), &untrusted); err != nil {
		t.Fatal(err)
	}
	if untrusted.Approved || untrusted.Token != "" || s.Handle(ctx, untrusted).OK || s.Handle(ctx, Request{Op: "login"}).OK {
		t.Fatal("configured without approval")
	}
	cfg := setup()
	r := s.Handle(ctx, cfg)
	if !r.OK || !r.HasToken || store.value.Token != cfg.Token || r.Config.Site != "https://web.example" || r.Config.API != "https://api.example/v1" {
		t.Fatal("failed to normalize approved origins")
	}
	session := store.value.Session
	for _, reply := range []Reply{r, s.Handle(ctx, Request{Op: "open"})} {
		packet, _ := json.Marshal(reply)
		if strings.Contains(string(packet), cfg.Token) || session == "" || strings.Contains(string(packet), session) {
			t.Fatal("session or secret exposed to page")
		}
	}
	if testService(t, store, browser, nil, "original").token != cfg.Token {
		t.Fatal("saved token not restored")
	}
	replaced := testService(t, store, browser, nil, "other")
	if replaced.token != "" || replaced.data.Session != "" || replaced.Handle(ctx, Request{Op: "login"}).OK {
		t.Fatal("different package inherited approval")
	}
	cfg.Token = ""
	cfg.Config.Remember = false
	if r = s.Handle(ctx, cfg); !r.OK || !r.HasToken || store.value.Token != "" || store.value.Session != session {
		t.Fatal("in-memory token should be valid only in this process")
	}
	if testService(t, store, browser, nil, "original").token != "" {
		t.Fatal("memory-only token survived reopen")
	}
	store.fail = true
	cfg.Config.Account = "another-user"
	if s.Handle(ctx, cfg).OK || s.data.Session != session || s.token == "" || s.data.Config.Account != setup().Config.Account {
		t.Fatal("failed save changed active settings")
	}
	store.fail = false
	if r = s.Handle(ctx, cfg); !r.OK || r.HasToken || s.data.Session == session {
		t.Fatal("changed user inherited session")
	}
	if len(browser.requests) > 0 {
		t.Fatal("unexpected browser operation")
	}
}
func TestChangedOriginsAndSessionReset(t *testing.T) {
	ctx := context.Background()
	for _, change := range []func(*Settings){
		func(c *Settings) { c.Site = "https://other.example" },
		func(c *Settings) { c.API = "https://api.example/v2" },
		func(c *Settings) { c.LoginPath = "/new" },
	} {
		store, browser := &memoryStore{}, &testWeb{}
		s := testService(t, store, browser, nil, "one")
		cfg := setup()
		if !s.Handle(ctx, cfg).OK {
			t.Fatal("setup")
		}
		old := s.data.Session
		change(&cfg.Config)
		cfg.Token = ""
		if r := s.Handle(ctx, cfg); !r.OK || r.HasToken || store.value.Token != "" || s.data.Session == old {
			t.Fatal("new origin inherited authorization")
		}
		if s.Handle(ctx, Request{Op: "request", Route: "detail", Params: map[string]string{"id": "i1"}}).OK {
			t.Fatal("API without a token")
		}
		profile := s.data.Session
		body := json.RawMessage(`{"hours":1.25}`)
		if !s.Handle(ctx, Request{Op: "request", Route: "post", Body: body}).OK || len(browser.requests) != 1 {
			t.Fatal("web call was not dispatched")
		}
		w := browser.requests[0]
		if w.Site != s.data.Config.Site || w.Profile != profile || w.Path != "/service/record?encoding=utf-8" || string(w.Body) != string(body) {
			t.Fatal("invalid web route")
		}
		if !s.Handle(ctx, Request{Op: "clear"}).OK || store.value.Session == profile || browser.requests[1].Profile != profile {
			t.Fatal("session not rotated")
		}
	}
}
func TestDeclaredRouteOnly(t *testing.T) {
	for _, path := range []string{"https://example.test", "//example.test/path", "/a/../x", "/a/.", "/x#anchor", "/x/{a%}", "/x/%2f", "/x\\y", "/x?url=//example.test"} {
		p := samplePolicy()
		p.Routes[0].Path = path
		if p.Validate() == nil {
			t.Fatalf("accepted invalid route %q", path)
		}
	}
	for _, host := range []string{"http://example.test", "https://user@example.test", "https://example.test/a/../b", "https://example.test/#", "https://example.test?auth", "https://example.test/%2f", "https://example.test:0", "https://example.test:99999"} {
		c := setup().Config
		c.API = host
		if c.Normalize() == nil {
			t.Fatalf("accepted invalid origin %q", host)
		}
	}
	p := samplePolicy()
	for _, args := range []map[string]string{nil, {"id": ".."}, {"id": "../extra"}, {"id": "x?param=1"}, {"id": "x%2f"}, {"id": "x#url"}, {"id": "x", "extra": "data"}} {
		if _, err := p.resolve("detail", args); err == nil {
			t.Fatal("accepted invalid route parameter")
		}
	}
	ctx := context.Background()
	browser := &testWeb{}
	s := testService(t, &memoryStore{}, browser, nil, "one")
	if !s.Handle(ctx, setup()).OK {
		t.Fatal("setup")
	}
	for _, req := range []Request{
		{Op: "request", Route: "undeclared"},
		{Op: "request", Route: "detail", Params: map[string]string{"id": "i1"}, Body: json.RawMessage(`{}`)},
		{Op: "request", Route: "post", Body: json.RawMessage(`["wrong"]`)},
		{Op: "request", Route: "post", Body: json.RawMessage(`{`)},
		{Op: "request", Route: "post", Body: json.RawMessage(`{"long":"` + strings.Repeat("z", 32<<10) + `"}`)},
	} {
		if s.Handle(ctx, req).OK {
			t.Fatal("accepted invalid request")
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if s.Handle(cancelled, Request{Op: "login"}).OK || len(browser.requests) != 0 {
		t.Fatal("cancelled or invalid calls hit browser")
	}
}
func TestAPITransport(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("x-test-token") != setup().Token || r.Header.Get("Cookie") != "" {
			t.Error("credential isolation")
		}
		switch r.URL.Path {
		case "/v1/items/first":
			if r.Method != "GET" {
				t.Error("expected GET")
			}
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "no"})
			fmt.Fprint(w, `{"id":"first"}`)
		case "/v1/items/redirect":
			http.Redirect(w, r, "/target", http.StatusTemporaryRedirect)
		case "/v1/items/empty":
			if r.Method != "PUT" || r.Header.Get("Content-Type") != "application/json" {
				t.Error("expected PUT JSON")
			}
			w.WriteHeader(http.StatusNoContent)
		case "/v1/items/html":
			fmt.Fprint(w, "<html>login</html>")
		case "/v1/items/overflow":
			fmt.Fprint(w, strings.Repeat("x", maxResponse+1))
		default:
			t.Error("request escaped its declared path")
		}
	}))
	defer server.Close()
	client := server.Client()
	client.Jar, _ = cookiejar.New(nil)
	origin, _ := url.Parse(server.URL)
	client.Jar.SetCookies(origin, []*http.Cookie{{Name: "existing", Value: "no"}})
	store := &memoryStore{}
	s := testService(t, store, &testWeb{}, client, "current")
	cfg := setup()
	cfg.Config.API = server.URL + "/v1"
	ctx := context.Background()
	if !s.Handle(ctx, cfg).OK {
		t.Fatal("setup")
	}
	for _, test := range [][2]string{{"first", "json"}, {"redirect", "redirect"}, {"empty", "empty"}, {"html", "html"}, {"overflow", "overflow"}} {
		req := Request{Op: "request", Route: "detail", Params: map[string]string{"id": test[0]}}
		if test[0] == "empty" {
			req.Route = "edit"
			req.Body = json.RawMessage(`{"value":1}`)
		}
		r := s.Handle(ctx, req)
		if !r.OK || r.Result.Kind != test[1] {
			t.Fatalf("unexpected %s result", test[0])
		}
		if test[0] != "first" && len(r.Result.Body) != 0 {
			t.Fatal("non-JSON body returned to page")
		}
	}
	if calls.Load() != 5 || client.Jar == nil || client.CheckRedirect != nil || store.value.Token != cfg.Token {
		t.Fatal("request replay or modified injected client")
	}
	data, _ := json.Marshal(store.value)
	if strings.Contains(string(data), "first") || strings.Contains(string(data), "value\":1") {
		t.Fatal("payload persisted")
	}
}

func TestResumeAfterPackageUpdate(t *testing.T) {
	ctx := context.Background()
	store, web := &memoryStore{}, &testWeb{}
	cfg := setup()
	cfg.Config.Options = map[string]string{"kind": "develop", "project": "sample", "user": "me"}
	if !testService(t, store, web, nil, "old").Handle(ctx, cfg).OK {
		t.Fatal("setup")
	}
	saved := store.value
	upgraded := testService(t, store, web, nil, "new")
	offer := upgraded.Handle(ctx, Request{Op: "open"})
	if offer.Offer == nil || !offer.Offer.Remembered || offer.Config != nil || offer.HasToken {
		t.Fatal("unexpected offer")
	}
	b, _ := json.Marshal(offer)
	for _, secret := range []string{saved.Session, saved.Token, saved.Config.Account, "develop"} {
		if strings.Contains(string(b), secret) {
			t.Fatal("configuration disclosed before approval")
		}
	}
	req := Request{Op: "resume", Config: Settings{Site: "https://wrong.example", API: "https://wrong.example", Account: "different", Remember: true}}
	if upgraded.Handle(ctx, req).OK || upgraded.Handle(ctx, Request{Op: "login"}).OK || len(web.requests) > 0 {
		t.Fatal("unapproved migration")
	}
	req.Approved = true
	store.fail = true
	if upgraded.Handle(ctx, req).OK || store.value.Digest != "old" || upgraded.token != "" {
		t.Fatal("failure should leave old settings intact")
	}
	store.fail = false
	got := upgraded.Handle(ctx, req)
	if !got.OK || !got.HasToken || got.Config.Account != saved.Config.Account || got.Config.Site != saved.Config.Site || got.Config.API != saved.Config.API || got.Config.Options["kind"] != "develop" || store.value.Token != saved.Token || store.value.Session != saved.Session || store.value.Digest != "new" {
		t.Fatal("approval did not preserve the original connection")
	}
	if upgraded.Handle(ctx, req).OK {
		t.Fatal("migration reused")
	}
	restarted := testService(t, store, web, nil, "new")
	open := restarted.Handle(ctx, Request{Op: "open"})
	if !open.OK || open.Offer != nil || !open.HasToken || open.Config.Options["project"] != "sample" {
		t.Fatal("repeated prompt")
	}
	if !restarted.Handle(ctx, Request{Op: "login"}).OK || web.requests[0].Profile != saved.Session {
		t.Fatal("lost profile")
	}
}
func TestResumeWithoutStoredTokenOrStartFresh(t *testing.T) {
	ctx := context.Background()
	store, web := &memoryStore{}, &testWeb{}
	cfg := setup()
	cfg.Config.Remember = false
	if !testService(t, store, web, nil, "v1").Handle(ctx, cfg).OK {
		t.Fatal("setup")
	}
	saved := store.value.Session
	next := testService(t, store, web, nil, "v2")
	r := next.Handle(ctx, Request{Op: "resume", Approved: true})
	if !r.OK || r.HasToken || store.value.Session != saved || r.Config.Account != cfg.Config.Account {
		t.Fatal("memory-only token must not persist")
	}
	cfg.Config.Remember = true
	if !next.Handle(ctx, cfg).OK {
		t.Fatal("token")
	}
	fresh := testService(t, store, web, nil, "v3")
	cfg.Token = ""
	r = fresh.Handle(ctx, cfg)
	if !r.OK || r.HasToken || store.value.Session == saved || fresh.previous != nil {
		t.Fatal("reconfiguring must not reuse the old grant")
	}
}
