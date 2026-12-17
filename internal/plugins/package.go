// Package plugins manages the offline desktop plugin catalogue. Import and
// installation never execute a plugin, nor extract archive entries to disk.
package plugins

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"desktophub/internal/connection"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxPackage  = 1 << 20
	maxManifest = 8 << 10
	maxPage     = 192 << 10
	MaxState    = 32 << 10
)

type Manifest struct {
	API         int                `json:"apiVersion"`
	ID          string             `json:"id"`
	Name        string             `json:"name"`
	Version     string             `json:"version"`
	Author      string             `json:"author"`
	Description string             `json:"description"`
	Category    string             `json:"category"`
	Width       int                `json:"width"`
	Height      int                `json:"height"`
	Connection  *connection.Policy `json:"connection,omitempty"`
}

type Package struct {
	Manifest
	Page   string `json:"-"`
	Digest string `json:"sha256"`
}

var (
	identifier = regexp.MustCompile(`^[a-z][a-z0-9]*(?:[.-][a-z0-9]+)*$`)
	version    = regexp.MustCompile(`^(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})$`)
)

func compareVersion(a, b string) int {
	aa, bb := strings.Split(a, "."), strings.Split(b, ".")
	for i := range aa {
		x, _ := strconv.Atoi(aa[i])
		y, _ := strconv.Atoi(bb[i])
		if x != y {
			return x - y
		}
	}
	return 0
}

func label(s string, limit int) bool {
	return s != "" && s == strings.TrimSpace(s) && utf8.RuneCountInString(s) <= limit &&
		strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) }) < 0
}

func parse(meta, page []byte) (Package, error) {
	var p Package
	meta = bytes.TrimPrefix(meta, []byte{0xef, 0xbb, 0xbf})
	page = bytes.TrimPrefix(page, []byte{0xef, 0xbb, 0xbf})
	if len(meta) > maxManifest || !utf8.Valid(meta) || !json.Valid(meta) {
		return p, errors.New("manifest.json 必须是 8 KiB 以内的 UTF-8 JSON")
	}
	// A field may occur exactly once and only with its specified spelling.
	// Struct decoding alone accepts both duplicate and case-folded keys.
	fields := map[string]any{
		"apiVersion": &p.API, "id": &p.ID, "name": &p.Name, "version": &p.Version,
		"author": &p.Author, "description": &p.Description, "category": &p.Category,
		"width": &p.Width, "height": &p.Height, "connection": &p.Connection,
	}
	dec := json.NewDecoder(bytes.NewReader(meta))
	dec.DisallowUnknownFields()
	if token, err := dec.Token(); err != nil || token != json.Delim('{') {
		return p, errors.New("manifest.json 必须是对象")
	}
	for dec.More() {
		key, err := dec.Token()
		name, ok := key.(string)
		if err != nil || !ok || fields[name] == nil || dec.Decode(fields[name]) != nil {
			return p, errors.New("清单字段重复或无效，请检查 manifest.json")
		}
		delete(fields, name)
	}
	_, noConnection := fields["connection"]
	delete(fields, "connection")
	if len(fields) > 0 {
		return p, errors.New("manifest.json 缺少必填字段")
	}
	switch {
	case p.API != 1 && p.API != 2:
		return p, errors.New("插件 API 版本不兼容，当前支持 apiVersion 1 和 2")
	case p.API == 1 && !noConnection || p.API == 2 && (p.Connection == nil || strings.HasPrefix(p.ID, "hub.")):
		return p, errors.New("只有 API 2 的独立插件可声明站点连接")
	case !identifier.MatchString(p.ID) || len(p.ID) > 64:
		return p, errors.New("插件 ID 必须以小写字母开头，可含数字、点和短横线，最长 64 位")
	case !version.MatchString(p.Version):
		return p, errors.New("请使用三段数字版本号，例如 1.2.0")
	case !label(p.Name, 36) || !label(p.Author, 48) || !label(p.Description, 180) || !label(p.Category, 12):
		return p, errors.New("插件名称、作者、描述或分类缺失、过长或含有控制字符")
	case p.Width < MinWidgetWidth || p.Width > 1000 || p.Height < MinWidgetHeight || p.Height > 820:
		return p, errors.New("窗口宽度须在 240–1000 之间，高度须在 140–820 之间")
	case len(page) > maxPage || len(bytes.TrimSpace(page)) == 0 || !utf8.Valid(page) || bytes.IndexByte(page, 0) >= 0:
		return p, errors.New("index.html 必须是非空的 UTF-8 文本，最大 192 KiB")
	}
	if p.Connection != nil {
		if err := p.Connection.Validate(); err != nil {
			return p, err
		}
	}
	p.Page = string(page)
	canonical, _ := json.Marshal(p.Manifest)
	p.Digest = fmt.Sprintf("%x", sha256.Sum256(append(append(canonical, 0), page...)))
	return p, nil
}

func readEntry(f fs.File, limit int) ([]byte, error) {
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > int64(limit) {
		return nil, errors.New("插件文件无效或超出大小限制")
	}
	return io.ReadAll(io.LimitReader(f, int64(limit)+1))
}

func readDir(dir fs.FS) (Package, error) {
	read := func(name string, n int) ([]byte, error) {
		f, err := dir.Open(name)
		if err != nil {
			return nil, fmt.Errorf("插件缺少 %s", name)
		}
		return readEntry(f, n)
	}
	m, err := read("manifest.json", maxManifest)
	if err != nil {
		return Package{}, err
	}
	html, err := read("index.html", maxPage)
	if err != nil {
		return Package{}, err
	}
	return parse(m, html)
}

// ReadLocal takes an already checked, local, non-reparse path. The package
// identity is a digest of the two validated entries, independent of ZIP dates.
func ReadLocal(path string) (Package, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return Package{}, errors.New("找不到本地插件包")
	}
	if info.IsDir() {
		dir, err := os.OpenRoot(path)
		if err != nil {
			return Package{}, err
		}
		defer dir.Close()
		for _, name := range []string{"manifest.json", "index.html"} {
			f, err := dir.Lstat(name)
			if err != nil || !f.Mode().IsRegular() {
				return Package{}, fmt.Errorf("请提供普通文件 %s", name)
			}
		}
		return readDir(dir.FS())
	}
	ext := strings.ToLower(filepath.Ext(path))
	if !info.Mode().IsRegular() || (ext != ".dhplugin" && ext != ".zip") {
		return Package{}, errors.New("请选择 .dhplugin、.zip 或插件文件夹")
	}
	f, err := os.Open(path)
	if err != nil {
		return Package{}, err
	}
	b, err := readEntry(f, maxPackage)
	if err != nil || len(b) > maxPackage {
		return Package{}, errors.New("插件压缩包不可读或超过 1 MiB")
	}
	return readArchive(b)
}

func readArchive(data []byte) (Package, error) {
	bad := errors.New("压缩包必须是同一目录内的 manifest.json 和 index.html，不能含其他文件或链接")
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(z.File) < 2 || len(z.File) > 3 {
		return Package{}, bad
	}
	prefix := ""
	seen := map[string]bool{}
	entries := map[string][]byte{}
	for _, f := range z.File {
		name := f.Name
		if f.FileInfo().IsDir() {
			if !strings.HasSuffix(name, "/") || strings.Count(name, "/") != 1 || f.UncompressedSize64 != 0 {
				return Package{}, bad
			}
			name = strings.TrimSuffix(name, "/")
		}
		if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\\:\x00") || seen[name] || f.Flags&1 != 0 || f.Mode()&fs.ModeSymlink != 0 {
			return Package{}, bad
		}
		seen[name] = true
		if f.FileInfo().IsDir() {
			continue
		}
		if !f.Mode().IsRegular() {
			return Package{}, bad
		}
		dir, base, ok := strings.Cut(name, "/")
		if !ok {
			base, dir = dir, ""
		}
		if len(entries) > 0 && dir != prefix {
			return Package{}, bad
		}
		prefix = dir
		limit := maxPage
		if base == "manifest.json" {
			limit = maxManifest
		} else if base != "index.html" {
			return Package{}, bad
		}
		if f.UncompressedSize64 > uint64(limit) {
			return Package{}, errors.New("插件清单或页面过大")
		}
		r, err := f.Open()
		if err != nil {
			return Package{}, bad
		}
		b, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
		r.Close()
		if err != nil || len(b) > limit {
			return Package{}, bad
		}
		entries[base] = b
	}
	if len(entries) != 2 || len(seen) == 3 && !seen[prefix] {
		return Package{}, bad
	}
	return parse(entries["manifest.json"], entries["index.html"])
}

//go:embed builtin/*/*
var bundled embed.FS

func builtins() ([]Package, error) {
	dirs, err := fs.ReadDir(bundled, "builtin")
	if err != nil {
		return nil, err
	}
	out := make([]Package, 0, len(dirs))
	for _, d := range dirs {
		base, err := fs.Sub(bundled, "builtin/"+d.Name())
		if err != nil {
			return nil, err
		}
		p, err := readDir(base)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", d.Name(), err)
		}
		if p.ID != "hub."+d.Name() {
			return nil, fmt.Errorf("内置插件 ID 无效 %s", d.Name())
		}
		out = append(out, p)
	}
	return out, nil
}
