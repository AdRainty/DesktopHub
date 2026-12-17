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
      "插件市场",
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
    const popup = () => document.querySelector(".shortcut-menu");
    const offered = await api.ShortcutMenu(pinned.ID);
    check(
      offered.some((item) => item.ID === "pickapp"),
      "panel command list",
    );
    async function showFolderMenu(el, label) {
      el.scrollIntoView({ block: "nearest" });
      await new Promise((resolve) =>
        requestAnimationFrame(() => requestAnimationFrame(resolve)),
      );
      const event = new MouseEvent("contextmenu", {
        button: 2,
        bubbles: true,
        cancelable: true,
        clientX: innerWidth - 4,
        clientY: innerHeight - 4,
      });
      check(!el.dispatchEvent(event), "default context menu not suppressed");
      await until(popup, "shortcut menu " + label);
      const rect = popup().getBoundingClientRect();
      check(
        rect.right <= innerWidth && rect.bottom <= innerHeight,
        "menu overflow",
      );
      const labels = popup().innerText;
      check(
        labels.includes("选择其他程序") &&
          labels.includes("复制路径") &&
          !labels.includes("管理员"),
        "folder menu actions",
      );
    }
    await showFolderMenu(document.querySelector(".item b"), "list");
    const first = popup().querySelector("button");
    check(document.activeElement === first, "menu focus");
    first.dispatchEvent(
      new KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true }),
    );
    check(document.activeElement !== first, "menu arrow key");
    window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    await until(() => !popup(), "menu Escape");
    await showFolderMenu(document.querySelector(".item b"), "reopen");
    document.querySelector("aside button").click();
    await until(
      () =>
        document.querySelector(`.tiles [data-icon-id="${pinned.ID}"] img`)
          ?.naturalWidth > 0,
      "pinned folder icon",
    );
    check(!popup(), "menu must close on navigation");
    await showFolderMenu(document.querySelector(".tiles button"), "tiles");
    document.body.dispatchEvent(
      new PointerEvent("pointerdown", { bubbles: true }),
    );
    await until(() => !popup(), "menu dismissal on outside click");
    await api.DeleteShortcut(pinned.ID);
    const pluginPage = pages.indexOf("插件市场");
    const openMarket = () =>
      document.querySelectorAll("aside button")[pluginPage].click();
    openMarket();
    await until(
      () => document.querySelectorAll(".plugin-card").length === 6,
      "built-in catalogue",
    );
    const plugin = (id) => document.querySelector('[data-plugin="' + id + '"]');
    const button = (root, label) =>
      [...root.querySelectorAll("button")].find(
        (b) => b.textContent.trim() === label && !b.disabled,
      );
    const invoke = async (root, label) => {
      await until(() => root() && button(root(), label), "button " + label);
      button(root(), label).click();
    };
    const market = () => document.querySelector(".market");
    const dialog = () => document.querySelector(".plugin-dialog[open]");
    const clock = () => plugin("hub.clock");
    const localCard = () => plugin("example.weekday");
    const search = document.querySelector(".market-search input");
    await invoke(market, "时间");
    await until(
      () =>
        clock() &&
        plugin("hub.progress") &&
        document.querySelectorAll(".plugin-card").length === 2,
      "filter by category",
    );
    enter(search, "missing-plugin");
    await invoke(market, "清除筛选");
    await until(
      () =>
        !search.value && document.querySelectorAll(".plugin-card").length === 6,
      "reset filters",
    );
    enter(search, "时钟");
    await until(
      () => clock() && document.querySelectorAll(".plugin-card").length === 1,
      "plugin search",
    );
    enter(search, "");
    await invoke(clock, "安装");
    await until(() => button(clock(), "启用"), "clock installed, not started");
    check(
      !(await api.Plugins()).some((i) => i.enabled),
      "install must not execute code",
    );
    await invoke(clock, "管理");
    await until(() => dialog(), "plugin detail");
    await delay(200);
    await snapshot("plugins-detail");
    await invoke(dialog, "启用");
    await until(
      () => clock() && button(clock(), "显示"),
      "real clock WebView2 child",
    );
    await invoke(clock, "显示");
    document.querySelector('[data-view="running"]').click();
    await until(
      () => clock() && document.querySelectorAll(".plugin-card").length === 1,
      "running view",
    );
    await invoke(clock, "停用");
    await until(
      () => document.querySelector(".market-empty"),
      "running view refreshed",
    );
    document.querySelector('[data-view="builtin"]').click();
    await until(() => clock(), "return to catalogue");
    await until(() => button(clock(), "启用"), "stop clock");
    await invoke(market, "本地导入");
    await until(() => dialog(), "import choices");
    dialog().querySelectorAll(".plugin-pick")[1].click();
    await until(
      () => dialog()?.textContent.includes("example.weekday"),
      "folder import preview",
    );
    await invoke(dialog, "取消");
    await until(() => !dialog(), "cancel import");
    check((await api.Plugins()).length === 6, "cancelled import persisted");
    await invoke(market, "本地导入");
    await until(() => dialog(), "choose archive");
    dialog().querySelector(".plugin-pick").click();
    await until(
      () => dialog()?.textContent.includes("example.weekday"),
      "ZIP import preview",
    );
    await delay(160);
    await snapshot("plugins-import");
    await invoke(dialog, "确认安装");
    await until(
      () => localCard() && button(localCard(), "启用"),
      "local install",
    );
    await invoke(localCard, "启用");
    await until(() => button(localCard(), "显示"), "local widget running");
    const current = (await api.Plugins()).find(
      (p) => p.id === "example.weekday",
    );
    check(
      current.running && !current.issue && current.source === "local",
      "local widget error",
    );
    document.querySelector(".market .toast")?.click();
    await delay(160);
    await snapshot("plugins-installed");
    await invoke(localCard, "停用");
    await until(() => button(localCard(), "启用"), "stop local");
    await invoke(localCard, "管理");
    await invoke(dialog, "卸载");
    await invoke(dialog, "取消");
    await until(() => !dialog() && localCard(), "cancel removal");
    await invoke(localCard, "管理");
    await invoke(dialog, "卸载");
    await invoke(dialog, "确认卸载");
    await until(() => !localCard(), "uninstall local");
    await invoke(clock, "管理");
    await invoke(dialog, "卸载");
    await invoke(dialog, "确认卸载");
    await until(
      () => document.querySelector(".market-empty"),
      "empty installed view",
    );
    check(!(await api.Plugins()).some((i) => i.installed), "registry cleanup");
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
    const visit = (title) =>
      document.querySelectorAll("aside button")[pages.indexOf(title)].click();
    visit("会话保活");
    const powerMode = () => document.querySelector(".power-settings select");
    const seconds = () => document.querySelector("#pulse-interval");
    const setMode = async (mode) => {
      powerMode().value = mode;
      powerMode().dispatchEvent(new Event("change", { bubbles: true }));
      await delay(80);
    };
    await until(powerMode, "keepalive page");
    await setMode("input");
    check(seconds().value === "60", "mouse interval");
    enter(seconds(), "73");
    await setMode("scroll");
    check(
      seconds().value === "240" &&
        !document.querySelector(".power-restore input").checked,
      "Scroll Lock defaults",
    );
    enter(seconds(), "14");
    await until(() => findButton("保存设置").disabled, "reject small interval");
    enter(seconds(), "251");
    await until(() => !findButton("保存设置").disabled, "allow valid interval");
    findButton("恢复默认 4 分钟").click();
    await until(() => seconds().value === "240", "restore interval");
    enter(seconds(), "251");
    document.querySelector(".power-restore input").click();
    document.querySelector(".power-settings input[type=checkbox]").click();
    await delay(100);
    findButton("保存设置").click();
    await until(async () => {
      const p = (await api.State()).cfg.Power;
      return (
        p.Enabled &&
        p.Mode === "scroll" &&
        p.ScrollInterval === 251 &&
        p.Interval === 73 &&
        p.RestoreScrollLock
      );
    }, "save scroll in simulation");
    document.querySelector(".toast")?.click();
    await delay(250);
    check(
      document.querySelector("main").scrollWidth <=
        document.querySelector("main").clientWidth + 1,
      "power overflow",
    );
    await snapshot("power-scroll");
    findButton("查看保活日志").click();
    await until(
      () =>
        document.querySelector(".hub-logs .entry") &&
        document.querySelector(".hub-logs").innerText.includes("251 秒"),
      "power log",
    );
    check(
      !!findButton("导出诊断") &&
        !document.querySelector(".hub-logs").innerText.includes("应用扫描"),
      "isolated diagnostics",
    );
    await snapshot("power-log");
    findButton("关机来源").click();
    await until(
      () =>
        document.querySelector(
          ".hub-logs .entry, .hub-logs .warning, .hub-logs .log-empty",
        ),
      "read system event summary",
    );
    findButton("最近活动").click();
    await until(
      () =>
        document.querySelector(".hub-logs .entry") && !findButton("导出诊断"),
      "all logs",
    );
    visit("会话保活");
    await until(
      () => seconds()?.value === "251" && powerMode().value === "scroll",
      "saved interval after navigation",
    );
    await setMode("input");
    check(seconds().value === "73", "preserve legacy mouse interval");
    await api.Power(s.cfg.Power);
    await until(
      async () => !(await api.State()).cfg.Power.Enabled,
      "restore disabled default",
    );
    openMarket();
    await until(() => clock(), "dark plugin market");
    await delay(300);
    check(
      document.querySelector("main").scrollWidth <=
        document.querySelector("main").clientWidth + 1,
      "plugins overflow",
    );
    await snapshot("plugins-narrow");
    window.runtime.WindowSetSize(1060, 738);
    await delay(400);
    await snapshot("plugins-dark");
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
