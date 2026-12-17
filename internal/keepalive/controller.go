package keepalive

import (
	"desktophub/internal/config"
	"desktophub/internal/eventbus"
	"fmt"
	"time"
)

type Session struct {
	Active        bool
	State, Detail string
}

type SessionEvent struct {
	Detail, Pause string
	Refresh       bool
}

type PulseResult struct {
	Before    time.Duration
	Sampled   bool
	Skipped   string
	Simulated bool
}

type PowerRequest struct {
	Label, Detail string
	Release       func() error
}

type Driver interface {
	Session() (Session, error)
	Idle() (time.Duration, error)
	Request(auto bool) (PowerRequest, error)
	Pulse(config.Power) (PulseResult, error)
}

type Entry struct{ Event, Detail string }

// Counts refer to this process only. Accepted input is not evidence of an
// active remote session or a reset of any platform-specific idle timer.
type Stats struct {
	Sent, Failed, Skipped, Simulated int
	LastAt, Last                     string
	LogCount                         uint64
}

type Controller struct {
	Driver                      Driver
	Bus                         *eventbus.Bus
	Config                      config.Power
	release                     func() error
	suspended, sleeping, ending bool
	sessionPause                string
	last, next                  time.Time
	Status                      string
	Stats                       Stats
	previous                    string
}

func (c *Controller) Connect() {
	c.Bus.On("shutdown", func(any) { c.suspended = true; c.Stop("关机中，已暂停保活") })
	for _, k := range []string{"resume", "failed"} {
		c.Bus.On(k, func(any) { c.suspended = false; c.Sync(time.Now()) })
	}
	c.Bus.On("session", func(v any) {
		e := v.(SessionEvent)
		if c.Config.Enabled {
			c.log("保活会话", e.Detail)
		}
		if e.Pause != "" {
			c.sessionPause = e.Pause
			if c.Config.Enabled {
				c.Stop(e.Pause)
			}
		} else if e.Refresh {
			c.sessionPause = ""
			c.Sync(time.Now())
		}
	})
}

// An OS shutdown, sleep and our own scheduler can overlap. A wake-up must
// not re-enable input while another suspension is still in effect.
func (c *Controller) Sleep(on bool) {
	c.sleeping = on
	if on {
		if c.Config.Enabled {
			c.Stop("系统挂起")
		}
	} else {
		c.Sync(time.Now())
	}
}

func (c *Controller) EndSession(on bool, detail string) {
	c.ending = on
	if c.Config.Enabled {
		c.log("保活会话", detail)
	}
	if on {
		c.Stop("会话结束")
	} else {
		c.Sync(time.Now())
	}
}

func (c *Controller) log(event, detail string) {
	c.Stats.LogCount++
	c.Bus.Publish("keepalive", Entry{event, detail})
}

func (c *Controller) status(label, detail string) {
	if label != c.Status || detail != c.previous {
		c.Status, c.previous = label, detail
		c.log("保活", detail)
	}
}

func (c *Controller) Stop(reason string) {
	c.stop(reason, reason)
}

func (c *Controller) stop(label, detail string) {
	c.next = time.Time{}
	if c.release != nil {
		err := c.release()
		c.release = nil
		if err != nil {
			c.log("保活", "释放电源请求失败 · "+err.Error())
		} else {
			c.log("保活", "已释放电源请求 · "+label)
		}
	}
	c.status(label, detail)
}

func describe(p config.Power) string {
	switch p.Mode {
	case "scroll":
		if p.RestoreScrollLock {
			return "Scroll Lock（连按两次）"
		}
		return "Scroll Lock"
	case "input":
		return "零位移鼠标"
	case "system":
		return "系统电源请求"
	}
	return "自动选择电源 API"
}

func (c *Controller) Configure(p config.Power) {
	if p != c.Config {
		if c.release != nil {
			c.Stop("切换保活策略")
		}
		c.Config = p
		c.last, c.next = time.Time{}, time.Time{}
		info := "停用"
		if p.Enabled {
			info = "启用"
		}
		info += " · " + describe(p)
		if p.Input() {
			info += fmt.Sprintf(" · 间隔 %d 秒", int(p.Delay()/time.Second))
		}
		c.log("保活配置", info)
	}
	c.Sync(time.Now())
}

// Recheck the session regularly, but do not round custom intervals up to
// multiples of the regular 15-second tick.
func (c *Controller) NextCheck(now time.Time) time.Duration {
	const normal = 15 * time.Second
	if c.next.IsZero() {
		return normal
	}
	return max(50*time.Millisecond, min(normal, c.next.Sub(now)))
}

func (c *Controller) Sync(now time.Time) {
	c.next = time.Time{}
	if c.suspended || c.sleeping || c.ending {
		return
	}
	if !c.Config.Enabled {
		c.Stop("未开启")
		return
	}
	// After an explicit lock/disconnect notification, WTS queries may
	// briefly return the previous desktop. Wait for a positive notification
	// and then still require a fresh, unlocked session below.
	if c.sessionPause != "" {
		c.Stop(c.sessionPause)
		return
	}
	session, err := c.Driver.Session()
	if err != nil {
		c.stop("会话查询失败", "会话查询失败 · "+err.Error())
		return
	}
	if !session.Active {
		c.stop(session.State, session.Detail)
		return
	}
	if !c.Config.Input() {
		if c.release == nil {
			request, err := c.Driver.Request(c.Config.Mode == "auto")
			if err != nil {
				c.status("电源请求失败", "电源请求失败 · "+err.Error())
				return
			}
			c.release = request.Release
			detail := describe(c.Config) + " · " + request.Label
			if request.Detail != "" {
				detail += " · " + request.Detail
			}
			c.status(request.Label, detail)
		}
		return
	}
	interval := c.Config.Delay()
	if !c.last.IsZero() && now.Sub(c.last) >= 0 && now.Sub(c.last) < interval {
		c.next = c.last.Add(interval)
		return
	}
	idle, err := c.Driver.Idle()
	if err != nil {
		c.status("读取空闲时间失败", "读取空闲时间失败 · "+err.Error())
		return
	}
	if idle < interval {
		c.next = now.Add(interval - idle)
		c.status("等待用户空闲", fmt.Sprintf("%s · 等待连续空闲 %d 秒", describe(c.Config), int(interval/time.Second)))
		return
	}
	c.last, c.next = now, now.Add(interval)
	result, err := c.Driver.Pulse(c.Config)
	if result.Sampled {
		idle = result.Before
	}
	c.recordPulse(now, idle, result, err)
}

func (c *Controller) recordPulse(now time.Time, before time.Duration, result PulseResult, err error) {
	mode := describe(c.Config)
	sample := "发送前空闲"
	if result.Skipped != "" || result.Simulated || err != nil {
		sample = "检查时空闲"
	}
	prefix := fmt.Sprintf("%s · 间隔 %d 秒 · %s %d 秒", mode, int(c.Config.Delay()/time.Second), sample, int(before/time.Second))
	var status, outcome string
	switch {
	case err != nil:
		c.Stats.Failed++
		status, outcome = "模拟输入失败", "失败 · "+err.Error()
	case result.Skipped != "":
		c.Stats.Skipped++
		status, outcome = "已跳过模拟输入", "跳过 · "+result.Skipped
	case result.Simulated:
		c.Stats.Simulated++
		status, outcome = "演练完成", "演练完成，未发送输入"
	default:
		c.Stats.Sent++
		status, outcome = "已发送 "+mode, "Windows 已接收"
		// This is an observation only. A concurrent real input or asynchronous
		// processing by Windows may affect the immediate sample.
		if after, err := c.Driver.Idle(); err == nil {
			outcome += fmt.Sprintf(" · 发送后即时空闲 %d 毫秒", after.Milliseconds())
		} else {
			outcome += " · 发送后采样失败 · " + err.Error()
		}
	}
	c.Status, c.previous = status, ""
	c.Stats.LastAt = now.Format("2006-01-02 15:04:05")
	c.Stats.Last = prefix + " · " + outcome
	// Log every attempt, even when the visible status did not change.
	c.log("保活输入", c.Stats.Last)
}
