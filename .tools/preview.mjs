// 开发预览：/ 和 /static/* 用磁盘上的新资源，其余请求转给正在跑的旧版后端。
// 这样改了 CSS/JS 不必重新编译 Go 就能在浏览器里看效果。
import http from "node:http";
import fs from "node:fs";
import path from "node:path";

const ASSETS = path.resolve((process.argv[2] || "").replace(/^\/([a-zA-Z])\//, "$1:/"));
const UPSTREAM = Number(process.argv[3] || 8791);
const PORT = Number(process.argv[4] || 8792);

if (!ASSETS || !fs.existsSync(path.join(ASSETS, "index.html"))) {
  console.error("assets 目录不对：", ASSETS);
  process.exit(1);
}

const TYPES = {
  ".html": "text/html; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".svg": "image/svg+xml",
  ".png": "image/png",
  ".ico": "image/x-icon",
};

function localAsset(urlPath) {
  let rel = urlPath === "/" ? "index.html" : urlPath.replace(/^\/static\//, "");
  const full = path.join(ASSETS, rel);
  if (!full.startsWith(ASSETS)) return null;
  return fs.existsSync(full) && fs.statSync(full).isFile() ? full : null;
}

const server = http.createServer((req, res) => {
  const url = new URL(req.url, "http://localhost");
  const isAsset = url.pathname === "/" || url.pathname.startsWith("/static/");
  if (isAsset) {
    const file = localAsset(url.pathname);
    if (file) {
      res.writeHead(200, {
        "content-type": TYPES[path.extname(file)] || "application/octet-stream",
        "cache-control": "no-store",
        "x-preview": "local",
      });
      return fs.createReadStream(file).pipe(res);
    }
    console.log("miss", url.pathname);
  }
  const proxy = http.request(
    { host: "127.0.0.1", port: UPSTREAM, path: req.url, method: req.method, headers: { ...req.headers, host: `127.0.0.1:${UPSTREAM}` } },
    (up) => {
      res.writeHead(up.statusCode || 502, up.headers);
      up.pipe(res);
    }
  );
  proxy.on("error", (e) => {
    res.writeHead(502, { "content-type": "text/plain" });
    res.end("upstream error: " + e.message);
  });
  req.pipe(proxy);
});

server.listen(PORT, "127.0.0.1", () => console.log(`preview on http://127.0.0.1:${PORT}/  assets=${ASSETS}`));
