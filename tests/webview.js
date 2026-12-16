(async () => {
  const api = new Proxy(window.go.panel.Client, {
      get:
        (c, k) =>
        (...args) =>
          c.Call(k, args),
    }),
    emit = (...v) => window.runtime.EventsEmit("test-report", ...v);
  const delay = (ms) => new Promise((r) => setTimeout(r, ms));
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
    const pages = [
      "概览",
      "定时关机",
      "会话保活",
      "快捷启动",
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
      emit("page" + index);
    }
    await api.Theme("dark");
    await until(
      () => document.querySelector(".app").dataset.theme === "dark",
      "theme",
    );
    document.querySelector("aside button").click();
    await delay(300);
    emit("dark");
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
      Pinned: true,
    });
    const item = (await api.State()).quick.recent[0];
    check(item.Name === "测试网址", "pin");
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
