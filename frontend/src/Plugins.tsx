import { useEffect, useRef, useState, type ReactNode } from "react";
import {
  ArrowUpFromLine,
  BadgeCheck,
  Blocks,
  Globe2,
  ChartNoAxesColumn,
  ChevronRight,
  Clock3,
  Download,
  FolderOpen,
  FileArchive,
  FileText,
  LoaderCircle,
  Palette,
  Power,
  Search,
  SquareArrowOutUpRight,
  StickyNote,
  Timer,
  Trash2,
  X,
} from "lucide-react";
import { api, host } from "./api";
import "./plugins.css";

type Entry = {
  id: string;
  name: string;
  author: string;
  category: string;
  description: string;
  width: number;
  height: number;
  version: string;
  apiVersion: number;
  sha256: string;
  source: "builtin" | "local";
  installed: boolean;
  enabled: boolean;
  running: boolean;
  stopping: boolean;
  update?: string;
  issue?: string;
  previous?: string;
  connection?: {
    tokenHeader: string;
    routes: { name: string; method: string; channel: string; path: string }[];
  };
};
type View = "builtin" | "installed" | "running";
type Popup =
  | { kind: "choose" }
  | { kind: "review"; entry: Entry }
  | { kind: "details" | "remove"; id: string };
const symbols: Record<string, typeof Clock3> = {
  "hub.clock": Clock3,
  "hub.color": Palette,
  "hub.focus": Timer,
  "hub.note": StickyNote,
  "hub.progress": ChartNoAxesColumn,
  "hub.text": FileText,
};

function Badge({ entry }: { entry: Entry }) {
  const Icon =
    entry.source === "builtin"
      ? symbols[entry.id] || Blocks
      : entry.connection
        ? Globe2
        : Blocks;
  return (
    <span
      className="plugin-icon"
      data-art={
        entry.source === "builtin"
          ? entry.id
          : entry.connection
            ? "connection"
            : "local"
      }
    >
      <Icon strokeWidth={1.9} />
    </span>
  );
}

function Overlay({
  title,
  children,
  dismiss,
  busy,
}: {
  title: string;
  children: ReactNode;
  dismiss: () => void;
  busy: boolean;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const d = ref.current!;
    d.showModal();
    return () => d.close();
  }, []);
  return (
    <dialog
      className="plugin-dialog"
      aria-labelledby="plugin-title"
      ref={ref}
      onCancel={(e) => {
        e.preventDefault();
        if (!busy) dismiss();
      }}
      onClick={(e) => {
        if (e.target === e.currentTarget && !busy) dismiss();
      }}
    >
      <div className="plugin-dialog-inner">
        <div className="row between">
          <h2 id="plugin-title">{title}</h2>
          <button
            aria-label="关闭"
            className="plugin-clear"
            disabled={busy}
            onClick={dismiss}
          >
            <X />
          </button>
        </div>
        {children}
      </div>
    </dialog>
  );
}

function Metadata({
  entry: e,
  review = false,
}: {
  entry: Entry;
  review?: boolean;
}) {
  return (
    <>
      <div className="plugin-id">
        <Badge entry={e} />
        <div>
          <h3>{e.name}</h3>
          <small>
            {e.author} · {e.category}
          </small>
        </div>
      </div>
      <p className="plugin-description">{e.description}</p>
      <dl>
        <dt>来源</dt>
        <dd>{e.source === "builtin" ? "内置目录" : "本地导入"}</dd>
        <dt>版本</dt>
        <dd>
          {e.previous && "v" + e.previous + " → "}v{e.version}
        </dd>
        <dt>插件 ID</dt>
        <dd>{e.id}</dd>
        <dt>窗口尺寸</dt>
        <dd>
          {e.width} × {e.height}
        </dd>
      </dl>
      {e.source === "local" && (
        <details>
          <summary>查看内容校验值 · SHA-256</summary>
          <code>{e.sha256}</code>
        </details>
      )}
      {e.connection && (
        <>
          <div className="plugin-notice">
            授权后，插件可通过 API 令牌和独立网页登录会话读写所选站点。
          </div>
          <details className="plugin-routes">
            <summary>查看申请的 {e.connection.routes.length} 个接口</summary>
            <div className="plugin-route-list">
              {e.connection.routes.map((r) => (
                <div className="plugin-route" key={r.name}>
                  <span>{r.channel === "web" ? "网页登录" : "API"}</span>
                  <b>{r.method}</b>
                  <code>{r.path}</code>
                </div>
              ))}
            </div>
          </details>
        </>
      )}
      {review ? (
        <div className={e.connection ? "plugin-trust" : "plugin-notice"}>
          {e.previous && e.connection
            ? "更新保留窗口位置。首次启用新版时，可确认沿用原配置、已保存的令牌和网页登录会话。"
            : e.previous
              ? "新版会替换已安装的代码，保留原有数据和窗口位置。"
              : "安装只会在本机保存插件副本。"}
          启用后会运行包内脚本，作者信息由插件自行声明，请只安装信任的内容。
        </div>
      ) : (
        <p>
          启用后会显示独立的桌面窗口，下次启动 Desktop Hub
          时自动恢复。拖动标题栏可移动窗口，滑块调节背景透明度，关闭窗口即停用。
        </p>
      )}
    </>
  );
}

export function Plugins() {
  const [items, setItems] = useState<Entry[]>([]);
  const [view, setView] = useState<View>("builtin");
  const [category, filter] = useState("");
  const [q, setQ] = useState("");
  const [popup, setPopup] = useState<Popup>();
  const [busy, setBusy] = useState("");
  const [problem, setProblem] = useState("");
  const [loading, setLoading] = useState(true);
  const [notice, setNotice] = useState("");
  const serial = useRef(0);

  async function reload() {
    const n = ++serial.current;
    try {
      const list = await api.Plugins();
      if (n === serial.current) {
        setItems(list);
        setLoading(false);
      }
    } catch (e) {
      if (n === serial.current) {
        setProblem(String(e));
        setLoading(false);
      }
    }
  }
  useEffect(() => {
    const cancel = host.EventsOn("plugins", reload);
    reload();
    return () => {
      serial.current++;
      cancel();
    };
  }, []);
  useEffect(() => {
    if (!notice) return;
    const timer = window.setTimeout(() => setNotice(""), 3000);
    return () => clearTimeout(timer);
  }, [notice]);
  const installed = items.filter((i) => i.installed);
  const running = installed.filter((i) => i.running);
  const base =
    view === "builtin"
      ? items.filter((i) => i.source === "builtin")
      : view === "installed"
        ? installed
        : running;
  const categories = Array.from(new Set(base.map((e) => e.category)));
  const selected = categories.includes(category) ? category : "";
  const visible = base.filter(
    (i) =>
      (!selected || i.category === selected) &&
      [i.id, i.name, i.author, i.category, i.description]
        .join(" ")
        .toLowerCase()
        .includes(q.trim().toLowerCase()),
  );
  const entry =
    popup?.kind === "review"
      ? popup.entry
      : popup && "id" in popup
        ? items.find((i) => i.id === popup.id)
        : undefined;
  function show(next?: Popup) {
    setProblem("");
    setPopup(next);
    setNotice("");
  }
  function dismiss() {
    if (popup?.kind === "review")
      api.PluginAction("discard", popup.entry.sha256).catch(() => {});
    show();
  }
  function change(next: View) {
    setView(next);
    filter("");
    setQ("");
    setProblem("");
  }
  async function pick(folder: boolean) {
    setBusy("pick");
    setProblem("");
    try {
      const result = await api.PickPlugin(folder);
      if (result)
        show({ kind: "review", entry: { ...result, source: "local" } });
    } catch (e) {
      setProblem(String(e));
    } finally {
      setBusy("");
    }
  }
  async function act(op: string, e: Entry) {
    if (busy) return;
    setProblem("");
    setBusy(e.id);
    const n = ++serial.current;
    try {
      const list = await api.PluginAction(
        op,
        op === "import" ? e.sha256 : e.id,
      );
      if (n === serial.current) setItems(list);
      if (op === "import") {
        change("installed");
        show();
        setNotice(
          e.name + (e.previous ? " 已更新" : " 已导入，点击「启用」开始使用"),
        );
      }
      if (op === "install") {
        show();
        setNotice(
          e.name + (e.update ? " 已更新" : " 已安装，点击「启用」开始使用"),
        );
      }
      if (op === "remove") {
        show();
        setNotice(e.name + " 已卸载");
      }
      if (op === "enable" || op === "show") {
        show();
      }
    } catch (err) {
      setProblem(String(err));
      reload();
    } finally {
      setBusy("");
    }
  }
  function controls(e: Entry) {
    const disabled = !!busy || e.stopping;
    if (e.stopping)
      return (
        <button disabled className="plugin-action">
          正在停用
        </button>
      );
    if (!e.installed || !e.enabled)
      return (
        <>
          {(!e.installed || e.update) && (
            <button
              disabled={disabled}
              className="plugin-action get"
              onClick={() => act("install", e)}
            >
              <Download />
              {e.update ? "更新" : "安装"}
            </button>
          )}
          {e.installed && (
            <button
              disabled={disabled}
              className="plugin-action primary"
              onClick={() => act("enable", e)}
            >
              <Power />
              启用
            </button>
          )}
        </>
      );
    return (
      <>
        {e.running && (
          <button
            disabled={disabled}
            className="plugin-action get"
            onClick={() => act("show", e)}
          >
            <SquareArrowOutUpRight />
            显示
          </button>
        )}
        <button
          disabled={disabled}
          className="plugin-action"
          onClick={() => act("disable", e)}
        >
          停用
        </button>
      </>
    );
  }
  const error = problem && (
    <div className="plugin-error row between" role="alert">
      <span>{problem}</span>
      <button
        aria-label="关闭提示"
        className="plugin-clear"
        onClick={() => setProblem("")}
      >
        <X />
      </button>
    </div>
  );
  return (
    <div className="market">
      <header>
        <h1>插件市场</h1>
        <button
          className="primary"
          disabled={!!busy || !items.length}
          onClick={() => show({ kind: "choose" })}
        >
          <ArrowUpFromLine />
          本地导入
        </button>
      </header>
      <div className="market-bar">
        <div className="market-tabs" aria-label="插件列表">
          {(
            [
              ["builtin", "内置目录"],
              ["installed", "已安装"],
              ["running", "运行中"],
            ] as const
          ).map(([key, name]) => (
            <button
              key={key}
              data-view={key}
              aria-pressed={view === key}
              onClick={() => change(key)}
            >
              {name}
              {key !== "builtin" && (
                <span>
                  {key === "running" ? running.length : installed.length}
                </span>
              )}
            </button>
          ))}
        </div>
        <div className="market-search">
          <Search />
          <input
            aria-label="搜索插件"
            placeholder="搜索插件或作者"
            value={q}
            onChange={(e) => setQ(e.target.value)}
          />
          {q && (
            <button
              className="plugin-clear"
              aria-label="清空搜索"
              onClick={() => setQ("")}
            >
              <X />
            </button>
          )}
        </div>
      </div>
      {!!base.length && (
        <div className="market-categories">
          {["", ...categories].map((c) => (
            <button
              key={c}
              aria-pressed={selected === c}
              onClick={() => filter(c)}
            >
              {c || "全部"}
            </button>
          ))}
        </div>
      )}
      {!popup && error}
      {loading ? (
        <p>正在读取本地插件…</p>
      ) : visible.length ? (
        <div className="market-grid">
          {visible.map((e) => (
            <article className="plugin-card" key={e.id} data-plugin={e.id}>
              <div className="plugin-top">
                <Badge entry={e} />
                <div className="plugin-caption">
                  <h3 title={e.name}>{e.name}</h3>
                  <small>
                    {e.category} · v{e.version}
                  </small>
                </div>
                <div className="plugin-controls">{controls(e)}</div>
              </div>
              <p title={e.description}>{e.description}</p>
              {e.issue && (
                <div className="plugin-error" role="alert">
                  {e.issue}
                </div>
              )}
              <div className="plugin-meta">
                {e.enabled ? (
                  <span className="plugin-live">
                    {e.running ? <i /> : <LoaderCircle />}
                    {e.running ? "运行中" : "启动中"}
                  </span>
                ) : e.update ? (
                  <span className="plugin-live">新版 v{e.update}</span>
                ) : e.source === "builtin" ? (
                  <span>
                    <BadgeCheck />
                    Desktop Hub
                  </span>
                ) : (
                  <span>
                    <FolderOpen />
                    本地导入
                  </span>
                )}
                <button
                  className="plugin-more"
                  aria-label={e.name + "详情"}
                  onClick={() => show({ kind: "details", id: e.id })}
                >
                  {e.installed ? "管理" : "详情"}
                  <ChevronRight />
                </button>
              </div>
            </article>
          ))}
        </div>
      ) : (
        <section className="market-empty">
          <Blocks />
          <h3>
            {!items.length
              ? "无法读取插件目录"
              : base.length
                ? "没有符合条件的插件"
                : view === "installed"
                  ? "还没有安装插件"
                  : "暂时没有运行中的插件"}
          </h3>
          <button
            className="link"
            onClick={() => {
              if (!items.length) {
                setProblem("");
                reload();
              } else
                change(
                  base.length
                    ? view
                    : view === "running" && installed.length
                      ? "installed"
                      : "builtin",
                );
            }}
          >
            {!items.length
              ? "重新加载"
              : base.length
                ? "清除筛选"
                : view === "running" && installed.length
                  ? "查看已安装"
                  : "浏览内置目录"}
          </button>
        </section>
      )}
      {notice && !popup && (
        <button className="toast" role="status" onClick={() => setNotice("")}>
          {notice}
          <X />
        </button>
      )}
      {popup && (
        <Overlay
          title={
            popup.kind === "choose"
              ? "本地导入"
              : popup.kind === "review"
                ? "确认导入"
                : popup.kind === "remove"
                  ? "卸载插件"
                  : "插件详情"
          }
          dismiss={dismiss}
          busy={!!busy}
        >
          {popup.kind === "choose" && (
            <>
              <p>选择一个插件包或解压后的插件目录，先检查信息再安装。</p>
              <button
                className="plugin-pick"
                disabled={!!busy}
                onClick={() => pick(false)}
              >
                <FileArchive />
                <span>
                  <b>选择插件包</b>
                  <small>.dhplugin 或 .zip，最大 1 MiB</small>
                </span>
                <ChevronRight />
              </button>
              <button
                className="plugin-pick"
                disabled={!!busy}
                onClick={() => pick(true)}
              >
                <FolderOpen />
                <span>
                  <b>选择文件夹</b>
                  <small>包含 manifest.json 和 index.html</small>
                </span>
                <ChevronRight />
              </button>
              <p>
                仅从本机导入。更新本地插件时，请先停用旧版，再导入相同 ID
                的更高版本。
              </p>
            </>
          )}
          {entry && popup.kind === "review" && (
            <>
              <Metadata entry={entry} review />
              <div className="plugin-ops">
                <button disabled={!!busy} onClick={dismiss}>
                  取消
                </button>
                <button
                  className="primary"
                  disabled={!!busy}
                  onClick={() => act("import", entry)}
                >
                  {entry.previous ? "确认更新" : "确认安装"}
                </button>
              </div>
            </>
          )}
          {entry && popup.kind === "details" && (
            <>
              <Metadata entry={entry} />
              {entry.issue && <div className="plugin-error">{entry.issue}</div>}
              <div className="plugin-ops">
                {entry.installed && !entry.enabled && (
                  <button
                    disabled={!!busy || entry.stopping}
                    className="danger"
                    onClick={() => show({ kind: "remove", id: entry.id })}
                  >
                    <Trash2 />
                    卸载
                  </button>
                )}
                {controls(entry)}
              </div>
            </>
          )}
          {entry && popup.kind === "remove" && (
            <>
              <p>
                确定卸载「{entry.name}
                」？此操作会清除这个插件的本地内容和窗口设置，无法撤销。原始导入文件会保留。
                {entry.connection && "授权连接和专用登录会话也会清除。"}
              </p>
              <div className="plugin-ops">
                <button disabled={!!busy} onClick={dismiss}>
                  取消
                </button>
                <button
                  className="danger"
                  disabled={!!busy}
                  onClick={() => act("remove", entry)}
                >
                  确认卸载
                </button>
              </div>
            </>
          )}
          {error}
        </Overlay>
      )}
    </div>
  );
}
