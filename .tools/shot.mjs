// 用 headless Edge + CDP 打开页面、执行脚本、截图。
// 用法：node shot.mjs <url> <out.png> [evalScript] [afterMs]
import { spawn } from "node:child_process";
import fs from "node:fs";
import http from "node:http";
import os from "node:os";
import path from "node:path";

// 装到别处或换浏览器时用 EDGE_PATH 覆盖。
const EDGE = process.env.EDGE_PATH || "C:\\Program Files (x86)\\Microsoft\\Edge\\Application\\msedge.exe";
const [url, out, evalJs, waitMs, clipSel] = process.argv.slice(2);
const port = 9600 + Math.floor(Math.random() * 200);
const profile = fs.mkdtempSync(path.join(os.tmpdir(), "avshot-"));

const edge = spawn(
  EDGE,
  [
    "--headless=new",
    `--remote-debugging-port=${port}`,
    `--user-data-dir=${profile}`,
    "--window-size=1440,1000",
    "--hide-scrollbars",
    "--no-first-run",
    "--no-default-browser-check",
    "about:blank",
  ],
  { stdio: "ignore", detached: false }
);

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

function getJson(p) {
  return new Promise((resolve, reject) => {
    http
      .get({ host: "127.0.0.1", port, path: p }, (res) => {
        let b = "";
        res.on("data", (c) => (b += c));
        res.on("end", () => {
          try {
            resolve(JSON.parse(b));
          } catch (e) {
            reject(e);
          }
        });
      })
      .on("error", reject);
  });
}

async function target() {
  for (let i = 0; i < 40; i++) {
    try {
      const list = await getJson("/json/list");
      const page = list.find((t) => t.type === "page");
      if (page) return page.webSocketDebuggerUrl;
    } catch {}
    await sleep(250);
  }
  throw new Error("no devtools target");
}

const wsUrl = await target();
const ws = new WebSocket(wsUrl);
let seq = 0;
const pending = new Map();
ws.addEventListener("message", (ev) => {
  const msg = JSON.parse(ev.data);
  if (msg.method === "Runtime.exceptionThrown") {
    const d = msg.params.exceptionDetails;
    console.error("[page error]", d.text, d.exception?.description || d.exception?.value || "");
  }
  if (msg.method === "Runtime.consoleAPICalled" && msg.params.type === "error") {
    console.error("[console]", msg.params.args.map((a) => a.value || a.description || "").join(" "));
  }
  if (msg.id && pending.has(msg.id)) {
    const { resolve, reject } = pending.get(msg.id);
    pending.delete(msg.id);
    msg.error ? reject(new Error(msg.error.message)) : resolve(msg.result);
  }
});
await new Promise((r) => ws.addEventListener("open", r, { once: true }));

function send(method, params = {}) {
  const id = ++seq;
  return new Promise((resolve, reject) => {
    pending.set(id, { resolve, reject });
    ws.send(JSON.stringify({ id, method, params }));
  });
}

await send("Page.enable");
await send("Runtime.enable");
await send("Emulation.setDeviceMetricsOverride", { width: 1440, height: 1000, deviceScaleFactor: 1, mobile: false });
await send("Page.navigate", { url });
await sleep(Number(waitMs || 2500));

if (evalJs) {
  const res = await send("Runtime.evaluate", { expression: evalJs, awaitPromise: true, returnByValue: true });
  if (res.exceptionDetails) console.error("eval error:", JSON.stringify(res.exceptionDetails.exception?.description || res.exceptionDetails));
  else if (res.result && res.result.value !== undefined) console.log(JSON.stringify(res.result.value, null, 2));
  await sleep(600);
}

// clipSel 给了就只截那个元素（带 12px 内边距），用来做 README 里的特写。
let clip;
if (clipSel) {
  // "#a||#b" 表示从 a 的顶边到 b 的底边，用来截「连续几行」。
  const [from, to] = clipSel.split("||");
  const box = await send("Runtime.evaluate", {
    expression: `(() => {
      const a = document.querySelector(${JSON.stringify(from)});
      const b = ${to ? `document.querySelector(${JSON.stringify(to)})` : "a"};
      if (!a || !b) return null;
      const ra = a.getBoundingClientRect(), rb = b.getBoundingClientRect();
      return { x: Math.min(ra.x, rb.x), y: ra.y, width: Math.max(ra.right, rb.right) - Math.min(ra.x, rb.x), height: rb.bottom - ra.y };
    })()`,
    returnByValue: true,
  });
  const r = box.result && box.result.value;
  if (r) {
    clip = { x: Math.max(0, r.x - 12), y: Math.max(0, r.y - 12), width: r.width + 24, height: r.height + 24, scale: 1 };
  }
}

const shot = await send("Page.captureScreenshot", { format: "png", captureBeyondViewport: false, ...(clip ? { clip } : {}) });
fs.writeFileSync(out, Buffer.from(shot.data, "base64"));
console.log("saved", out);

ws.close();
edge.kill();
await sleep(300);
try {
  fs.rmSync(profile, { recursive: true, force: true });
} catch {}
process.exit(0);
