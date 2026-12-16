package plugins

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func metadata(id, version string) Manifest {
	return Manifest{API: 1, ID: id, Name: "测试工具", Version: version, Author: "测试", Description: "测试离线插件", Category: "时间", Width: 300, Height: 185}
}

func writePlugin(t *testing.T, dir string, v Manifest, html string) {
	t.Helper()
	meta, _ := json.Marshal(v)
	for name, content := range map[string][]byte{"manifest.json": meta, "index.html": []byte(html)} {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

type part struct{ name, data string }

func archive(t *testing.T, parts ...part) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, p := range parts {
		h := &zip.FileHeader{Name: p.name, Method: zip.Deflate}
		if p.data == "link" {
			h.SetMode(fs.ModeSymlink | 0777)
		}
		f, err := w.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write([]byte(p.data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestArchiveAndFolder(t *testing.T) {
	p := metadata("local.decimal-time", "1.0.0")
	dir := t.TempDir()
	writePlugin(t, dir, p, "<b>Tick</b>")
	want, err := ReadLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	meta, _ := json.MarshalIndent(p, "", " ")
	for _, ext := range []string{".zip", ".dhplugin", ".ZIP"} {
		for _, prefix := range []string{"", "本地工具/"} {
			parts := []part{{prefix + "manifest.json", "\ufeff" + string(meta)}, {prefix + "index.html", want.Page}}
			if prefix != "" {
				parts = append(parts, part{prefix, ""})
			}
			file := filepath.Join(t.TempDir(), "插件"+ext)
			if err := os.WriteFile(file, archive(t, parts...), 0600); err != nil {
				t.Fatal(err)
			}
			got, err := ReadLocal(file)
			if err != nil || got != want {
				t.Fatalf("%s %s: %+v %v", ext, prefix, got, err)
			}
		}
	}
	if _, err := ReadLocal(filepath.Join(dir, "index.html")); err == nil {
		t.Fatal("unpacked page accepted as archive")
	}
}

func TestInvalidArchives(t *testing.T) {
	meta, _ := json.Marshal(metadata("local.test", "1.0.0"))
	m, p := part{"manifest.json", string(meta)}, part{"index.html", "page"}
	for name, entries := range map[string][]part{
		"duplicate": {m, m, p}, "directoryTraversal": {m, p, {"../escape", "page"}},
		"drive":     {{"C:/manifest.json", m.data}, {"C:/index.html", p.data}},
		"backslash": {{"foo\\bar/manifest.json", m.data}, {"foo\\bar/index.html", p.data}},
		"separate":  {{"one/manifest.json", m.data}, {"two/index.html", p.data}},
		"extra":     {m, p, {"extra.js", "script"}}, "link": {m, {"index.html", "link"}},
		"oversized": {m, {"index.html", strings.Repeat("x", maxPage+1)}},
		"missing":   {p}, "empty": {m, {"index.html", "  \n"}},
		"invalidUtf8": {m, {"index.html", "\xff"}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := readArchive(archive(t, entries...)); err == nil {
				t.Fatal("invalid package accepted")
			}
		})
	}
	if _, err := readArchive([]byte("bad")); err == nil {
		t.Fatal("junk accepted")
	}
}

func TestStrictManifest(t *testing.T) {
	v := metadata("sample.tool", "1.0.0")
	b, _ := json.Marshal(v)
	for _, invalid := range [][2]string{
		{`"apiVersion":1`, `"apiVersion":2`},
		{"sample.tool", "../tool"}, {"sample.tool", "tool._example"},
		{"1.0.0", "v1"}, {"1.0.0", "1.00.0"}, {"1.0.0", "1.0.4294967297"},
		{"300", "99"}, {"185", "9999"}, {"测试工具", "测试\u202eexe"},
		{`"author"`, `"permissions":["shell"],"author"`},
		{`"author"`, `"author":"另一个作者","author"`},
		{`"id"`, `"ID"`},
		{`"width":300,`, ``},
	} {
		meta := strings.Replace(string(b), invalid[0], invalid[1], 1)
		if _, err := parse([]byte(meta), []byte("<b>ok</b>")); err == nil {
			t.Fatal("invalid manifest accepted", meta)
		}
	}
}
