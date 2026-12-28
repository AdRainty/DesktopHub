// Package panel manages the optional Wails child. Only inherited pipes connect it
// to the tray owner. One owner holds SQLite, the hotkey and power requests.
package panel

import (
	"bufio"
	"context"
	"desktophub/internal/startup"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"sync"
	"time"
)

type Message struct {
	ID    uint64
	Name  string
	Args  []json.RawMessage
	Value json.RawMessage
	Error string
}
type session struct {
	out    chan Message
	done   chan struct{}
	cancel context.CancelFunc
}
type Owner struct {
	Args     []string
	Dispatch func(string, []json.RawMessage) (any, error)
	OnExit   func(error)
	mu       sync.Mutex
	active   *session
	closed   bool
}

func (o *Owner) Show(page string) (err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.closed {
		return errors.New("应用已退出")
	}
	if o.active != nil {
		select {
		case o.active.out <- Message{Name: "page", Value: encode(page)}:
			return nil
		default:
			return errors.New("设置窗口繁忙")
		}
	}
	// Measure through the first request from the mounted UI, not just the
	// creation of its process. React calls State when it attaches.
	ready := startup.Begin("主窗口首屏数据")
	defer func() {
		if err != nil {
			ready(err)
		}
	}()
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, exe, append([]string{"--panel"}, o.Args...)...)
	in, e := cmd.StdinPipe()
	if e != nil {
		cancel()
		return e
	}
	out, e := cmd.StdoutPipe()
	if e != nil {
		in.Close()
		cancel()
		return e
	}
	if e = cmd.Start(); e != nil {
		in.Close()
		out.Close()
		cancel()
		return e
	}
	s := &session{out: make(chan Message, 64), done: make(chan struct{}), cancel: cancel}
	o.active = s
	s.out <- Message{Name: "page", Value: encode(page)}
	go func() {
		defer in.Close()
		encoder := json.NewEncoder(in)
		for {
			select {
			case <-ctx.Done():
				return
			case m := <-s.out:
				if m.Name == "exit" || encoder.Encode(m) != nil {
					return
				}
			}
		}
	}()
	go func() {
		scan := bufio.NewScanner(out)
		first := true
		scan.Buffer(nil, 4<<20)
		for scan.Scan() {
			var m Message
			if json.Unmarshal(scan.Bytes(), &m) != nil || m.ID == 0 {
				continue
			}
			value, err := o.Dispatch(m.Name, m.Args)
			if first && m.Name == "State" {
				ready(err)
				first = false
			}
			reply := Message{ID: m.ID, Value: encode(value)}
			if err != nil {
				reply.Error = err.Error()
			}
			select {
			case s.out <- reply:
			case <-ctx.Done():
			}
		}
		if err := scan.Err(); err != nil {
			slog.Error("界面通信异常", "err", err)
			cancel()
		}
		err := cmd.Wait()
		if first {
			ready(errors.Join(errors.New("主窗口在请求首屏数据前退出"), err))
		}
		cancel()
		o.mu.Lock()
		o.active = nil
		closed := o.closed
		o.mu.Unlock()
		close(s.done)
		if !closed && o.OnExit != nil {
			o.OnExit(err)
		}
	}()
	return nil
}
func encode(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
func (o *Owner) Refresh()          { o.signal("refresh") }
func (o *Owner) IconsChanged()     { o.signal("icons") }
func (o *Owner) PluginsChanged()   { o.signal("plugins") }
func (o *Owner) signal(name string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if s := o.active; s != nil {
		select {
		case s.out <- Message{Name: name}:
		default:
		}
	}
}
func (o *Owner) Close() {
	o.mu.Lock()
	o.closed = true
	s := o.active
	o.mu.Unlock()
	if s == nil {
		return
	}
	select {
	case s.out <- Message{Name: "exit"}:
	default:
		s.cancel()
	}
	select {
	case <-s.done:
	case <-time.After(4 * time.Second):
		s.cancel()
	}
}
func read(in io.Reader, receive func(Message)) {
	dec := json.NewDecoder(in)
	for {
		var m Message
		if dec.Decode(&m) != nil {
			return
		}
		receive(m)
	}
}
