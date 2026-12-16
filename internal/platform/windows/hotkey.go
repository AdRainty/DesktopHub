package platform

import (
	"errors"
	"fmt"
	"github.com/lxn/win"
	"strconv"
	"strings"
)

func CheckHotkey(key string) error { _, _, e := parseKey(key); return e }
func parseKey(raw string) (uintptr, uintptr, error) {
	parts := strings.Split(strings.ToUpper(strings.TrimSpace(raw)), "+")
	var mods, key uintptr
	for _, s := range parts[:len(parts)-1] {
		m := map[string]uintptr{"ALT": 1, "CTRL": 2, "SHIFT": 4, "WIN": 8}[strings.TrimSpace(s)]
		if m == 0 || mods&m != 0 {
			return 0, 0, errors.New("修饰键无效或重复")
		}
		mods |= m
	}
	k := strings.TrimSpace(parts[len(parts)-1])
	switch {
	case k == "SPACE":
		key = 32
	case len(k) == 1 && (k[0] >= 'A' && k[0] <= 'Z' || k[0] >= '0' && k[0] <= '9'):
		key = uintptr(k[0])
	case strings.HasPrefix(k, "F"):
		if n, e := strconv.Atoi(k[1:]); e == nil && n >= 1 && n <= 24 && n != 12 {
			key = uintptr(111 + n)
		}
	}
	if mods == 0 || key == 0 {
		return 0, 0, errors.New("使用 Alt、Ctrl、Shift 或 Win 加字母、数字、Space 或功能键（不含 F12）")
	}
	return mods | 0x4000, key, nil
}

type Hotkey struct {
	h    win.HWND
	id   uintptr
	key  string
	slot uintptr
}

func (k *Hotkey) Matches(id uintptr) bool { return id != 0 && k.id == id }

func CheckDistinctKeys(keys ...string) error {
	seen := make(map[[2]uintptr]bool)
	for _, key := range keys {
		if key == "" {
			continue
		}
		mods, v, err := parseKey(key)
		if err != nil {
			return err
		}
		pair := [2]uintptr{mods, v}
		if seen[pair] {
			return fmt.Errorf("快捷键 %s 与其他功能重复", key)
		}
		seen[pair] = true
	}
	return nil
}

func (k *Hotkey) Register(h win.HWND, key string) error {
	if k.id != 0 && strings.EqualFold(key, k.key) {
		return nil
	}
	mods, v, e := parseKey(key)
	if e != nil {
		return e
	}
	id := 2*k.slot + 1
	if k.id == id {
		id++
	}
	r, _, err := user.NewProc("RegisterHotKey").Call(uintptr(h), id, mods, v)
	if r == 0 {
		return fmt.Errorf("%s 注册失败，可能已被占用 (%w)", key, err)
	}
	k.Close()
	k.h = h
	k.id = id
	k.key = key
	return nil
}
func (k *Hotkey) Close() {
	if k.id != 0 {
		user.NewProc("UnregisterHotKey").Call(uintptr(k.h), k.id)
		k.id = 0
		k.key = ""
	}
}
func (s *Shell) Call(fn func() error) error {
	done := make(chan error, 1)
	s.Do(func() { done <- fn() })
	select {
	case e := <-done:
		return e
	case <-s.done:
		return errors.New("窗口已关闭")
	}
}
