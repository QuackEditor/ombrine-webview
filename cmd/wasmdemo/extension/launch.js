"use strict";
const api = chrome;
const form = document.querySelector("form");
const splash = document.querySelector("main");
const statusLine = document.querySelector("[role=status]");
globalThis.browserGo = {hostFetch: true};
globalThis.browserGoStats = {};

async function start(address) {
  form.hidden = true;
  try {
    let target = "http://demo.test/";
    if (address) {
      const url = new URL(address.includes("://") ? address : "https://" + address);
      if (url.protocol !== "https:" || url.username || url.password || url.hostname.includes("*"))
        throw new Error("Enter an HTTPS address without credentials or wildcards.");
      const origins = ["https://" + url.hostname + "/*"];
      if (!url.hostname.startsWith("www.") && /[a-z]$/i.test(url.hostname) && url.hostname.includes("."))
        origins.push("https://www." + url.hostname + "/*");
      statusLine.textContent = "Waiting for site access…";
      if (!await api.permissions.request({origins}))
        throw new Error("Site access was declined. You can still open the offline demo.");

      // Resolve redirects for the user-entered address only. The module
      // starts at the final URL so its document has the correct origin.
      statusLine.textContent = "Opening " + url.hostname + "…";
      const head = await fetch(url, {method: "HEAD", credentials: "omit",
        referrerPolicy: "no-referrer", signal: AbortSignal.timeout(10000)}).catch(() => null);
      target = head?.redirected ? head.url : url.href;
      if (!target.startsWith("https://")) throw new Error("The site redirected outside HTTPS.");
    }
    statusLine.textContent = "Starting Ombrine…";
    const go = new Go();
    go.argv = ["browser", "-no-first-run", target];
    go.env = {HOME: "/home/web", LANG: navigator.language.replace("-", "_") + ".UTF-8"};
    const module = await fetch(api.runtime.getURL("browser.wasm.gz"));
    const bytes = module.body.pipeThrough(new DecompressionStream("gzip"));
    const response = new Response(bytes, {headers: {"Content-Type": "application/wasm"}});
    const result = await WebAssembly.instantiateStreaming(response, go.importObject);
    splash.hidden = true;
    await go.run(result.instance);
    location.reload();
  } catch (error) {
    statusLine.textContent = error.message;
    splash.hidden = form.hidden = false;
  }
}
form.addEventListener("submit", event => {
  event.preventDefault();
  const address = document.getElementById("address").value.trim();
  if (address) start(address);
});
document.getElementById("demo").addEventListener("click", () => start());
