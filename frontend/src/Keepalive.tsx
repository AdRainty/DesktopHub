import { useEffect, useState } from "react";
import {
  Activity,
  ChevronRight,
  Download,
  History,
  RefreshCw,
  Settings2,
  ShieldCheck,
} from "lucide-react";
import { api, type Props } from "./api";
import "./keepalive.css";

function duration(seconds: number) {
  const minutes = Math.floor(seconds / 60),
    rest = seconds % 60;
  if (!minutes) return rest + " 秒";
  return minutes + " 分钟" + (rest ? " " + rest + " 秒" : "");
}
const valid = (n: number) => Number.isInteger(n) && n >= 15 && n <= 3600;
export function PowerPage({ s, run, go }: Props) {
  const cfg = s.cfg.Power,
    stats = s.powerStats;
  const [v, set] = useState(cfg);
  const [saving, setSaving] = useState(false);
  useEffect(
    () => set(cfg),
    [
      cfg.Enabled,
      cfg.Mode,
      cfg.Interval,
      cfg.ScrollInterval,
      cfg.RestoreScrollLock,
    ],
  );
  const keyboard = v.Mode === "scroll",
    custom = keyboard || v.Mode === "input";
  const field = keyboard ? "ScrollInterval" : "Interval";
  const seconds = v[field];
  function save() {
    if (saving || (custom && !valid(seconds))) return;
    setSaving(true);
    run(
      api.Power(v).finally(() => setSaving(false)),
      "已保存保活设置",
    );
  }
  return (
    <>
      <section className="power-live">
        <div className="row between">
          <h3>
            <Activity />
            会话状态
          </h3>
          <button className="link" onClick={() => go("logs", "keepalive")}>
            查看保活日志
            <ChevronRight />
          </button>
        </div>
        <div className="row between power-summary">
          <div>
            <strong>{s.power}</strong>
            <p>
              {s.idle < 0 ? "空闲时间不可用" : "当前空闲 " + duration(s.idle)}
            </p>
          </div>
          <div>
            <small>本次运行 · 模拟输入</small>
            <div className="power-counts">
              <span>
                {s.dry ? "演练" : "已发送"}{" "}
                <b>{s.dry ? stats.Simulated : stats.Sent}</b>
              </span>
              <span>
                跳过 <b>{stats.Skipped}</b>
              </span>
              <span>
                失败 <b>{stats.Failed}</b>
              </span>
            </div>
          </div>
        </div>
        {stats.LastAt && (
          <p className="power-last">
            {stats.LastAt}　{stats.Last}
          </p>
        )}
      </section>
      <section className="power-settings">
        <div className="row between">
          <h3>
            <Settings2 />
            保活策略
          </h3>
          <label>
            <input
              type="checkbox"
              checked={v.Enabled}
              onChange={(e) => set({ ...v, Enabled: e.target.checked })}
            />
            启用会话保活
          </label>
        </div>
        <div className="power-fields">
          <label>
            保活方式
            <select
              value={v.Mode}
              onChange={(e) =>
                set({
                  ...v,
                  [field]: valid(seconds) ? seconds : cfg[field],
                  Mode: e.target.value,
                })
              }
            >
              <option value="auto">自动选择 · 仅电源 API</option>
              <option value="system">系统电源请求</option>
              <option value="input">授权模拟输入 · 零位移鼠标</option>
              <option value="scroll">授权模拟输入 · Scroll Lock</option>
            </select>
          </label>
          {custom && (
            <div>
              <label htmlFor="pulse-interval">空闲及输入间隔（秒）</label>
              <div className="row">
                <input
                  id="pulse-interval"
                  type="number"
                  min={15}
                  max={3600}
                  step={1}
                  value={seconds || ""}
                  aria-invalid={!valid(seconds)}
                  onChange={(e) =>
                    set({ ...v, [field]: Number(e.target.value) })
                  }
                />
                {valid(seconds) && <small>{duration(seconds)}</small>}
              </div>
            </div>
          )}
        </div>
        {custom && !valid(seconds) && (
          <p role="alert" className="warning">
            请输入 15 至 3600 之间的整数秒数。
          </p>
        )}
        {keyboard && (
          <label className="power-restore">
            <input
              type="checkbox"
              checked={v.RestoreScrollLock}
              onChange={(e) =>
                set({ ...v, RestoreScrollLock: e.target.checked })
              }
            />
            再按一次，恢复 Scroll Lock 原状态
          </label>
        )}
        {keyboard && (
          <p>
            {v.RestoreScrollLock
              ? "每次连续按下并释放两次，前台程序可能收到两次按键。"
              : "每次按下并释放一次，会切换滚动锁定，可能改变 Excel 方向键的行为。"}
          </p>
        )}
        {custom ? (
          <p>
            仅限获授权的会话。连续空闲达到设定间隔才发送，操作电脑时会推迟。
            {!keyboard && "零位移鼠标事件可能被系统忽略。"}
          </p>
        ) : (
          <p>
            请求 Windows 保持系统唤醒。
            {v.Mode === "auto"
              ? "系统请求失败后会尝试线程电源请求。"
              : "仅使用系统电源请求。"}
            不会发送键鼠事件。
          </p>
        )}
        <p>锁屏、断开或关机期间暂停。云平台的锁屏和关机策略仍然有效。</p>
        <div className="row power-save">
          <button
            className="primary"
            disabled={saving || (custom && !valid(seconds))}
            onClick={save}
          >
            {saving ? "正在保存…" : "保存设置"}
          </button>
          {keyboard && seconds !== 240 && (
            <button
              className="link"
              onClick={() => set({ ...v, ScrollInterval: 240 })}
            >
              恢复默认 4 分钟
            </button>
          )}
          {s.dry && <small>模拟模式不发送真实输入</small>}
        </div>
      </section>
    </>
  );
}

type Row = { Stamp: string; Event: string; Detail: string };
type Shutdown = { Stamp: string; Process: string; Kind: string; Code: string };
const tabs = {
  all: "最近活动",
  power: "保活日志",
  shutdown: "关机来源",
} as const;
type Tab = keyof typeof tabs;
async function readRows(tab: Tab): Promise<Row[]> {
  if (tab === "power") return api.PowerHistory();
  if (tab === "all") return api.History();
  const list: Shutdown[] = await api.ShutdownHistory();
  return list.map((x) => ({
    Stamp: x.Stamp,
    Event: x.Kind,
    Detail: x.Process + " · 原因码 " + x.Code,
  }));
}

export function Logs({ s, run, startInPowerLog }: Props) {
  const [tab, setTab] = useState<Tab>(startInPowerLog ? "power" : "all");
  const [rows, set] = useState<Row[]>();
  const [error, fail] = useState("");
  const [refresh, reload] = useState(0);
  const [exporting, setExporting] = useState(false);
  const watch = tab === "power" ? s.powerStats.LogCount : 0;
  useEffect(() => {
    let current = true;
    fail("");
    readRows(tab)
      .then((data) => {
        if (current) set(data);
      })
      .catch((reason) => {
        if (current) {
          set([]);
          fail(String(reason));
        }
      });
    return () => {
      current = false;
    };
  }, [tab, refresh, watch]);
  return (
    <section className="hub-logs">
      <div className="row between log-actions">
        <div className="log-views" role="group" aria-label="日志类别">
          {(Object.keys(tabs) as Tab[]).map((id) => (
            <button
              key={id}
              aria-pressed={tab === id}
              onClick={() => {
                if (tab !== id) {
                  setTab(id);
                  set(undefined);
                  fail("");
                }
              }}
            >
              {tabs[id]}
            </button>
          ))}
        </div>
        <div className="row">
          {tab === "power" && (
            <button
              title="仅导出保活设置、运行统计和最近 100 条保活记录"
              disabled={exporting}
              onClick={() => {
                setExporting(true);
                run(
                  api.Transfer("keepalive").finally(() => setExporting(false)),
                  "保活诊断已导出",
                );
              }}
            >
              <Download />
              导出诊断
            </button>
          )}
          <button
            onClick={() => {
              set(undefined);
              reload((n) => n + 1);
            }}
          >
            <RefreshCw />
            刷新
          </button>
        </div>
      </div>
      {tab === "all" && <p>最近 100 条活动 · {s.root}\hub.log</p>}
      {tab === "power" && (
        <p>
          <ShieldCheck />
          最近 100 条保活记录。即时空闲时间来自 Windows，云平台可能单独计时。
        </p>
      )}
      {tab === "shutdown" && (
        <p>
          <History />
          只读查询最近 5 条 Windows 系统事件
          1074。显示发起请求的进程，无法确认关机是否完成。
        </p>
      )}
      {error ? (
        <p className="warning" role="alert">
          {error}
        </p>
      ) : !rows ? (
        <p>正在读取…</p>
      ) : rows.length === 0 ? (
        <p className="log-empty">
          {tab === "shutdown" ? "系统日志中没有找到关机请求" : "暂无相关记录"}
        </p>
      ) : (
        rows.map((row, i) => (
          <div className="entry" key={i}>
            <small>{row.Stamp}</small>
            <b>{row.Event}</b>
            <span>{row.Detail}</span>
          </div>
        ))
      )}
    </section>
  );
}
