/* AppVault UI — plain DOM, no framework, no network access beyond 127.0.0.1. */

const $ = (sel, root = document) => root.querySelector(sel);
const $$ = (sel, root = document) => [...root.querySelectorAll(sel)];

// 首屏文案按已存的语言偏好铺一遍，避免中文闪一下再变英文。
applyStatic();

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
  const t0 = new Date(iso).getTime();
  if (!t0) return "";
  const d = (Date.now() - t0) / 1000;
  if (d < 60) return t("time.now");
  if (d < 3600) return t("time.min", { n: Math.floor(d / 60) });
  if (d < 86400) return t("time.hour", { n: Math.floor(d / 3600) });
  if (d < 86400 * 30) return t("time.day", { n: Math.floor(d / 86400) });
  return t("time.month", { n: Math.floor(d / 86400 / 30) });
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
  if (!res.ok) throw new Error(data.error || t("err.request", { status: res.status }));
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
    warn.innerHTML = `<span>⚠︎</span><div>${esc(t("warn.unreadable", { n: s.warnings.length }))}<br>${s.warnings
      .map((w) => esc(w)).join("<br>")}</div>`;
  } else {
    warn.classList.add("hidden");
  }
}

function latest() {
  return S.snapshots && S.snapshots.length ? S.snapshots[0] : null;
}

/* profile 可以带 name_en：英文界面显示它，没有就退回中文名。 */
function appName(a) {
  return LANG === "en" && a && a.name_en ? a.name_en : a && a.name;
}

function renderHero() {
  const s = latest();
  const when = $("#hero-when");
  const meta = $("#hero-meta");
  if (!s) {
    when.textContent = t("hero.none");
    meta.textContent = S.apps.length ? t("hero.noneSub") : t("hero.noAppsSub");
    $("#btn-preview").disabled = true;
    $("#btn-restore-latest").disabled = true;
    return;
  }
  when.textContent = ago(s.created);
  const bits = [t("n.apps", { n: s.apps }), t("n.files", { n: s.files }), fmtSize(s.size)];
  if (s.redacted) bits.push(t("n.redacted", { n: s.redacted }));
  if (s.note) bits.push("“" + s.note + "”");
  meta.textContent = stamp(s.created) + " · " + bits.join(" · ");
  $("#btn-preview").disabled = false;
  $("#btn-restore-latest").disabled = false;
}

function renderApps() {
  const grid = $("#app-grid");
  if (!S.apps.length) {
    grid.innerHTML = `<div class="empty" style="grid-column:1/-1">
      <h3>${t("apps.empty.title")}</h3>
      <p>${t("apps.empty.sub")}</p>
    </div>`;
    return;
  }

  grid.innerHTML = S.apps
    .map((a) => {
      const on = sel.has(a.id);
      const usable = a.detected && !a.disabled && !a.missing;
      let badge = "";
      if (a.disabled) badge = `<span class="chip">${t("chip.disabled")}</span>`;
      else if (!a.detected) badge = `<span class="chip">${t("chip.notInstalled")}</span>`;
      else if (a.missing) badge = `<span class="chip warn">${t("chip.noConfig")}</span>`;
      else badge = `<span class="chip ok">${t("chip.installed")}</span>`;

      const meta = a.detected
        ? [
            a.files ? t("n.files", { n: a.files }) : "",
            a.size ? fmtSize(a.size) : "",
            a.registry ? t("n.registry", { n: a.registry }) : "",
            a.commands ? t("n.commands", { n: a.commands }) : "",
          ]
            .filter(Boolean)
            .join(" · ") || t("apps.meta.none")
        : t("apps.meta.absent");

      const redacted = a.redacted ? `<span class="chip warn">${t("chip.redacted")}</span>` : "";
      const origin = a.origin === "builtin" ? "" : `<span class="chip">${t("chip.custom")}</span>`;

      return `<label class="app ${on ? "on" : ""} ${usable ? "" : "off"}" data-id="${esc(a.id)}" title="${esc(
        t("apps.ctxTitle")
      )}">
        <span class="box"><svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="3" stroke-linecap="round" stroke-linejoin="round"><path d="M5 12.5l4.4 4.4L19 7"/></svg></span>
        <div class="app-body">
          <div class="app-name">${esc(appName(a))} ${badge} ${redacted} ${origin}</div>
          <div class="app-id">${esc(a.id)}</div>
          <div class="app-meta">${esc(meta)}</div>
        </div>
        <button class="text-btn rule-btn" data-rule="${esc(a.id)}" title="${esc(t("ctx.editRules"))}">${t("btn.rule")}</button>
      </label>`;
    })
    .join("");
}

function updateDock() {
  const total = S.apps.filter((a) => a.detected && !a.missing).length;
  $("#btn-pack").disabled = busy || sel.size === 0;
  $("#btn-pack").textContent = sel.size ? t("dock.pack", { n: sel.size }) : t("dock.packNone");
  $("#sel-hint").textContent = t("sel.hint", { n: sel.size, total });
}

function renderSnapshots() {
  const list = $("#snap-list");
  if (!S.snapshots.length) {
    list.innerHTML = `<div class="empty">
      <h3>${t("snap.empty.title")}</h3>
      <p>${t("snap.empty.sub")}</p>
    </div>`;
    return;
  }
  list.innerHTML = S.snapshots
    .map(
      (s, i) => `<div class="snap" data-id="${esc(s.id)}">
      <div class="snap-main">
        <div class="snap-title">
          <span class="snap-id">${esc(s.id)}</span>
          <span class="snap-ago">${ago(s.created)}${i === 0 ? " · " + t("snap.latest") : ""}</span>
        </div>
        <div class="snap-meta">
          <span>${stamp(s.created)}</span>
          <span>${t("n.apps", { n: s.apps })}</span>
          <span>${t("n.files", { n: s.files })}</span>
          <span>${fmtSize(s.size)}</span>
          ${s.redacted ? `<span class="chip warn">${t("n.redactedShort", { n: s.redacted })}</span>` : ""}
        </div>
        ${s.note ? `<div class="snap-note">${esc(s.note)}</div>` : ""}
      </div>
      <div class="snap-actions">
        <button class="btn text sm" data-act="browse">${t("btn.files")}</button>
        <button class="btn text sm" data-act="diff">${t("btn.diff")}</button>
        <button class="btn text sm" data-act="verify">${t("btn.verify")}</button>
        <button class="btn filled sm" data-act="restore">${t("btn.restore")}</button>
      </div>
    </div>`
    )
    .join("");
}

function renderSettings() {
  $("#set-vault").textContent = S.vault || "—";
  $("#set-machine").textContent = S.machine || "—";
  $("#set-version").textContent = "AppVault " + (S.version || "");
  $("#rail-ver").textContent = "v" + (S.version || "");
  const exp = (S.settings && S.settings.export_dir) || "";
  $("#set-export").textContent = exp || t("set.exportDefault");
  const roots = (S.settings && S.settings.scan_roots) || [];
  $("#set-roots").textContent = roots.length ? roots.join("  ") : t("set.rootsDefault");
  const pref = (S.settings && S.settings.lang) || store("appvault-lang") || "auto";
  $$("#set-lang button").forEach((b) => {
    const on = b.dataset.lang === pref;
    b.classList.toggle("on", on);
    b.setAttribute("aria-pressed", String(on));
  });
  $("#lang-code").textContent = LANG === "zh" ? "中" : "EN";
  renderLook();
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
    toast(t("toast.copied"), "ok");
  } catch {
    const ta = document.createElement("textarea");
    ta.value = text;
    document.body.appendChild(ta);
    ta.select();
    document.execCommand("copy");
    ta.remove();
    toast(t("toast.copied"), "ok");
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
      label: !p.exists ? t("ctx.absent") : p.kind === "file" ? t("ctx.locate") : t("ctx.openDir"),
      hint: p.template,
      disabled: !p.exists,
      run: () => revealPath(p.path),
    });
  });
  if (paths.length > 6) items.push({ label: t("ctx.more", { n: paths.length - 6 }), disabled: true });
  if (keys.length) {
    items.push("-");
    keys.slice(0, 4).forEach((k) =>
      items.push({ label: t("ctx.copyKey"), hint: k, run: () => copyText(k) })
    );
  }
  if (!paths.length && !keys.length) items.push({ label: t("ctx.noSource"), disabled: true });
  items.push("-");
  items.push({
    label: t("ctx.copyAll"),
    disabled: paths.length === 0,
    run: () => copyText(paths.map((p) => p.path).join("\r\n")),
  });
  items.push({ label: t("ctx.editRules"), run: () => openProfile(data.id) });
  menuAt(x, y, items, name || data.name);
}

/* 发现页卡片：路径是扫描当场读到的绝对路径，不用再问后端。 */
function discoverPathMenu(x, y, s) {
  const configs = s.configs || [];
  const items = [];
  configs.slice(0, 6).forEach((c) =>
    items.push({ label: t("ctx.openDir"), hint: c.template, run: () => revealPath(c.path) })
  );
  if (configs.length > 6) items.push({ label: t("ctx.more", { n: configs.length - 6 }), disabled: true });
  if (!configs.length) items.push({ label: t("ctx.noConfigDir"), disabled: true });
  if ((s.install_dirs || []).length) {
    items.push({
      label: t("ctx.installDir"),
      hint: s.install_dirs[0],
      run: () => revealPath(s.install_dirs[0]),
    });
  }
  items.push("-");
  items.push({
    label: t("ctx.copyAll"),
    disabled: configs.length === 0,
    run: () => copyText(configs.map((c) => c.path).join("\r\n")),
  });
  if (configs.length && !s.covered_by) {
    items.push({ label: t("btn.addAndBackup"), run: () => addSuggestion(s) });
    items.push({ label: t("ctx.viewRules"), run: () => openYAMLPreview(s) });
  }
  if (s.covered_by) {
    items.push({ label: t("ctx.existing"), run: () => openProfile(s.covered_by) });
  } else if (!configs.length) {
    items.push({
      label: t("ctx.manualDir"),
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
    return appPathMenu(e.clientX, e.clientY, appEl.dataset.id, a && appName(a));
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
      <h3>${t("pack.title")}</h3>
      <p>${t("pack.sub")}</p>
    </div>
    <div class="sheet-body" id="prog"></div>
    <div class="sheet-foot"><button class="btn text" disabled>${t("pack.wait")}</button></div>`);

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
        let text = `<span class="stat-text">${t("pack.reading")}</span>`;
        if (ev.status === "ok") {
          icon = `<span class="dot new"></span>`;
          const bits = [
            ev.files ? t("pack.files", { n: ev.files }) : "",
            ev.registry ? t("pack.registry", { n: ev.registry }) : "",
            ev.size ? fmtSize(ev.size) : "",
          ]
            .filter(Boolean)
            .join(" · ");
          text = `<span class="stat-text">${bits}${ev.redacted ? ` · ${t("pack.redacted", { n: ev.redacted })}` : ""}</span>`;
        } else if (ev.status === "skipped") {
          icon = `<span class="dot same"></span>`;
          text = `<span class="stat-text">${esc(ev.message || t("pack.skip"))}</span>`;
        } else if (ev.status === "error") {
          icon = `<span class="dot error"></span>`;
          text = `<span class="stat-text" style="color:var(--error)">${esc(ev.message || t("pack.fail"))}</span>`;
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
      toast(t("toast.saved", { id: s.id, n: s.apps, size: fmtSize(s.size) }), "ok");
      await load();
    }, 450);
  }, 260);
}

function startPack() {
  const ids = [...sel];
  if (!ids.length) return toast(t("toast.pickFirst"), "err");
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
            : r.state === "redacted" ? t("plan.redactedRow")
            : r.state === "error" ? r.error
            : "";
          return `<div class="change"><span class="dot ${r.state}"></span><span class="rel" title="${esc(label)}">${esc(label)}</span><span class="dim">${esc(detail)}</span></div>`;
        })
        .join("");
      return `<div class="group">
        <div class="group-title">${esc(names[app] || app)} <span class="app-id">${esc(app)}</span></div>
        ${list}
        ${same ? `<div class="change"><span class="dot same"></span><span class="dim">${t("plan.others", { n: same })}</span></div>` : ""}
      </div>`;
    })
    .join("") || `<div class="empty"><h3>${t("plan.empty.title")}</h3><p>${t("plan.empty.sub")}</p></div>`;

  const nothing = p.added + p.changed === 0;
  const action =
    mode === "restore"
      ? `<button class="btn text" data-close>${t("btn.cancel")}</button>
         <button class="btn filled" id="do-restore" ${nothing ? "disabled" : ""}>${t("btn.confirmRestore")}</button>`
      : `<button class="btn text" data-close>${t("btn.close")}</button>
         <button class="btn filled" id="do-restore" ${nothing ? "disabled" : ""}>${t("btn.restoreThis")}</button>`;

  openSheet(`
    <div class="sheet-head">
      <h3>${mode === "restore" ? t("plan.restoreTitle") : t("plan.diffTitle")}</h3>
      <p>${t("plan.meta", { id: esc(p.snapshot_id), time: stamp(p.created) })}${p.note ? " · " + esc(p.note) : ""}</p>
    </div>
    <div class="sheet-body">
      <div class="summary-grid">
        <div class="stat g"><b>${p.added}</b><span>${t("plan.missing")}</span></div>
        <div class="stat a"><b>${p.changed}</b><span>${t("plan.changed")}</span></div>
        <div class="stat"><b>${p.same}</b><span>${t("plan.same")}</span></div>
        <div class="stat a"><b>${p.redacted}</b><span>${t("plan.redacted")}</span></div>
      </div>
      ${p.errors ? `<p class="muted" style="font-size:12.5px">${t("plan.errors", { n: p.errors })}</p>` : ""}
      ${body}
      <p class="foot-note" style="margin-top:16px">${t("plan.note")}</p>
    </div>
    <div class="sheet-foot">${action}</div>`);

  $$("[data-close]").forEach((b) => b.addEventListener("click", closeSheet));
  const btn = $("#do-restore");
  if (btn) btn.addEventListener("click", () => doRestore(p.snapshot_id));
}

async function doRestore(snapshot) {
  busy = true;
  const btn = $("#do-restore");
  if (btn) { btn.disabled = true; btn.textContent = t("restore.writing"); }
  try {
    const res = await api("/api/restore", { snapshot });
    busy = false;
    closeSheet();
    const bits = [t("restore.written", { n: res.written })];
    if (res.imported) bits.push(t("restore.imported", { n: res.imported }));
    toast(bits.join(" · "), "ok");
    if (res.skipped) toast(t("restore.skipped", { n: res.skipped }), "err");
    if (res.failed && res.failed.length) toast(t("restore.failed", { n: res.failed.length }), "err");
    await load();
  } catch (err) {
    busy = false;
    if (btn) { btn.disabled = false; btn.textContent = t("btn.confirmRestore"); }
    toast(err.message, "err");
  }
}

/* ───────── 发现 ───────── */

async function loadDiscover(refresh) {
  const list = $("#disc-list");
  list.innerHTML = `<div class="empty"><h3>${t("disc.scanning.title")}</h3><p>${t("disc.scanning.sub")}</p></div>`;
  $("#btn-scan").disabled = true;
  try {
    D = await api("/api/discover" + (refresh ? "?refresh=1" : ""));
  } catch (err) {
    list.innerHTML = `<div class="empty"><h3>${t("disc.failed")}</h3><p>${esc(err.message)}</p></div>`;
    $("#btn-scan").disabled = false;
    return;
  }
  $("#btn-scan").disabled = false;
  renderDiscover();
}

function managerLabel(id) {
  const key = "src." + id;
  const tr = t(key);
  if (tr !== key) return tr;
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
    if (LANG === "zh" && m && m.note) return m.note;
    const key = "src.desc." + id;
    const tr = t(key);
    if (tr !== key) return tr;
    return (m && m.name) || t("src.only");
  };
  const chip = (id, label, count, on) =>
    `<button class="src-chip ${on ? "on" : ""}" data-src="${esc(id)}" title="${esc(noteOf(id))}">${esc(
      label
    )}${count != null ? `<b>${count}</b>` : ""}</button>`;
  // 计数按当前「系统组件」开关算，否则 npm 会显示 5 但仍然只列出 3 条。
  const pool = D.suggestions.filter((s) => !DF.hideSystem || !s.system);
  const parts = [chip("", t("src.all"), pool.length, !DF.source)];
  (D.sources || []).forEach((m) => {
    const n = pool.filter((s) => (s.sources || []).includes(m.id)).length;
    if (!n) return;
    parts.push(chip(m.id, managerLabel(m.id), n, DF.source === m.id));
  });
  parts.push(
    `<button class="src-chip ${DF.hideSystem ? "on" : ""}" data-sys="1" title="${esc(t("src.sysTitle"))}">
       ${DF.hideSystem ? t("src.hideSys") : t("src.showSys")}</button>`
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
    ? t("disc.count", { n: all.length, m: backupable.length })
    : t("disc.countNone");
  $("#disc-sub").textContent = all.length
    ? t("disc.sub", { dirs: D.scanned, installed: installed.length, live: live.length })
    : t("disc.subNone");
  $("#disc-hint").textContent =
    shown.length === all.length
      ? t("disc.hintSorted")
      : t("disc.hintFiltered", { n: shown.length, total: all.length });
  $("#btn-add-all").disabled = backupable.length === 0;

  renderSourceBar();
  $("#disc-status").querySelectorAll("button").forEach((b) => b.classList.toggle("on", b.dataset.status === DF.status));

  const list = $("#disc-list");
  if (!all.length) {
    list.innerHTML = `<div class="empty">
      <h3>${t("disc.empty.title")}</h3>
      <p>${t("disc.empty.sub")}</p>
    </div>`;
    return;
  }
  if (!shown.length) {
    list.innerHTML = `<div class="empty"><h3>${t("disc.noresult.title")}</h3><p>${t("disc.noresult.sub")}</p></div>`;
    return;
  }

  list.innerHTML = shown
    .map((s) => {
      const covered = !!s.covered_by;
      const hasConfigs = !!(s.configs && s.configs.length);
      const weak = s.score < 25;
      let status;
      if (covered) status = `<span class="chip ok">${t("chip.hasProfile")}</span>`;
      else if (!hasConfigs) status = `<span class="chip">${t("chip.installedNoConfig")}</span>`;
      else if (weak) status = `<span class="chip warn">${t("chip.maybeCache")}</span>`;
      else status = `<span class="chip ok">${t("chip.suggest")}</span>`;

      const srcChips = (s.sources || [])
        .map(
          (id) =>
            `<span class="chip src" title="${esc(t("chip.srcTitle"))}" data-src="${esc(id)}">${esc(managerLabel(id))}</span>`
        )
        .join("");
      const dirs = (s.configs || []).map((c) => esc(c.template));
      const shownDirs = dirs.length
        ? dirs.slice(0, 2).join("<br>") + (dirs.length > 2 ? `<br>${t("disc.moreDirs", { n: dirs.length })}` : "")
        : t("disc.noDirs");
      const exts = [...new Set((s.configs || []).flatMap((c) => c.exts || []).filter(Boolean))].slice(0, 5).join(" ");
      const meta = [
        s.version ? `<span>v${esc(s.version)}</span>` : "",
        hasConfigs ? `<span>${t("n.files", { n: s.files })}</span>` : "",
        hasConfigs ? `<span>${fmtSize(s.size)}</span>` : "",
        exts ? `<span>${esc(exts)}</span>` : "",
        s.portable ? `<span>${t("chip.portable")}</span>` : "",
        s.package_id ? `<span class="mono">${esc(s.package_id)}</span>` : "",
        s.notes && s.notes.length ? `<span>${esc(s.notes[0])}</span>` : "",
      ]
        .filter(Boolean)
        .join("");

      const actions = covered
        ? `<button class="btn text sm" data-edit="${esc(covered)}">${t("btn.viewRules")}</button>`
        : hasConfigs
        ? `<button class="btn text sm" data-json="1" title="${esc(t("ctx.viewRules"))}">${t("btn.rule")}</button>
           <button class="btn filled sm" data-add="1">${t("btn.addAndBackup")}</button>`
        : `<button class="btn outlined sm" data-manual="1">${t("btn.manualDir")}</button>`;

      return `<div class="dcard ${covered ? "done" : ""}" data-id="${esc(s.id)}" title="${esc(t("apps.ctxTitle"))}">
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
    toast(t("toast.added", { name: s.name }), "ok");
    await load();
    await runPack([s.id], t("toast.bodyScan"));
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
  lines.push(t("yaml.comment"));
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
      <p>${esc(t("yaml.note", { id: s.id }))}</p>
    </div>
    <div class="sheet-body"><pre class="code" style="border-radius:16px"><code>${highlight(yaml, "yaml")}</code></pre></div>
    <div class="sheet-foot">
      <button class="btn text" data-close>${t("btn.close")}</button>
      <button class="btn filled" id="yaml-add">${t("btn.addToVault")}</button>
    </div>`);
  $$("[data-close]").forEach((b) => b.addEventListener("click", closeSheet));
  $("#yaml-add").addEventListener("click", async () => {
    try {
      await api("/api/profile/add", { yaml, force: false });
      closeSheet();
      toast(t("toast.added", { name: s.name }), "ok");
      await load();
      loadDiscover(true);
    } catch (err) { toast(err.message, "err"); }
  });
}

/* ───────── 手动添加 ───────── */

function openAddDialog() {
  openSheet(`
    <div class="sheet-head">
      <h3>${t("add.title")}</h3>
      <p>${t("add.sub")}</p>
    </div>
    <div class="sheet-body">
      <div class="field">
        <label>${t("add.name")}</label>
        <input class="input" id="f-name" placeholder="${esc(t("add.namePh"))}" autocomplete="off">
      </div>
      <div class="field">
        <label>${t("add.from")}</label>
        <div class="path-row">
          <input class="input mono" id="f-from" placeholder="${esc(t("add.fromPh"))}" autocomplete="off">
          <button class="btn outlined sm" data-pick="folder">${t("btn.browse")}</button>
        </div>
        <p class="hint">${t("add.fromHint")}</p>
      </div>
      <div class="field">
        <label>${t("add.to")}</label>
        <div class="path-row">
          <input class="input mono" id="f-to" placeholder="${esc(t("add.toPh"))}" autocomplete="off">
          <button class="btn outlined sm" data-pick="folder" data-target="f-to">${t("btn.browse")}</button>
        </div>
        <p class="hint">${t("add.toHint")}</p>
      </div>
      <div class="field">
        <label>${t("add.id")}</label>
        <input class="input mono" id="f-id" placeholder="${esc(t("add.idPh"))}" autocomplete="off">
      </div>
    </div>
    <div class="sheet-foot">
      <button class="btn text" data-close>${t("btn.cancel")}</button>
      <button class="btn filled" id="f-save">${t("btn.addAndBackup")}</button>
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
    if (!from) return toast(t("toast.fromFirst"), "err");
    if (!id) id = "custom-" + Date.now().toString(36);
    if (!/^[a-z0-9][a-z0-9._-]*$/.test(id)) return toast(t("toast.idChars"), "err");
    const btn = $("#f-save");
    btn.disabled = true;
    try {
      await api("/api/profile/add", { id, name: name || id, from, to });
      closeSheet();
      toast(t("toast.added", { name: name || id }), "ok");
      await load();
      await runPack([id], t("toast.bodyManual"));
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
      <h3>${esc(t("profile.title", { id }))}</h3>
      <p>${p.origin === "builtin" ? t("profile.builtin") : esc(p.path)}</p>
    </div>
    <div class="sheet-body code-wrap">
      <textarea class="code code-edit" id="yaml-edit" spellcheck="false" style="min-height:min(52vh,440px)">${esc(p.yaml)}</textarea>
    </div>
    <div class="sheet-foot">
      <button class="btn text" data-close>${t("btn.cancel")}</button>
      <button class="btn filled" id="yaml-save">${t("btn.save")}</button>
    </div>`, true);

  $$("[data-close]").forEach((b) => b.addEventListener("click", closeSheet));
  $("#yaml-save").addEventListener("click", async () => {
    try {
      await api("/api/profile", { id, yaml: $("#yaml-edit").value });
      closeSheet();
      toast(t("toast.rulesSaved"), "ok");
      await load();
    } catch (err) { toast(err.message, "err"); }
  });
}

/* ───────── 快照文件树 ───────── */

let browseCtx = null;

async function openTree(snapshot) {
  let tree;
  try {
    tree = await api("/api/tree?snapshot=" + encodeURIComponent(snapshot));
  } catch (err) {
    return toast(err.message, "err");
  }
  browseCtx = tree;
  const body = tree.apps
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
              ${f.redacted ? `<span class="chip warn">${t("chip.masked")}</span>` : ""}
              <span class="fsize">${fmtSize(f.size)}</span>
            </div>`).join("");
        })
        .join("");
      const regs = a.registry.map((r) => `<div class="tree-src">${t("tree.registry")}</div>
        <div class="frow" data-app="${esc(a.id)}" data-rel="${esc(r.key)}" data-kind="registry">
          <span class="fname">${esc(r.key)}</span><span class="fsize">${fmtSize(r.size)}</span>
        </div>`).join("");
      const cmds = a.commands.map((c) => `<div class="frow" data-app="${esc(a.id)}" data-rel="${esc(c.name)}" data-kind="command">
          <span class="fname">${esc(t("tree.command", { name: c.name }))}</span><span class="fsize">${c.exit_code === 0 ? "" : t("tree.exit", { n: c.exit_code })}</span>
        </div>`).join("");
      const count = a.files.length + a.registry.length + a.commands.length;
      return `<details class="tree-app" open>
        <summary>${esc(a.name)} <span class="app-id">${esc(a.id)}</span><span class="count">${t("tree.items", { n: count })}</span></summary>
        ${groups}${regs}${cmds}
        ${a.notes && a.notes.length ? `<div class="tree-src">${esc(a.notes.slice(0, 3).join(" · "))}</div>` : ""}
      </details>`;
    })
    .join("");

  openSheet(`
    <div class="sheet-head">
      <h3>${esc(t("tree.title", { id: tree.id }))}</h3>
      <p>${stamp(tree.created)} · ${t("n.apps", { n: tree.apps.length })} · ${t("n.files", { n: tree.total })} · ${fmtSize(tree.size)}${
    tree.note ? " · " + esc(tree.note) : ""
  }</p>
    </div>
    <div class="sheet-body">${body || `<div class="empty"><h3>${t("tree.empty.title")}</h3><p>${t("tree.empty.sub")}</p></div>`}</div>
    <div class="sheet-foot">
      <button class="btn text" data-close>${t("btn.close")}</button>
      <button class="btn filled" id="tree-restore">${t("btn.restoreAll")}</button>
    </div>`, true);

  $$("[data-close]").forEach((b) => b.addEventListener("click", closeSheet));
  $("#tree-restore").addEventListener("click", () => showPlan(tree.id, "restore"));
  $("#sheet").onclick = (e) => {
    const row = e.target.closest(".frow");
    if (!row) return;
    openFile(tree.id, row.dataset.app, row.dataset.rel, row.dataset.kind);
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
  if (!el) return toast(t("file.noLine", { n }), "err");
  $$(".cl.hl").forEach((x) => x.classList.remove("hl"));
  el.classList.add("hl");
  el.scrollIntoView({ block: "center", behavior: "smooth" });
}

function renderFile(snapshot, v, editing, dirty, audit, jumpLine) {
  const title = v.kind === "registry" ? v.rel : v.rel.split("/").pop();
  const metaRows = [];
  if (v.kind === "file") {
    metaRows.push(`<span title="${esc(v.source)}">${esc(t("file.source", { src: v.source }))}</span>`);
    if (v.dest) metaRows.push(`<span title="${esc(v.dest)}">${esc(t("file.writeBack", { dest: v.dest }))}</span>`);
  } else if (v.kind === "registry") {
    metaRows.push(`<span>${t("file.regMeta")}</span>`);
  } else {
    metaRows.push(`<span>${t("file.cmdMeta")}</span>`);
  }

  const canEdit = !v.binary && !v.too_big;
  const codeHtml = v.binary
    ? `<div class="empty" style="margin:20px"><h3>${t("file.binary.title")}</h3><p>${t("file.binary.sub", { size: fmtSize(v.size) })}</p></div>`
    : v.too_big
    ? `<div class="empty" style="margin:20px"><h3>${t("file.tooBig.title")}</h3><p>${t("file.tooBig.sub", { size: fmtSize(v.size) })}</p></div>`
    : editing
    ? `<textarea class="code code-edit" id="file-edit" spellcheck="false">${esc(v.content)}</textarea>`
    : `<pre class="code code-lines"><code>${highlightLines(v.content, v.lang)}</code></pre>`;

  const foot = editing
    ? `<button class="btn text" id="cancel-edit">${t("btn.cancelEdit")}</button>
       <button class="btn filled" id="save-file">${t("btn.saveToSnapshot")}</button>`
    : `<button class="btn text" data-close>${t("btn.close")}</button>
       ${v.kind === "registry" ? `<button class="btn outlined" id="open-snapshot">${t("btn.backToSnapshot")}</button>` : ""}
       ${v.kind === "file" && !v.redacted ? `<button class="btn outlined" id="push-file">${t("btn.pushLocal")}</button>` : ""}
       ${canEdit ? `<button class="btn outlined" id="audit-file">${audit ? t("btn.recheck") : t("btn.check")}</button>` : ""}
       ${canEdit ? `<button class="btn filled" id="edit-file">${t("btn.edit")}</button>` : ""}`;

  const head = `
    <div class="sheet-head">
      <h3>${esc(title)}${v.redacted ? ` <span class="chip warn">${t("chip.maskedFull")}</span>` : ""}<span class="chip">${fmtSize(v.size)}</span></h3>
      <div class="file-meta">${metaRows.join("")}</div>
    </div>`;

  const tools = `
      <div class="code-tools">
        <span>${esc(v.lang || "text")}</span>
        <span>·</span>
        <span>${fmtSize(v.size)}</span>
        ${dirty ? `<span>·</span><span style="color:var(--amber)">${t("file.unsaved")}</span>` : ""}
        <span class="spacer"></span>
        ${v.lang === "json" && !editing ? `<button class="text-btn" id="fmt-json">${t("file.format")}</button>` : ""}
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
    } catch { toast(t("file.notJson"), "err"); }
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
      toast(t("file.saved"), "ok");
      renderFile(snapshot, updated, false, false, null);
      await load();
    } catch (err) {
      save.disabled = false;
      toast(err.message, "err");
    }
  });

  const push = $("#push-file");
  if (push) push.addEventListener("click", async () => {
    if (!confirm(t("file.pushConfirm", { dest: v.dest }))) return;
    push.disabled = true;
    try {
      const res = await api("/api/file/push", { snapshot, app: v.app, rel: v.rel });
      toast(t("file.pushed", { dest: res.dest }), "ok");
    } catch (err) { toast(err.message, "err"); }
    push.disabled = false;
  });

  const back = $("#open-snapshot");
  if (back) back.addEventListener("click", () => openTree(snapshot));
}

/* ───────── 审计 ───────── */

// startAudit 先渲染面板骨架，再请求结果：语法检查快，AI 慢，两者都立刻可见。
async function startAudit(snapshot, v, withAI) {
  const pending = `<div class="audit-head"><h4>${t("audit.checking")}</h4></div>
    <div class="audit-busy"><span class="spinner"></span>${esc(t("audit.parsing", { lang: v.lang || "file" }))}</div>`;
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
    return `<div class="audit-head"><h4>${t("audit.failed")}</h4></div><div class="audit-empty">${esc(res.error)}</div>`;
  }
  const lint = res.lint || { issues: [] };
  const ai = res.ai;
  const sev = { error: "error", warning: "warning", info: "info" };

  let cls = "good";
  if ((lint.issues || []).some((i) => i.severity === "error")) cls = "bad";
  else if ((lint.issues || []).length || (ai && (ai.issues || []).length)) cls = "warn";

  const parts = [];
  parts.push(`<div class="audit-head">
      <h4>${t("audit.title")}</h4>
      <span class="chip">${esc((lint.lang || "").toUpperCase() || "TEXT")}</span>
      <span class="spacer"></span>
      ${res.ai_ready ? `<button class="text-btn" data-ai="1">${t("audit.aiAgain")}</button>` : ""}
    </div>`);
  parts.push(`<p class="audit-summary ${cls}">${esc(lint.summary || "")}${ai && ai.summary ? "<br>" + esc(ai.summary) : ""}</p>`);

  if ((lint.issues || []).length) {
    parts.push(`<div class="audit-sec">${t("audit.syntax")}</div>`);
    for (const i of lint.issues) {
      parts.push(`<div class="audit-item ${sev[i.severity] || "info"}">
        <span class="sev"></span>
        <div class="body">
          <div class="msg">${i.line ? `<a href="#" class="ln" data-jump="${i.line}">${t("audit.line", { n: i.line })}</a>` : ""}${esc(i.message)}</div>
          ${i.fix ? `<div class="fix">→ ${esc(i.fix)}</div>` : ""}
        </div>
      </div>`);
    }
  } else {
    parts.push(
      `<div class="audit-sec">${t("audit.syntax")}</div><div class="audit-empty">${lint.checked ? t("audit.clean") : t("audit.cleanBasic")}</div>`
    );
  }

  if (ai) {
    if ((ai.issues || []).length) {
      parts.push(`<div class="audit-sec">${t("audit.aiIssues")}</div>`);
      for (const i of ai.issues) {
        parts.push(`<div class="audit-item ${sev[i.severity] || "info"}">
          <span class="sev"></span>
          <div class="body">
            <div class="msg">${i.line ? `<a href="#" class="ln" data-jump="${i.line}">${t("audit.line", { n: i.line })}</a>` : ""}${esc(i.message)}</div>
            ${i.fix ? `<div class="fix">→ ${esc(i.fix)}</div>` : ""}
          </div>
        </div>`);
      }
    }
    if ((ai.sections || []).length) {
      parts.push(`<div class="audit-sec">${t("audit.sections")}</div>`);
      for (const s of ai.sections) {
        parts.push(`<div class="audit-part">
          <div class="part">${esc(s.part)}</div>
          <div class="meaning">${esc(s.meaning)}</div>
          ${s.advice ? `<div class="advice">${esc(t("audit.advice", { text: s.advice }))}</div>` : ""}
        </div>`);
      }
    }
    if (ai.notes) {
      parts.push(`<div class="audit-sec">${t("audit.raw")}</div><div class="audit-empty" style="white-space:pre-wrap">${esc(ai.notes)}</div>`);
    }
    parts.push(`<div class="audit-sec">${t("audit.source")}</div><div class="audit-empty">${esc(ai.model || "")} ${
      ai.usage && ai.usage.total ? `· ${ai.usage.total} tokens` : ""
    } · ${ai.elapsed_ms} ms</div>`);
  } else if (res.ai_error) {
    parts.push(`<div class="audit-sec">AI</div>
      <div class="audit-empty">${esc(res.ai_error)}
      <br><button class="text-btn" data-goto-settings="1">${t("audit.goSettings")}</button></div>`);
  } else if (!res.ai_ready) {
    parts.push(`<div class="audit-sec">AI</div>
      <div class="audit-empty">${t("audit.noAI")}
      <button class="text-btn" data-goto-settings="1">${t("audit.goSettingsShort")}</button></div>`);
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
          <label>${t("sheet.path")}</label>
          <div class="path-row">
            <input class="input mono" id="p-val" placeholder="${esc(placeholder)}" value="${esc(initial || "")}">
            <button class="btn outlined sm" data-pick="folder">${t("btn.browse")}</button>
          </div>
          <p class="hint">${t("sheet.pathHint")}</p>
        </div>
      </div>
      <div class="sheet-foot">
        <button class="btn text" data-close>${t("btn.cancel")}</button>
        <button class="btn filled" id="p-ok">${t("btn.ok")}</button>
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

$("#rail").addEventListener("click", (e) => {
  const item = e.target.closest(".rail-item");
  if (!item) return;
  showView(item.dataset.view);
  history.replaceState(null, "", "#" + item.dataset.view);
});

const VIEW_TITLE = { discover: "nav.apps", backup: "nav.backup", history: "nav.history", settings: "nav.settings" };
let CURRENT_VIEW = "discover";

function showView(name) {
  CURRENT_VIEW = name;
  $$(".rail-item").forEach((el) => el.classList.toggle("active", el.dataset.view === name));
  $$(".view").forEach((v) => v.classList.toggle("active", v.id === "view-" + name));
  document.body.classList.toggle("no-dock", name !== "backup");
  $("#page-title").textContent = t(VIEW_TITLE[name] || "nav.apps");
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
$("#btn-refresh").addEventListener("click", () => load().then(() => toast(t("toast.refreshed"))));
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
  toast(t("toast.addedAll", { n: ok }), "ok");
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
      if (res.failed && res.failed.length) toast(t("toast.verifyFail", { n: res.failed.length }), "err");
      else toast(t("toast.verifyPass", { n: res.checked }), "ok");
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
  const p = await askPath(t("set.vaultQ"), t("set.vaultPh"), S.vault);
  if (!p) return;
  try {
    await saveSettings({ vault_dir: p });
    toast(t("toast.vaultMoved"), "ok");
  } catch (err) { toast(err.message, "err"); }
});

$("#btn-change-export").addEventListener("click", async () => {
  const p = await askPath(t("set.exportQ"), t("set.exportPh"), (S.settings && S.settings.export_dir) || "");
  if (!p) return;
  try {
    await saveSettings({ export_dir: p });
    toast(t("toast.exportSet"), "ok");
  } catch (err) { toast(err.message, "err"); }
});

$("#btn-add-root").addEventListener("click", async () => {
  const p = await pickPath("folder", "");
  if (!p) return;
  const roots = ((S.settings && S.settings.scan_roots) || []).concat([p]);
  try {
    await saveSettings({ scan_roots: roots });
    toast(t("toast.rootAdded"), "ok");
  } catch (err) { toast(err.message, "err"); }
});

$("#btn-export").addEventListener("click", async () => {
  const s = latest();
  if (!s) return toast(t("toast.noSnapshot"), "err");
  const target = await askPath(t("set.exportQ2"), t("set.exportPh2"), (S.settings && S.settings.export_dir) || "");
  if (!target) return;
  try {
    const res = await api("/api/export", { snapshot: s.id, target });
    toast(t("toast.exported", { path: res.path }), "ok");
  } catch (err) { toast(err.message, "err"); }
});

$("#btn-verify-latest").addEventListener("click", async () => {
  const s = latest();
  if (!s) return toast(t("toast.noSnapshot"), "err");
  try {
    const res = await api("/api/verify", { snapshot: s.id });
    if (res.failed && res.failed.length) toast(t("toast.verifyFail", { n: res.failed.length }), "err");
    else toast(t("toast.verifyPass", { n: res.checked }), "ok");
  } catch (err) {
    toast(err.message, "err");
  }
});

/* 外观：显示模式（跟随系统 / 浅色 / 深色）+ 配色方案。
   模式存偏好值，页面上只放解析后的 light/dark；配色直接落 data-accent。
   两样都写进 settings.json，换机器也记得；localStorage 只做首屏防闪。 */
const THEME_MODES = ["auto", "light", "dark"];
const ACCENTS = ["violet", "blue", "teal", "green", "rose", "amber", "graphite"];
const LOOK = { mode: "auto", accent: "violet" };

function systemDark() {
  return !!(window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches);
}

function applyLook() {
  const dark = LOOK.mode === "dark" || (LOOK.mode === "auto" && systemDark());
  document.documentElement.dataset.theme = dark ? "dark" : "light";
  document.documentElement.dataset.accent = ACCENTS.includes(LOOK.accent) ? LOOK.accent : "violet";
  // 顶栏那颗按钮的动作是「切到另一边」，提示写的是下一步而不是当前状态。
  const label = t(dark ? "top.themeToLight" : "top.themeToDark");
  $("#theme").setAttribute("title", label);
  $("#theme").setAttribute("aria-label", label);
}

function setThemeMode(mode) {
  LOOK.mode = THEME_MODES.includes(mode) ? mode : "auto";
  applyLook();
  renderLook();
}

function setAccent(accent) {
  LOOK.accent = ACCENTS.includes(accent) ? accent : "violet";
  applyLook();
  renderLook();
}

function persistLook() {
  const theme = LOOK.mode;
  const accent = LOOK.accent;
  store("appvault-theme", theme);
  store("appvault-accent", accent);
  S.settings = Object.assign({}, S.settings, { theme, accent });
  api("/api/settings", { theme, accent }).catch(() => toast(t("toast.saveFailed"), "err"));
}

/* 设置页两组选择器的选中态：显示模式三段、配色七个圆点 */
function renderLook() {
  $$("#set-theme button").forEach((b) => {
    const on = b.dataset.mode === LOOK.mode;
    b.classList.toggle("on", on);
    b.setAttribute("aria-pressed", String(on));
  });
  $$("#set-accent .swatch").forEach((b) => {
    const on = b.dataset.a === LOOK.accent;
    b.classList.toggle("on", on);
    b.setAttribute("aria-pressed", String(on));
  });
  $("#accent-name").textContent = t("accent." + LOOK.accent);
  const dark = document.documentElement.dataset.theme === "dark";
  $("#theme-note").textContent =
    LOOK.mode === "auto" ? t("theme.followSystem", { mode: t(dark ? "theme.dark" : "theme.light") }) : t("theme.pinned");
}

$("#set-accent").innerHTML = ACCENTS.map(
  (a) =>
    `<button class="swatch" data-a="${a}" data-t-aria="accent.${a}" data-t-title="accent.${a}" aria-pressed="false"></button>`
).join("");
/* 插入发生在 applyStatic 之后，先手工填一次；之后切语言由 applyStatic 接管。 */
$$("#set-accent .swatch").forEach((b) => {
  const label = t("accent." + b.dataset.a);
  b.setAttribute("title", label);
  b.setAttribute("aria-label", label);
});

$("#set-accent").addEventListener("click", (e) => {
  const b = e.target.closest(".swatch");
  if (!b) return;
  setAccent(b.dataset.a);
  persistLook();
});

$("#set-theme").addEventListener("click", (e) => {
  const b = e.target.closest("button");
  if (!b) return;
  setThemeMode(b.dataset.mode);
  persistLook();
});

/* 顶栏的月亮/太阳是快捷开关：点一下就在明暗之间翻，并把模式钉住。 */
$("#theme").addEventListener("click", () => {
  setThemeMode(document.documentElement.dataset.theme === "dark" ? "light" : "dark");
  persistLook();
});

/* 跟随系统时要能跟着系统变（Windows 的日落切换）。 */
if (window.matchMedia) {
  const mq = window.matchMedia("(prefers-color-scheme: dark)");
  const onScheme = () => {
    if (LOOK.mode !== "auto") return;
    applyLook();
    renderLook();
  };
  if (mq.addEventListener) mq.addEventListener("change", onScheme);
  else if (mq.addListener) mq.addListener(onScheme);
}

/* 首屏先按 localStorage 上色，避免白闪；settings.json 到了再校正。 */
LOOK.mode = store("appvault-theme");
LOOK.accent = store("appvault-accent") || "violet";
applyLook();

/* 语言：切完立刻重画，不重载页面；偏好写回 settings.json，换机器也记得。 */
function persistLang(pref) {
  S.settings = Object.assign({}, S.settings, { lang: pref });
  renderSettings();
  api("/api/settings", { lang: pref }).catch(() => {});
}

window.onLangChange = () => {
  applyStatic();
  applyLook(); // 顶栏按钮的提示跟着语言走
  renderHero();
  renderApps();
  renderSnapshots();
  renderSettings();
  updateDock();
  if (D) renderDiscover();
  showView(CURRENT_VIEW);
  api("/api/settings")
    .then((st) => {
      S.settings = st.settings;
      fillAI(st);
      loadMCP();
    })
    .catch(() => {});
};

$("#lang").addEventListener("click", () => {
  const pref = LANG === "zh" ? "en" : "zh";
  setLang(pref);
  persistLang(pref);
});

$("#set-lang").addEventListener("click", (e) => {
  const b = e.target.closest("button");
  if (!b) return;
  setLang(b.dataset.lang);
  persistLang(b.dataset.lang);
});

load()
  .then(async () => {
    const view = (location.hash || "").replace("#", "");
    if (["backup", "discover", "history", "settings"].includes(view)) showView(view);
    else showView("discover"); // 应用清单就是首页
    const st = await api("/api/settings");
    S.settings = st.settings;
    // settings.json 里的选择优先，localStorage 只是首屏防闪烁。
    setLang((st.settings && st.settings.lang) || store("appvault-lang") || "auto");
    setThemeMode((st.settings && st.settings.theme) || LOOK.mode);
    setAccent((st.settings && st.settings.accent) || LOOK.accent);
    renderSettings();
  })
  .catch((err) => toast(err.message, "err"));

/* ───────── 搜索面板（Ctrl+K） ───────── */

const Q = { open: false, hits: [], sel: 0, seq: 0, timer: 0, meta: null, query: "" };

function nameOf(id) {
  const a = (S.apps || []).find((x) => x.id === id);
  return a ? appName(a) : id;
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
    body.innerHTML = `<div class="palette-empty">${t("pal.empty")}<br>${t("pal.emptySub")}</div>`;
    $("#q-foot").textContent = t("pal.footIdle");
    return;
  }
  if (!Q.hits.length) {
    body.innerHTML = `<div class="palette-empty">${
      Q.meta ? t("pal.noMatch", { files: Q.meta.files, size: fmtSize(Q.meta.bytes), ms: Q.meta.took_ms }) : t("pal.noMatchPlain")
    }</div>`;
    return;
  }
  let html = "";
  let last = null;
  Q.hits.forEach((h, i) => {
    const label = h.app || "profiles";
    if (label !== last) {
      html += `<div class="palette-group">${esc(h.app ? nameOf(label) : t("pal.rules"))}</div>`;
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
  $("#q-foot").innerHTML =
    esc(t("pal.foot", { n: m.matches || 0, files: m.files || 0, ms: m.took_ms || 0 })) +
    (m.truncated ? t("pal.truncated") : "") +
    ` · <kbd>↑</kbd><kbd>↓</kbd> ${esc(t("pal.keys"))} <kbd>Enter</kbd>`;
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
    `<option value="">${t("ai.off")}</option>`;
  const cur = AI.saved.provider || "";
  sel.value = cur;
  $("#ai-base").value = AI.saved.base_url || "";
  $("#ai-model").value = AI.saved.model || "";
  $("#ai-key").value = "";
  $("#ai-key").placeholder = AI.saved.key_set
    ? t("ai.keySaved", { hint: AI.saved.key_hint || "" })
    : t("ai.keyPaste");
  const box = $("#ai-state");
  box.className = AI.saved.ready ? "muted ok" : "muted";
  box.textContent = AI.saved.ready
    ? t("ai.ready") + (AI.saved.key_from_env ? t("ai.fromEnv") : "")
    : cur
    ? t("ai.incomplete")
    : t("ai.disabledState");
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
    toast(t("toast.aiSaved"), "ok");
  } catch (err) {
    toast(err.message, "err");
  }
  btn.disabled = false;
});

$("#ai-clear").addEventListener("click", async () => {
  if (!confirm(t("ai.clearConfirm"))) return;
  try {
    await saveAI({ clear_key: true });
    toast(t("toast.keyCleared"), "ok");
  } catch (err) {
    toast(err.message, "err");
  }
});

$("#ai-test").addEventListener("click", async () => {
  const btn = $("#ai-test");
  const box = $("#ai-state");
  btn.disabled = true;
  box.className = "muted";
  box.textContent = t("ai.testing");
  try {
    const res = await api("/api/ai/test", {
      provider: $("#ai-provider").value,
      base_url: $("#ai-base").value.trim(),
      model: $("#ai-model").value.trim(),
      api_key: $("#ai-key").value.trim(),
    });
    if (res.ok) {
      box.className = "ok";
      box.textContent = t("ai.testOk", { endpoint: res.endpoint, reply: res.reply || "ok" });
    } else {
      box.className = "err";
      box.textContent = res.error || t("ai.testFail");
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
      (target) =>
        `<button class="btn outlined sm" data-mcp="${esc(target.id)}" title="${esc(target.path)}">${esc(
          t("mcp.write", { name: target.name })
        )}${target.exists ? "" : esc(t("mcp.missing"))}</button>`
    )
    .join("");
  $("#mcp-targets").onclick = async (e) => {
    const b = e.target.closest("[data-mcp]");
    if (!b) return;
    const id = b.dataset.mcp;
    const target = (info.targets || []).find((x) => x.id === id);
    if (!confirm(t("mcp.confirm", { name: target.name, path: target.path }))) return;
    b.disabled = true;
    try {
      const res = await api("/api/mcp/register", { target: id });
      toast(t("toast.mcpWritten", { path: res.path }), "ok");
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
      toast(t("toast.copied"), "ok");
    } catch {
      const ta = document.createElement("textarea");
      ta.value = text;
      document.body.appendChild(ta);
      ta.select();
      document.execCommand("copy");
      ta.remove();
      toast(t("toast.copied"), "ok");
    }
  }
});

$("#btn-shortcut").addEventListener("click", async () => {
  try {
    const res = await api("/api/shortcut", {});
    toast(t("toast.shortcut", { path: res.path }), "ok");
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
