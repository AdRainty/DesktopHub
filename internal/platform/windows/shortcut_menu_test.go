package platform

import (
	"desktophub/internal/search"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestShortcutHitRegions(t *testing.T) {
	l := Launcher{items: make([]search.Item, 21), cols: 9, rows: 2, width: 800, offset: 1}
	for _, tc := range []struct{ x, y, want int }{
		{10, 82, 9}, {95, 82, 9}, {96, 82, 10}, {789, 168, 17}, {10, 170, 18}, {210, 170, 20},
		{490, 221, -1}, {10, 81, -1}, {9, 145, -1}, {790, 145, -1}, {10, 258, -1},
	} {
		if got := l.itemAt(tc.x, tc.y); got != tc.want {
			t.Errorf("grid %d,%d: %d want %d", tc.x, tc.y, got, tc.want)
		}
	}
	l.query = "test"
	l.offset = 5
	for _, tc := range []struct{ x, y, want int }{
		{8, 58, 5}, {791, 111, 5}, {30, 112, 6}, {650, 165, 6}, {30, 166, -1}, {30, 57, -1}, {2, 59, -1}, {800, 58, -1},
	} {
		if got := l.itemAt(tc.x, tc.y); got != tc.want {
			t.Errorf("list %d,%d: %d want %d", tc.x, tc.y, got, tc.want)
		}
	}
}

func TestShortcutActions(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		kind, target, source string
		code                 bool
		want                 string
	}{
		{"文件夹", dir, "", true, "open code pickapp folder copy"},
		{"文件夹", dir, "", false, "open pickapp folder copy"},
		{"文件", filepath.Join(dir, "test.txt"), "", true, "open code openwith pickapp folder copy"},
		{"文件", filepath.Join(dir, "test.txt"), "", false, "open openwith pickapp folder copy"},
		{"应用", filepath.Join(dir, "word.EXE"), "", true, "open runas folder copy"},
		{"应用", filepath.Join(dir, "word.Lnk"), "开始菜单", false, "open runas folder copy"},
		{"文件", filepath.Join(dir, "word.exe"), "本机索引", false, "open runas folder copy"},
		{"应用", `shell:AppsFolder\Example.X!App`, "应用列表", true, "open copy"},
		{"应用", `\\server\dir\app.exe`, "", true, ""},
		{"网址", "https://example.org/", "", true, "open copy"},
		{"命令", "settings", "", false, "open"},
		{"仅登记", dir, "", true, ""},
	} {
		actions := shortcutActions(search.New("项目", tc.target, tc.kind, tc.source), tc.code)
		var ids []string
		for _, a := range actions {
			if a.ID != "" {
				ids = append(ids, a.ID)
			}
		}
		if got := strings.Join(ids, " "); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.kind, got, tc.want)
		}
	}
}

func TestAlternateLaunch(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "中文 空格 & (test) %TMP%")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "A & B.txt")
	program := filepath.Join(dir, "Code.exe")
	link := filepath.Join(dir, "应用.lnk")
	for _, p := range []string{file, program, link} {
		if err := os.WriteFile(p, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	folder := search.File(dir, true, 0, 0)
	doc := search.File(file, false, 0, 0)
	app := search.New("应用", program, "应用", "自定义")
	app.Args = `--new-window "a b"`
	app.Dir = dir
	var calls [][]string
	var approved bool
	chosen := program
	tools := shortcutTools{
		confirm: func(text string) bool { return approved && strings.Contains(text, "管理员") },
		pick: func() (string, error) {
			if chosen == "" {
				return "", windows.ERROR_CANCELLED
			}
			return chosen, nil
		},
		code:     func() string { return program },
		openWith: func(path string) error { calls = append(calls, []string{"dialog", path}); return nil },
		execute: func(verb, file, args, working string) error {
			calls = append(calls, []string{verb, file, args, working})
			return nil
		},
	}
	for _, v := range []search.Item{doc, folder} {
		for _, mode := range []string{"code", "pickapp"} {
			calls = nil
			if err := tools.run(v, mode); err != nil {
				t.Fatal(err)
			}
			if len(calls) != 1 || calls[0][0] != "open" || calls[0][1] != program || calls[0][3] != "" {
				t.Fatalf("incorrect launcher arguments %q", calls)
			}
			argv, err := windows.DecomposeCommandLine("program.exe " + calls[0][2])
			if err != nil || !reflect.DeepEqual(argv, []string{"program.exe", v.Target}) {
				t.Fatal("path must be a single argument", argv, err)
			}
		}
	}
	calls = nil
	if err := tools.run(doc, "openwith"); err != nil || !reflect.DeepEqual(calls, [][]string{{"dialog", file}}) {
		t.Fatal(err, calls)
	}
	calls = nil
	if err := tools.run(app, "runas"); !errors.Is(err, windows.ERROR_CANCELLED) {
		t.Fatal(err)
	}
	chosen = ""
	if err := tools.run(folder, "pickapp"); !errors.Is(err, windows.ERROR_CANCELLED) {
		t.Fatal(err)
	}
	for _, bad := range []string{file, dir, link, "relative.exe", `\\server\dir\tool.exe`, program + "\x00hidden"} {
		chosen = bad
		if tools.run(doc, "pickapp") == nil {
			t.Error("allowed invalid application", bad)
		}
	}
	approved = true
	for _, tc := range []struct {
		v    search.Item
		mode string
	}{
		{folder, "runas"}, {doc, "runas"}, {search.New("网址", "https://example.org/", "网址", ""), "runas"},
		{search.New("应用", `shell:AppsFolder\Example.X!App`, "应用", "应用列表"), "runas"},
		{folder, "openwith"}, {app, "code"}, {app, "cmd"}, {doc, "arbitrary"}, {search.File(file+".missing", false, 0, 0), "code"},
	} {
		if err := tools.run(tc.v, tc.mode); err == nil {
			t.Errorf("allowed %s on %s", tc.mode, tc.v.Kind)
		}
	}
	if len(calls) != 0 {
		t.Fatal("cancelled or unsupported actions launched something", calls)
	}
	if err := tools.run(app, "runas"); err != nil {
		t.Fatal(err)
	}
	if err := tools.run(search.New("应用", link, "应用", "开始菜单"), "runas"); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(calls, [][]string{{"runas", program, app.Args, dir}, {"runas", link, "", ""}}) {
		t.Fatal("unexpected admin action", calls)
	}
}

func TestCodeCandidate(t *testing.T) {
	root := t.TempDir()
	if codeCandidate(filepath.Join(root, "Code.exe")) != "" {
		t.Fatal("accepted stale registration")
	}
	code := filepath.Join(root, "Code.exe")
	if err := os.WriteFile(code, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if codeCandidate(`"`+code+`"`) != code || codeCandidate(`"`+code+`" "%1"`) != "" || codeCandidate("Code.exe") != "" {
		t.Fatal("expected only the registered local executable")
	}
}
