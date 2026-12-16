package keepalive

import (
	"desktophub/internal/config"
	"desktophub/internal/eventbus"
	"time"
)

type Driver interface {
	Active() bool
	Idle() (time.Duration, error)
	Request(auto bool) (func(), string, error)
	Pulse() error
}
type Controller struct {
	Driver    Driver
	Bus       *eventbus.Bus
	Config    config.Power
	release   func()
	suspended bool
	last      time.Time
	Status    string
}

func (c *Controller) Connect() {
	c.Bus.On("shutdown", func(any) { c.suspended = true; c.Stop("关机中，已释放电源请求") })
	for _, k := range []string{"resume", "failed"} {
		c.Bus.On(k, func(any) { c.suspended = false; c.Sync(time.Now()) })
	}
	c.Bus.On("session", func(v any) {
		if v.(bool) {
			c.Sync(time.Now())
		} else {
			c.Stop("会话不可用")
		}
	})
}
func (c *Controller) status(v string) {
	if v != c.Status {
		c.Status = v
		c.Bus.Publish("keepalive", v)
	}
}
func (c *Controller) Stop(reason string) {
	if c.release != nil {
		c.release()
		c.release = nil
	}
	c.status(reason)
}
func (c *Controller) Configure(p config.Power) {
	if p != c.Config {
		c.Stop("重新配置")
		c.Config = p
		c.last = time.Time{}
	}
	c.Sync(time.Now())
}
func (c *Controller) Sync(now time.Time) {
	if c.suspended {
		return
	}
	if !c.Config.Enabled {
		c.Stop("未开启")
		return
	}
	if !c.Driver.Active() {
		c.Stop("会话锁定或断开")
		return
	}
	if c.Config.Mode != "input" {
		if c.release == nil {
			fn, label, err := c.Driver.Request(c.Config.Mode == "auto")
			if err != nil {
				c.status("电源请求失败 · " + err.Error())
				return
			}
			c.release = fn
			c.status(label)
		}
		return
	}
	interval := time.Duration(c.Config.Interval) * time.Second
	if !c.last.IsZero() && now.Sub(c.last) >= 0 && now.Sub(c.last) < interval {
		return
	}
	idle, err := c.Driver.Idle()
	if err != nil {
		c.status("读取空闲时间失败")
		return
	}
	if idle < interval {
		c.status("等待用户空闲")
		return
	}
	c.last = now
	if err = c.Driver.Pulse(); err != nil {
		c.status("模拟输入失败 · " + err.Error())
		return
	}
	c.status("已发送零位移输入")
}
