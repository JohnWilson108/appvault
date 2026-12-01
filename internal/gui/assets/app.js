/* AppVault UI — plain DOM, no framework, no network access beyond 127.0.0.1. */

const $ = (sel, root = document) => root.querySelector(sel);
const $$ = (sel, root = document) => [...root.querySelectorAll(sel)];

let S = { apps: [], snapshots: [], vault: "", version: "", machine: "" };
let D = null;               // last discovery result
const sel = new Set();
let busy = false;

/* ───────── 工具 ───────── */

const esc = (s) =>
  String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));

function fmtSize(n) {
  n = Number(n) || 0;
  if (n < 1024) return n + " B";
  const units = ["KB", "MB", "GB", "TB"];
  let i = -1;
  do { n /= 1024; i++; } while (n >= 1024 && i < units.length - 1);
  return n.toFixed(n >= 10 ? 0 : 1) + " " + units[i];
}

function ago(iso) {
  const t = new Date(iso).getTime();
  if (!t) return "";
  const d = (Date.now() - t) / 1000;
  if (d < 60) return "刚刚";
  if (d < 3600) return Math.floor(d / 60) + " 分钟前";
  if (d < 86400) return Math.floor(d / 3600) + " 小时前";
  if (d < 86400 * 30) return Math.floor(d / 86400) + " 天前";
  return Math.floor(d / 86400 / 30) + " 个月前";
}

function stamp(iso) {
  const d = new Date(iso);
  if (isNaN(d)) return "";
  const p = (n) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`;
}

function toast(msg, kind = "") {
  const el = document.createElement("div");
  el.className = "toast " + kind;
  el.textContent = msg;
  $("#toasts").appendChild(el);
  setTimeout(() => {
    el.style.transition = "opacity .25s, transform .25s";
    el.style.opacity = "0";
    el.style.transform = "translateY(6px)";
    setTimeout(() => el.remove(), 260);
  }, 2800);
}

async function api(path, body) {
  const opt = body === undefined
    ? { cache: "no-store" }
    : { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) };
  // Polling endpoints must never be served from a cache, so every GET is
  // uniquely stamped.
  if (body === undefined) path += (path.includes("?") ? "&" : "?") + "_t=" + Date.now();
  const res = await fetch(path, opt);
  let data = {};
  try { data = await res.json(); } catch { /* empty body */ }
  if (!res.ok) throw new Error(data.error || "请求失败 (" + res.status + ")");
  return data;
}

const qs = (o) => Object.entries(o).map(([k, v]) => k + "=" + encodeURIComponent(v)).join("&");

function slug(s) {
  return String(s || "").toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "");
}

/* ───────── 语法高亮 ───────── */

const HL = {
  json: {
    re: /\/\/[^\n]*|\/\*[\s\S]*?\*\/|"(?:\\.|[^"\\])*"|-?\b\d+(?:\.\d+)?(?:[eE][+-]?\d+)?\b|\b(?:true|false|null)\b/g,
    cls(m, code) {
      const t = m[0];
      if (t[0] === "/") return "t-c";
      if (t[0] === '"') return /^\s*:/.test(code.slice(m.index + t.length)) ? "t-k" : "t-s";
      if (/^(true|false|null)$/.test(t)) return "t-b";
      return "t-n";
    },
  },
  yaml: {
    re: /^[ \t]*#[^\n]*|^[ \t]*-(?=[ \t])|^[ \t]*[^\s#][^:\n]*?(?=[ \t]*:(?:[ \t]|$))|"(?:\\.|[^"\\])*"|'(?:''|[^'])*'|\b(?:true|false|null|yes|no|on|off)\b|-?\b\d+(?:\.\d+)?\b/gm,
    cls(m) {
      const t = m[0];
      if (/^[ \t]*#/.test(t)) return "t-c";
      if (/^[ \t]*-$/.test(t)) return "t-t";
      if (t[0] === '"' || t[0] === "'") return "t-s";
      if (/^(true|false|null|yes|no|on|off)$/i.test(t)) return "t-b";
      if (/^-?\d/.test(t)) return "t-n";
      return "t-k";
    },
  },
  xml: {
    re: /<!--[\s\S]*?-->|<\/?[\w:.-]+|\/?>|[\w:.-]+(?=[ \t]*=)|"(?:[^"]*)"|'(?:[^']*)'/g,
    cls(m) {
      const t = m[0];
      if (t.startsWith("<!--")) return "t-c";
      if (t[0] === '"' || t[0] === "'") return "t-s";
      if (t[0] === "<" || t === ">" || t === "/>") return "t-t";
      return "t-a";
    },
  },
  ini: {
    re: /^[ \t]*[;#][^\n]*|^\[[^\]\n]*\]|^[ \t]*[^=:;\r\n[][^=:\r\n]*(?=[ \t]*[=:])|"(?:\\.|[^"\\])*"|-?\b\d+(?:\.\d+)?\b/gm,
    cls(m) {
      const t = m[0];
      if (/^[ \t]*[;#]/.test(t)) return "t-c";
      if (/^\[/.test(t)) return "t-t";
      if (t[0] === '"') return "t-s";
      if (/^-?\d/.test(t)) return "t-n";
      return "t-k";
    },
  },
};
HL.reg = HL.ini;
HL.toml = HL.ini;

function highlight(code, lang) {
  const rule = HL[lang];
  if (!rule) return esc(code);
  let out = "", last = 0;
  for (const m of code.matchAll(rule.re)) {
    out += esc(code.slice(last, m.index));
    out += `<span class="${rule.cls(m, code)}">${esc(m[0])}</span>`;
    last = m.index + m[0].length;
  }
  return out + esc(code.slice(last));
}

/* ───────── 状态加载 ───────── */

async function load() {
  const s = await api("/api/state");
  S = s;
  sel.clear();
  for (const a of s.apps) {
    if (a.detected && !a.disabled && !a.missing) sel.add(a.id);
  }
  renderHero();
  renderApps();
  renderSnapshots();
  renderSettings();
  updateDock();

  const warn = $("#warnbar");
  if (s.warnings && s.warnings.length) {
    warn.classList.remove("hidden");
    warn.innerHTML = `<span>⚠︎</span><div>有 ${s.warnings.length} 个配置文件读不出来：<br>${s.warnings
      .map((w) => esc(w)).join("<br>")}</div>`;
  } else {
    warn.classList.add("hidden");
  }
}

function latest() {
  return S.snapshots && S.snapshots.length ? S.snapshots[0] : null;
}

function renderHero() {
  const s = latest();
  const when = $("#hero-when");
  const meta = $("#hero-meta");
  if (!s) {
    when.textContent = "还没有备份";
    meta.textContent = "选择下面的应用，点右下角的按钮存下第一份配置";
    $("#btn-preview").disabled = true;
    $("#btn-restore-latest").disabled = true;
    return;
  }
  when.textContent = ago(s.created);
  const bits = [`${s.apps} 个应用`, `${s.files} 个文件`, fmtSize(s.size)];
  if (s.redacted) bits.push(`${s.redacted} 处密钥已脱敏`);
  if (s.note) bits.push("「" + s.note + "」");
  meta.textContent = stamp(s.created) + " · " + bits.join(" · ");
  $("#btn-preview").disabled = false;
  $("#btn-restore-latest").disabled = false;
}

function renderApps() {
  const grid = $("#app-grid");
  if (!S.apps.length) {
    grid.innerHTML = `<div class="empty" style="grid-column:1/-1">
      <h3>还没有任何应用</h3>
      <p>去「发现」页扫一下本机，或者用「+ 手动添加」指定配置目录。</p>
    </div>`;
    return;
  }

  grid.innerHTML = S.apps
    .map((a) => {
      const on = sel.has(a.id);
      const usable = a.detected && !a.disabled && !a.missing;
      let badge = "";
      if (a.disabled) badge = `<span class="chip">已停用</span>`;
      else if (!a.detected) badge = `<span class="chip">未安装</span>`;
      else if (a.missing) badge = `<span class="chip warn">没有配置</span>`;
      else badge = `<span class="chip ok">已安装</span>`;

      const meta = a.detected
        ? [a.files ? `${a.files} 个文件` : "", a.size ? fmtSize(a.size) : "", a.registry ? `${a.registry} 个注册表项` : "", a.commands ? `${a.commands} 条命令输出` : ""]
            .filter(Boolean)
            .join(" · ") || "暂无可采集内容"
        : "这台机器上没有检测到";

      const redacted = a.redacted ? `<span class="chip warn">密钥脱敏</span>` : "";
      const origin = a.origin === "builtin" ? "" : `<span class="chip">自定义</span>`;

      return `<label class="app ${on ? "on" : ""} ${usable ? "" : "off"}" data-id="${esc(a.id)}" title="右键查看配置位置">
        <span class="box"><svg viewBox="0 0 16 16" width="11" height="11" fill="none" stroke="#fff" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 8.5l3.2 3.2L13 4.8"/></svg></span>
        <div class="app-body">
          <div class="app-name">${esc(a.name)} ${badge} ${redacted} ${origin}</div>
          <div class="app-id">${esc(a.id)}</div>
          <div class="app-meta">${esc(meta)}</div>
        </div>
        <button class="link" data-rule="${esc(a.id)}" title="编辑采集规则">规则</button>
      </label>`;
    })
    .join("");
}

function updateDock() {
  $("#dock-count").textContent = sel.size;
  $("#btn-pack").disabled = busy || sel.size === 0;
  $("#sel-hint").textContent = `已选 ${sel.size} / ${S.apps.filter((a) => a.detected && !a.missing).length} 个可备份`;
}

function renderSnapshots() {
  const list = $("#snap-list");
  if (!S.snapshots.length) {
    list.innerHTML = `<div class="empty">
      <h3>还没有快照</h3>
      <p>回到「备份」页，点一下按钮就会生成第一份。</p>
    </div>`;
    return;
  }
  list.innerHTML = S.snapshots
    .map(
      (s, i) => `<div class="snap" data-id="${esc(s.id)}">
      <div class="snap-main">
        <div class="snap-title">
          <span class="snap-id">${esc(s.id)}</span>
          <span class="snap-ago">${ago(s.created)}${i === 0 ? " · 最新" : ""}</span>
        </div>
        <div class="snap-meta">
          <span>${stamp(s.created)}</span>
          <span>${s.apps} 个应用</span>
          <span>${s.files} 个文件</span>
          <span>${fmtSize(s.size)}</span>
          ${s.redacted ? `<span class="chip warn">${s.redacted} 处脱敏</span>` : ""}
        </div>
        ${s.note ? `<div class="snap-note">${esc(s.note)}</div>` : ""}
      </div>
      <div class="snap-actions">
        <button class="btn ghost sm" data-act="browse">文件</button>
        <button class="btn ghost sm" data-act="diff">差异</button>
        <button class="btn ghost sm" data-act="verify">校验</button>
        <button class="btn primary sm" data-act="restore">还原</button>
      </div>
    </div>`
    )
    .join("");
}

function renderSettings() {
  $("#set-vault").textContent = S.vault || "—";
  $("#set-machine").textContent = S.machine || "—";
  $("#set-version").textContent = "AppVault " + (S.version || "");
  const exp = (S.settings && S.settings.export_dir) || "";
  $("#set-export").textContent = exp || "默认放桌面";
  const roots = (S.settings && S.settings.scan_roots) || [];
  $("#set-roots").textContent = roots.length ? roots.join("  ") : "默认的 APPDATA / Program Files";
}

/* ───────── 右键菜单 ───────── */

/* 一个应用会同时从好几个目录读配置，右键就是为这件事准备的：
   菜单里每一项都是一个真实路径，点开资源管理器或复制走。 */
const CTX = { el: null };

function closeCtx() {
  if (CTX.el) {
    CTX.el.remove();
    CTX.el = null;
  }
}

function menuAt(x, y, items, title) {
  closeCtx();
  const valid = items.filter(Boolean);
  if (!valid.length) return;
  const el = document.createElement("div");
  el.className = "ctxmenu";
  el.innerHTML =
    (title ? `<div class="ctx-title">${esc(title)}</div>` : "") +
    valid
      .map((it, i) =>
        it === "-"
          ? `<div class="ctx-sep"></div>`
          : `<button class="ctx-it" data-i="${i}" ${it.disabled ? "disabled" : ""}>
               <span class="ctx-label">${esc(it.label)}</span>
               ${it.hint ? `<span class="ctx-hint">${esc(it.hint)}</span>` : ""}
             </button>`
      )
      .join("");
  document.body.appendChild(el);
  // 贴着右/下边缘时翻转，避免菜单跑出窗口。
  const box = el.getBoundingClientRect();
  el.style.left = Math.max(8, Math.min(x, window.innerWidth - box.width - 8)) + "px";
  el.style.top = Math.max(8, Math.min(y, window.innerHeight - box.height - 8)) + "px";
  el.addEventListener("click", (e) => {
    const b = e.target.closest(".ctx-it");
    if (!b || b.disabled) return;
    const item = valid[Number(b.dataset.i)];
    closeCtx();
    if (item && item.run) item.run();
  });
  CTX.el = el;
}

async function copyText(text) {
  try {
    await navigator.clipboard.writeText(text);
    toast("已复制", "ok");
  } catch {
    const ta = document.createElement("textarea");
    ta.value = text;
    document.body.appendChild(ta);
    ta.select();
    document.execCommand("copy");
    ta.remove();
    toast("已复制", "ok");
  }
}

function revealPath(path) {
  api("/api/reveal", { target: "path", path }).catch((err) => toast(err.message, "err"));
}

/* 应用卡片：路径来自 profile 本身，需要后端展开 %APPDATA% 之类的变量。 */
async function appPathMenu(x, y, id, name) {
  let data;
  try {
    data = await api("/api/paths?" + qs({ id }));
  } catch (err) {
    toast(err.message, "err");
    return;
  }
  const paths = data.paths || [];
  const keys = data.registry || [];
  const items = [];
  paths.slice(0, 6).forEach((p) => {
    items.push({
      label: !p.exists ? "（路径不在这台机器上）" : p.kind === "file" ? "在资源管理器里定位文件" : "打开配置目录",
      hint: p.template,
      disabled: !p.exists,
      run: () => revealPath(p.path),
    });
  });
  if (paths.length > 6) items.push({ label: `…还有 ${paths.length - 6} 个目录`, disabled: true });
  if (keys.length) {
    items.push("-");
    keys.slice(0, 4).forEach((k) =>
      items.push({ label: "复制注册表路径", hint: k, run: () => copyText(k) })
    );
  }
  if (!paths.length && !keys.length) items.push({ label: "这个应用没有配置来源", disabled: true });
  items.push("-");
  items.push({
    label: "复制全部路径",
    disabled: paths.length === 0,
    run: () => copyText(paths.map((p) => p.path).join("\r\n")),
  });
  items.push({ label: "编辑采集规则", run: () => openProfile(data.id) });
  menuAt(x, y, items, name || data.name);
}

/* 发现页卡片：路径是扫描当场读到的绝对路径，不用再问后端。 */
function discoverPathMenu(x, y, s) {
  const configs = s.configs || [];
  const items = [];
  configs.slice(0, 6).forEach((c) =>
    items.push({ label: "打开配置目录", hint: c.template, run: () => revealPath(c.path) })
  );
  if (configs.length > 6) items.push({ label: `…还有 ${configs.length - 6} 个目录`, disabled: true });
  if (!configs.length) items.push({ label: "没找到配置目录", disabled: true });
  if ((s.install_dirs || []).length) {
    items.push({
      label: "打开安装目录",
      hint: s.install_dirs[0],
      run: () => revealPath(s.install_dirs[0]),
    });
  }
  items.push("-");
  items.push({
    label: "复制全部路径",
    disabled: configs.length === 0,
    run: () => copyText(configs.map((c) => c.path).join("\r\n")),
  });
  if (configs.length && !s.covered_by) {
    items.push({ label: "添加并备份", run: () => addSuggestion(s) });
    items.push({ label: "查看将要写入的规则", run: () => openYAMLPreview(s) });
  }
  if (s.covered_by) {
    items.push({ label: "查看已有 profile", run: () => openProfile(s.covered_by) });
  } else if (!configs.length) {
    items.push({
      label: "手动指定配置目录",
      run: () => {
        showView("backup");
        $("#btn-add-manual").click();
      },
    });
  }
  menuAt(x, y, items, s.name);
}

document.addEventListener("contextmenu", (e) => {
  const appEl = e.target.closest("#app-grid .app");
  if (appEl) {
    e.preventDefault();
    const a = S.apps.find((x) => x.id === appEl.dataset.id);
    return appPathMenu(e.clientX, e.clientY, appEl.dataset.id, a && a.name);
  }
  const card = e.target.closest("#disc-list .dcard");
  if (card && D) {
    const s = (D.suggestions || []).find((x) => x.id === card.dataset.id);
    if (!s) return;
    e.preventDefault();
    return discoverPathMenu(e.clientX, e.clientY, s);
  }
});
document.addEventListener("mousedown", (e) => {
  if (CTX.el && !e.target.closest(".ctxmenu")) closeCtx();
});
document.addEventListener("scroll", closeCtx, true);
window.addEventListener("blur", closeCtx);

/* ───────── 弹层 ───────── */

function openSheet(html, wide) {
  const sheet = $("#sheet");
  sheet.className = "sheet" + (wide ? " wide" : "");
  sheet.onclick = null; // per-sheet row handlers are re-attached by the caller
  sheet.innerHTML = html;
  $("#overlay").classList.remove("hidden");
}

function closeSheet() {
  $("#overlay").classList.add("hidden");
  $("#sheet").innerHTML = "";
}

$("#overlay").addEventListener("click", (e) => {
  if (e.target.id === "overlay") closeSheet();
});
document.addEventListener("keydown", (e) => {
  if (e.key === "Escape") closeCtx();
  if (e.key === "Escape" && !$("#overlay").classList.contains("hidden") && !busy) closeSheet();
});

/* ───────── 备份流程 ───────── */

async function runPack(ids, note) {
  if (busy || !ids.length) return;
  busy = true;
  updateDock();

  openSheet(`
    <div class="sheet-head">
      <h3>正在备份</h3>
      <p>逐个读取配置文件，密码与 token 会在写入前替换成掩码。</p>
    </div>
    <div class="sheet-body" id="prog"></div>
    <div class="sheet-foot"><button class="btn ghost" disabled>完成前请稍候…</button></div>`);

  let job;
  try {
    job = (await api("/api/pack", { ids, note })).job;
  } catch (err) {
    busy = false;
    closeSheet();
    updateDock();
    return toast(err.message, "err");
  }

  const seen = new Map();
  const paint = (events) => {
    for (const ev of events) seen.set(ev.id, ev);
    $("#prog").innerHTML = [...seen.values()]
      .map((ev) => {
        let icon = `<div class="spinner"></div>`;
        let text = `<span class="stat-text">读取中…</span>`;
        if (ev.status === "ok") {
          icon = `<span class="dot new"></span>`;
          const bits = [ev.files ? ev.files + " 文件" : "", ev.registry ? ev.registry + " 注册表" : "", ev.size ? fmtSize(ev.size) : ""]
            .filter(Boolean)
            .join(" · ");
          text = `<span class="stat-text">${bits}${ev.redacted ? ` · ${ev.redacted} 处脱敏` : ""}</span>`;
        } else if (ev.status === "skipped") {
          icon = `<span class="dot same"></span>`;
          text = `<span class="stat-text">${esc(ev.message || "跳过")}</span>`;
        } else if (ev.status === "error") {
          icon = `<span class="dot error"></span>`;
          text = `<span class="stat-text" style="color:var(--red)">${esc(ev.message || "失败")}</span>`;
        }
        return `<div class="prog-row">${icon}<span class="name">${esc(ev.name || ev.id)}</span>${text}</div>`;
      })
      .join("");
  };

  const poll = setInterval(async () => {
    let st;
    try {
      st = await api("/api/job?id=" + encodeURIComponent(job));
    } catch {
      return;
    }
    paint(st.events || []);
    if (!st.done) return;

    clearInterval(poll);
    busy = false;
    updateDock();

    if (st.error) {
      closeSheet();
      toast(st.error, "err");
      await load();
      return;
    }
    const s = st.snapshot;
    setTimeout(async () => {
      closeSheet();
      $("#note").value = "";
      toast(`已保存快照 ${s.id}（${s.apps} 个应用 · ${fmtSize(s.size)}）`, "ok");
      await load();
    }, 450);
  }, 260);
}

function startPack() {
  const ids = [...sel];
  if (!ids.length) return toast("先选至少一个应用", "err");
  runPack(ids, $("#note").value.trim());
}

/* ───────── 差异与还原 ───────── */

async function showPlan(snapshot, mode) {
  if (busy) return;
  busy = true;
  try {
    const { plan, names } = await api("/api/plan", { snapshot });
    busy = false;
    renderPlan(plan, names, mode);
  } catch (err) {
    busy = false;
    toast(err.message, "err");
  }
}

function renderPlan(p, names, mode) {
  const groups = new Map();
  for (const f of p.files || []) {
    if (!groups.has(f.app)) groups.set(f.app, []);
    groups.get(f.app).push({ ...f, kind: "file" });
  }
  for (const r of p.registry || []) {
    if (!groups.has(r.app)) groups.set(r.app, []);
    groups.get(r.app).push({ ...r, kind: "reg" });
  }

  const order = { changed: 0, new: 1, redacted: 2, error: 3, same: 4 };
  const body = [...groups.entries()]
    .map(([app, rows]) => {
      rows.sort((a, b) => (order[a.state] ?? 9) - (order[b.state] ?? 9));
      const shown = rows.filter((r) => r.state !== "same");
      const same = rows.length - shown.length;
      const list = (shown.length ? shown : rows.slice(0, 3))
        .slice(0, 40)
        .map((r) => {
          const label = r.kind === "reg" ? r.key : r.rel;
          const detail =
            r.state === "new" ? fmtSize(r.size)
            : r.state === "changed" ? `${fmtSize(r.old_size)} → ${fmtSize(r.size)}`
            : r.state === "redacted" ? "含掩码，将跳过"
            : r.state === "error" ? r.error
            : "";
          return `<div class="change"><span class="dot ${r.state}"></span><span class="rel" title="${esc(label)}">${esc(label)}</span><span class="dim">${esc(detail)}</span></div>`;
        })
        .join("");
      return `<div class="group">
        <div class="group-title">${esc(names[app] || app)} <span class="app-id">${esc(app)}</span></div>
        ${list}
        ${same ? `<div class="change"><span class="dot same"></span><span class="dim">其余 ${same} 项与当前机器一致</span></div>` : ""}
      </div>`;
    })
    .join("") || `<div class="empty"><h3>没有可还原的内容</h3><p>这个快照里没有任何文件记录。</p></div>`;

  const nothing = p.added + p.changed === 0;
  const action =
    mode === "restore"
      ? `<button class="btn ghost" data-close>取消</button>
         <button class="btn primary" id="do-restore" ${nothing ? "disabled" : ""}>确认还原</button>`
      : `<button class="btn ghost" data-close>关闭</button>
         <button class="btn primary" id="do-restore" ${nothing ? "disabled" : ""}>还原这份快照</button>`;

  openSheet(`
    <div class="sheet-head">
      <h3>${mode === "restore" ? "还原前先看一眼" : "这份快照与当前机器的差异"}</h3>
      <p>快照 ${esc(p.snapshot_id)} · ${stamp(p.created)}${p.note ? " · " + esc(p.note) : ""}</p>
    </div>
    <div class="sheet-body">
      <div class="summary-grid">
        <div class="stat g"><b>${p.added}</b><span>本机缺失</span></div>
        <div class="stat a"><b>${p.changed}</b><span>内容不同</span></div>
        <div class="stat"><b>${p.same}</b><span>完全一致</span></div>
        <div class="stat a"><b>${p.redacted}</b><span>脱敏跳过</span></div>
      </div>
      ${p.errors ? `<p class="muted" style="font-size:12.5px">有 ${p.errors} 项读不到，已跳过。</p>` : ""}
      ${body}
      <p class="foot-note" style="margin-top:16px">
        还原会覆盖本机现在的同名文件。被替换的旧文件会自动备份到仓库的 <code>backups</code> 目录，
        所以做错了也能拿回来。含掩码的文件不会被写入，避免把 <code>***REDACTED***</code> 写进真实配置。
      </p>
    </div>
    <div class="sheet-foot">${action}</div>`);

  $$("[data-close]").forEach((b) => b.addEventListener("click", closeSheet));
  const btn = $("#do-restore");
  if (btn) btn.addEventListener("click", () => doRestore(p.snapshot_id));
}

async function doRestore(snapshot) {
  busy = true;
  const btn = $("#do-restore");
  if (btn) { btn.disabled = true; btn.textContent = "正在写入…"; }
  try {
    const res = await api("/api/restore", { snapshot });
    busy = false;
    closeSheet();
    const bits = [`写入 ${res.written} 个文件`];
    if (res.imported) bits.push(`导入 ${res.imported} 个注册表项`);
    toast(bits.join("，"), "ok");
    if (res.skipped) toast(`${res.skipped} 个含掩码的文件已跳过，请手动补回密钥`, "err");
    if (res.failed && res.failed.length) toast(`${res.failed.length} 项失败`, "err");
    await load();
  } catch (err) {
    busy = false;
    if (btn) { btn.disabled = false; btn.textContent = "确认还原"; }
    toast(err.message, "err");
  }
}

/* ───────── 发现 ───────── */

async function loadDiscover(refresh) {
  const list = $("#disc-list");
  list.innerHTML = `<div class="empty"><h3>正在扫描…</h3><p>读注册表和各个包管理器的安装记录，第一次可能要几秒。</p></div>`;
  $("#btn-scan").disabled = true;
  try {
    D = await api("/api/discover" + (refresh ? "?refresh=1" : ""));
  } catch (err) {
    list.innerHTML = `<div class="empty"><h3>扫描失败</h3><p>${esc(err.message)}</p></div>`;
    $("#btn-scan").disabled = false;
    return;
  }
  $("#btn-scan").disabled = false;
  renderDiscover();
}

function managerLabel(id) {
  const m = (D && D.sources || []).find((x) => x.id === id);
  return m ? m.name : id;
}

/* 当前筛选。来源与状态是单选的，和卸载器里的过滤器一样：
   点一个来源就只看它，再点一次取消。 */
const DF = { q: "", source: "", status: "all", hideSystem: true };

function visibleSuggestions() {
  if (!D) return [];
  const q = DF.q.trim().toLowerCase();
  return D.suggestions.filter((s) => {
    const hasConfigs = !!(s.configs && s.configs.length);
    if (DF.hideSystem && s.system) return false;
    if (DF.source && !(s.sources || []).includes(DF.source)) return false;
    if (DF.status === "backup" && !hasConfigs) return false;
    if (DF.status === "installed" && hasConfigs) return false;
    if (!q) return true;
    const hay = [s.name, s.id, s.package_id, ...(s.configs || []).map((c) => c.template), ...(s.install_dirs || [])]
      .join(" ")
      .toLowerCase();
    return hay.includes(q);
  });
}

function renderSourceBar() {
  const bar = $("#disc-sources");
  if (!D) {
    bar.innerHTML = "";
    return;
  }
  // 悬停说明这个来源是怎么读出来的（winget 调命令，其余读磁盘）。
  const noteOf = (id) => {
    const m = (D.sources || []).find((x) => x.id === id);
    return (m && m.note) || "只看这个来源";
  };
  const chip = (id, label, count, on) =>
    `<button class="src-chip ${on ? "on" : ""}" data-src="${esc(id)}" title="${esc(noteOf(id))}">${esc(
      label
    )}${count != null ? `<b>${count}</b>` : ""}</button>`;
  // 计数按当前「系统组件」开关算，否则 npm 会显示 5 但仍然只列出 3 条。
  const pool = D.suggestions.filter((s) => !DF.hideSystem || !s.system);
  const parts = [chip("", "全部来源", pool.length, !DF.source)];
  (D.sources || []).forEach((m) => {
    const n = pool.filter((s) => (s.sources || []).includes(m.id)).length;
    if (!n) return;
    parts.push(chip(m.id, m.name, n, DF.source === m.id));
  });
  parts.push(
    `<button class="src-chip ${DF.hideSystem ? "on" : ""}" data-sys="1" title="包管理器自带的工具，不是你自己装的">
       ${DF.hideSystem ? "已隐藏系统组件" : "显示系统组件"}</button>`
  );
  bar.innerHTML = parts.join("");
}

function renderDiscover() {
  if (!D) return;
  const all = D.suggestions || [];
  const backupable = all.filter((s) => s.configs && s.configs.length && !s.covered_by);
  const installed = all.filter((s) => (s.sources || []).length);
  const live = (D.sources || []).filter((m) => m.count);
  const shown = visibleSuggestions();

  $("#disc-count").textContent = all.length
    ? `${all.length} 个应用 · ${backupable.length} 个可以备份`
    : "没找到新的应用";
  $("#disc-sub").textContent = all.length
    ? `扫描了 ${D.scanned} 个配置目录 · ${installed.length} 个已安装 · ${live.length} 个来源有响应`
    : "这台机器上没读到任何软件来源";
  $("#disc-hint").textContent =
    shown.length === all.length
      ? `按配置密度排序 · 右键看配置位置`
      : `${shown.length} / ${all.length} · 右键看配置位置`;
  $("#btn-add-all").disabled = backupable.length === 0;

  renderSourceBar();
  $("#disc-status").querySelectorAll("button").forEach((b) => b.classList.toggle("on", b.dataset.status === DF.status));

  const list = $("#disc-list");
  if (!all.length) {
    list.innerHTML = `<div class="empty">
      <h3>没有发现可备份的配置</h3>
      <p>可以回到「备份」页用「+ 手动添加」直接指定目录。</p>
    </div>`;
    return;
  }
  if (!shown.length) {
    list.innerHTML = `<div class="empty"><h3>当前筛选没有结果</h3><p>换个来源，或者清空搜索词。</p></div>`;
    return;
  }

  list.innerHTML = shown
    .map((s) => {
      const covered = !!s.covered_by;
      const hasConfigs = !!(s.configs && s.configs.length);
      const weak = s.score < 25;
      let status;
      if (covered) status = `<span class="chip ok">已有 profile</span>`;
      else if (!hasConfigs) status = `<span class="chip">已安装 · 找不到配置</span>`;
      else if (weak) status = `<span class="chip warn">可能是缓存</span>`;
      else status = `<span class="chip ok">建议添加</span>`;

      const srcChips = (s.sources || [])
        .map((id) => `<span class="chip src" title="点按只看这个来源" data-src="${esc(id)}">${esc(managerLabel(id))}</span>`)
        .join("");
      const dirs = (s.configs || []).map((c) => esc(c.template));
      const shownDirs = dirs.length
        ? dirs.slice(0, 2).join("<br>") + (dirs.length > 2 ? `<br>…等 ${dirs.length} 个目录` : "")
        : "没有找到配置目录";
      const exts = [...new Set((s.configs || []).flatMap((c) => c.exts || []).filter(Boolean))].slice(0, 5).join(" ");
      const meta = [
        s.version ? `<span>v${esc(s.version)}</span>` : "",
        hasConfigs ? `<span>${s.files} 个文件</span>` : "",
        hasConfigs ? `<span>${fmtSize(s.size)}</span>` : "",
        exts ? `<span>${esc(exts)}</span>` : "",
        s.portable ? "<span>便携版</span>" : "",
        s.package_id ? `<span class="mono">${esc(s.package_id)}</span>` : "",
        s.notes && s.notes.length ? `<span>${esc(s.notes[0])}</span>` : "",
      ]
        .filter(Boolean)
        .join("");

      const actions = covered
        ? `<button class="btn ghost sm" data-edit="${esc(covered)}">查看规则</button>`
        : hasConfigs
        ? `<button class="btn ghost sm" data-json="1" title="查看将要写入的 profile">规则</button>
           <button class="btn primary sm" data-add="1">添加并备份</button>`
        : `<button class="btn ghost sm" data-manual="1">手动指定目录</button>`;

      return `<div class="dcard ${covered ? "done" : ""}" data-id="${esc(s.id)}" title="右键查看配置位置">
        <div class="dcard-main">
          <div class="dcard-title"><span class="name">${esc(s.name)}</span>${status}
            ${srcChips}<span class="app-id">${esc(s.id)}</span></div>
          <div class="dcard-path">${shownDirs}</div>
          <div class="dcard-meta">${meta}</div>
        </div>
        <div class="dcard-act">${actions}</div>
      </div>`;
    })
    .join("");

  $("#disc-list").onclick = async (e) => {
    const srcChip = e.target.closest(".chip.src");
    if (srcChip) {
      DF.source = DF.source === srcChip.dataset.src ? "" : srcChip.dataset.src;
      return renderDiscover();
    }
    const card = e.target.closest(".dcard");
    if (!card) return;
    const id = card.dataset.id;
    const s = D.suggestions.find((x) => x.id === id);
    if (!s) return;
    if (e.target.closest("[data-edit]")) {
      return openProfile(e.target.closest("[data-edit]").dataset.edit);
    }
    if (e.target.closest("[data-json]")) {
      return openYAMLPreview(s);
    }
    if (e.target.closest("[data-manual]")) {
      showView("backup");
      $("#btn-add-manual").click();
      return;
    }
    if (e.target.closest("[data-add]")) {
      const btn = card.querySelector("[data-add]");
      btn.disabled = true;
      const ok = await addSuggestion(s);
      if (!ok) btn.disabled = false;
    }
  };
}

/* 添加一份扫描结果并立刻备份。列表按钮和右键菜单用的是同一条路径。 */
async function addSuggestion(s) {
  try {
    await api("/api/profile/add", { yaml: s.yaml || suggestionYAML(s), force: false });
    toast(`已添加 ${s.name}`, "ok");
    await load();
    await runPack([s.id], "扫描添加");
    loadDiscover(true);
    return true;
  } catch (err) {
    toast(err.message, "err");
    return false;
  }
}

/* 筛选控件是静态节点，绑定一次即可。 */
function initDiscoverFilters() {
  let timer = null;
  $("#disc-q").addEventListener("input", (e) => {
    clearTimeout(timer);
    const v = e.target.value;
    timer = setTimeout(() => {
      DF.q = v;
      renderDiscover();
    }, 120);
  });
  $("#disc-sources").addEventListener("click", (e) => {
    const chip = e.target.closest(".src-chip");
    if (!chip) return;
    if (chip.dataset.sys) {
      DF.hideSystem = !DF.hideSystem;
    } else {
      DF.source = chip.dataset.src;
    }
    renderDiscover();
  });
  $("#disc-status").addEventListener("click", (e) => {
    const b = e.target.closest("button");
    if (!b) return;
    DF.status = b.dataset.status;
    renderDiscover();
  });
}

/* 服务端渲染的 YAML 更准，这里退化实现只用于预览。 */
function suggestionYAML(s) {
  const lines = [];
  lines.push("# 由 AppVault 扫描生成");
  lines.push("id: " + s.id);
  lines.push("name: '" + String(s.name).replace(/'/g, "''") + "'");
  lines.push("sources:");
  lines.push("  files:");
  for (const c of s.configs) {
    lines.push("    - from: '" + String(c.template).replace(/'/g, "''") + "'");
    lines.push("      include:");
    lines.push("        - '**/*'");
    lines.push("      exclude:");
    for (const ex of [
      "**/Cache/**", "**/cache/**", "**/GPUCache/**", "**/Code Cache/**",
      "**/Crashpad/**", "**/logs/**", "**/*.log", "**/node_modules/**",
    ]) lines.push("        - '" + ex + "'");
    lines.push("      max_file_size: 4194304");
  }
  lines.push("restore:");
  lines.push("  strategy: overwrite");
  lines.push("secrets:");
  lines.push("  enabled: true");
  return lines.join("\n") + "\n";
}

function openYAMLPreview(s) {
  const yaml = s.yaml || suggestionYAML(s);
  openSheet(`
    <div class="sheet-head">
      <h3>${esc(s.name)}</h3>
      <p>点「添加」后会写入 <code>profiles/${esc(s.id)}.yaml</code>，路径和排除规则之后都能改。</p>
    </div>
    <div class="sheet-body"><pre class="code" style="border-radius:10px;border:1px solid var(--border)"><code>${highlight(yaml, "yaml")}</code></pre></div>
    <div class="sheet-foot">
      <button class="btn ghost" data-close>关闭</button>
      <button class="btn primary" id="yaml-add">添加到仓库</button>
    </div>`);
  $$("[data-close]").forEach((b) => b.addEventListener("click", closeSheet));
  $("#yaml-add").addEventListener("click", async () => {
    try {
      await api("/api/profile/add", { yaml, force: false });
      closeSheet();
      toast(`已添加 ${s.name}`, "ok");
      await load();
      loadDiscover(true);
    } catch (err) { toast(err.message, "err"); }
  });
}

/* ───────── 手动添加 ───────── */

function openAddDialog() {
  openSheet(`
    <div class="sheet-head">
      <h3>手动添加一个应用</h3>
      <p>软件自己导出的配置、单个 ini/json 文件、或者别处拷来的配置文件夹，都可以。</p>
    </div>
    <div class="sheet-body">
      <div class="field">
        <label>应用名称</label>
        <input class="input" id="f-name" placeholder="例如 PotPlayer、公司内部工具" autocomplete="off">
      </div>
      <div class="field">
        <label>配置位置（从这里读取）</label>
        <div class="path-row">
          <input class="input mono" id="f-from" placeholder="%APPDATA%\\Foo 或 D:\\export\\foo" autocomplete="off">
          <button class="btn ghost sm" data-pick="folder">浏览…</button>
        </div>
        <p class="hint">选文件夹会备份整棵树（自动排除 Cache、logs 等），选单个文件就只备份那个文件。</p>
      </div>
      <div class="field">
        <label>还原到（可选）</label>
        <div class="path-row">
          <input class="input mono" id="f-to" placeholder="留空 = 还原到上面的位置" autocomplete="off">
          <button class="btn ghost sm" data-pick="folder" data-target="f-to">浏览…</button>
        </div>
        <p class="hint">如果配置是从 <code>D:\\export\\foo</code> 读的，但程序真正的配置在 <code>%APPDATA%\\Foo</code>，这里就填后者。</p>
      </div>
      <div class="field">
        <label>ID（用作文件名）</label>
        <input class="input mono" id="f-id" placeholder="自动生成" autocomplete="off">
      </div>
    </div>
    <div class="sheet-foot">
      <button class="btn ghost" data-close>取消</button>
      <button class="btn primary" id="f-save">添加并备份</button>
    </div>`);

  $$("[data-close]").forEach((b) => b.addEventListener("click", closeSheet));
  $$("[data-pick]").forEach((b) =>
    b.addEventListener("click", async () => {
      const target = b.dataset.target || "f-from";
      const from = $("#f-from").value.trim();
      const got = await pickPath(b.dataset.pick, from);
      if (got) $("#" + target).value = got;
    })
  );
  $("#f-name").addEventListener("input", () => {
    const idEl = $("#f-id");
    if (idEl.dataset.touched) return;
    idEl.value = slug($("#f-name").value);
  });
  $("#f-id").addEventListener("input", (e) => { e.target.dataset.touched = "1"; });

  $("#f-save").addEventListener("click", async () => {
    const name = $("#f-name").value.trim();
    const from = $("#f-from").value.trim();
    const to = $("#f-to").value.trim();
    let id = $("#f-id").value.trim() || slug(name);
    if (!from) return toast("先选一个配置位置", "err");
    if (!id) id = "custom-" + Date.now().toString(36);
    if (!/^[a-z0-9][a-z0-9._-]*$/.test(id)) return toast("ID 只能用 a-z 0-9 . _ -", "err");
    const btn = $("#f-save");
    btn.disabled = true;
    try {
      await api("/api/profile/add", { id, name: name || id, from, to });
      closeSheet();
      toast(`已添加 ${name || id}`, "ok");
      await load();
      await runPack([id], "手动添加");
    } catch (err) {
      btn.disabled = false;
      toast(err.message, "err");
    }
  });
}

async function pickPath(kind, start) {
  try {
    const res = await api("/api/pick", { kind, start: start || "" });
    return res.path;
  } catch (err) {
    toast(err.message, "err");
    return "";
  }
}

/* ───────── profile 规则编辑 ───────── */

async function openProfile(id) {
  let p;
  try {
    p = await api("/api/profile?id=" + encodeURIComponent(id));
  } catch (err) {
    return toast(err.message, "err");
  }
  openSheet(`
    <div class="sheet-head">
      <h3>${esc(id)} 的采集规则</h3>
      <p>${p.origin === "builtin" ? "内置 profile，保存会生成一份覆盖它的用户副本。" : esc(p.path)}</p>
    </div>
    <div class="sheet-body code-wrap">
      <textarea class="code code-edit" id="yaml-edit" spellcheck="false" style="min-height:min(52vh,440px)">${esc(p.yaml)}</textarea>
    </div>
    <div class="sheet-foot">
      <button class="btn ghost" data-close>取消</button>
      <button class="btn primary" id="yaml-save">保存</button>
    </div>`, true);

  $$("[data-close]").forEach((b) => b.addEventListener("click", closeSheet));
  $("#yaml-save").addEventListener("click", async () => {
    try {
      await api("/api/profile", { id, yaml: $("#yaml-edit").value });
      closeSheet();
      toast("规则已保存", "ok");
      await load();
    } catch (err) { toast(err.message, "err"); }
  });
}

/* ───────── 快照文件树 ───────── */

let browseCtx = null;

async function openTree(snapshot) {
  let t;
  try {
    t = await api("/api/tree?snapshot=" + encodeURIComponent(snapshot));
  } catch (err) {
    return toast(err.message, "err");
  }
  browseCtx = t;
  const body = t.apps
    .map((a) => {
      const bySrc = new Map();
      for (const f of a.files) {
        if (!bySrc.has(f.source)) bySrc.set(f.source, []);
        bySrc.get(f.source).push(f);
      }
      const groups = [...bySrc.entries()]
        .map(([src, files]) => {
          const label = files[0].to ? `${src}  →  ${files[0].to}` : src;
          return `<div class="tree-src">${esc(label)}</div>` +
            files.map((f) => `<div class="frow" data-app="${esc(a.id)}" data-rel="${esc(f.rel)}" data-kind="file">
              <span class="fname">${esc(f.rel)}</span>
              ${f.redacted ? `<span class="chip warn">脱敏</span>` : ""}
              <span class="fsize">${fmtSize(f.size)}</span>
            </div>`).join("");
        })
        .join("");
      const regs = a.registry.map((r) => `<div class="tree-src">注册表导出</div>
        <div class="frow" data-app="${esc(a.id)}" data-rel="${esc(r.key)}" data-kind="registry">
          <span class="fname">${esc(r.key)}</span><span class="fsize">${fmtSize(r.size)}</span>
        </div>`).join("");
      const cmds = a.commands.map((c) => `<div class="frow" data-app="${esc(a.id)}" data-rel="${esc(c.name)}" data-kind="command">
          <span class="fname">命令输出 · ${esc(c.name)}</span><span class="fsize">${c.exit_code === 0 ? "" : "退出码 " + c.exit_code}</span>
        </div>`).join("");
      const count = a.files.length + a.registry.length + a.commands.length;
      return `<details class="tree-app" open>
        <summary>${esc(a.name)} <span class="app-id">${esc(a.id)}</span><span class="count">${count} 项</span></summary>
        ${groups}${regs}${cmds}
        ${a.notes && a.notes.length ? `<div class="tree-src">${esc(a.notes.slice(0, 3).join(" · "))}</div>` : ""}
      </details>`;
    })
    .join("");

  openSheet(`
    <div class="sheet-head">
      <h3>快照 ${esc(t.id)} 里存了什么</h3>
      <p>${stamp(t.created)} · ${t.apps.length} 个应用 · ${t.total} 个文件 · ${fmtSize(t.size)}${t.note ? " · " + esc(t.note) : ""}</p>
    </div>
    <div class="sheet-body">${body || `<div class="empty"><h3>空快照</h3><p>没有任何记录。</p></div>`}</div>
    <div class="sheet-foot">
      <button class="btn ghost" data-close>关闭</button>
      <button class="btn primary" id="tree-restore">还原整份快照</button>
    </div>`, true);

  $$("[data-close]").forEach((b) => b.addEventListener("click", closeSheet));
  $("#tree-restore").addEventListener("click", () => showPlan(t.id, "restore"));
  $("#sheet").onclick = (e) => {
    const row = e.target.closest(".frow");
    if (!row) return;
    openFile(t.id, row.dataset.app, row.dataset.rel, row.dataset.kind);
  };
}

/* ───────── 文件查看 / 编辑 ───────── */

async function openFile(snapshot, app, rel, kind, line) {
  let v;
  try {
    v = await api("/api/file?" + qs({ snapshot, app, rel }));
  } catch (err) {
    return toast(err.message, "err");
  }
  renderFile(snapshot, v, false, false, null, line);
}

// 逐行渲染，好让审计面板里的「第 12 行」可以直接跳过去。
function highlightLines(code, lang) {
  const lines = code.split("\n");
  // 文件末尾的换行不该多出一个空行号
  if (lines.length > 1 && lines[lines.length - 1] === "") lines.pop();
  return lines
    .map((line, i) => `<span class="cl" id="L${i + 1}" data-n="${i + 1}">${highlight(line, lang) || " "}</span>`)
    .join("");
}

function jumpToLine(n) {
  const el = document.getElementById("L" + n);
  if (!el) return toast("这个文件里没有第 " + n + " 行", "err");
  $$(".cl.hl").forEach((x) => x.classList.remove("hl"));
  el.classList.add("hl");
  el.scrollIntoView({ block: "center", behavior: "smooth" });
}

function renderFile(snapshot, v, editing, dirty, audit, jumpLine) {
  const title = v.kind === "registry" ? v.rel : v.rel.split("/").pop();
  const metaRows = [];
  if (v.kind === "file") {
    metaRows.push(`<span title="${esc(v.source)}">来源 ${esc(v.source)}</span>`);
    if (v.dest) metaRows.push(`<span title="${esc(v.dest)}">写回 ${esc(v.dest)}</span>`);
  } else if (v.kind === "registry") {
    metaRows.push(`<span>注册表导出 · 还原时用 reg import 写回</span>`);
  } else {
    metaRows.push(`<span>命令输出 · 只作记录</span>`);
  }

  const canEdit = !v.binary && !v.too_big;
  const codeHtml = v.binary
    ? `<div class="empty" style="margin:20px"><h3>二进制文件</h3><p>${fmtSize(v.size)}，不能当文本查看。</p></div>`
    : v.too_big
    ? `<div class="empty" style="margin:20px"><h3>文件太大</h3><p>${fmtSize(v.size)}，超过 4 MB 的预览上限。</p></div>`
    : editing
    ? `<textarea class="code code-edit" id="file-edit" spellcheck="false">${esc(v.content)}</textarea>`
    : `<pre class="code code-lines"><code>${highlightLines(v.content, v.lang)}</code></pre>`;

  const foot = editing
    ? `<button class="btn ghost" id="cancel-edit">取消</button>
       <button class="btn primary" id="save-file">保存到快照</button>`
    : `<button class="btn ghost" data-close>关闭</button>
       ${v.kind === "registry" ? `<button class="btn ghost" id="open-snapshot">回到快照</button>` : ""}
       ${v.kind === "file" && !v.redacted ? `<button class="btn ghost" id="push-file">写回本机</button>` : ""}
       ${canEdit ? `<button class="btn ghost" id="audit-file">${audit ? "重新检查" : "检查这份配置"}</button>` : ""}
       ${canEdit ? `<button class="btn primary" id="edit-file">编辑</button>` : ""}`;

  const head = `
    <div class="sheet-head">
      <h3>${esc(title)}${v.redacted ? ` <span class="chip warn">含掩码</span>` : ""}<span class="chip">${fmtSize(v.size)}</span></h3>
      <div class="file-meta">${metaRows.join("")}</div>
    </div>`;

  const tools = `
      <div class="code-tools">
        <span>${esc(v.lang || "text")}</span>
        <span>·</span>
        <span>${fmtSize(v.size)}</span>
        ${dirty ? `<span>·</span><span style="color:var(--amber)">未保存</span>` : ""}
        <span class="spacer"></span>
        ${v.lang === "json" && !editing ? `<button class="link" id="fmt-json">格式化</button>` : ""}
      </div>`;

  if (audit) {
    openSheet(`${head}
      <div class="sheet-body" style="padding:0">
        <div class="audit-wrap">
          <div class="pane code-pane"><div style="padding:12px 14px 0">${tools}</div>${codeHtml}</div>
          <aside class="pane audit-panel" id="audit-panel">${auditPanel(audit)}</aside>
        </div>
      </div>
      <div class="sheet-foot">${foot}</div>`, true);
    $("#sheet").classList.add("dossier");
  } else {
    openSheet(`${head}
      <div class="sheet-body code-wrap">${tools}${codeHtml}</div>
      <div class="sheet-foot">${foot}</div>`, true);
  }

  const close = () => { $("#sheet").onclick = null; closeSheet(); };
  $$("[data-close]").forEach((b) => b.addEventListener("click", close));

  if (jumpLine) setTimeout(() => jumpToLine(jumpLine), 60);

  // 审计面板里的行号可以跳转
  const panel = $("#audit-panel");
  if (panel) {
    panel.onclick = (e) => {
      const jump = e.target.closest("[data-jump]");
      if (jump) return jumpToLine(Number(jump.dataset.jump));
      if (e.target.closest("[data-ai]")) return startAudit(snapshot, v, true);
      if (e.target.closest("[data-goto-settings]")) {
        closeSheet();
        showView("settings");
        return;
      }
    };
  }

  const fmt = $("#fmt-json");
  if (fmt) fmt.addEventListener("click", () => {
    try {
      v.content = JSON.stringify(JSON.parse(v.content), null, 2);
      renderFile(snapshot, v, false, false, audit);
    } catch { toast("不是合法 JSON，无法格式化", "err"); }
  });

  const edit = $("#edit-file");
  if (edit) edit.addEventListener("click", () => renderFile(snapshot, v, true, false, audit));

  const cancel = $("#cancel-edit");
  if (cancel) cancel.addEventListener("click", () => renderFile(snapshot, v, false, false, audit));

  const auditBtn = $("#audit-file");
  if (auditBtn) auditBtn.addEventListener("click", () => startAudit(snapshot, v, true));

  const save = $("#save-file");
  if (save) save.addEventListener("click", async () => {
    save.disabled = true;
    try {
      const updated = await api("/api/file", { snapshot, app: v.app, rel: v.rel, content: $("#file-edit").value });
      toast("已保存到快照", "ok");
      renderFile(snapshot, updated, false, false, null);
      await load();
    } catch (err) {
      save.disabled = false;
      toast(err.message, "err");
    }
  });

  const push = $("#push-file");
  if (push) push.addEventListener("click", async () => {
    if (!confirm(`把这份内容写回本机？\n${v.dest}\n\n被覆盖的旧文件会先备份到仓库的 backups 目录。`)) return;
    push.disabled = true;
    try {
      const res = await api("/api/file/push", { snapshot, app: v.app, rel: v.rel });
      toast("已写回 " + res.dest, "ok");
    } catch (err) { toast(err.message, "err"); }
    push.disabled = false;
  });

  const back = $("#open-snapshot");
  if (back) back.addEventListener("click", () => openTree(snapshot));
}

/* ───────── 审计 ───────── */

// startAudit 先渲染面板骨架，再请求结果：语法检查快，AI 慢，两者都立刻可见。
async function startAudit(snapshot, v, withAI) {
  const pending = `<div class="audit-head"><h4>检查中</h4></div>
    <div class="audit-busy"><span class="spinner"></span>正在解析 ${esc(v.lang || "文件")}…</div>`;
  renderFile(snapshot, v, false, false, { pending }, null);

  let res;
  try {
    res = await api("/api/audit", { snapshot, app: v.app, rel: v.rel, with_ai: !!withAI });
  } catch (err) {
    renderFile(snapshot, v, false, false, { error: err.message }, null);
    return;
  }
  renderFile(snapshot, v, false, false, res, null);
}

function auditPanel(res) {
  if (res.pending) return res.pending;
  if (res.error) {
    return `<div class="audit-head"><h4>审计失败</h4></div><div class="audit-empty">${esc(res.error)}</div>`;
  }
  const lint = res.lint || { issues: [] };
  const ai = res.ai;
  const sev = { error: "error", warning: "warning", info: "info" };

  let cls = "good";
  if ((lint.issues || []).some((i) => i.severity === "error")) cls = "bad";
  else if ((lint.issues || []).length || (ai && (ai.issues || []).length)) cls = "warn";

  const parts = [];
  parts.push(`<div class="audit-head">
      <h4>配置检查</h4>
      <span class="chip">${esc((lint.lang || "").toUpperCase() || "TEXT")}</span>
      <span class="spacer"></span>
      ${res.ai_ready ? `<button class="link" data-ai="1">让 AI 复查</button>` : ""}
    </div>`);
  parts.push(`<p class="audit-summary ${cls}">${esc(lint.summary || "")}${ai && ai.summary ? "<br>" + esc(ai.summary) : ""}</p>`);

  if ((lint.issues || []).length) {
    parts.push(`<div class="audit-sec">语法与格式</div>`);
    for (const i of lint.issues) {
      parts.push(`<div class="audit-item ${sev[i.severity] || "info"}">
        <span class="sev"></span>
        <div class="body">
          <div class="msg">${i.line ? `<a href="#" class="ln" data-jump="${i.line}">第 ${i.line} 行</a>` : ""}${esc(i.message)}</div>
          ${i.fix ? `<div class="fix">→ ${esc(i.fix)}</div>` : ""}
        </div>
      </div>`);
    }
  } else {
    parts.push(`<div class="audit-sec">语法与格式</div><div class="audit-empty">没有发现语法问题${lint.checked ? "" : "（这个格式只做了基础检查）"}。</div>`);
  }

  if (ai) {
    if ((ai.issues || []).length) {
      parts.push(`<div class="audit-sec">AI 觉得该改的地方</div>`);
      for (const i of ai.issues) {
        parts.push(`<div class="audit-item ${sev[i.severity] || "info"}">
          <span class="sev"></span>
          <div class="body">
            <div class="msg">${i.line ? `<a href="#" class="ln" data-jump="${i.line}">第 ${i.line} 行</a>` : ""}${esc(i.message)}</div>
            ${i.fix ? `<div class="fix">→ ${esc(i.fix)}</div>` : ""}
          </div>
        </div>`);
      }
    }
    if ((ai.sections || []).length) {
      parts.push(`<div class="audit-sec">每个部分是干什么的</div>`);
      for (const s of ai.sections) {
        parts.push(`<div class="audit-part">
          <div class="part">${esc(s.part)}</div>
          <div class="meaning">${esc(s.meaning)}</div>
          ${s.advice ? `<div class="advice">建议：${esc(s.advice)}</div>` : ""}
        </div>`);
      }
    }
    if (ai.notes) {
      parts.push(`<div class="audit-sec">模型原文</div><div class="audit-empty" style="white-space:pre-wrap">${esc(ai.notes)}</div>`);
    }
    parts.push(`<div class="audit-sec">来源</div><div class="audit-empty">${esc(ai.model || "")} ${
      ai.usage && ai.usage.total ? `· ${ai.usage.total} tokens` : ""
    } · ${ai.elapsed_ms} ms</div>`);
  } else if (res.ai_error) {
    parts.push(`<div class="audit-sec">AI</div>
      <div class="audit-empty">${esc(res.ai_error)}
      <br><button class="link" data-goto-settings="1">去设置里填一个接口</button></div>`);
  } else if (!res.ai_ready) {
    parts.push(`<div class="audit-sec">AI</div>
      <div class="audit-empty">还没配置 AI 接口，现在只有离线的语法检查。
      <button class="link" data-goto-settings="1">去设置</button></div>`);
  }
  return parts.join("");
}

/* ───────── 设置 ───────── */

async function saveSettings(patch) {
  const res = await api("/api/settings", patch);
  await load();
  D = null;
  const st = await api("/api/settings");
  S.settings = st.settings;
  renderSettings();
  return res;
}

function askPath(title, placeholder, initial) {
  return new Promise((resolve) => {
    openSheet(`
      <div class="sheet-head"><h3>${esc(title)}</h3></div>
      <div class="sheet-body">
        <div class="field">
          <label>路径</label>
          <div class="path-row">
            <input class="input mono" id="p-val" placeholder="${esc(placeholder)}" value="${esc(initial || "")}">
            <button class="btn ghost sm" data-pick="folder">浏览…</button>
          </div>
          <p class="hint">可以直接粘贴，支持 <code>%APPDATA%</code> 这样的变量。</p>
        </div>
      </div>
      <div class="sheet-foot">
        <button class="btn ghost" data-close>取消</button>
        <button class="btn primary" id="p-ok">确定</button>
      </div>`);
    $$("[data-close]").forEach((b) => b.addEventListener("click", () => { closeSheet(); resolve(""); }));
    $$("[data-pick]").forEach((b) => b.addEventListener("click", async () => {
      const got = await pickPath("folder", $("#p-val").value);
      if (got) $("#p-val").value = got;
    }));
    $("#p-ok").addEventListener("click", () => {
      const v = $("#p-val").value.trim();
      closeSheet();
      resolve(v);
    });
  });
}

/* ───────── 事件绑定 ───────── */

$("#tabs").addEventListener("click", (e) => {
  const tab = e.target.closest(".tab");
  if (!tab) return;
  showView(tab.dataset.view);
  history.replaceState(null, "", "#" + tab.dataset.view);
});

function showView(name) {
  $$(".tab").forEach((t) => t.classList.toggle("active", t.dataset.view === name));
  $$(".view").forEach((v) => v.classList.toggle("active", v.id === "view-" + name));
  document.body.classList.toggle("no-dock", name !== "backup");
  if (name === "discover" && !D) loadDiscover(false);
}

$("#app-grid").addEventListener("click", (e) => {
  const rule = e.target.closest("[data-rule]");
  if (rule) {
    e.preventDefault();
    e.stopPropagation();
    return openProfile(rule.dataset.rule);
  }
  const card = e.target.closest(".app");
  if (!card || card.classList.contains("off")) return;
  e.preventDefault();
  const id = card.dataset.id;
  if (sel.has(id)) sel.delete(id);
  else sel.add(id);
  card.classList.toggle("on", sel.has(id));
  updateDock();
});

$$("[data-select]").forEach((b) =>
  b.addEventListener("click", () => {
    const mode = b.dataset.select;
    sel.clear();
    if (mode !== "none") {
      for (const a of S.apps) {
        if (!a.detected || a.disabled || a.missing) continue;
        sel.add(a.id);
      }
    }
    $$(".app").forEach((c) => c.classList.toggle("on", sel.has(c.dataset.id)));
    updateDock();
  })
);

$("#btn-pack").addEventListener("click", startPack);
$("#btn-preview").addEventListener("click", () => showPlan("latest", "diff"));
$("#btn-restore-latest").addEventListener("click", () => showPlan("latest", "restore"));
$("#btn-refresh").addEventListener("click", () => load().then(() => toast("已刷新")));
$("#btn-add-manual").addEventListener("click", openAddDialog);

$("#btn-scan").addEventListener("click", () => { D = null; loadDiscover(true); });
initDiscoverFilters();
$("#btn-disc-refresh").addEventListener("click", () => loadDiscover(true));
$("#btn-add-all").addEventListener("click", async () => {
  if (!D) return;
  const fresh = D.suggestions.filter((s) => !s.covered_by && s.configs && s.configs.length);
  if (!fresh.length) return;
  const btn = $("#btn-add-all");
  btn.disabled = true;
  let ok = 0;
  for (const s of fresh) {
    try {
      await api("/api/profile/add", { yaml: s.yaml || suggestionYAML(s) });
      ok++;
    } catch { /* 已存在或校验失败就跳过 */ }
  }
  await load();
  toast(`添加了 ${ok} 个应用，回「备份」页勾选后即可打包`, "ok");
  loadDiscover(true);
});

$("#snap-list").addEventListener("click", async (e) => {
  const btn = e.target.closest("button[data-act]");
  if (!btn) return;
  const id = btn.closest(".snap").dataset.id;
  const act = btn.dataset.act;
  if (act === "browse") return openTree(id);
  if (act === "diff") return showPlan(id, "diff");
  if (act === "restore") return showPlan(id, "restore");
  if (act === "verify") {
    try {
      const res = await api("/api/verify", { snapshot: id });
      if (res.failed && res.failed.length) toast(`${res.failed.length} 个文件校验失败`, "err");
      else toast(`${res.checked} 个文件校验通过`, "ok");
    } catch (err) {
      toast(err.message, "err");
    }
  }
});

$("#btn-open-vault").addEventListener("click", async () => {
  try {
    await api("/api/reveal", { target: "vault" });
  } catch (err) {
    toast(err.message, "err");
  }
});

$("#btn-move-vault").addEventListener("click", async () => {
  const p = await askPath("把仓库放到哪里", "D:\\AppVault 或 %USERPROFILE%\\.appvault", S.vault);
  if (!p) return;
  try {
    await saveSettings({ vault_dir: p });
    toast("仓库已切换", "ok");
  } catch (err) { toast(err.message, "err"); }
});

$("#btn-change-export").addEventListener("click", async () => {
  const p = await askPath("导出到哪个目录", "D:\\backup", (S.settings && S.settings.export_dir) || "");
  if (!p) return;
  try {
    await saveSettings({ export_dir: p });
    toast("导出位置已更新", "ok");
  } catch (err) { toast(err.message, "err"); }
});

$("#btn-add-root").addEventListener("click", async () => {
  const p = await pickPath("folder", "");
  if (!p) return;
  const roots = ((S.settings && S.settings.scan_roots) || []).concat([p]);
  try {
    await saveSettings({ scan_roots: roots });
    toast("已加入扫描范围", "ok");
  } catch (err) { toast(err.message, "err"); }
});

$("#btn-export").addEventListener("click", async () => {
  const s = latest();
  if (!s) return toast("还没有快照", "err");
  const target = await askPath("导出到哪个位置", "D:\\backup 或 D:\\backup\\snapshot.zip", (S.settings && S.settings.export_dir) || "");
  if (!target) return;
  try {
    const res = await api("/api/export", { snapshot: s.id, target });
    toast("已导出到 " + res.path, "ok");
  } catch (err) { toast(err.message, "err"); }
});

$("#btn-verify-latest").addEventListener("click", async () => {
  const s = latest();
  if (!s) return toast("还没有快照", "err");
  try {
    const res = await api("/api/verify", { snapshot: s.id });
    if (res.failed && res.failed.length) toast(`${res.failed.length} 个文件校验失败`, "err");
    else toast(`${res.checked} 个文件校验通过`, "ok");
  } catch (err) {
    toast(err.message, "err");
  }
});

/* 主题 */
const savedTheme = localStorage.getItem("appvault-theme");
const prefersDark = window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches;
document.documentElement.dataset.theme = savedTheme || (prefersDark ? "dark" : "light");
$("#theme").addEventListener("click", () => {
  const next = document.documentElement.dataset.theme === "dark" ? "light" : "dark";
  document.documentElement.dataset.theme = next;
  localStorage.setItem("appvault-theme", next);
});

load()
  .then(async () => {
    const view = (location.hash || "").replace("#", "");
    if (["backup", "discover", "history", "settings"].includes(view)) showView(view);
    else showView("discover"); // 应用清单就是首页
    const st = await api("/api/settings");
    S.settings = st.settings;
    renderSettings();
  })
  .catch((err) => toast(err.message, "err"));

/* ───────── 搜索面板（Ctrl+K） ───────── */

const Q = { open: false, hits: [], sel: 0, seq: 0, timer: 0, meta: null, query: "" };

function nameOf(id) {
  const a = (S.apps || []).find((x) => x.id === id);
  return a ? a.name : id;
}

function openPalette() {
  Q.open = true;
  Q.hits = [];
  Q.sel = 0;
  Q.meta = null;
  $("#palette").classList.remove("hidden");
  $("#q").value = "";
  $("#q").focus();
  renderPalette();
}

function closePalette() {
  Q.open = false;
  $("#palette").classList.add("hidden");
}

function mark(text, q) {
  const safe = esc(text);
  if (!q) return safe;
  try {
    const re = new RegExp("(" + q.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + ")", "ig");
    return safe.replace(re, "<mark>$1</mark>");
  } catch {
    return safe;
  }
}

function renderPalette() {
  const body = $("#q-results");
  if (!Q.query) {
    body.innerHTML = `<div class="palette-empty">输入关键词：文件名、配置项、路径都能搜。<br>
      内嵌 fd + grep，不需要装任何外部工具。</div>`;
    $("#q-foot").innerHTML = `在快照里搜索文件名和内容 · <kbd>Esc</kbd> 关闭`;
    return;
  }
  if (!Q.hits.length) {
    body.innerHTML = `<div class="palette-empty">没有匹配${
      Q.meta ? `（搜了 ${Q.meta.files} 个文件 / ${fmtSize(Q.meta.bytes)} / ${Q.meta.took_ms} ms）` : ""
    }。</div>`;
    return;
  }
  let html = "";
  let last = null;
  Q.hits.forEach((h, i) => {
    const label = h.app || "profiles";
    if (label !== last) {
      html += `<div class="palette-group">${esc(h.app ? nameOf(label) : "应用规则")}</div>`;
      last = label;
    }
    html += `<div class="q-row ${i === Q.sel ? "sel" : ""}" data-i="${i}">
      ${h.kind === "content" ? `<span class="q-line">${h.line}</span>` : ""}
      <span class="q-rel">${esc(h.rel)}</span>
      <span class="q-text">${h.kind === "content" ? mark(h.text, Q.query) : fmtSize(h.size || 0)}</span>
    </div>`;
  });
  body.innerHTML = html;
  const cur = body.querySelector(".q-row.sel");
  if (cur) cur.scrollIntoView({ block: "nearest" });
  const m = Q.meta || {};
  $("#q-foot").innerHTML = `${m.matches || 0} 条匹配 / ${m.files || 0} 个文件 · ${m.took_ms || 0} ms${
    m.truncated ? " · 已截断" : ""
  } · <kbd>↑</kbd><kbd>↓</kbd> 选择 <kbd>Enter</kbd> 打开`;
}

async function runSearch(q) {
  Q.query = q.trim();
  if (!Q.query) {
    Q.hits = [];
    Q.meta = null;
    return renderPalette();
  }
  const seq = ++Q.seq;
  let res;
  try {
    res = await api("/api/search", { query: Q.query, profiles: true, content: true, limit: 120 });
  } catch (err) {
    if (seq === Q.seq) {
      Q.hits = [];
      $("#q-results").innerHTML = `<div class="palette-empty">${esc(err.message)}</div>`;
    }
    return;
  }
  if (seq !== Q.seq) return;
  Q.meta = res;
  Q.hits = res.results || [];
  Q.sel = 0;
  renderPalette();
}

function openHit(h) {
  if (!h) return;
  closePalette();
  if (h.origin === "profile") return openProfile(h.app);
  openFile(h.snapshot || "latest", h.app, h.rel, "file", h.line || 0);
}

$("#btn-search").addEventListener("click", openPalette);
$("#palette").addEventListener("click", (e) => {
  if (e.target.id === "palette") closePalette();
});
$("#q").addEventListener("input", (e) => {
  clearTimeout(Q.timer);
  const v = e.target.value;
  Q.timer = setTimeout(() => runSearch(v), 160);
});
$("#q-results").addEventListener("click", (e) => {
  const row = e.target.closest(".q-row");
  if (row) openHit(Q.hits[Number(row.dataset.i)]);
});
$("#q").addEventListener("keydown", (e) => {
  if (e.key === "ArrowDown") {
    e.preventDefault();
    if (Q.hits.length) {
      Q.sel = (Q.sel + 1) % Q.hits.length;
      renderPalette();
    }
  } else if (e.key === "ArrowUp") {
    e.preventDefault();
    if (Q.hits.length) {
      Q.sel = (Q.sel - 1 + Q.hits.length) % Q.hits.length;
      renderPalette();
    }
  } else if (e.key === "Enter") {
    e.preventDefault();
    openHit(Q.hits[Q.sel]);
  } else if (e.key === "Escape") {
    e.preventDefault();
    closePalette();
  }
});

document.addEventListener("keydown", (e) => {
  const k = e.key.toLowerCase();
  if ((e.ctrlKey || e.metaKey) && k === "k") {
    e.preventDefault();
    Q.open ? closePalette() : openPalette();
  }
});

/* ───────── 设置：AI / MCP / 快捷方式 ───────── */

const AI = { presets: [], saved: null };

function fillAI(st) {
  AI.presets = st.ai_presets || [];
  AI.saved = st.ai || {};
  const sel = $("#ai-provider");
  sel.innerHTML =
    AI.presets.map((p) => `<option value="${esc(p.id)}">${esc(p.name)}</option>`).join("") +
    `<option value="">未启用</option>`;
  const cur = AI.saved.provider || "";
  sel.value = cur;
  $("#ai-base").value = AI.saved.base_url || "";
  $("#ai-model").value = AI.saved.model || "";
  $("#ai-key").value = "";
  $("#ai-key").placeholder = AI.saved.key_set
    ? "已保存 " + (AI.saved.key_hint || "") + "（留空不改）"
    : "粘贴 API Key";
  const box = $("#ai-state");
  box.className = AI.saved.ready ? "muted ok" : "muted";
  box.textContent = AI.saved.ready
    ? "已就绪" + (AI.saved.key_from_env ? "（Key 来自环境变量）" : "")
    : cur
    ? "已选服务商，但还缺 Key 或模型"
    : "未启用，只做离线检查";
}

$("#ai-provider").addEventListener("change", (e) => {
  const p = AI.presets.find((x) => x.id === e.target.value);
  if (!p) return;
  if (p.base_url) $("#ai-base").value = p.base_url;
  if (p.model) $("#ai-model").value = p.model;
});

async function saveAI(patch) {
  const body = {
    ai: Object.assign(
      {
        provider: $("#ai-provider").value,
        base_url: $("#ai-base").value.trim(),
        model: $("#ai-model").value.trim(),
        api_key: $("#ai-key").value.trim(),
      },
      patch || {}
    ),
  };
  const res = await api("/api/settings", body);
  const st = await api("/api/settings");
  fillAI(st);
  return res;
}

$("#ai-save").addEventListener("click", async () => {
  const btn = $("#ai-save");
  btn.disabled = true;
  try {
    await saveAI();
    toast("AI 配置已保存", "ok");
  } catch (err) {
    toast(err.message, "err");
  }
  btn.disabled = false;
});

$("#ai-clear").addEventListener("click", async () => {
  if (!confirm("清除已保存的 API Key？")) return;
  try {
    await saveAI({ clear_key: true });
    toast("Key 已清除", "ok");
  } catch (err) {
    toast(err.message, "err");
  }
});

$("#ai-test").addEventListener("click", async () => {
  const btn = $("#ai-test");
  const box = $("#ai-state");
  btn.disabled = true;
  box.className = "muted";
  box.textContent = "正在连接…";
  try {
    const res = await api("/api/ai/test", {
      provider: $("#ai-provider").value,
      base_url: $("#ai-base").value.trim(),
      model: $("#ai-model").value.trim(),
      api_key: $("#ai-key").value.trim(),
    });
    if (res.ok) {
      box.className = "ok";
      box.textContent = `连接成功（${res.endpoint}）· 模型回复：${res.reply || "ok"}`;
    } else {
      box.className = "err";
      box.textContent = res.error || "连接失败";
    }
  } catch (err) {
    box.className = "err";
    box.textContent = err.message;
  }
  btn.disabled = false;
});

async function loadMCP() {
  let info;
  try {
    info = await api("/api/mcp");
  } catch (err) {
    $("#mcp-json").textContent = err.message;
    return;
  }
  $("#mcp-json").textContent = info.json;
  $("#mcp-targets").innerHTML = (info.targets || [])
    .map(
      (t) =>
        `<button class="btn ghost sm" data-mcp="${esc(t.id)}" title="${esc(t.path)}">写入 ${esc(t.name)}${
          t.exists ? "" : "（未检测到）"
        }</button>`
    )
    .join("");
  $("#mcp-targets").onclick = async (e) => {
    const b = e.target.closest("[data-mcp]");
    if (!b) return;
    const id = b.dataset.mcp;
    const t = (info.targets || []).find((x) => x.id === id);
    if (!confirm(`把这台机器的 AppVault 写进 ${t.name} 的 MCP 配置？\n${t.path}\n\n原有内容会先备份成 .bak。`)) return;
    b.disabled = true;
    try {
      const res = await api("/api/mcp/register", { target: id });
      toast("已写入 " + res.path + "，重启客户端后生效", "ok");
    } catch (err) {
      toast(err.message, "err");
    }
    b.disabled = false;
  };
}

document.addEventListener("click", async (e) => {
  const copy = e.target.closest("[data-copy]");
  if (copy) {
    const text = $("#mcp-json").textContent;
    try {
      await navigator.clipboard.writeText(text);
      toast("已复制", "ok");
    } catch {
      const ta = document.createElement("textarea");
      ta.value = text;
      document.body.appendChild(ta);
      ta.select();
      document.execCommand("copy");
      ta.remove();
      toast("已复制", "ok");
    }
  }
});

$("#btn-shortcut").addEventListener("click", async () => {
  try {
    const res = await api("/api/shortcut", {});
    toast("已创建：" + res.path, "ok");
  } catch (err) {
    toast(err.message, "err");
  }
});

(async () => {
  try {
    const st = await api("/api/settings");
    fillAI(st);
    loadMCP();
  } catch (err) {
    toast(err.message, "err");
  }
})();
