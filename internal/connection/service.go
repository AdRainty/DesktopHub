package connection

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

const maxResponse = 6 << 20

// Only connection preferences and optional credentials may be serialized.
// Requests and results are transient. Never pass this type to the page.
type Data struct {
	Digest  string   `json:"digest"`
	Config  Settings `json:"config"`
	Token   string   `json:"token,omitempty"`
	Session string   `json:"session"`
}

type Store interface {
	Load() (Data, error)
	Save(Data) error
}

type WebSession interface {
	Do(context.Context, WebRequest) WebResponse
}
type WebRequest struct {
	Action, Site, LoginPath, Profile, Path string
	Body                                   json.RawMessage
}
type WebResponse struct {
	HTTP int             `json:"http"`
	Kind string          `json:"kind"`
	Body json.RawMessage `json:"body,omitempty"`
}

type Request struct {
	Op     string            `json:"op"`
	Config Settings          `json:"config"`
	Route  string            `json:"route"`
	Params map[string]string `json:"params"`
	Body   json.RawMessage   `json:"body"`
	// Populated only by the host-owned approval dialog.
	Approved bool   `json:"-"`
	Token    string `json:"-"`
}

// ResumeOffer is consumed by the host's approval dialog. Account settings,
// tokens and profile identifiers stay out of the new package until approval.
type ResumeOffer struct {
	Site       string `json:"site"`
	API        string `json:"api"`
	Remembered bool   `json:"remembered"`
}

type Reply struct {
	Offer    *ResumeOffer `json:"offer,omitempty"`
	OK       bool         `json:"ok"`
	Message  string       `json:"message,omitempty"`
	Config   *Settings    `json:"config,omitempty"`
	HasToken bool         `json:"hasToken"`
	Result   *WebResponse `json:"result,omitempty"`
}

type Service struct {
	policy   Policy
	digest   string
	store    Store
	browser  WebSession
	client   *http.Client
	data     Data
	previous *Data
	token    string
}

func Open(policy Policy, digest string, store Store, browser WebSession, client *http.Client) (*Service, error) {
	if err := policy.Validate(); err != nil {
		return nil, err
	}
	if digest == "" {
		return nil, errors.New("插件校验信息缺失")
	}
	d, err := store.Load()
	if err != nil {
		return nil, errors.New("插件连接无法解密，请检查用户账户及数据目录")
	}
	if d.Digest != "" && (d.Config.Normalize() != nil || !safeID.MatchString(d.Session)) {
		return nil, errors.New("连接设置损坏，请检查插件数据目录")
	}
	if d.Digest == "" {
		d = Data{}
	}
	if !d.Config.Remember {
		d.Token = ""
	}
	// Same ID means we can offer a migration, not that new code is trusted.
	// Leave the encrypted snapshot intact until a trusted click commits it.
	var previous *Data
	if d.Digest != "" && d.Digest != digest {
		old := d
		previous = &old
		d = Data{}
	}
	if client == nil {
		client = &http.Client{}
	}
	safe := *client
	safe.Timeout = 18 * time.Second
	safe.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	safe.Jar = nil
	return &Service{policy: policy, digest: digest, store: store, browser: browser, client: &safe, data: d, previous: previous, token: d.Token}, nil
}

func (s *Service) configure(r Request) error {
	if !r.Approved {
		return errors.New("请在桌面插件窗口确认站点连接")
	}
	current, existingToken := s.data, s.token
	c := r.Config
	if r.Op == "resume" {
		if s.previous == nil {
			return errors.New("没有可沿用的旧配置")
		}
		current = *s.previous
		existingToken = current.Token
		// The request may not change who receives the stored credentials.
		c = current.Config
		c.Remember = r.Config.Remember
	}
	if err := c.Normalize(); err != nil {
		return err
	}
	before := current.Config
	same := before.Site == c.Site && before.API == c.API && before.LoginPath == c.LoginPath && before.Account == c.Account
	d := Data{Digest: s.digest, Config: c, Session: current.Session}
	if !same || d.Session == "" {
		d.Session = rand.Text()
	}
	token := strings.TrimSpace(r.Token)
	if token == "" && same {
		token = existingToken
	}
	if len(token) > 8192 || strings.IndexFunc(token, func(v rune) bool { return v < '!' || v > '~' }) >= 0 {
		return errors.New("令牌格式无效")
	}
	if token == "" {
		d.Config.Remember = false
	}
	if d.Config.Remember {
		d.Token = token
	}
	if err := s.store.Save(d); err != nil {
		return errors.New("连接设置保存失败，请检查数据目录")
	}
	s.data, s.token, s.previous = d, token, nil
	return nil
}

// The bridge serializes operations. Never repeat a network call on a lost
// connection, login, unknown HTTP outcome, or a malformed JSON response.
func (s *Service) Handle(ctx context.Context, r Request) Reply {
	bad := func(text string) Reply { return Reply{Message: text} }
	if ctx.Err() != nil {
		return bad("插件已停止")
	}
	if r.Op == "open" && s.previous != nil {
		d := s.previous
		return Reply{Offer: &ResumeOffer{Site: d.Config.Site, API: d.Config.API, Remembered: d.Token != ""}}
	}
	if r.Op == "configure" || r.Op == "resume" {
		if err := s.configure(r); err != nil {
			return bad(err.Error())
		}
	}
	if r.Op == "open" || r.Op == "configure" || r.Op == "resume" {
		c := s.data.Config
		return Reply{OK: true, Config: &c, HasToken: s.token != ""}
	}
	c := s.data.Config
	if c.Site == "" {
		return bad("请先授权插件连接")
	}
	web := WebRequest{Site: c.Site, Profile: s.data.Session, LoginPath: c.LoginPath}
	var result WebResponse
	switch r.Op {
	case "login", "clear":
		web.Action = r.Op
		result = s.browser.Do(ctx, web)
		if r.Op == "clear" && result.Kind == "cleared" {
			d := s.data
			d.Session = rand.Text()
			if s.store.Save(d) != nil {
				return bad("会话已清除，无法保存新会话设置")
			}
			s.data = d
		}
	case "request":
		route, err := s.policy.resolve(r.Route, r.Params)
		if err != nil {
			return bad(err.Error())
		}
		body := bytes.TrimSpace(r.Body)
		if (route.Method == "GET" && len(body) != 0) || (route.Method != "GET" && (len(body) == 0 || len(body) > 32<<10 || body[0] != '{' || !json.Valid(body))) {
			return bad("接口请求正文无效")
		}
		if route.Channel == "web" {
			web.Action, web.Path, web.Body = "request", route.Path, body
			result = s.browser.Do(ctx, web)
		} else {
			if s.token == "" {
				return bad("请先在连接设置中提供 API 令牌")
			}
			result = s.api(ctx, route, body)
		}
	default:
		return bad("不支持的连接操作")
	}
	return Reply{OK: true, Result: &result, HasToken: s.token != ""}
}

func (s *Service) api(ctx context.Context, route Route, body []byte) WebResponse {
	failed := WebResponse{Kind: "network"}
	req, err := http.NewRequestWithContext(ctx, route.Method, s.data.Config.API+route.Path, bytes.NewReader(body))
	if err != nil {
		return failed
	}
	req.Header.Set(s.policy.TokenHeader, s.token)
	req.Header.Set("Accept", "application/json")
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := s.client.Do(req)
	if err != nil {
		return failed
	}
	defer res.Body.Close()
	response := WebResponse{HTTP: res.StatusCode}
	if res.StatusCode >= 300 && res.StatusCode < 400 {
		response.Kind = "redirect"
		return response
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
	if err != nil {
		return failed
	}
	trimmed := bytes.TrimSpace(raw)
	switch {
	case len(raw) > maxResponse:
		response.Kind = "overflow"
	case len(trimmed) == 0:
		response.Kind = "empty"
	case json.Valid(trimmed):
		response.Kind = "json"
		response.Body = trimmed
	case trimmed[0] == '<':
		response.Kind = "html"
	default:
		response.Kind = "invalid"
	}
	return response
}
