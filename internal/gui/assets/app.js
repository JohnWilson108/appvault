/* AppVault UI — plain DOM, no framework, no network access beyond 127.0.0.1. */

const $ = (sel, root = document) => root.querySelector(sel);
const $$ = (sel, root = document) => [...root.querySelectorAll(sel)];

let S = { apps: [], snapshots: [], vault: "", version: "", machine: "" };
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
  }, 2600);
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
      <h3>没有找到任何应用描述</h3>
      <p>仓库的 profiles 目录是空的。用命令行 <code>appvault new &lt;id&gt;</code> 新建一份即可。</p>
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

      return `<label class="app ${on ? "on" : ""} ${usable ? "" : "off"}" data-id="${esc(a.id)}">
        <span class="box"><svg viewBox="0 0 16 16" width="11" height="11" fill="none" stroke="#fff" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 8.5l3.2 3.2L13 4.8"/></svg></span>
        <div class="app-body">
          <div class="app-name">${esc(a.name)} ${badge} ${redacted}</div>
          <div class="app-id">${esc(a.id)}</div>
          <div class="app-meta">${esc(meta)}</div>
        </div>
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
}

/* ───────── 弹层 ───────── */

function openSheet(html) {
  $("#sheet").innerHTML = html;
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
  if (e.key === "Escape" && !$("#overlay").classList.contains("hidden") && !busy) closeSheet();
});

/* ───────── 备份流程 ───────── */

async function startPack() {
  if (busy) return;
  const ids = [...sel];
  if (!ids.length) return toast("先选至少一个应用", "err");

  busy = true;
  updateDock();
  const note = $("#note").value.trim();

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
    if (res.failed && res.failed.length) toast(`${res.failed.length} 项失败，详见设置页`, "err");
    await load();
  } catch (err) {
    busy = false;
    if (btn) { btn.disabled = false; btn.textContent = "确认还原"; }
    toast(err.message, "err");
  }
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
}

$("#app-grid").addEventListener("click", (e) => {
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
        if (mode === "detected" || mode === "all") sel.add(a.id);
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

$("#snap-list").addEventListener("click", async (e) => {
  const btn = e.target.closest("button[data-act]");
  if (!btn) return;
  const id = btn.closest(".snap").dataset.id;
  const act = btn.dataset.act;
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
  .then(() => {
    const view = (location.hash || "").replace("#", "");
    if (["backup", "history", "settings"].includes(view)) showView(view);
  })
  .catch((err) => toast(err.message, "err"));
