// Package connection provides user-approved HTTPS routes to individually
// installed widgets. It has no business-specific routes or data model.
package connection

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

const SnapshotFile = "connection.dpapi"

type Policy struct {
	TokenHeader string  `json:"tokenHeader"`
	Routes      []Route `json:"routes"`
}
type Route struct {
	Name    string `json:"name"`
	Channel string `json:"channel"`
	Method  string `json:"method"`
	Path    string `json:"path"`
}

type Settings struct {
	Site      string            `json:"site"`
	LoginPath string            `json:"loginPath"`
	API       string            `json:"api"`
	Account   string            `json:"account"`
	Options   map[string]string `json:"options"`
	Remember  bool              `json:"remember"`
}

func Directory(id string) string {
	return fmt.Sprintf("Plugin-%x", sha256.Sum256([]byte(id)))[:39]
}

var (
	safeID   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
	safePath = regexp.MustCompile(`^(/[A-Za-z0-9._~-]+)*$`)
	safeHost = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]*$`)
)

// Use HTTPS only. A changed service must never inherit another service's
// access token. Browser operations always use the web origin, not the API URL.
func endpoint(raw string, root bool) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	bad := errors.New("请填写 HTTPS 站点地址，不支持账号、查询参数或片段")
	if err != nil || u.Scheme != "https" || !safeHost.MatchString(u.Hostname()) || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" || strings.Contains(raw, "#") || len(raw) > 512 {
		return "", bad
	}
	if strings.HasSuffix(u.Host, ":") || strings.Contains(u.Hostname(), "..") || strings.HasSuffix(u.Hostname(), ".") {
		return "", bad
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return "", bad
		}
		u.Host = u.Hostname()
		if n != 443 {
			u.Host += ":" + strconv.FormatUint(n, 10)
		}
	}
	path := strings.TrimSuffix(u.Path, "/")
	if (root && path != "") || !safePath.MatchString(path) {
		return "", bad
	}
	for _, s := range strings.Split(path, "/") {
		if s == "." || s == ".." {
			return "", bad
		}
	}
	return "https://" + strings.ToLower(u.Host) + path, nil
}

func (c *Settings) Normalize() error {
	site, err := endpoint(c.Site, true)
	if err != nil {
		return errors.New("网页站点只填 HTTPS 域名和可选端口")
	}
	c.Site = site
	c.LoginPath = strings.TrimSpace(c.LoginPath)
	if c.LoginPath != "" {
		if !strings.HasPrefix(c.LoginPath, "/") || strings.HasPrefix(c.LoginPath, "//") || !safePath.MatchString(strings.TrimSuffix(c.LoginPath, "/")) {
			return errors.New("登录入口请填本站路径，例如 /portal/，也可留空")
		}
		if _, err := endpoint(site+c.LoginPath, false); err != nil {
			return errors.New("登录入口路径无效")
		}
	}
	if c.API, err = endpoint(c.API, false); err != nil {
		return err
	}
	if len(c.Account) > 512 || c.Account == "" || !accountID.MatchString(c.Account) || len(c.Options) > 32 {
		return errors.New("插件连接身份或设置无效")
	}
	for k, v := range c.Options {
		if !safeID.MatchString(k) || len(v) > 512 {
			return errors.New("插件设置字段无效")
		}
	}
	return nil
}

var (
	accountID   = regexp.MustCompile(`^[A-Za-z0-9._:/-]+$`)
	headerName  = regexp.MustCompile(`^x-([a-z0-9]+-){1,5}(token|key)$`)
	placeholder = regexp.MustCompile(`\{([a-zA-Z][a-zA-Z0-9_]{0,31})\}`)
	// No scheme, authority, encoding, backslash, fragment, or dot segments.
	routePath = regexp.MustCompile(`^(/[A-Za-z0-9_.~:-]+)+(\?[A-Za-z0-9_-]+=[A-Za-z0-9_.~-]+(&[A-Za-z0-9_-]+=[A-Za-z0-9_.~-]+)*)?$`)
)

func (p Policy) Validate() error {
	if len(p.Routes) < 1 || len(p.Routes) > 16 || !headerName.MatchString(p.TokenHeader) {
		return errors.New("插件连接的路由数量或令牌标头无效")
	}
	seen := make(map[string]bool)
	for _, r := range p.Routes {
		if !safeID.MatchString(r.Name) || seen[r.Name] || len(r.Path) > 512 ||
			(r.Channel != "api" && r.Channel != "web") ||
			(r.Method != "POST" && r.Method != "PUT" && r.Method != "GET") ||
			(r.Channel == "web" && r.Method != "POST") ||
			!validPath(placeholder.ReplaceAllString(r.Path, "id")) {
			return errors.New("插件连接路由无效或重复")
		}
		seen[r.Name] = true
	}
	return nil
}

func validPath(path string) bool {
	if !routePath.MatchString(path) {
		return false
	}
	base, _, _ := strings.Cut(path, "?")
	for _, part := range strings.Split(base, "/") {
		if part == "." || part == ".." {
			return false
		}
	}
	return true
}

// The caller chooses a named operation and simple ID values. Only the sealed
// manifest supplies a method and path. Never accept a URL or arbitrary header.
func (p Policy) resolve(name string, params map[string]string) (Route, error) {
	for _, r := range p.Routes {
		if r.Name != name {
			continue
		}
		used := make(map[string]bool)
		valid := true
		r.Path = placeholder.ReplaceAllStringFunc(r.Path, func(token string) string {
			key := token[1 : len(token)-1]
			value := params[key]
			if !safeID.MatchString(value) {
				valid = false
			}
			used[key] = true
			return value
		})
		if valid && len(used) == len(params) && len(r.Path) <= 2048 && validPath(r.Path) {
			return r, nil
		}
		break
	}
	return Route{}, errors.New("请求未在插件清单中声明或参数无效")
}
