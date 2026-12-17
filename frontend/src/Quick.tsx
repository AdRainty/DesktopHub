import { useState, useEffect } from "react";
import { useShortcutMenu } from "./ShortcutMenu";
import { api, host, type Props, type Item } from "./api";
import {
  Search,
  Plus,
  Keyboard,
  FolderOpen,
  Pin,
  RefreshCw,
  Pencil,
  Trash2,
  Globe,
  FileText,
  Folder,
  AppWindow,
} from "lucide-react";

type IconView = { Data: string; Plate: string };
type Icons = Record<string, IconView>;

// Request only the entries on screen. Shell and network work stays in the
// parent process, which signals when more icons become available.
function useIcons(items: Item[], online: boolean) {
  const [icons, update] = useState<Icons>({});
  const signature = JSON.stringify(items.map((i) => [i.ID, i.Target, i.Icon]));
  useEffect(() => {
    const ids = new Set<string>();
    let current = 0;
    let timer: number;
    function refresh() {
      window.clearTimeout(timer);
      timer = window.setTimeout(() => {
        if (!ids.size) return;
        const seq = ++current;
        api
          .ShortcutIcons([...ids].slice(0, 128))
          .then((data: Icons) => {
            if (seq === current) update(data);
          })
          .catch(() => {});
      }, 25);
    }
    const observer = new IntersectionObserver(
      (changes) => {
        for (const change of changes) {
          const id = (change.target as HTMLElement).dataset.iconId!;
          if (change.isIntersecting) ids.add(id);
          else ids.delete(id);
        }
        refresh();
      },
      { root: document.querySelector("main"), rootMargin: "60px" },
    );
    document
      .querySelectorAll("[data-icon-id]")
      .forEach((el) => observer.observe(el));
    const cancel = host.EventsOn("icons", refresh);
    return () => {
      current++;
      observer.disconnect();
      window.clearTimeout(timer);
      cancel();
    };
  }, [signature, online]);
  return icons;
}

function ShortcutIcon({
  item,
  icons,
  index = 0,
}: {
  item: Item;
  icons: Icons;
  index?: number;
}) {
  const custom =
    item.Icon && Array.from(item.Icon).length <= 2 ? item.Icon : "";
  const image = custom ? undefined : icons[item.ID];
  const Glyph =
    item.Kind === "网址"
      ? Globe
      : item.Kind === "文件夹"
        ? Folder
        : item.Kind === "文件"
          ? FileText
          : AppWindow;
  const colors = [
    "#385cc6",
    "#178273",
    "#a14261",
    "#b05e32",
    "#584ebc",
    "#3078a8",
  ];
  return (
    <span
      className={`shortcut-icon ${image?.Plate || ""}`}
      data-icon-id={
        item.Kind === "命令" || item.Kind === "仅登记" || custom
          ? undefined
          : item.ID
      }
      aria-hidden="true"
      style={{
        backgroundColor: image ? undefined : colors[index % colors.length],
      }}
    >
      {image ? <img alt="" src={image.Data} /> : custom || <Glyph />}
    </span>
  );
}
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
  const { menu, showMenu } = useShortcutMenu(run);
  const items = s.quick.recent;
  const icons = useIcons(items, s.cfg.WebsiteIcons);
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
            onContextMenu={(e) => showMenu(e, v)}
            onClick={() =>
              run(
                v.Kind === "命令" &&
                  (v.Target === "snip" || v.Target === "record")
                  ? api.CaptureAction(v.Target)
                  : api.Open(v.ID),
              )
            }
          >
            <ShortcutIcon item={v} index={i} icons={icons} />
            <small>{v.Name}</small>
          </button>
        ))}
      </div>
      {menu}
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
  const { menu, showMenu } = useShortcutMenu(run);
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
  const visible = results.slice(0, count);
  const icons = useIcons(
    [...(entry ? [] : list?.custom || []), ...visible],
    s.cfg.WebsiteIcons,
  );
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
          {field(
            "图标",
            "Icon",
            v.Kind === "网址"
              ? "默认 /favicon.ico，也可填图片链接、本机文件或文字"
              : "留空跟随系统，或填本机图标路径、1 至 2 个字",
          )}
          <button onClick={() => pick("Icon")}>选择图标</button>
          {v.Icon && (
            <button onClick={() => set({ ...v, Icon: "" })}>恢复默认</button>
          )}
        </div>
        {v.Kind === "网址" && (
          <p>
            留空时只取网站根目录的 /favicon.ico，找不到时显示地球图标。可指定
            ICO、PNG、JPEG 或 GIF，最大 1 MiB。请勿在链接中包含密钥。
          </p>
        )}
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
      <div className="item" key={v.ID} onContextMenu={(e) => showMenu(e, v)}>
        <ShortcutIcon item={v} icons={icons} />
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
          bookmark
          后按空格限定范围。右键快捷项可选择打开方式或以管理员身份运行应用。
        </p>
        <label className="site-icons">
          <input
            type="checkbox"
            checked={s.cfg.WebsiteIcons}
            onChange={(e) => run(api.WebsiteIcons(e.target.checked))}
          />
          联网获取已收藏网址的图标
        </label>
        <p>
          显示网址时按需获取，成功后缓存到本机。关闭后只用缓存、本机图标或默认图标。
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
        {visible.map((v) => row(v))}
        {results.length > count && (
          <button className="link" onClick={() => more(count + 50)}>
            加载更多
          </button>
        )}
      </section>
      {menu}
    </>
  );
}
