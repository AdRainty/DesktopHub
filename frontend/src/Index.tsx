import { useEffect, useState } from "react";
import { Database, RefreshCw, Search, FolderPlus } from "lucide-react";
import { api, type Props } from "./api";
const split = (s: string) =>
  s
    .split(/[\n,，]+/)
    .map((p) => p.trim())
    .filter(Boolean);
export function Index({ s, run }: Props) {
  const { status: t, active, reason } = s.files;
  const c = s.cfg.Index;
  const [v, set] = useState(c),
    [roots, dirs] = useState(c.Roots?.join("\n") || ""),
    [exclude, skip] = useState(c.Exclude?.join(", ") || ""),
    [extensions, types] = useState(c.Extensions?.join(", ") || ""),
    [q, query] = useState("");
  useEffect(() => {
    set((old) => ({ ...old, Paused: c.Paused }));
  }, [c.Paused]);
  const action = (a: string) =>
    run(
      api.Index(
        {
          ...v,
          Roots: roots
            .split("\n")
            .map((x) => x.trim())
            .filter(Boolean),
          Exclude: split(exclude),
          Extensions: split(extensions),
        },
        a,
      ),
      "索引状态已更新",
    );
  return (
    <>
      <section>
        <div className="row between">
          <h3>
            <Database />
            {active}
          </h3>
          <small>{reason}</small>
        </div>
        <div className="row between">
          <strong>{t.Count.toLocaleString()} 条本机记录</strong>
          <div className="row">
            <button onClick={() => action(c.Paused ? "resume" : "pause")}>
              {c.Paused ? "恢复" : "暂停"}
            </button>
            <button
              onClick={() => {
                if (confirm("清空本机索引并重新扫描？原文件会保留。"))
                  action("rebuild");
              }}
            >
              <RefreshCw />
              重建
            </button>
          </div>
        </div>
        <p>
          {t.State} · {t.Reused ? "已复用索引 · 已更新" : "已扫描"}{" "}
          {t.Scanned.toLocaleString()} · 跳过 {t.Skipped.toLocaleString()}
        </p>
        {t.Issue && <p className="warning">{t.Issue}</p>}
        <p>{t.Roots?.join("  ·  ")}</p>
        <form
          className="row mt-4"
          onSubmit={(e) => {
            e.preventDefault();
            run(api.FileQuery(q));
          }}
        >
          <input
            className="flex-1"
            placeholder="例如 合同 ext:pdf 或 *.xlsx"
            value={q}
            onChange={(e) => query(e.target.value)}
          />
          <button className="primary">
            <Search />
            搜索文件
          </button>
        </form>
        <p>
          在快速访问里使用 Ctrl + Enter 打开所在目录，Shift + Enter 复制路径。
        </p>
      </section>
      <section className="editor">
        <h3>搜索来源与本机索引</h3>
        <label>
          优先来源
          <select
            value={v.Backend}
            onChange={(e) => set({ ...v, Backend: e.target.value })}
          >
            <option value="auto">自动检测</option>
            <option value="native">仅本机索引</option>
            <option value="everything">Everything 优先</option>
          </select>
        </label>
        <p>
          仅使用已运行的本机 Everything
          实例。无法连接时回退到本机索引。目录与排除规则只影响本机索引。
        </p>
        <div className="row between mt-4">
          索引目录
          <button
            onClick={() =>
              run(
                api.Pick(true).then((p: string) => {
                  if (p) dirs([roots, p].filter(Boolean).join("\n"));
                }),
              )
            }
          >
            <FolderPlus />
            添加目录
          </button>
        </div>
        <textarea
          className="w-full mt-2"
          rows={3}
          placeholder={
            s.dry
              ? "留空使用模拟目录"
              : "每行一个本机目录。留空使用桌面、文档和下载。"
          }
          value={roots}
          onChange={(e) => dirs(e.target.value)}
        />
        <label>
          排除目录
          <input
            value={exclude}
            onChange={(e) => skip(e.target.value)}
            placeholder="目录名或完整路径，逗号分隔"
          />
        </label>
        <label>
          排除扩展名
          <input
            value={extensions}
            onChange={(e) => types(e.target.value)}
            placeholder="例如 tmp, log"
          />
        </label>
        <div className="row">
          <label>
            每秒条目上限
            <input
              type="number"
              min={50}
              max={50000}
              value={v.Rate}
              onChange={(e) => set({ ...v, Rate: Number(e.target.value) })}
            />
          </label>
          <label>
            <input
              type="checkbox"
              checked={v.Hidden}
              onChange={(e) => set({ ...v, Hidden: e.target.checked })}
            />
            包含隐藏文件
          </label>
        </div>
        <button className="primary mt-4" onClick={() => action("save")}>
          保存索引设置
        </button>
      </section>
    </>
  );
}
