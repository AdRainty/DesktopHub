(async () => {
  const api = new Proxy(window.go.panel.Client, {
      get:
        (c, k) =>
        (...args) =>
          c.Call(k, args),
    }),
    emit = (...v) => window.runtime.EventsEmit("test-report", ...v);
  const delay = (ms) => new Promise((r) => setTimeout(r, ms));
  const saved = new Set();
  window.runtime.EventsOn("snapshot-saved", (name) => saved.add(name));
  window.runtime.EventsOn("snapshot-error", (name) =>
    emit("fail", "cannot save " + name),
  );
  async function snapshot(name) {
    emit(name);
    await until(() => saved.has(name), name + " screenshot timed out");
  }
  function check(value, msg) {
    if (!value) throw Error(msg);
  }
  async function until(fn, label) {
    for (let n = 0; n < 90; n++) {
      if (await fn()) return;
      await delay(80);
    }
    throw Error(label);
  }
  try {
    const s = await api.State();
    check(
      s.dry &&
        s.cfg.Schedule.Daily === "20:00" &&
        s.cfg.Schedule.Enabled &&
        !s.cfg.Power.Enabled,
      "isolated defaults",
    );
    await until(() => document.querySelector("main h1"), "dashboard");
    await until(async () => !(await api.State()).quick.scanning, "inventory");
    check(
      s.cfg.Capture.FPS === 24 && s.cfg.Capture.Cursor && !s.capture.Phase,
      "capture defaults",
    );
    check(
      s.quick.recent.some((i) => i.Target === "snip") &&
        s.quick.recent.some((i) => i.Target === "record"),
      "capture commands",
    );
    const pages = [
      "概览",
      "定时关机",
      "会话保活",
      "快捷启动",
      "截图与录屏",
      "文件搜索",
      "通用设置",
      "日志与诊断",
    ];
    for (const [index, title] of pages.entries()) {
      document.querySelectorAll("aside button")[index].click();
      await until(
        () => document.querySelector("main h1")?.innerText === title,
        title,
      );
      await delay(250);
      const el = document.querySelector("main");
      check(el.scrollWidth <= el.clientWidth + 1, title + " overflow");
      await snapshot("page" + index);
    }
    const shortcutPage = pages.indexOf("快捷启动");
    document.querySelectorAll("aside button")[shortcutPage].click();
    await until(
      () => document.querySelector(".site-icons input")?.checked,
      "website icon setting",
    );
    document.querySelector(".site-icons input").click();
    await until(
      async () => !(await api.State()).cfg.WebsiteIcons,
      "offline icons",
    );
    await until(
      () => document.querySelector(".item [data-icon-id]"),
      "app list",
    );
    document
      .querySelector(".item [data-icon-id]")
      .scrollIntoView({ block: "start" });
    await until(
      () =>
        document.querySelector(".item .shortcut-icon img")?.naturalWidth > 0,
      "application icons from native cache",
    );
    check(
      Object.keys(await api.ShortcutIcons(["https://example.org/icon.png"]))
        .length === 0,
      "icon lookup must only accept known shortcut IDs",
    );
    const findButton = (label) =>
      Array.from(document.querySelectorAll("main button")).find(
        (b) => b.textContent.trim() === label,
      );
    const enter = (el, text) => {
      Object.getOwnPropertyDescriptor(
        HTMLInputElement.prototype,
        "value",
      ).set.call(el, text);
      el.dispatchEvent(new Event("input", { bubbles: true }));
    };
    findButton("新增").click();
    await until(
      () => document.querySelector(".editor select"),
      "shortcut editor",
    );
    const type = document.querySelector(".editor select");
    type.value = "文件夹";
    type.dispatchEvent(new Event("change", { bubbles: true }));
    await until(
      () => !document.querySelector(".editor input[placeholder='仅限 EXE']"),
      "folder editor",
    );
    enter(document.querySelector(".editor input"), "测试文件夹");
    enter(
      document.querySelector(".editor input[placeholder='本机绝对路径']"),
      s.root,
    );
    document.querySelector(".editor input[type=checkbox]").click();
    await delay(100);
    document.querySelector(".editor .primary").click();
    await until(
      () => document.querySelector(".item b")?.innerText.includes("测试文件夹"),
      "save folder shortcut",
    );
    const pinned = (await api.State()).quick.recent[0];
    check(pinned.Name === "测试文件夹", "pin folder shortcut");
    document.querySelector("aside button").click();
    await until(
      () =>
        document.querySelector(`.tiles [data-icon-id="${pinned.ID}"] img`)
          ?.naturalWidth > 0,
      "pinned folder icon",
    );
    await api.DeleteShortcut(pinned.ID);
    const capturePage = pages.indexOf("截图与录屏");
    document.querySelectorAll("aside button")[capturePage].click();
    await until(
      () => document.querySelector('[aria-label="录屏帧率"]'),
      "capture settings",
    );
    let refused = false;
    try {
      await api.CaptureOptions({ ...s.cfg.Capture, SnipKey: s.cfg.Hotkey });
    } catch (err) {
      refused = String(err).includes("重复");
    }
    check(
      refused &&
        (await api.State()).cfg.Capture.SnipKey === s.cfg.Capture.SnipKey,
      "duplicate shortcut",
    );
    document.querySelector('[aria-label="清除截图"]').click();
    document.querySelector('[aria-label="清除录屏"]').click();
    const fps = document.querySelector('[aria-label="录屏帧率"]');
    fps.value = "15";
    fps.dispatchEvent(new Event("change", { bubbles: true }));
    document.querySelector(".capture-options input").click();
    await until(
      () =>
        !document.querySelector(".capture-save .primary").disabled &&
        !document.querySelector('[aria-label="截图"]').value &&
        !document.querySelector('[aria-label="录屏"]').value &&
        !document.querySelector(".capture-options input").checked &&
        fps.value === "15",
      "dirty settings",
    );
    document.querySelector(".capture-save .primary").click();
    await until(async () => {
      const c = (await api.State()).cfg.Capture;
      return !c.SnipKey && !c.RecordKey && !c.Cursor && c.FPS === 15;
    }, "capture save");
    await api.Theme("dark");
    await until(
      () => document.querySelector(".app").dataset.theme === "dark",
      "theme",
    );
    document.querySelector(".toast")?.click();
    window.runtime.WindowSetSize(790, 610);
    await delay(400);
    check(
      document.querySelector("main").scrollWidth <=
        document.querySelector("main").clientWidth + 1,
      "compact capture overflow",
    );
    await snapshot("capture-dark");
    window.runtime.WindowSetSize(1060, 738);
    document.querySelector("aside button").click();
    await delay(300);
    await snapshot("dark");
    await api.Plan("skip", "", "", 0);
    check(Object.values((await api.State()).plan.Dates).includes(""), "skip");
    await api.Plan("now", "", "", 0);
    check(
      (await api.History()).some((a) => a.Event === "模拟关机"),
      "dry executor",
    );
    await api.SaveShortcut({
      ID: "",
      Name: "测试网址",
      Target: "https://example.org/",
      Kind: "网址",
      Icon: s.root + "\\test-site.ico",
      Pinned: true,
    });
    const item = (await api.State()).quick.recent[0];
    check(item.Name === "测试网址", "pin");
    document.querySelectorAll("aside button")[shortcutPage].click();
    const iconSelector = `.item [data-icon-id="${item.ID}"]`;
    await until(
      () => document.querySelector(iconSelector + " img")?.naturalWidth > 0,
      "custom local website icon",
    );
    document
      .querySelector(iconSelector)
      .closest(".item")
      .querySelector('[aria-label="编辑"]')
      .click();
    await until(() => findButton("恢复默认"), "edit icon");
    findButton("恢复默认").click();
    await until(() => !findButton("恢复默认"), "clear icon");
    document.querySelector(".editor .primary").click();
    await until(
      () => document.querySelector(iconSelector + " svg"),
      "offline globe fallback",
    );
    check(
      !(await api.Shortcuts()).custom.find((v) => v.ID === item.ID).Icon,
      "reset website icon",
    );
    await api.DeleteShortcut(item.ID);
    check(
      !(await api.State()).quick.recent.some((i) => i.ID === item.ID),
      "delete",
    );
    emit("file");
    await until(
      async () => (await api.State()).files.status.Count === 1,
      "watch",
    );
    await api.Index({}, "pause");
    check((await api.State()).cfg.Index.Paused, "pause");
    await api.Index({}, "resume");
    await until(
      async () => (await api.State()).files.status.State === "监听中",
      "resume",
    );
    emit("pass");
  } catch (e) {
    emit("fail", String(e));
  }
})();
