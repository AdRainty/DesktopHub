// Only injected by the pluginintegration test, inside the actual sandbox.
async function checkWidget(id) {
  function check(ok, reason) {
    if (!ok) throw new Error(reason);
  }
  const el = (selector) => document.querySelector(selector);
  const all = (selector) => Array.from(document.querySelectorAll(selector));
  const enter = (selector, value) => {
    el(selector).value = value;
    el(selector).dispatchEvent(new Event("input"));
  };
  try {
    await new Promise((done) =>
      window.addEventListener("load", done, { once: true }),
    );
    // DOMContentLoaded tells the host to show the window. Its first resize
    // can arrive after load, especially on a cold WebView2 profile.
    if (!innerWidth || !innerHeight) {
      await new Promise((done) => {
        const observer = new ResizeObserver(() => {
          if (innerWidth && innerHeight) {
            observer.disconnect();
            done();
          }
        });
        observer.observe(document.documentElement);
      });
    }
    await document.fonts.ready;
    await new Promise(requestAnimationFrame);
    check(document.visibilityState === "visible", "hidden WebView2");
    check(innerWidth >= 200 && innerHeight >= 95, "empty viewport");
    check(
      window.origin === "null" && typeof window.go === "undefined",
      "origin/bridge",
    );
    let isolated = false;
    try {
      void parent.document;
    } catch {
      isolated = true;
    }
    check(isolated, "parent DOM accessible");
    let blocked = false;
    try {
      await fetch("data:text/plain,offline-probe");
    } catch {
      blocked = true;
    }
    check(blocked, "CSP connect-src");
    try {
      hub.save("界".repeat(11000));
      throw new Error("excessive UTF-8 payload accepted");
    } catch (e) {
      check(e.message.includes("32 KiB"), e.message);
    }
    switch (id) {
      case "hub.clock":
        check(/^\d\d:\d\d:\d\d$/.test(el("#face").innerText), "time");
        el("#face").click();
        check(el("#face small") && el("#date").innerText, "12 hour clock");
        break;
      case "hub.note":
        enter("textarea", "abc中文");
        check(el("#counter").innerText === "5 / 3000", "note count");
        break;
      case "hub.color":
        enter("#hex", "#FF00AB");
        check(el("#rgb").innerText === "rgb(255, 0, 171)", "hex to rgb");
        enter("input[type=range]", "127");
        check(el("#hex").value === "#7F00AB", "rgb to hex");
        break;
      case "hub.text":
        enter("textarea", "A中\n文🙂");
        check(
          all("b")
            .map((n) => n.innerText)
            .join() === "5,2,2",
          "counts",
        );
        el("button").click();
        check(
          el("textarea").value === "" && el("b").innerText === "0",
          "clear",
        );
        break;
      case "hub.focus":
        check(el("#time").innerText === "25:00", "initial time");
        el("#mode button:last-child").click();
        check(el("#time").innerText === "05:00", "break");
        el("#toggle").click();
        check(el("#toggle").innerText === "暂停", "start");
        el("#toggle").click();
        el("#reset").click();
        check(
          el("#time").innerText === "05:00" &&
            el("#toggle").innerText === "开始",
          "reset",
        );
        break;
      case "hub.progress":
        check(all("section i").length === 3, "missing progress");
        all("section").forEach((row) => {
          const pct = parseFloat(row.querySelector("b").textContent);
          check(
            pct >= 0 &&
              pct <= 100 &&
              parseFloat(row.querySelector("i").style.width) === pct,
            "percent",
          );
        });
        break;
      case "example.weekday":
        check(el("#count").innerText.startsWith("今年"), "year");
        el("#date").click();
        check(el("#count").innerText.startsWith("本周"), "week");
        break;
      default:
        throw new Error("no checks for " + id);
    }
    const root = document.documentElement;
    check(
      root.scrollWidth <= innerWidth + 1 &&
        root.scrollHeight <= innerHeight + 1,
      "layout " +
        [innerWidth, innerHeight, root.scrollWidth, root.scrollHeight].join(
          "/",
        ),
    );
    hub.save({ checked: id });
  } catch (e) {
    hub.save({ failed: String(e) });
  }
}
