import { useState, useEffect } from "react";
import { api, type Props, type Item } from "./api";
import {
  Search,
  Plus,
  Keyboard,
  FolderOpen,
  Pin,
  RefreshCw,
  Pencil,
  Trash2,
} from "lucide-react";
const blank: Item = {
  ID: "",
  Name: "",
  Target: "",
  Kind: "应用",
  Source: "",
  Args: "",
  Dir: "",
  Icon: "",
  Keywords: "",
  Alias: "",
  Pinned: false,
};
export function Recents({ s, run }: Props) {
  const items = s.quick.recent;
  return (
    <section>
      <div className="row between mb-3">
        <h3 className="mb-0">
          {items[0]?.Pinned
            ? "置顶与最近使用"
            : items[0]?.Last
              ? "最近使用"
              : "常用入口"}
        </h3>
        <button className="link" onClick={() => run(api.Quick())}>
          <Search />
          快速访问 {!s.quick.hotErr && <kbd>{s.cfg.Hotkey}</kbd>}
        </button>
      </div>
      <div className="tiles">
        {items.map((v, i) => (
          <button
            key={v.ID}
            title={v.Name}
            onClick={() =>
              run(
                v.Kind === "命令" &&
                  (v.Target === "snip" || v.Target === "record")
                  ? api.CaptureAction(v.Target)
                  : api.Open(v.ID),
              )
            }
          >
            <span
              style={{
                background: [
                  "#385cc6",
                  "#178273",
                  "#a14261",
                  "#b05e32",
                  "#584ebc",
                  "#3078a8",
                ][i % 6],
              }}
            >
              {v.Icon && v.Icon.length <= 2 ? v.Icon : v.Name.slice(0, 1)}
            </span>
            <small>{v.Name}</small>
          </button>
        ))}
      </div>
    </section>
  );
}
type Inventory = {
  Registered: number;
  Paths: number;
  Links: number;
  Store: number;
  Only: number;
  Apps: Item[];
};
export function Shortcuts({ s, run }: Props) {
  const [key, change] = useState(s.cfg.Hotkey),
    [entry, set] = useState<Item>(),
    [q, filter] = useState(""),
    [src, source] = useState("全部");
  const [list, show] = useState<{ inventory: Inventory; custom: Item[] }>();
  function load() {
    run(api.Shortcuts().then(show));
  }
  useEffect(load, [s.quick.scanning]);
  const inv = list?.inventory;
  const results = (inv?.Apps || []).filter(
    (i) =>
      (src === "全部" || i.Source === src || i.Kind === src) &&
      i.Name.toLowerCase().includes(q.toLowerCase()),
  );
  const [count, more] = useState(30);
  function form(v: Item) {
    const field = (label: string, k: keyof Item, placeholder = "") => (
      <label>
        {label}
        <input
          value={String(v[k] || "")}
          placeholder={placeholder}
          onChange={(e) => set({ ...v, [k]: e.target.value })}
        />
      </label>
    );
    const pick = (k: "Dir" | "Target" | "Icon", folder = false) =>
      run(
        api.Pick(folder).then((p: string) => {
          if (p)
            set({
              ...v,
              [k]: p,
              Name:
                k === "Target" && !v.Name ? p.split("\\").pop() || "" : v.Name,
            });
        }),
      );
    return (
      <section className="editor">
        <h3>{v.ID ? "编辑" : "新增"}快捷项</h3>
        <div className="grid2">
          {field("名称", "Name")}
          <label>
            类型
            <select
              value={v.Kind}
              onChange={(e) =>
                set({ ...v, Kind: e.target.value, Args: "", Dir: "" })
              }
            >
              {["应用", "文件", "文件夹", "网址"].map((k) => (
                <option key={k}>{k}</option>
              ))}
            </select>
          </label>
        </div>
        <div className="row">
          {field(
            v.Kind === "网址" ? "网址" : "路径",
            "Target",
            v.Kind === "网址" ? "https://" : "本机绝对路径",
          )}
          {v.Kind !== "网址" && (
            <button onClick={() => pick("Target", v.Kind === "文件夹")}>
              <FolderOpen />
              浏览
            </button>
          )}
        </div>
        {v.Kind === "应用" && (
          <>
            {field("参数", "Args", "仅限 EXE")}
            <div className="row">
              {field("工作目录", "Dir")}
              <button onClick={() => pick("Dir", true)}>浏览</button>
            </div>
          </>
        )}
        <div className="grid2">
          {field("别名", "Alias")}
          {field("关键词", "Keywords", "空格分隔")}
        </div>
        <div className="row">
          {field("图标", "Icon", "一至两个字或本机图标路径")}
          <button onClick={() => pick("Icon")}>浏览</button>
        </div>
        <label>
          <input
            type="checkbox"
            checked={v.Pinned}
            onChange={(e) => set({ ...v, Pinned: e.target.checked })}
          />
          置顶
        </label>
        <div className="row mt-3">
          <button
            className="primary"
            onClick={() =>
              run(
                api.SaveShortcut(v).then(() => {
                  set(undefined);
                  load();
                }),
                "快捷项已保存",
              )
            }
          >
            保存
          </button>
          <button onClick={() => set(undefined)}>取消</button>
        </div>
      </section>
    );
  }
  function row(v: Item, custom = false) {
    const only = v.Kind === "仅登记";
    return (
      <div className="item" key={v.ID}>
        <div>
          <b>
            {v.Pinned && <Pin />}
            {v.Name}
          </b>
          <small title={v.Target}>
            {v.Source} · {only ? "仅登记，未发现启动入口" : v.Target}
          </small>
        </div>
        {!only && <button onClick={() => run(api.Open(v.ID))}>打开</button>}
        {custom && (
          <>
            <button aria-label="编辑" onClick={() => set(v)}>
              <Pencil />
            </button>
            <button
              aria-label="删除"
              onClick={() => {
                if (confirm("仅移除快捷项，保留原文件？"))
                  run(api.DeleteShortcut(v.ID).then(load));
              }}
            >
              <Trash2 />
            </button>
          </>
        )}
      </div>
    );
  }
  return (
    <>
      <section>
        <h3>
          <Keyboard />
          快速访问
        </h3>
        <div className="row">
          <input
            aria-label="快捷键"
            onKeyDown={(e) => {
              const k = e.code.replace(/^Key|^Digit/, "");
              if (
                (e.ctrlKey || e.altKey) &&
                /^(Space|[A-Z0-9]|F[0-9]+)$/.test(k) &&
                !(e.ctrlKey && !e.altKey && ["A", "V", "C", "X"].includes(k))
              ) {
                e.preventDefault();
                change(
                  [
                    e.ctrlKey && "Ctrl",
                    e.altKey && "Alt",
                    e.shiftKey && "Shift",
                    k,
                  ]
                    .filter(Boolean)
                    .join("+"),
                );
              }
            }}
            value={key}
            onChange={(e) => change(e.target.value)}
          />
          <button onClick={() => run(api.Hotkey(key), "快捷键已注册")}>
            应用快捷键
          </button>
          <button className="primary" onClick={() => run(api.Quick())}>
            <Search />
            打开快速访问
          </button>
        </div>
        {s.quick.hotErr && (
          <button
            className="link"
            onClick={() =>
              run(
                api
                  .Hotkey("Ctrl+Alt+Space")
                  .then(() => change("Ctrl+Alt+Space")),
                "已切换快捷键",
              )
            }
          >
            改用 Ctrl + Alt + Space
          </button>
        )}
        <p>
          可直接按下 Ctrl 或 Alt 组合，也可输入 Win+K 等组合。输入 file 或
          bookmark 后按空格限定范围。
        </p>
      </section>
      {entry ? (
        form(entry)
      ) : (
        <section>
          <div className="row between">
            <h3>自定义快捷项与网址收藏</h3>
            <button onClick={() => set({ ...blank })}>
              <Plus />
              新增
            </button>
          </div>
          {list?.custom.map((i) => row(i, true))}
          {!list?.custom.length && (
            <p>添加常用应用、文件、目录或网址，设置别名后即可快速搜索。</p>
          )}
        </section>
      )}
      <section>
        <div className="row between">
          <h3>应用清单 · {s.quick.apps} 个启动入口</h3>
          <button disabled={s.quick.scanning} onClick={() => run(api.Rescan())}>
            <RefreshCw />
            {s.quick.scanning ? "扫描中" : "重新扫描"}
          </button>
        </div>
        {inv && (
          <p>
            原始记录 · 注册表 {inv.Registered}，App Paths {inv.Paths}
            ，快捷方式等 {inv.Links}，商店应用 {inv.Store}。合并后另有{" "}
            {inv.Only} 项仅登记。
          </p>
        )}
        <div className="row my-4">
          <input
            placeholder="筛选软件名称"
            value={q}
            onChange={(e) => filter(e.target.value)}
          />
          <select value={src} onChange={(e) => source(e.target.value)}>
            {[
              "全部",
              "注册表",
              "App Paths",
              "桌面",
              "开始菜单",
              "应用列表",
              "仅登记",
            ].map((v) => (
              <option key={v}>{v}</option>
            ))}
          </select>
          <small>{results.length} 条</small>
        </div>
        {results.slice(0, count).map((v) => row(v))}
        {results.length > count && (
          <button className="link" onClick={() => more(count + 50)}>
            加载更多
          </button>
        )}
      </section>
    </>
  );
}
