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
  if (s.loading.power) return <div className="next">正在读取关机计划…</div>;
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
