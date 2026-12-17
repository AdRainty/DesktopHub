package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type Schedule struct {
	Enabled, CatchUp bool
	Daily            string
	Weekly           [7]string // Monday first
	Reminders        []int
}
type Power struct {
	Enabled           bool
	Mode              string
	Interval          int // zero-motion mouse, seconds
	ScrollInterval    int // independent of legacy mouse settings, seconds
	RestoreScrollLock bool
}

const DefaultScrollInterval = 240

func (p Power) Input() bool { return p.Mode == "input" || p.Mode == "scroll" }

func (p Power) Delay() time.Duration {
	seconds := p.Interval
	if p.Mode == "scroll" {
		seconds = p.ScrollInterval
	}
	return time.Duration(seconds) * time.Second
}

func (p Power) Validate() error {
	if !slices.Contains([]string{"auto", "system", "input", "scroll"}, p.Mode) {
		return errors.New("保活模式无效")
	}
	if p.Interval < 15 || p.Interval > 3600 || p.ScrollInterval < 15 || p.ScrollInterval > 3600 {
		return errors.New("保活间隔应为 15 到 3600 秒")
	}
	return nil
}

type Index struct {
	Backend                    string
	Roots, Exclude, Extensions []string
	Hidden, Paused             bool
	Rate                       int
}
type Capture struct {
	SnipKey, RecordKey, Directory string
	FPS                           int
	Cursor                        bool
}

func DefaultCapture() Capture {
	return Capture{SnipKey: "Ctrl+Alt+S", RecordKey: "Ctrl+Alt+F9", FPS: 24, Cursor: true}
}

type Settings struct {
	Theme, Hotkey string
	WebsiteIcons  bool
	Schedule      Schedule
	Power         Power
	Index         Index
	Capture       Capture
}

func Default() Settings {
	return Settings{Theme: "system", Hotkey: "Alt+Space", WebsiteIcons: true, Capture: DefaultCapture(), Schedule: Schedule{Enabled: true, Daily: "20:00", Reminders: []int{10, 5, 1}}, Power: Power{Mode: "auto", Interval: 60, ScrollInterval: DefaultScrollInterval}, Index: Index{Backend: "auto", Roots: []string{}, Extensions: []string{}, Exclude: []string{"node_modules", ".git", "AppData", "$RECYCLE.BIN"}, Rate: 1200}}
}

// Decode preserves pre-capture settings, including an explicitly disabled schedule.
func Decode(b []byte) (Settings, error) {
	s := Settings{Capture: DefaultCapture(), WebsiteIcons: true, Power: Power{ScrollInterval: DefaultScrollInterval}}
	if err := json.Unmarshal(b, &s); err != nil {
		return s, err
	}
	return s, s.Validate()
}
func ValidTime(s string) bool { _, err := time.Parse("15:04", s); return len(s) == 5 && err == nil }
func (s Settings) Validate() error {
	if !slices.Contains([]int{15, 24, 30}, s.Capture.FPS) || len(s.Capture.SnipKey) > 64 || len(s.Capture.RecordKey) > 64 || len(s.Capture.Directory) > 32000 || strings.ContainsAny(s.Capture.Directory, "\x00\r\n") {
		return errors.New("截图或录屏设置无效")
	}
	if !slices.Contains([]string{"system", "dark", "light"}, s.Theme) || strings.TrimSpace(s.Hotkey) == "" {
		return errors.New("主题或快捷键无效")
	}
	if !ValidTime(s.Schedule.Daily) {
		return errors.New("每日时间格式应为 HH:mm")
	}
	for _, v := range s.Schedule.Weekly {
		if v != "" && !ValidTime(v) {
			return errors.New("每周时间无效")
		}
	}
	for _, m := range s.Schedule.Reminders {
		if m < 1 || m > 1440 {
			return errors.New("提醒应在 1 到 1440 分钟之间")
		}
	}
	if err := s.Power.Validate(); err != nil {
		return err
	}
	if len(s.Index.Roots) > 64 || len(s.Index.Exclude) > 1024 || len(s.Index.Extensions) > 1024 {
		return errors.New("索引范围过大")
	}
	if !slices.Contains([]string{"auto", "native", "everything"}, s.Index.Backend) || s.Index.Rate < 50 || s.Index.Rate > 50000 {
		return errors.New("索引后端或限速无效")
	}
	return nil
}
func Dir(portable bool) (string, error) {
	if portable {
		e, err := os.Executable()
		return filepath.Join(filepath.Dir(e), "data"), err
	}
	d, err := os.UserConfigDir()
	return filepath.Join(d, "DesktopHub"), err
}
func Atomic(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".hub-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
func Read(path string) (Settings, error) {
	var s Settings
	b, err := os.ReadFile(path)
	if err != nil {
		return s, err
	}
	return Decode(b)
}
func Save(path string, s Settings) error {
	if err := s.Validate(); err != nil {
		return err
	}
	if old, err := Read(path); err == nil {
		b, _ := json.MarshalIndent(old, "", "  ")
		if err = Atomic(path+".bak", b); err != nil {
			return err
		}
	}
	b, _ := json.MarshalIndent(s, "", "  ")
	return Atomic(path, b)
}
func Load(path string) (Settings, string, error) {
	s, e := Read(path)
	if e == nil {
		return s, "", nil
	}
	if errors.Is(e, os.ErrNotExist) {
		if _, err := os.Stat(path + ".bak"); errors.Is(err, os.ErrNotExist) {
			s = Default()
			return s, "", Save(path, s)
		}
	}
	msg := "配置异常，已从备份恢复。自动关机和保活已暂停，请检查。"
	s, e = Read(path + ".bak")
	if e != nil {
		s = Default()
		msg = "配置异常，已恢复默认值。自动关机和保活已暂停，请检查。"
	}
	s.Schedule.Enabled = false
	s.Power.Enabled = false
	if b, e := os.ReadFile(path); e == nil {
		if err := Atomic(fmt.Sprintf("%s.%d.bad", path, time.Now().UnixNano()), b); err != nil {
			return s, msg, err
		}
	}
	return s, msg, Save(path, s)
}
