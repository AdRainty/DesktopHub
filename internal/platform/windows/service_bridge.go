package platform

import (
	"context"
	"crypto/rand"
	"desktophub/internal/connection"
	"encoding/json"
	"errors"
	"path/filepath"

	"github.com/lxn/win"
)

// The bridge belongs to one approved package and profile. Network I/O,
// encryption and JSON parsing run off the STA. WebView2 calls are marshalled
// back onto it. No native handle or per-user secret is sent to the widget.
type serviceBridge struct {
	owner         win.HWND
	permit        string
	ctx           context.Context
	cancel        context.CancelFunc
	svc           *connection.Service
	problem       error
	calls         chan serviceCall
	replies       chan string
	browser       serviceBrowser
	busy, closing bool
}

type serviceCall struct {
	req    connection.WebRequest
	answer chan connection.WebResponse
}

func (p *pluginWindow) openService() error {
	root := p.boot.Profile
	if p.boot.Connection == nil || p.boot.Page == "" || !filepath.IsAbs(root) || filepath.Base(root) != connection.Directory(p.boot.ID) || len(p.boot.Digest) != 64 {
		return errors.New("插件连接启动信息无效")
	}
	p.boot.State = json.RawMessage("{}")
	p.boot.Profile = filepath.Join(root, "UI")
	p.boot.Permit = rand.Text()
	ctx, cancel := context.WithCancel(context.Background())
	b := &serviceBridge{
		owner: p.h, permit: p.boot.Permit, ctx: ctx, cancel: cancel, calls: make(chan serviceCall, 1), replies: make(chan string, 1),
		browser: serviceBrowser{root: root},
	}
	b.svc, b.problem = connection.Open(*p.boot.Connection, p.boot.Digest, serviceStore{root}, b, nil)
	p.link = b
	return nil
}

func servicePacket(id uint32, result connection.Reply) string {
	packet, _ := json.Marshal(struct {
		Request uint32           `json:"request"`
		Reply   connection.Reply `json:"reply"`
	}{id, result})
	return "service:" + string(packet)
}

func (b *serviceBridge) handle(id uint32, raw json.RawMessage, permit, token string) string {
	if b.busy || b.closing {
		return servicePacket(id, connection.Reply{Message: "请等待上一笔连接操作完成"})
	}
	var request connection.Request
	if json.Unmarshal(raw, &request) != nil {
		return servicePacket(id, connection.Reply{Message: "插件连接参数不正确"})
	}
	request.Approved = permit != "" && permit == b.permit
	if request.Approved {
		request.Token = token
	}
	b.busy = true
	go func() {
		var result connection.Reply
		if b.problem != nil {
			result.Message = b.problem.Error()
		} else {
			result = b.svc.Handle(b.ctx, request)
		}
		if b.ctx.Err() == nil {
			b.replies <- servicePacket(id, result)
			win.PostMessage(b.owner, pluginServiceReply, 0, 0)
		}
	}()
	return ""
}

func (b *serviceBridge) Do(ctx context.Context, r connection.WebRequest) connection.WebResponse {
	job := serviceCall{req: r, answer: make(chan connection.WebResponse, 1)}
	select {
	case <-ctx.Done():
		return connection.WebResponse{Kind: "cancel"}
	case b.calls <- job:
	}
	if win.PostMessage(b.owner, pluginServiceCall, 0, 0) == 0 {
		return connection.WebResponse{Kind: "network"}
	}
	select {
	case out := <-job.answer:
		return out
	case <-ctx.Done():
		return connection.WebResponse{Kind: "cancel"}
	}
}

func (b *serviceBridge) dispatch(p *pluginWindow, msg uint32) {
	if b.closing {
		return
	}
	if msg == pluginServiceReply {
		select {
		case reply := <-b.replies:
			b.busy = false
			p.postString(reply)
		default:
		}
		return
	}
	select {
	case job := <-b.calls:
		b.browser.start(job)
		if b.closing {
			win.PostMessage(p.h, win.WM_CLOSE, 0, 0)
		}
	default:
	}
}

func (b *serviceBridge) close() {
	b.closing = true
	b.cancel()
	b.browser.destroy()
}
