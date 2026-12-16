package scheduler

import (
	"database/sql"
	"desktophub/internal/config"
	"desktophub/internal/eventbus"
	"errors"
	"fmt"
	"slices"
	"time"
)

const Date = "2006-01-02"

type Plan struct {
	Time   time.Time
	Source string
}

func (p Plan) Key() string { return p.Time.Format("2006-01-02 15:04") }

type Snapshot struct {
	Next                string
	Source              string
	Dates               map[string]string
	Authorized, Pending bool
	Reminder            string
}
type Engine struct {
	DB             *sql.DB
	Bus            *eventbus.Bus
	Execute        func() error
	Record         func(string, string)
	Dry            bool
	Schedule       config.Schedule
	dates          map[string]string
	done           map[string]bool
	authorized     bool
	last           time.Time
	pending        time.Time
	reminder, seen string
}

func (e *Engine) Load() error {
	e.dates = make(map[string]string)
	e.done = make(map[string]bool)
	rows, err := e.DB.Query("SELECT day,at FROM plans")
	if err != nil {
		return err
	}
	for rows.Next() {
		var day, at string
		if err = rows.Scan(&day, &at); err != nil {
			rows.Close()
			return err
		}
		e.dates[day] = at
	}
	if err = rows.Close(); err != nil {
		return err
	}
	rows, err = e.DB.Query("SELECT slot FROM attempts")
	if err != nil {
		return err
	}
	for rows.Next() {
		var k string
		if err = rows.Scan(&k); err != nil {
			rows.Close()
			return err
		}
		e.done[k] = true
	}
	if err = rows.Close(); err != nil {
		return err
	}
	var n int
	err = e.DB.QueryRow("SELECT count(*) FROM state WHERE name='authorized' AND value='yes'").Scan(&n)
	e.authorized = e.Dry || n == 1
	return err
}
func (e *Engine) Authorize(yes bool) error {
	v := "no"
	if yes {
		v = "yes"
	}
	if _, err := e.DB.Exec("INSERT OR REPLACE INTO state VALUES('authorized',?)", v); err != nil {
		return err
	}
	e.authorized = yes
	e.Record("自动关机授权", v)
	e.Reset()
	return nil
}
func (e *Engine) Reset() {
	e.last = time.Now()
	e.seen = ""
	e.reminder = ""
	e.Bus.Publish("plan", nil)
}
func (e *Engine) For(d time.Time) Plan {
	if !e.Schedule.Enabled {
		return Plan{}
	}
	date := d.Format(Date)
	at, src := e.Schedule.Daily, "每日"
	if weekly := e.Schedule.Weekly[(int(d.Weekday())+6)%7]; weekly != "" {
		at, src = weekly, "每周"
	}
	if v, ok := e.dates[date]; ok {
		at, src = v, "指定日期"
	}
	if at == "" {
		return Plan{}
	}
	t, err := time.ParseInLocation("2006-01-02 15:04", date+" "+at, d.Location())
	if err != nil || t.Format("15:04") != at {
		return Plan{}
	}
	p := Plan{t, src}
	if e.done[p.Key()] {
		return Plan{}
	}
	return p
}
func (e *Engine) Next(now time.Time) Plan {
	if !e.Schedule.Enabled {
		return Plan{}
	}
	for i := 0; i < len(e.dates)+len(e.done)+8; i++ {
		p := e.For(now.AddDate(0, 0, i))
		if p.Time.After(now) {
			return p
		}
	}
	return Plan{}
}
func (e *Engine) State(now time.Time) Snapshot {
	p := e.Next(now)
	s := Snapshot{Authorized: e.authorized, Pending: !e.pending.IsZero(), Source: p.Source, Dates: map[string]string{}, Reminder: e.reminder}
	if !p.Time.IsZero() {
		s.Next = p.Time.Format(time.RFC3339)
	}
	for d, v := range e.dates {
		if d >= now.Format(Date) {
			s.Dates[d] = v
		}
	}
	return s
}

// Set stores a time, an explicit skip (empty), or removes the override ("default").
func (e *Engine) Set(now time.Time, day, at string) error {
	if _, err := time.Parse(Date, day); err != nil || day < now.Format(Date) {
		return errors.New("日期无效或已过期")
	}
	if at != "default" && at != "" {
		if !config.ValidTime(at) {
			return errors.New("时间无效")
		}
		t, err := time.ParseInLocation("2006-01-02 15:04", day+" "+at, now.Location())
		if err != nil || !t.After(now) || t.Format("15:04") != at || e.done[day+" "+at] {
			return errors.New("请指定未来且未执行的时间")
		}
	}
	var err error
	if at == "default" {
		_, err = e.DB.Exec("DELETE FROM plans WHERE day=?", day)
		if err == nil {
			delete(e.dates, day)
		}
	} else {
		_, err = e.DB.Exec("INSERT OR REPLACE INTO plans VALUES(?,?)", day, at)
		if err == nil {
			e.dates[day] = at
		}
	}
	if err != nil {
		return err
	}
	if at == "" {
		at = "跳过"
		e.Bus.Publish("cancel", day)
	}
	e.Record("日期计划", day+" "+at)
	e.Reset()
	return nil
}
func (e *Engine) Delay(now time.Time, minutes int) error {
	if !slices.Contains([]int{15, 30, 60}, minutes) {
		return errors.New("延迟分钟数无效")
	}
	p := e.Next(now)
	if p.Time.IsZero() {
		return errors.New("没有可延迟的计划")
	}
	t := p.Time.Add(time.Duration(minutes) * time.Minute)
	if t.Format(Date) == p.Time.Format(Date) {
		return e.Set(now, t.Format(Date), t.Format("15:04"))
	}
	day, other := p.Time.Format(Date), t.Format(Date)
	if _, ok := e.dates[other]; ok {
		return errors.New("跨天延迟与次日指定计划冲突")
	}
	if _, err := e.DB.Exec("INSERT OR REPLACE INTO plans VALUES(?,''),(?,?)", day, other, t.Format("15:04")); err != nil {
		return err
	}
	e.dates[day] = ""
	e.dates[other] = t.Format("15:04")
	e.Record("跨天延迟", t.Format("2006-01-02 15:04"))
	e.Reset()
	return nil
}

// Tick is serialized with all plan edits. Local wall time is re-evaluated after a time jump.
func (e *Engine) Tick(now time.Time) error {
	last := e.last
	e.last = now
	if !e.pending.IsZero() {
		if now.Sub(e.pending) > 90*time.Second || now.Before(e.pending) {
			e.Cancel("系统仍在运行，关机可能已取消或受阻")
		}
		return nil
	}
	if !e.authorized || !e.Schedule.Enabled {
		return nil
	}
	today := e.For(now)
	delta := now.Unix() - last.Unix()
	continuous := !last.IsZero() && delta >= 0 && delta <= 30
	if continuous && last.Format(Date) != now.Format(Date) {
		p := e.For(last)
		if p.Time.After(last) && !p.Time.After(now) {
			today = p
		}
	}
	if !today.Time.IsZero() && !today.Time.After(now) {
		due := continuous && last.Before(today.Time)
		if !continuous && e.Schedule.CatchUp && now.Format(Date) == today.Time.Format(Date) {
			due = true
		}
		if due {
			k := today.Key()
			res, err := e.DB.Exec("INSERT OR IGNORE INTO attempts VALUES(?,?)", k, now.Unix())
			if err != nil {
				return err
			}
			e.done[k] = true
			n, err := res.RowsAffected()
			if err != nil || n == 0 {
				return err
			}
			e.reminder = ""
			return e.Run(now, k)
		}
	}
	p := e.Next(now)
	if p.Time.IsZero() {
		return nil
	}
	remaining := p.Time.Unix() - now.Unix()
	closest := int64(0)
	for _, v := range e.Schedule.Reminders {
		d := int64(v) * 60
		if remaining <= d && (closest == 0 || closest > d) {
			closest = d
		}
	}
	if closest == 0 {
		e.reminder = ""
		return nil
	}
	k := fmt.Sprintf("%s/%d", p.Key(), closest)
	if e.seen != k {
		e.seen = k
		e.reminder = p.Key()
		e.Bus.Publish("reminder", p.Key())
	}
	return nil
}
func (e *Engine) Run(now time.Time, reason string) error {
	if !e.pending.IsZero() {
		return errors.New("关机请求正在处理")
	}
	e.pending = now
	e.Bus.Publish("shutdown", nil)
	e.Record("准备关机", reason)
	var busy, logFrames, flushed int
	if err := e.DB.QueryRow("PRAGMA wal_checkpoint(FULL)").Scan(&busy, &logFrames, &flushed); err != nil || busy != 0 {
		if err == nil {
			err = errors.New("数据库忙，已停止关机")
		}
		e.Cancel(err.Error())
		return err
	}
	if err := e.Execute(); err != nil {
		e.Cancel(err.Error())
		return err
	}
	if e.Dry {
		e.Record("模拟关机", "未执行系统命令")
		e.pending = time.Time{}
		e.Bus.Publish("resume", nil)
	} else {
		e.Record("关机请求已提交", "等待系统处理")
	}
	return nil
}
func (e *Engine) Cancel(reason string) {
	if e.pending.IsZero() {
		return
	}
	e.pending = time.Time{}
	e.Record("关机未完成", reason)
	e.Bus.Publish("failed", reason)
}
