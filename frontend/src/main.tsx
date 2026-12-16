import { createRoot } from "react-dom/client";
import { useState, useEffect } from "react";
import {
  LayoutDashboard,
  Settings2,
  Activity,
  PanelsTopLeft,
  Monitor,
  ChevronRight,
  X,
  CheckCircle2,
  ScanLine,
  Blocks,
} from "lucide-react";
import { api, host, type State, type Props, useTimeString } from "./api";
import "./style.css";
import { SchedulePage, PowerPage, Next } from "./Power";
import { Index } from "./Index";
import { Capture } from "./Capture";
import { Plugins } from "./Plugins";
import { Database } from "lucide-react";
import { Shortcuts, Recents } from "./Quick";
import { Timer, ShieldCheck, Command } from "lucide-react";

const pages = {
  home: ["概览", LayoutDashboard, Home],
  schedule: ["定时关机", Timer, SchedulePage],
  power: ["会话保活", ShieldCheck, PowerPage],
  shortcuts: ["快捷启动", Command, Shortcuts],
  plugins: ["插件市场", Blocks, Plugins],
  capture: ["截图与录屏", ScanLine, Capture],
  index: ["文件搜索", Database, Index],
  settings: ["通用设置", Settings2, Settings],
  logs: ["日志与诊断", Activity, Logs],
} as const;
function Clock() {
  const [now, set] = useState(new Date());
  useEffect(() => {
    const i = setInterval(() => set(new Date()), 1000);
    return () => clearInterval(i);
  }, []);
  return (
    <div>
      <div className="clock">{useTimeString(now)}</div>
      <div>
        {now.toLocaleDateString("zh-CN", {
          year: "numeric",
          month: "long",
          day: "numeric",
          weekday: "long",
        })}
      </div>
    </div>
  );
}
function Home({ s, go, run }: Props) {
  return (
    <>
      <section className="hero row between">
        <Clock />
        <Next s={s} />
      </section>
      <div className="metrics">
        <section>
          <h3>
            <Database /> {s.files.active}
          </h3>
          <strong>{s.files.status.Count.toLocaleString()} 条</strong>
          <button className="link" onClick={() => go("index")}>
            {s.files.status.State}
            <ChevronRight />
          </button>
        </section>
        <section>
          <h3>
            <ShieldCheck /> 会话保活
          </h3>
          <strong>{s.power}</strong>
          <button className="link" onClick={() => go("power")}>
            管理策略 <ChevronRight />
          </button>
        </section>
        <section>
          <h3>
            <Monitor /> 主进程工作集
          </h3>
          <strong>
            {s.memory ? (s.memory / 1048576).toFixed(1) + " MiB" : "读取失败"}
          </strong>
          <p>不含设置窗口及 WebView2</p>
        </section>
      </div>
      <Recents {...{ s, go, run }} />
      <div className="row between">
        <small>
          {s.quick.scanning
            ? "正在查找应用…"
            : "已发现 " + s.quick.apps + " 个应用入口"}
        </small>
        <button className="link" onClick={() => go("shortcuts")}>
          管理快捷项 <ChevronRight />
        </button>
      </div>
    </>
  );
}
function Settings({ s, run }: Props) {
  return (
    <>
      <section>
        <h3>外观</h3>
        <div className="row">
          {[
            ["system", "跟随系统"],
            ["light", "浅色"],
            ["dark", "深色"],
          ].map(([id, label]) => (
            <button
              key={id}
              className={id === s.cfg.Theme ? "primary" : ""}
              onClick={() => run(api.Theme(id))}
            >
              {label}
            </button>
          ))}
        </div>
      </section>
      <section>
        <h3>登录启动</h3>
        <label>
          <input
            type="checkbox"
            checked={s.autostart}
            disabled={s.dry}
            onChange={(e) =>
              run(api.Startup(e.target.checked), "登录启动已更新")
            }
          />
          登录 Windows 时在托盘启动
        </label>
        <p>
          {s.dry
            ? "模拟模式不会更改 Windows 启动项。"
            : "仅当前用户有效。移动或删除程序前，请先关闭登录启动。"}
        </p>
      </section>
      <section>
        <h3>使用记录</h3>
        <p>
          仅在本机保存成功打开的次数和时间，以及最近打开的文件路径。清除后会保留快捷项和置顶设置。
        </p>
        <button
          onClick={() => {
            if (confirm("清除全部启动使用记录？"))
              run(api.ClearUsage(), "使用记录已清除");
          }}
        >
          清除使用记录
        </button>
      </section>
      <section>
        <h3>迁移与备份</h3>
        <div className="row">
          {[
            ["settings", "导出设置"],
            ["load", "导入设置"],
            ["backup", "备份数据"],
            ["restore", "恢复数据"],
          ].map(([k, v]) => (
            <button key={k} onClick={() => run(api.Transfer(k), v + "完成")}>
              {v}
            </button>
          ))}
        </div>
        <p>
          设置与数据分开保存。数据备份含快捷项、路径、参数、网址、日期计划和使用记录。请妥善保管
          JSON 明文文件。插件和插件数据单独保存在 plugins.db，不含在这份备份中。
        </p>
        <p>
          导入设置会暂停自动关机和保活。恢复数据会替换当前数据并撤销自动关机授权。
        </p>
      </section>
      <section>
        <h3>
          数据目录 · {s.dry ? "模拟环境" : s.portable ? "便携模式" : "标准模式"}
        </h3>
        <code>{s.root}</code>
      </section>
    </>
  );
}
function Logs({ s, run }: Props) {
  const [data, set] = useState<
    { Stamp: string; Event: string; Detail: string }[]
  >([]);
  function refresh() {
    run(api.History().then(set));
  }
  useEffect(refresh, []);
  return (
    <section>
      <div className="row between">
        <h3>最近 100 条活动</h3>
        <button onClick={refresh}>刷新</button>
      </div>
      <p>{s.root}\\hub.log</p>
      {data.map((a, i) => (
        <div className="entry" key={i}>
          <small>{a.Stamp}</small>
          <b>{a.Event}</b>
          <span>{a.Detail}</span>
        </div>
      ))}
    </section>
  );
}
function App() {
  const [s, set] = useState<State>(),
    [page, nav] = useState<keyof typeof pages>("home"),
    [toast, tell] = useState("");
  const go = (id: string) => {
    if (Object.hasOwn(pages, id)) {
      tell("");
      nav(id as keyof typeof pages);
    }
  };
  const fail = (e: unknown) => tell("操作失败 · " + String(e));
  const refresh = () => api.State().then(set).catch(fail);
  const run = (p: Promise<unknown>, message = "") => {
    p.then(() => {
      if (message) tell(message);
      refresh();
    }).catch(fail);
  };
  useEffect(() => {
    host.EventsOn("page", go);
    host.EventsOn("refresh", refresh);
    api.Ready().then(go).catch(fail);
    refresh();
    const timer = setInterval(() => {
      if (!document.hidden) refresh();
    }, 15000);
    return () => clearInterval(timer);
  }, []);
  useEffect(() => {
    if (toast) {
      const i = setTimeout(() => tell(""), 5200);
      return () => clearTimeout(i);
    }
  }, [toast]);
  if (!s) return <p>{toast || "正在打开 Desktop Hub…"}</p>;
  const [title, , View] = pages[page];
  return (
    <div className="app" data-theme={s.cfg.Theme}>
      <aside>
        <div className="brand">
          <span>
            <PanelsTopLeft />
          </span>
          Desktop Hub
        </div>
        {Object.entries(pages).map(([id, [label, Icon]]) => (
          <button
            key={id}
            className={id === page ? "active" : ""}
            onClick={() => go(id)}
          >
            <Icon />
            {label}
          </button>
        ))}
        <footer>
          <CheckCircle2 />
          {s.dry ? "模拟运行" : s.portable ? "便携模式" : "本地运行"}
        </footer>
      </aside>
      <main key={page}>
        {page !== "plugins" && (
          <header>
            <h1>{title}</h1>
            {page === "home" && (
              <button onClick={() => go("schedule")}>
                <Timer />
                管理关机计划
              </button>
            )}
          </header>
        )}
        {s.quick.hotErr && (page === "home" || page === "shortcuts") && (
          <div className="warning row between">
            <span title={s.quick.hotErr}>
              {s.cfg.Hotkey} 注册失败，可能已被占用。仍可从托盘打开快速访问。
            </span>
            {page === "home" && (
              <button onClick={() => go("shortcuts")}>更换快捷键</button>
            )}
          </div>
        )}
        {s.warning && <div className="warning">{s.warning}</div>}
        <View {...{ s, go, run }} />
      </main>
      {toast && (
        <button className="toast" onClick={() => tell("")}>
          {toast}
          <X />
        </button>
      )}
    </div>
  );
}
createRoot(document.getElementById("root")!).render(<App />);
