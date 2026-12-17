package panel

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"os"
	"sync"
	"time"
)

type Client struct {
	mu      sync.Mutex
	ctx     context.Context
	seq     uint64
	waiting map[uint64]chan Message
	ready   bool
	page    string
}

func (c *Client) Start(ctx context.Context) {
	c.mu.Lock()
	c.ctx = ctx
	c.waiting = make(map[uint64]chan Message)
	c.mu.Unlock()
	go func() {
		read(os.Stdin, func(m Message) {
			c.mu.Lock()
			if m.ID != 0 {
				if ch := c.waiting[m.ID]; ch != nil {
					select {
					case ch <- m:
					default:
					}
				}
				c.mu.Unlock()
				return
			}
			if m.Name == "page" {
				json.Unmarshal(m.Value, &c.page)
			}
			ready, page := c.ready, c.page
			c.mu.Unlock()
			if !ready {
				return
			}
			if m.Name == "icons" || m.Name == "plugins" {
				runtime.EventsEmit(ctx, m.Name)
				return
			}
			if m.Name == "page" {
				runtime.WindowUnminimise(ctx)
				runtime.WindowShow(ctx)
				runtime.EventsEmit(ctx, "page", page)
			}
			runtime.EventsEmit(ctx, "refresh")
		})
		runtime.Quit(ctx)
	}()
}
func (c *Client) Ready() string { c.mu.Lock(); defer c.mu.Unlock(); c.ready = true; return c.page }
func (c *Client) Call(name string, args []any) (any, error) {
	if name == "Transfer" || name == "Pick" || name == "Ready" || name == "InspectPlugin" || name == "PickPlugin" {
		return nil, errors.New("需使用原生对话框")
	}
	if name == "CaptureAction" && len(args) == 1 && (args[0] == "snip" || args[0] == "record") {
		// Only panel-initiated captures minimize it. A user can still capture
		// the panel itself by using a shortcut or the tray.
		runtime.WindowMinimise(c.ctx)
		time.Sleep(230 * time.Millisecond)
		v, err := c.send(name, args)
		if err != nil {
			runtime.WindowUnminimise(c.ctx)
		}
		return v, err
	}
	return c.send(name, args)
}
func (c *Client) send(name string, args []any) (any, error) {
	c.mu.Lock()
	if c.waiting == nil {
		c.mu.Unlock()
		return nil, errors.New("界面尚未初始化")
	}
	c.seq++
	m := Message{ID: c.seq, Name: name}
	ch := make(chan Message, 1)
	for _, arg := range args {
		m.Args = append(m.Args, encode(arg))
	}
	c.waiting[m.ID] = ch
	err := json.NewEncoder(os.Stdout).Encode(m)
	c.mu.Unlock()
	defer func() { c.mu.Lock(); delete(c.waiting, m.ID); c.mu.Unlock() }()
	if err != nil {
		return nil, err
	}
	select {
	case response := <-ch:
		if response.Error != "" {
			return nil, errors.New(response.Error)
		}
		return response.Value, nil
	case <-time.After(5 * time.Minute):
		return nil, errors.New("后台响应超时")
	}
}
func (c *Client) Pick(folder bool) (string, error) {
	options := runtime.OpenDialogOptions{Title: "选择本机目标"}
	if folder {
		return runtime.OpenDirectoryDialog(c.ctx, options)
	}
	return runtime.OpenFileDialog(c.ctx, options)
}

// The panel gets package metadata only. File selection stays native and
// plugin scripts never share the settings window's document or this API.
var choosePlugin = func(ctx context.Context, folder bool) (string, error) {
	if folder {
		return runtime.OpenDirectoryDialog(ctx, runtime.OpenDialogOptions{Title: "选择包含 manifest.json 和 index.html 的文件夹"})
	}
	return runtime.OpenFileDialog(ctx, runtime.OpenDialogOptions{Title: "选择本地插件包", Filters: []runtime.FileFilter{{DisplayName: "Desktop Hub 插件包", Pattern: "*.dhplugin;*.zip"}}})
}

func (c *Client) PickPlugin(folder bool) (any, error) {
	path, err := choosePlugin(c.ctx, folder)
	if err != nil || path == "" {
		return nil, err
	}
	return c.send("InspectPlugin", []any{path})
}
func (c *Client) Transfer(kind string) error {
	filters := []runtime.FileFilter{{DisplayName: "Desktop Hub JSON", Pattern: "*.json"}}
	var p string
	var e error
	switch kind {
	case "settings", "backup", "keepalive":
		name := "DesktopHub-" + kind + "-" + time.Now().Format("20060102-150405") + ".json"
		p, e = runtime.SaveFileDialog(c.ctx, runtime.SaveDialogOptions{Title: "保存到本机", DefaultFilename: name, Filters: filters, CanCreateDirectories: true})
	case "load", "restore":
		p, e = runtime.OpenFileDialog(c.ctx, runtime.OpenDialogOptions{Title: "选择本机 JSON 文件", Filters: filters})
	default:
		return errors.New("操作无效")
	}
	if e != nil {
		return e
	}
	if p == "" {
		return errors.New("已取消")
	}
	_, e = c.send("Transfer", []any{kind, p})
	return e
}
