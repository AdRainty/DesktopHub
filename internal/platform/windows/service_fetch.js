// Executed once, only in the dedicated profile on the configured site.
// Browser-managed credentials include HttpOnly cookies. No cookie is exposed.
(async () => {
  const [path, body] = __DATA__;
  const stop = new AbortController();
  const deadline = setTimeout(() => stop.abort(), 16000);
  const post = (kind, http = 0, body = null) =>
    window.chrome.webview.postMessage(JSON.stringify({ kind, http, body }));
  try {
    const response = await fetch(path, {
      method: "POST",
      mode: "same-origin",
      credentials: "same-origin",
      cache: "no-store",
      redirect: "manual",
      signal: stop.signal,
      headers: {
        "Content-Type": "application/json;charset=UTF-8",
        Accept: "application/json",
        "X-Requested-With": "XMLHttpRequest",
      },
      body,
    });
    if (response.type === "opaqueredirect") return post("redirect");
    const reader = response.body?.getReader();
    if (!reader) return post("empty", response.status);
    const decoder = new TextDecoder();
    let text = "",
      size = 0;
    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      size += value.byteLength;
      if (size > 6 * 1024 * 1024) {
        stop.abort();
        return post("overflow", response.status);
      }
      text += decoder.decode(value, { stream: true });
    }
    text += decoder.decode();
    try {
      post("json", response.status, JSON.parse(text));
    } catch {
      post(/^\s*</.test(text) ? "html" : "invalid", response.status);
    }
  } catch {
    post("network");
  } finally {
    clearTimeout(deadline);
  }
})();
