package platform

import (
	"desktophub/internal/config"
	"desktophub/internal/keepalive"
	"errors"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/lxn/win"
)

// Test the actual INPUT buffers without passing anything to the desktop.
func inputFixture() (config.Power, inputGuard) {
	p := config.Default().Power
	p.Enabled = true
	p.Mode = "scroll"
	return p, inputGuard{
		session: func() (keepalive.Session, error) { return keepalive.Session{Active: true}, nil },
		idle:    func() (time.Duration, error) { return 240 * time.Second, nil },
		blocked: func() (bool, error) { return false, nil },
		held:    func() bool { return false },
	}
}

func TestScrollLockPacketsAndMouseCompatibility(t *testing.T) {
	for _, restore := range []bool{false, true} {
		p, g := inputFixture()
		p.RestoreScrollLock = restore
		calls := 0
		g.send = func(n int, ptr unsafe.Pointer, size uintptr) (int, error) {
			calls++
			if size != unsafe.Sizeof(win.MOUSE_INPUT{}) || size != 40 || unsafe.Offsetof(win.KEYBD_INPUT{}.Ki) != 8 {
				t.Fatalf("wrong amd64 INPUT layout %d", size)
			}
			if restore && n != 4 || !restore && n != 2 {
				t.Fatalf("wrong packet count %d", n)
			}
			for i, input := range unsafe.Slice((*win.KEYBD_INPUT)(ptr), n) {
				expect := win.KEYBD_INPUT{Type: win.INPUT_KEYBOARD, Ki: win.KEYBDINPUT{WVk: 0x91}}
				if i%2 == 1 {
					expect.Ki.DwFlags = win.KEYEVENTF_KEYUP
				}
				if input != expect {
					t.Fatalf("packet %d: %#v", i, input)
				}
			}
			return n, nil
		}
		r, e := g.pulse(p)
		if e != nil || r.Skipped != "" || calls != 1 {
			t.Fatalf("pulse %+v %d %v", r, calls, e)
		}
		p.Mode = "input"
		g.send = func(n int, ptr unsafe.Pointer, size uintptr) (int, error) {
			calls++
			expect := win.MOUSE_INPUT{Type: win.INPUT_MOUSE, Mi: win.MOUSEINPUT{DwFlags: win.MOUSEEVENTF_MOVE}}
			if n != 1 || size != unsafe.Sizeof(expect) || *(*win.MOUSE_INPUT)(ptr) != expect {
				t.Error("unexpected mouse input")
			}
			return 1, nil
		}
		if _, e := g.pulse(p); e != nil || calls != 2 {
			t.Fatal(e, calls)
		}
	}
}

func TestInputGuardsAndDryRun(t *testing.T) {
	p, g := inputFixture()
	g.send = func(int, unsafe.Pointer, uintptr) (int, error) { t.Fatal("unsafe dispatch"); return 0, nil }
	if r, e := (Power{Dry: true}).Pulse(p); e != nil || !r.Simulated {
		t.Fatal("simulation", r, e)
	}
	for _, mode := range []string{"scroll", "input"} {
		p.Mode = mode
		for _, tc := range []struct {
			name  string
			set   func(*inputGuard)
			issue bool
		}{
			{"lock", func(x *inputGuard) {
				x.session = func() (keepalive.Session, error) { return keepalive.Session{Detail: "已锁定"}, nil }
			}, false},
			{"unknown", func(x *inputGuard) {
				x.session = func() (keepalive.Session, error) { return keepalive.Session{}, errors.New("WTS failed") }
			}, true},
			{"policy", func(x *inputGuard) { x.blocked = func() (bool, error) { return true, nil } }, false},
			{"policy unavailable", func(x *inputGuard) {
				x.blocked = func() (bool, error) { return true, errors.New("policy unavailable") }
			}, true},
			{"modifier", func(x *inputGuard) { x.held = func() bool { return true } }, false},
			{"activity", func(x *inputGuard) { x.idle = func() (time.Duration, error) { return 25 * time.Second, nil } }, false},
			{"idle error", func(x *inputGuard) {
				x.idle = func() (time.Duration, error) { return 0, errors.New("cannot query idle") }
			}, true},
		} {
			x := g
			tc.set(&x)
			r, e := x.pulse(p)
			if tc.issue != (e != nil) || !tc.issue && r.Skipped == "" {
				t.Errorf("%s %s: %+v %v", mode, tc.name, r, e)
			}
		}
	}
	p.Enabled = false
	if _, e := g.pulse(p); e == nil {
		t.Fatal("accepted disabled mode")
	}
	p.Enabled = true
	p.Mode = "arbitrary"
	if _, e := g.pulse(p); e == nil {
		t.Fatal("accepted unknown key mode")
	}
}

func TestPartialScrollLockRelease(t *testing.T) {
	for _, n := range []int{0, 1, 2, 3} {
		calls := 0
		e := sendScrollLock(func(count int, buf unsafe.Pointer, _ uintptr) (int, error) {
			calls++
			if calls == 1 {
				return n, syscall.Errno(5)
			}
			in := *(*win.KEYBD_INPUT)(buf)
			if count != 1 || in.Ki.WVk != win.VK_SCROLL || in.Ki.DwFlags != win.KEYEVENTF_KEYUP {
				t.Fatalf("only one key-up permitted: %v", in)
			}
			return 1, nil
		}, true)
		if calls != 1+n%2 || e == nil || !strings.Contains(e.Error(), "Win32 5") {
			t.Fatalf("partial %d: %d %v", n, calls, e)
		}
	}
}

func TestSessionClassification(t *testing.T) {
	for _, tc := range []struct {
		state, flags uint32
		active       bool
		label        string
	}{
		{0, 1, true, "解锁"}, {0, 0, false, "锁定"}, {0, ^uint32(0), false, "未知"}, {4, 1, false, "断开"}, {1, 1, false, "未就绪"},
	} {
		s, e := readSession(&sessionInfo{Level: 1, ID: 12, State: tc.state, Flags: tc.flags}, 20)
		if e != nil || s.Active != tc.active || !strings.Contains(s.State, tc.label) || !strings.Contains(s.Detail, "会话 12") {
			t.Error(s, e)
		}
	}
	if _, e := readSession(&sessionInfo{Level: 1}, 19); e == nil {
		t.Fatal("short WTS data")
	}
	if _, e := readSession(nil, 0); e == nil {
		t.Fatal("nil WTS data")
	}
	for _, id := range []uintptr{2, 4, 6, 7, 11} {
		e := SessionChange(id, 7)
		if e.Pause == "" || e.Refresh || !strings.Contains(e.Detail, "会话 7") {
			t.Fatal(e)
		}
	}
	for _, id := range []uintptr{1, 3, 5, 8, 15} {
		if !SessionChange(id, 2).Refresh {
			t.Fatal("missing refresh", id)
		}
	}
	for _, id := range []uintptr{9, 10, 999} {
		e := SessionChange(id, 2)
		if e.Refresh || e.Pause != "" {
			t.Fatal("misclassified event", e)
		}
	}
	if !strings.Contains(EndSessionReason(true, 0x80000000), "注销") || !strings.Contains(EndSessionReason(false, 0), "取消") {
		t.Fatal("session-end interpretation")
	}
}
