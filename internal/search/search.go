package search

import (
	"context"
	"crypto/sha256"
	"desktophub/internal/config"
	"fmt"
	"github.com/mozillazg/go-pinyin"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

type Item struct {
	ID, Name, Target, Kind, Source   string
	Alias, Keywords, Icon, Args, Dir string
	Pinned                           bool
	Size, Modified                   int64
	Hits, Last                       int64
	score                            int
	keys                             []string
}

func New(name, target, kind, src string) Item {
	id := fmt.Sprintf("%x", sha256.Sum256([]byte(kind+"\x00"+strings.ToLower(target))))
	return Item{ID: id[:32], Name: name, Target: target, Kind: kind, Source: src}
}
func File(path string, folder bool, size, modified int64) Item {
	kind := "文件"
	if folder {
		kind = "文件夹"
	}
	v := New(filepath.Base(path), path, kind, "本机索引")
	v.Size = size
	v.Modified = modified
	return v
}
func (i Item) IsFile() bool { return i.Kind == "文件" || i.Kind == "文件夹" }

type SearchProvider interface {
	Search(context.Context, string, int) []Item
}
type Usage struct{ Hits, Last int64 }
type Catalog struct {
	mu    sync.RWMutex
	items []Item
	usage map[string]Usage
	files SearchProvider
}

func keys(name string) []string {
	s := strings.ToLower(name)
	if strings.IndexFunc(s, func(r rune) bool { return unicode.Is(unicode.Han, r) }) < 0 {
		return []string{s}
	}
	a := pinyin.NewArgs()
	a.Fallback = func(r rune, _ pinyin.Args) []string { return []string{string(r)} }
	words := pinyin.LazyPinyin(s, a)
	var abbr strings.Builder
	for _, w := range words {
		for _, r := range w {
			abbr.WriteRune(r)
			break
		}
	}
	return []string{s, strings.Join(words, ""), abbr.String()}
}
func (i *Item) Prepare() {
	i.keys = keys(i.Name)
	for _, s := range []string{i.Alias, i.Keywords} {
		for _, w := range strings.Fields(s) {
			i.keys = append(i.keys, keys(w)...)
		}
	}
}
func match(s, q string) int {
	if s == q {
		return 1000
	}
	if strings.HasPrefix(s, q) {
		return 800
	}
	if strings.Contains(s, q) {
		return 620
	}
	rest := s
	for _, r := range q {
		_, tail, ok := strings.Cut(rest, string(r))
		if !ok {
			return 0
		}
		rest = tail
	}
	return 300
}
func (i Item) rank(q string, now int64) int {
	points := 0
	if q != "" {
		if i.keys == nil {
			i.Prepare()
		}
		for _, s := range i.keys {
			points = max(points, match(s, q))
		}
		if points == 0 && strings.Contains(strings.ToLower(i.Target), q) {
			points = 200
		}
		if points == 0 {
			return 0
		}
	}
	if i.Pinned {
		points += 1200
	}
	if i.Kind == "应用" || i.Kind == "命令" {
		points += 30
	}
	if i.Last > 0 {
		points += max(0, 90-int((now-i.Last)/3600000))
	}
	return points + int(min(i.Hits, 40))*2 + 1
}
func (c *Catalog) SetFiles(files SearchProvider) {
	c.mu.Lock()
	c.files = files
	c.mu.Unlock()
}
func (c *Catalog) Replace(items []Item, u map[string]Usage) {
	for j := range items {
		items[j].Prepare()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.items = items
	c.usage = u
}
func (c *Catalog) Used(id string, u Usage) { c.mu.Lock(); defer c.mu.Unlock(); c.usage[id] = u }
func (c *Catalog) Lookup(id string) (Item, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, i := range c.items {
		if i.ID == id {
			return i, true
		}
	}
	return Item{}, false
}
func (c *Catalog) Search(ctx context.Context, raw string, limit int) []Item {
	q := strings.ToLower(strings.TrimSpace(raw))
	only := ""
	for _, prefix := range []string{"file ", "bookmark "} {
		if strings.HasPrefix(strings.ToLower(strings.TrimLeft(raw, " ")), prefix) {
			only = strings.TrimSpace(prefix)
			q = strings.TrimSpace(strings.TrimPrefix(strings.ToLower(strings.TrimLeft(raw, " ")), prefix))
		}
	}
	now := time.Now().UnixMilli()
	out := []Item{}
	c.mu.RLock()
	provider := c.files
	if only != "file" {
		for _, i := range c.items {
			if only == "bookmark" && i.Kind != "网址" {
				continue
			}
			if i.Kind == "仅登记" || i.Source == "最近文件" && q != "" {
				continue
			}
			u := c.usage[i.ID]
			i.Hits = u.Hits
			i.Last = u.Last
			if q == "" && only == "" && !i.Pinned && i.Last == 0 {
				continue
			}
			if i.score = i.rank(q, now); i.score > 0 {
				out = append(out, i)
			}
		}
	}
	if only == "" && q == "" && len(out) == 0 {
		for _, v := range c.items {
			if v.Kind == "命令" {
				out = append(out, v)
			}
		}
	}
	c.mu.RUnlock()
	if strings.HasPrefix(q, "shutdown ") && config.ValidTime(strings.TrimPrefix(q, "shutdown ")) && only == "" {
		v := New("设置今天 "+q[9:]+" 关机", q, "命令", "需确认")
		v.score = 4000
		out = append(out, v)
	}
	if provider != nil && (q != "" || only == "file") && only != "bookmark" {
		files := provider.Search(ctx, q, limit)
		c.mu.RLock()
		for _, v := range files {
			u := c.usage[v.ID]
			v.Hits = u.Hits
			v.Last = u.Last
			v.score = max(150, v.rank(q, now))
			out = append(out, v)
		}
		c.mu.RUnlock()
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if q == "" {
			if a.Pinned != b.Pinned {
				return a.Pinned
			}
			return a.Last > b.Last
		}
		return a.score > b.score
	})
	return out[:min(len(out), max(0, limit))]
}
func Commands() []Item {
	list := []Item{}
	for _, a := range [][4]string{
		{"框选截图", "snip", "截", "截图 截屏 截图标注 贴图 screenshot capture"},
		{"区域录屏", "record", "录", "录屏 屏幕录制 录像 video recorder"},
		{"插件市场", "plugins", "插", "插件 插件管理 桌面小工具 plugin widget marketplace"},
	} {
		v := New(a[0], a[1], "命令", "Desktop Hub")
		v.Alias, v.Icon, v.Keywords = a[1], a[2], a[3]
		list = append(list, v)
	}
	for _, a := range [][3]string{{"定时关机", "shutdown", "时"}, {"会话保活", "keepalive", "电"}, {"文件搜索", "file", "查"}, {"网址收藏", "bookmark", "链"}, {"快捷启动", "shortcuts", "快"}, {"通用设置", "settings", "设"}, {"日志诊断", "logs", "志"}, {"控制面板", "home", "主"}} {
		v := New(a[0], a[1], "命令", "Desktop Hub")
		v.Alias = a[1]
		v.Icon = a[2]
		list = append(list, v)
	}
	return list
}
