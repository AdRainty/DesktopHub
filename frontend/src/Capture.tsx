import { useEffect, useState, type KeyboardEvent } from "react";
import {
  Camera,
  Video,
  Keyboard,
  FolderOpen,
  SlidersHorizontal,
  CircleStop,
  Pause,
  Play,
  Pin,
  RotateCcw,
  MousePointer2,
  X,
  ChevronRight,
  LoaderCircle,
} from "lucide-react";
import { api, type Props } from "./api";

function ShortcutInput({
  label,
  value,
  onChange,
}: {
  label: string;
  value: string;
  onChange: (key: string) => void;
}) {
  function onKey(e: KeyboardEvent<HTMLInputElement>) {
    if (
      e.nativeEvent.isComposing ||
      !(e.altKey || e.ctrlKey || e.metaKey || e.shiftKey)
    )
      return;
    const code = e.code.replace(/^(Key|Digit)/, "");
    if (!/^(Space|[A-Z0-9]|F([1-9]|1[0-9]|2[0-4]))$/.test(code)) return;
    if (
      e.shiftKey &&
      !e.altKey &&
      !e.ctrlKey &&
      !e.metaKey &&
      code.length === 1
    )
      return;
    if (
      e.ctrlKey &&
      !e.altKey &&
      !e.shiftKey &&
      !e.metaKey &&
      ["A", "C", "V", "X", "Z"].includes(code)
    )
      return;
    e.preventDefault();
    onChange(
      [
        e.ctrlKey && "Ctrl",
        e.altKey && "Alt",
        e.shiftKey && "Shift",
        e.metaKey && "Win",
        code,
      ]
        .filter(Boolean)
        .join("+"),
    );
  }
  return (
    <label className="capture-key">
      {label}
      <span>
        <input
          aria-label={label}
          value={value}
          onChange={(e) => onChange(e.target.value)}
          onKeyDown={onKey}
          onFocus={(e) => e.currentTarget.select()}
          placeholder="未启用"
          maxLength={64}
          spellCheck={false}
        />
        {value && (
          <button
            type="button"
            aria-label={"清除" + label}
            title="停用快捷键"
            onClick={() => onChange("")}
          >
            <X />
          </button>
        )}
      </span>
    </label>
  );
}

export function Capture({ s, run }: Props) {
  const status = s.capture,
    saved = s.cfg.Capture;
  const [opts, setOpts] = useState(saved);
  function update(patch: Partial<typeof saved>) {
    setOpts((current) => ({ ...current, ...patch }));
  }
  const [busy, setBusy] = useState(false);
  const source = JSON.stringify(saved);
  useEffect(() => {
    setOpts(saved);
  }, [source]);
  const changed = JSON.stringify(opts) !== source;
  const phase = status.Phase;
  const idle = phase === "";
  const video = phase === "recording" || phase === "paused";
  const act = (id: string) => {
    setBusy(true);
    run(api.CaptureAction(id).finally(() => setBusy(false)));
  };
  const chooseDirectory = () =>
    run(
      api.Pick(true).then((p: string) => {
        if (p) update({ Directory: p });
      }),
    );
  const apply = () => {
    setBusy(true);
    run(
      api.CaptureOptions(opts).finally(() => setBusy(false)),
      "截图与录屏设置已保存",
    );
  };
  const keys = [
    ["Ctrl+C", "复制"],
    ["Ctrl+S", "保存"],
    ["Ctrl+T", "贴图"],
    ["Ctrl+Z", "撤销"],
    ["Esc", "取消"],
  ];
  return (
    <>
      {status.Issue && <div className="warning">{status.Issue}</div>}
      {idle ? (
        <div className="grid2 capture-actions">
          <button disabled={busy} onClick={() => act("snip")}>
            <span className="capture-icon">
              <Camera />
            </span>
            <b>框选截图</b>
            {saved.SnipKey && !status.SnipIssue && <kbd>{saved.SnipKey}</kbd>}
            <small>画笔、图形、文字、马赛克和贴图</small>
          </button>
          <button disabled={busy} onClick={() => act("record")}>
            <span className="capture-icon video-icon">
              <Video />
            </span>
            <b>区域录屏</b>
            {saved.RecordKey && !status.RecordIssue && (
              <kbd>{saved.RecordKey}</kbd>
            )}
            <small>框选后确认开始 · 无声 MP4 · {saved.FPS} FPS</small>
          </button>
        </div>
      ) : (
        <section className="row between capture-live">
          <h3>
            {phase === "starting" || phase === "finishing" ? (
              <LoaderCircle />
            ) : (
              <Video />
            )}
            {
              {
                snip: "正在框选截图",
                record: "正在选择录制区域",
                starting: "正在准备录制",
                recording: "正在录屏",
                paused: "录制已暂停",
                finishing: "正在保存录屏",
              }[phase]
            }
          </h3>
          <div className="row">
            {video && (
              <button onClick={() => act("pause")}>
                {phase === "paused" ? (
                  <>
                    <Play />
                    继续
                  </>
                ) : (
                  <>
                    <Pause />
                    暂停
                  </>
                )}
              </button>
            )}
            {(video || phase === "starting") && (
              <button className="danger" onClick={() => act("stop")}>
                <CircleStop />
                停止并保存
              </button>
            )}
            {(phase === "snip" || phase === "record") && (
              <button onClick={() => act("cancel")}>取消框选</button>
            )}
          </div>
        </section>
      )}
      {(status.Pins > 0 || status.LastFile) && (
        <section className="capture-results">
          {status.LastFile && (
            <div className="row between">
              <span title={status.LastFile}>
                最近保存 · {status.LastFile.split("\\").pop()}
              </span>
              <button className="link" onClick={() => act("lastFolder")}>
                打开目录
                <ChevronRight />
              </button>
            </div>
          )}
          {status.Pins > 0 && (
            <div className="row between">
              <div className="row">
                <Pin />
                {status.Pins} 张置顶贴图{" "}
                <small>拖动移动，滚轮缩放，双击关闭</small>
              </div>
              <button className="link" onClick={() => act("unpin")}>
                关闭全部贴图
              </button>
            </div>
          )}
        </section>
      )}
      <section className="capture-editor">
        <h3>
          <Keyboard />
          全局快捷键
        </h3>
        <div className="grid2 capture-keys">
          <ShortcutInput
            label="截图"
            value={opts.SnipKey}
            onChange={(SnipKey) => update({ SnipKey })}
          />
          <ShortcutInput
            label="录屏"
            value={opts.RecordKey}
            onChange={(RecordKey) => update({ RecordKey })}
          />
        </div>
        <p>输入组合键或留空停用。录制时再按一次录屏快捷键即可停止并保存。</p>
        {[status.SnipIssue, status.RecordIssue].filter(Boolean).map((issue) => (
          <p key={issue} className="warning">
            {issue}，仍可从托盘启动。
          </p>
        ))}
        <div className="capture-divider" />
        <h3>
          <SlidersHorizontal />
          录制与保存
        </h3>
        <div className="row capture-options">
          <label>
            帧率
            <select
              aria-label="录屏帧率"
              value={opts.FPS}
              onChange={(e) => update({ FPS: Number(e.target.value) })}
            >
              {[15, 24, 30].map((n) => (
                <option key={n} value={n}>
                  {n} FPS
                </option>
              ))}
            </select>
          </label>
          <label>
            <input
              type="checkbox"
              checked={opts.Cursor}
              onChange={(e) => update({ Cursor: e.target.checked })}
            />
            <MousePointer2 />
            录制鼠标指针
          </label>
        </div>
        <div className="row capture-folder">
          <span>保存到</span>
          <code
            title={
              opts.Directory ||
              (saved.Directory ? "默认目录" : status.Directory)
            }
          >
            {opts.Directory ||
              (saved.Directory ? "默认目录" : status.Directory)}
          </code>
          <button onClick={chooseDirectory}>更改</button>
          {opts.Directory && (
            <button
              title="恢复默认目录"
              aria-label="恢复默认目录"
              onClick={() => update({ Directory: "" })}
            >
              <RotateCcw />
            </button>
          )}
        </div>
        <div className="row between capture-save">
          <button className="link" onClick={() => act("folder")}>
            <FolderOpen />
            打开保存目录
          </button>
          <button
            className="primary"
            disabled={!idle || !changed || busy}
            onClick={apply}
          >
            保存设置
          </button>
        </div>
      </section>
      <div className="capture-tips row">
        <small>截图标注</small>
        {keys.map(([key, title]) => (
          <small key={key}>
            <kbd>{key}</kbd> {title}
          </small>
        ))}
      </div>
    </>
  );
}
