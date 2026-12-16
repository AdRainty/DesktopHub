import { useEffect, useState } from "react";
import { Timer, Power, ShieldCheck } from "lucide-react";
import { api, type Props, type State } from "./api";
function today() {
  const d = new Date();
  return [
    d.getFullYear(),
    String(d.getMonth() + 1).padStart(2, "0"),
    String(d.getDate()).padStart(2, "0"),
  ].join("-");
}
export function Next({ s }: { s: State }) {
  const [now, set] = useState(Date.now());
  useEffect(() => {
    const i = setInterval(() => set(Date.now()), 1000);
    return () => clearInterval(i);
  }, []);
  const p = s.plan,
    d = new Date(p.Next),
    left = Math.max(0, Math.ceil((+d - now) / 1000));
  const countdown = [
    Math.floor(left / 3600),
    Math.floor(left / 60) % 60,
    left % 60,
  ]
    .map((v) => String(v).padStart(2, "0"))
    .join(":");
  return (
    <div className="next">
      <span>
        {p.Pending
          ? "系统正在处理"
          : p.Next
            ? "下次关机 · " + p.Source
            : "自动关机已暂停"}
      </span>
      {p.Next && (
        <>
          <b>
            {d.toLocaleString("zh-CN", {
              month: "numeric",
              day: "numeric",
              hour: "2-digit",
              minute: "2-digit",
              hour12: false,
            })}
          </b>
          <span>
            剩余 {countdown}
            {!p.Authorized && " · 待授权"}
          </span>
        </>
      )}
    </div>
  );
}
export function SchedulePage({ s, run }: Props) {
  const [c, set] = useState(s.cfg.Schedule),
    [day, date] = useState(today),
    [at, time] = useState("21:30"),
    [mins, edit] = useState(c.Reminders?.join(",") || "");
  const plan = (action: string, d = "", v = "", n = 0) =>
    run(api.Plan(action, d, v, n), "已处理计划");
  const p = s.plan;
  return (
    <>
      {p.Reminder && (
        <div className="warning">
          关机提醒 · {p.Reminder} 即将关机，请保存工作。
          <button onClick={() => plan("set", p.Reminder.slice(0, 10), "")}>
            取消这次关机
          </button>
        </div>
      )}
      <section>
        <div className="row between">
          <Next s={s} />
          <div className="row">
            {!s.dry && (
              <button
                className={p.Authorized ? "" : "primary"}
                onClick={() => plan(p.Authorized ? "revoke" : "authorize")}
              >
                <ShieldCheck />
                {p.Authorized ? "撤销授权" : "授权实际关机"}
              </button>
            )}
            <button
              className="danger"
              disabled={p.Pending}
              onClick={() => plan("now")}
            >
              <Power />
              {s.dry ? "模拟立即关机" : "立即关机"}
            </button>
          </div>
        </div>
        <div className="row mt-4">
          <button onClick={() => plan("skip")}>跳过今天</button>
          {[15, 30, 60].map((n) => (
            <button
              key={n}
              disabled={!p.Next}
              onClick={() => plan("delay", "", "", n)}
            >
              延迟 {n} 分钟
            </button>
          ))}
        </div>
      </section>
      <section>
        <h3>
          <Timer />
          临时计划
        </h3>
        <div className="row">
          <input
            type="date"
            min={today()}
            value={day}
            onChange={(e) => date(e.target.value)}
          />
          <input
            type="time"
            value={at}
            onChange={(e) => time(e.target.value)}
          />
          <button disabled={!at || !day} onClick={() => plan("set", day, at)}>
            设置{day === today() ? "今天" : "指定日"}
          </button>
        </div>
        {Object.entries(p.Dates)
          .sort()
          .map(([d, v]) => (
            <div key={d} className="row between mt-2">
              {d} · {v || "跳过"}
              <button
                className="link"
                onClick={() => plan("set", d, "default")}
              >
                恢复常规计划
              </button>
            </div>
          ))}
      </section>
      <section>
        <h3>常规计划</h3>
        <div className="row">
          <label>
            <input
              type="checkbox"
              checked={c.Enabled}
              onChange={(e) => set({ ...c, Enabled: e.target.checked })}
            />
            启用自动关机
          </label>
          <label>
            每日{" "}
            <input
              type="time"
              value={c.Daily}
              onChange={(e) => set({ ...c, Daily: e.target.value })}
            />
          </label>
        </div>
        <p className="mt-4">每周覆盖 · 留空沿用每日时间，指定日期优先</p>
        <div className="row">
          {Array.from("一二三四五六日").map((d, i) => (
            <label key={d}>
              周{d}
              <input
                type="time"
                value={c.Weekly[i]}
                onChange={(e) =>
                  set({
                    ...c,
                    Weekly: c.Weekly.map((v, j) =>
                      i === j ? e.target.value : v,
                    ),
                  })
                }
              />
            </label>
          ))}
        </div>
        <label className="my-4">
          提前提醒（分钟）
          <input
            value={mins}
            placeholder="逗号分隔，留空关闭"
            onChange={(e) => edit(e.target.value)}
          />
        </label>
        <label>
          <input
            type="checkbox"
            checked={c.CatchUp}
            onChange={(e) => set({ ...c, CatchUp: e.target.checked })}
          />
          重启或唤醒时补执行当天已错过的关机
        </label>
        <button
          disabled={!c.Daily}
          className="primary mt-4"
          onClick={() =>
            run(
              api.Schedule({
                ...c,
                Reminders: mins
                  .split(/[,， ]+/)
                  .filter(Boolean)
                  .map(Number),
              }),
              "已保存常规计划",
            )
          }
        >
          保存常规计划
        </button>
      </section>
    </>
  );
}
export function PowerPage({ s, run }: Props) {
  const [v, set] = useState(s.cfg.Power);
  useEffect(
    () => set(s.cfg.Power),
    [s.cfg.Power.Enabled, s.cfg.Power.Interval, s.cfg.Power.Mode],
  );
  return (
    <>
      <section>
        <h3>会话状态</h3>
        <strong>{s.power}</strong>
        <p>{s.idle < 0 ? "无法检测空闲时间" : "用户空闲 " + s.idle + " 秒"}</p>
      </section>
      <section>
        <h3>保活策略</h3>
        <label>
          <input
            type="checkbox"
            checked={v.Enabled}
            onChange={(e) => set({ ...v, Enabled: e.target.checked })}
          />
          启用会话保活
        </label>
        <div className="row my-4">
          <select
            value={v.Mode}
            onChange={(e) => set({ ...v, Mode: e.target.value })}
          >
            <option value="auto">自动选择 · 仅电源 API</option>
            <option value="system">系统电源请求</option>
            <option value="input">授权模拟输入</option>
          </select>
          <label>
            空闲及输入间隔（秒）
            <input
              className="w-24"
              type="number"
              min={15}
              max={3600}
              value={v.Interval}
              onChange={(e) => set({ ...v, Interval: Number(e.target.value) })}
            />
          </label>
        </div>
        <p>
          电源模式持续请求系统保持唤醒。模拟输入仅在已授权且空闲时发送零位移鼠标事件，可能被系统忽略。锁定、断开和关机期间暂停。
        </p>
        <p>
          云平台可能在服务端执行强制回收或锁屏，客户端无法保证阻止。请遵守管理员策略。
        </p>
        <button
          className="primary mt-4"
          onClick={() => run(api.Power(v), "已保存保活设置")}
        >
          保存设置
        </button>
      </section>
    </>
  );
}
