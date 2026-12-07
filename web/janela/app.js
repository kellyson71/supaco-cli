// Janela do supaco. A página só mostra e pede: os dados vêm de /api/* (servido pelo próprio
// supaco em 127.0.0.1) e cada botão roda um comando do supaco, onde moram as regras.
"use strict";

const TOKEN = new URLSearchParams(location.search).get("t") || sessionStorage.getItem("supaco-t") || "";
sessionStorage.setItem("supaco-t", TOKEN);
history.replaceState(null, "", location.pathname + location.hash);

async function api(path, { json, body, method } = {}) {
  const headers = { "X-Supaco-Token": TOKEN };
  if (json) headers["Content-Type"] = "application/json";
  const r = await fetch("/api/" + path, {
    method: method || (json || body ? "POST" : "GET"),
    headers,
    body: json ? JSON.stringify(json) : body,
  });
  const data = await r.json().catch(() => ({}));
  if (!r.ok) throw new Error(data.error || `erro ${r.status}`);
  return data;
}

// ── Utilidades ────────────────────────────────────────────────────────────
const $ = (sel, root = document) => root.querySelector(sel);
const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]);
const WD = ["dom", "seg", "ter", "qua", "qui", "sex", "sáb"];
const pad = (n) => String(n).padStart(2, "0");
const hm = (d) => `${pad(d.getHours())}:${pad(d.getMinutes())}`;
function absDate(ms) { if (!ms) return ""; const d = new Date(ms); return `${WD[d.getDay()]} ${pad(d.getDate())}/${pad(d.getMonth() + 1)} ${hm(d)}`; }
function shortDate(ms) { const d = new Date(ms); return `${pad(d.getDate())}/${pad(d.getMonth() + 1)} ${hm(d)}`; }
function relDue(ms) {
  if (!ms) return "sem prazo";
  const left = (ms - Date.now()) / 3.6e6;
  const d = new Date(ms), today = new Date();
  const days = Math.round((new Date(d.getFullYear(), d.getMonth(), d.getDate()) - new Date(today.getFullYear(), today.getMonth(), today.getDate())) / 864e5);
  if (left < -48) return `atrasada há ${Math.floor(-left / 24)} dias`;
  if (left < -1) return `atrasada há ${Math.floor(-left)} h`;
  if (left <= 0) return "venceu agora";
  if (left < 1) return `em ${Math.floor(left * 60) + 1} min`;
  if (days === 0) return `hoje ${hm(d)}`;
  if (days === 1) return `amanhã ${hm(d)}`;
  if (days < 7) return `${absDate(ms)} · em ${days} dias`;
  return absDate(ms);
}
function ago(ms) {
  if (!ms) return "nunca";
  const m = Math.floor((Date.now() - ms) / 6e4);
  if (m <= 0) return "agora";
  if (m < 60) return `há ${m} min`;
  if (m < 1440) return `há ${Math.floor(m / 60)} h`;
  return `há ${Math.floor(m / 1440)} dias`;
}
function dueTone(ms) {
  if (!ms) return "faint";
  const left = ms - Date.now();
  if (left <= 0) return "t-bad";
  if (left < 864e5) return "t-warn";
  if (left < 3 * 864e5) return "t-info";
  return "faint";
}
const gradeTxt = (g) => (Number.isInteger(g) ? String(g) : g.toFixed(1)).replace(".", ",");
const susTone = (v) => (v <= 3 ? "ok" : v <= 5 ? "warn" : "bad");
const COURSE = ["#60a5fa", "#4ade80", "#f87171", "#c084fc", "#fb923c", "#2dd4bf", "#f472b6", "#94a3b8"];
function courseColor(c) { let h = 5381; for (const ch of c || "") h = ((h * 33) ^ ch.charCodeAt(0)) >>> 0; return COURSE[h % COURSE.length]; }
function splitRef(item) {
  const i = item.indexOf(": ");
  if (i <= 0 || i > 40 || !/\d/.test(item.slice(0, i))) return ["", item];
  let r = item.slice(0, i).replace(/^(Linhas?|linhas?) (?=\d)/, "");
  return [r.replace(/-/g, "–"), item.slice(i + 2).trim()];
}

const ICON = {
  play: '<path d="M7 4v16l13-8z"/>',
  ext: '<path d="M14 4h6v6M20 4l-9 9M18 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h5"/>',
  more: '<circle cx="5" cy="12" r="1.5"/><circle cx="12" cy="12" r="1.5"/><circle cx="19" cy="12" r="1.5"/>',
  sync: '<path d="M20 11a8 8 0 0 0-14.9-3.9L4 9M4 4v5h5M4 13a8 8 0 0 0 14.9 3.9L20 15M20 20v-5h-5"/>',
  folder: '<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>',
  file: '<path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z"/><path d="M14 3v5h5"/>',
  upload: '<path d="M12 16V4M7 9l5-5 5 5M4 16v3a1 1 0 0 0 1 1h14a1 1 0 0 0 1-1v-3"/>',
  send: '<path d="M22 2 11 13M22 2l-7 20-4-9-9-4z"/>',
  cap: '<path d="M22 10 12 5 2 10l10 5 10-5z"/><path d="M6 12v5c3 2 9 2 12 0v-5"/>',
  page: '<path d="M4 4h16v16H4z"/><path d="M8 9h8M8 13h8M8 17h5"/>',
  redo: '<path d="M4 12a8 8 0 1 0 2.3-5.6L4 8.7M4 4v4.7h4.7"/>',
  x: '<path d="M6 6l12 12M18 6 6 18"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  chat: '<path d="M21 12a8 8 0 0 1-11.6 7.1L4 20l1-4.6A8 8 0 1 1 21 12z"/>',
  eye: '<path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12z"/><circle cx="12" cy="12" r="3"/>',
  stop: '<rect x="6" y="6" width="12" height="12" rx="2"/>',
  ban: '<circle cx="12" cy="12" r="9"/><path d="m5.6 5.6 12.8 12.8"/>',
  back: '<path d="M9 14 4 9l5-5M4 9h11a5 5 0 0 1 0 10h-3"/>',
  q: '<circle cx="12" cy="12" r="9"/><path d="M9.5 9a2.5 2.5 0 1 1 3.5 2.3c-.6.3-1 .9-1 1.6V14M12 17h.01"/>',
};
const icon = (n) => `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">${ICON[n] || ""}</svg>`;
const btn = (label, act, { kind = "", ic = "", attrs = "", title = "" } = {}) =>
  `<button class="btn ${kind}" data-act="${act}" ${attrs} ${title ? `title="${esc(title)}"` : ""}>${ic ? icon(ic) : ""}${esc(label)}</button>`;

function toast(msg, bad = false) {
  const el = document.createElement("div");
  el.className = "toast" + (bad ? " bad" : "");
  el.innerHTML = `<b class="${bad ? "t-bad" : "t-ok"}">${bad ? "✕" : "✓"}</b><span>${esc(msg)}</span>`;
  $("#toasts").appendChild(el);
  setTimeout(() => { el.classList.add("out"); setTimeout(() => el.remove(), 260); }, bad ? 8000 : 5000);
}

// ── Estado ────────────────────────────────────────────────────────────────
const FILTERS = [
  { id: "pending", label: "Pendentes", groups: ["ready", "todo", "late"] },
  { id: "ready", label: "Prontas", groups: ["ready"], tone: "ok" },
  { id: "late", label: "Atrasadas", groups: ["late"], tone: "bad" },
  { id: "delivered", label: "Entregues", groups: ["delivered"] },
  { id: "archived", label: "Arquivadas", groups: ["archived", "ignored"] },
];
const S = {
  tab: "atividades", data: null, reviews: [], filter: "pending", sel: null, q: "",
  rsel: null, menu: false,
  form: { mode: "files", files: [], text: "", enun: "", enunText: "", title: "" },
  reviewing: null, taskReviewing: null,
  cfg: null, cfgOrig: null, extra: "", extraSaved: "", extraPath: "", promptTask: "", promptText: "", promptLoading: false,
};
const all = () => (S.data && S.data.all) || [];
const find = (id) => all().find((t) => t.id === id);
const tasksIn = (fid) => {
  const f = FILTERS.find((x) => x.id === fid);
  const q = S.q.toLowerCase();
  return all().filter((t) => f.groups.includes(t.group) && (!q || t.title.toLowerCase().includes(q) || (t.course || "").toLowerCase().includes(q)));
};
const reviewsOf = (key) => S.reviews.filter((e) => e.key === key);
const refOf = (e) => `${e.key}/${e.id}`;

async function loadData() {
  try {
    S.data = await api("data");
  } catch (e) {
    renderStatus(e.message);
    return;
  }
  renderStatus();
  if (S.tab === "atividades") { renderFilters(); renderList(); renderMain(); }
}
async function loadReviews() {
  try { S.reviews = await api("reviews"); } catch { return; }
  if (S.tab === "revisor") { renderSide(); if (S.rsel || !S.reviewing) renderMain(); }
  if (S.tab === "atividades") renderMain();
}

// ── Ações ─────────────────────────────────────────────────────────────────
async function act(args, msg, wait = false) {
  if (msg) toast(msg);
  try {
    const r = await api("action", { json: { args, wait } });
    if (wait && r.output) toast(r.output);
  } catch (e) {
    toast(e.message, true);
  }
  setTimeout(loadData, wait ? 0 : 1800);
}
async function reviewTask(id) {
  if (S.taskReviewing || S.reviewing) return toast("Já tem uma revisão rodando. Espere ela terminar.", true);
  S.taskReviewing = id;
  renderMain();
  toast("Revisando como professor. Leva de 1 a 3 minutos.");
  try {
    const r = await api("action", { json: { args: ["vigiar", "revisar", id], wait: true } });
    toast(r.output || "Parecer pronto.");
  } catch (e) { toast("O revisor não terminou: " + e.message, true); }
  S.taskReviewing = null;
  await loadReviews();
  loadData();
}

// ── Topo ──────────────────────────────────────────────────────────────────
function renderTabs() {
  document.querySelectorAll("#tabs button").forEach((b) => b.classList.toggle("on", b.dataset.tab === S.tab));
  $(".body").classList.toggle("no-side", S.tab === "ajustes");
}
function renderStatus(err) {
  const d = S.data;
  let html = "";
  if (err && !d) html = `<span class="t-bad">${esc(err)}</span>`;
  else if (!d) html = `<span class="spinner"></span><span>carregando…</span>`;
  else {
    let txt = "monitor ativo", c = "var(--ok)", extra = "";
    if (d.auth !== "ok") { txt = "Google desconectado"; c = "var(--bad)"; extra = btn("Entrar no Google", "google-login"); }
    else if (!d.daemon) { txt = "monitor parado"; c = "var(--warn)"; extra = btn("Iniciar monitor", "start-monitor", { ic: "play" }); }
    html = `<span><i class="status-dot" style="background:${c}"></i>${txt}</span><span>verificado ${ago(d.lastSync)}</span>${extra}`;
  }
  html += btn("Sincronizar", "sync", { ic: "sync", title: "Consulta o Classroom agora" });
  $("#status").innerHTML = html;
}

// ── Barra lateral ─────────────────────────────────────────────────────────
function renderSide() {
  const side = $("#side");
  if (S.tab === "atividades") {
    side.innerHTML = `<div class="side-head"><div class="filters" id="filters"></div>
      <input class="search" id="search" placeholder="Buscar atividade ou matéria" value="${esc(S.q)}"></div>
      <div class="sep"></div><div class="side-list" id="list"></div>`;
    renderFilters();
    renderList(true);
  } else if (S.tab === "revisor") {
    const groups = [];
    for (const e of S.reviews) {
      const g = groups.find((x) => x.key === e.key);
      g ? g.list.push(e) : groups.push({ key: e.key, list: [e] });
    }
    let list = groups.map((g) => {
      const f = g.list[0];
      const origem = f.source === "avulsa" ? "revisão avulsa" : "entrega da atividade";
      return `<div class="group-title">${esc(f.title)}</div><div class="group-sub">${esc(f.course ? f.course + " · " + origem : origem)}</div>` +
        g.list.map((e, i) => {
          const r = e.review || {}, older = g.list[i + 1];
          let delta = "";
          if (older) {
            const d = r.suspeita_ia - (older.review || {}).suspeita_ia;
            if (d) delta = `<span class="${d < 0 ? "t-ok" : "t-bad"} small">${d < 0 ? "▼" : "▲"}${Math.abs(d)}</span>`;
          }
          const nota = r.nota_estimada != null ? `<span class="chip ok">nota ${gradeTxt(r.nota_estimada)}</span>` : "";
          return `<button class="row ${S.rsel === refOf(e) ? "on" : ""}" data-act="open-review" data-ref="${esc(refOf(e))}" style="padding:8px 12px">
            <div class="row-title" style="font-weight:400"><span class="t muted small">${shortDate(e.when)}</span><span style="margin-left:auto;display:flex;gap:6px;align-items:center">${delta}${nota}<span class="chip ${susTone(r.suspeita_ia)}">IA ${r.suspeita_ia}/10</span></span></div></button>`;
        }).join("");
    }).join("");
    if (!groups.length) list = `<div class="empty"><b>Nenhuma revisão ainda</b>Mande um trabalho em “Nova revisão”.</div>`;
    side.innerHTML = `<div class="side-head">${btn(S.reviewing ? "Revisão em andamento…" : "Nova revisão", "new-review", { kind: "primary block", ic: S.reviewing ? "" : "plus" })}
      <div class="eyebrow" style="padding:6px 2px 0">Histórico</div></div><div class="side-list">${list}</div>`;
  } else side.innerHTML = "";
}
function renderFilters() {
  const el = $("#filters");
  if (!el) return;
  el.innerHTML = FILTERS.map((f) => {
    const n = all().filter((t) => f.groups.includes(t.group)).length;
    return `<button class="filter ${S.filter === f.id ? "on" : ""}" data-act="filter" data-f="${f.id}">${f.label}<span class="count ${n && f.tone ? f.tone : ""}">${n || ""}</span></button>`;
  }).join("");
}
function renderList(animate = false) {
  const el = $("#list");
  if (!el) return;
  el.classList.toggle("enter", animate);
  if (!S.data) { el.innerHTML = '<div class="skel"></div><div class="skel"></div><div class="skel"></div>'; return; }
  const tasks = tasksIn(S.filter);
  if (!tasks.some((t) => t.id === S.sel)) S.sel = tasks[0]?.id || null;
  if (!tasks.length) {
    const msg = { pending: "Nada pendente", ready: "Nada pronto para entregar", late: "Nenhuma atrasada", delivered: "Nenhuma entrega registrada", archived: "Nada arquivado" }[S.filter];
    el.innerHTML = `<div class="empty"><b>${msg}</b>${S.q ? "Tente outra busca." : ""}</div>`;
    return;
  }
  el.innerHTML = tasks.map((t, i) => {
    const [badge, tone] = taskBadge(t);
    const sub = t.group === "delivered" ? `entregue ${ago(t.handled)}` : relDue(t.due);
    const subTone = t.group === "delivered" ? "faint" : dueTone(t.due);
    return `<button class="row ${t.id === S.sel ? "on" : ""}" data-act="select" data-id="${esc(t.id)}" style="animation-delay:${Math.min(i, 12) * 18}ms">
      <div class="row-title"><span class="dot" style="background:${courseColor(t.course)}"></span><span class="t">${esc(t.title)}</span></div>
      <div class="row-sub"><span class="c">${esc(t.course)}</span></div>
      <div class="row-sub"><span class="${subTone}">${esc(sub)}</span>${badge ? `<span class="chip ${tone}" style="margin-left:auto">${esc(badge)}</span>` : ""}</div></button>`;
  }).join("");
}
function taskBadge(t) {
  const st = t.run?.status;
  if (t.group === "delivered") {
    if (t.grade != null) return [`★ ${gradeTxt(t.grade)}${t.points ? "/" + t.points : ""}`, "ok"];
    return ["entregue", "ok"];
  }
  if (t.group === "ignored") return ["ignorada", "dim"];
  if (t.group === "archived") return ["arquivada", "dim"];
  if (st === "running" && t.run.waiting) return ["esperando você", "warn"];
  if (st === "running") return ["resolvendo", "info"];
  if (st === "failed") return ["falhou", "bad"];
  if (t.decisions > 0) return ["perguntas", "warn"];
  if (t.group === "ready") return ["pronta", "ok"];
  if (t.fresh && !t.run) return ["nova", "accent"];
  return ["", ""];
}

// ── Conteúdo ──────────────────────────────────────────────────────────────
let lastView = "";
function renderMain() {
  const main = $("#main");
  const html = S.tab === "atividades" ? taskView() : S.tab === "revisor" ? reviewerView() : settingsView();
  // a entrada anima só quando muda de tela, não a cada atualização dos dados
  const view = `${S.tab}|${S.tab === "atividades" ? S.sel : S.tab === "revisor" ? S.rsel || (S.reviewing ? "busy" : "new") : ""}`;
  main.innerHTML = `<div class="main-inner ${view !== lastView ? "view-enter" : ""}">${html}</div>`;
  if (view !== lastView) main.scrollTop = 0;
  lastView = view;
}

function taskView() {
  if (!S.data) return '<div class="skel" style="height:180px"></div><div class="skel" style="height:120px"></div>';
  const t = find(S.sel);
  if (!t) return `<div class="empty"><b>Escolha uma atividade</b>Ela aparece aqui com o enunciado, o andamento e o parecer do revisor.</div>`;
  const meta = [t.professor, t.points ? `${t.points} pontos` : "", t.due ? `prazo ${absDate(t.due)}` : ""].filter(Boolean).map(esc);
  // o relativo só aparece quando diz algo a mais que a data ("amanhã", "em 3 dias", "atrasada")
  const rel = t.due ? relDue(t.due) : "";
  const dueChip = t.group === "delivered" ? `<span class="chip ok">entregue</span>`
    : rel && rel !== absDate(t.due) ? `<span class="${dueTone(t.due)}" style="font-weight:600">${esc(rel.replace(absDate(t.due) + " · ", ""))}</span>` : "";
  return `
  <section class="card">
    <div class="meta" style="margin-bottom:6px"><span style="display:flex;align-items:center;gap:8px"><span class="dot" style="background:${courseColor(t.course)}"></span>${esc(t.course)}</span>${t.kindLabel ? `<span class="faint">${esc(t.kindLabel)}</span>` : ""}</div>
    <h1>${esc(t.title)}</h1>
    <div class="meta" style="margin-top:8px">${meta.map((m) => `<span>${m}</span>`).join("")}${dueChip}</div>
    <div class="actions" style="margin-top:18px">${taskActions(t)}</div>
    ${runStatus(t)}
  </section>
  ${reviewSummary(t)}
  <section class="card"><h2>Instruções</h2>${prose(t.description)}</section>
  ${materials(t)}
  ${resolution(t)}`;
}

function taskActions(t) {
  const st = t.run?.status || "", delivered = t.group === "delivered", hasDir = !!t.dir;
  let primary = "";
  if (delivered) primary = btn("Abrir no Classroom", "classroom", { kind: "primary", ic: "ext" });
  else if (st === "running" && t.run.waiting) primary = btn("Responder ao Claude", "answer", { kind: "primary", ic: "q" }) + btn("Ver ao vivo", "live", { ic: "eye" });
  else if (st === "running") primary = btn("Ver ao vivo", "live", { kind: "primary", ic: "eye", title: t.run.live ? "Abre a sessão do Claude que está resolvendo" : "" });
  else if (t.decisions > 0) primary = btn(t.decisions === 1 ? "Responder 1 pergunta" : `Responder ${t.decisions} perguntas`, "decide", { kind: "primary", ic: "q" });
  else if (t.ready) primary = btn("Entregar", "deliver", { kind: "primary", ic: "send", title: "Publica, anexa no Classroom e clica em Entregar, com conferência antes" });
  else if (st === "failed") primary = btn("Tentar de novo", "retry", { kind: "primary", ic: "redo" });
  else if (!t.run) primary = btn("Começar agora", "start", { kind: "primary", ic: "play" });
  else if (hasDir) primary = btn("Abrir resultado", "open-result", { kind: "primary", ic: "ext" });
  const resultIsPrimary = !delivered && st === "done" && !t.decisions && !t.ready && hasDir;

  const items = [];
  if (st === "running") items.push(["Parar a resolução", "stop", "stop"]);
  if (t.ready) items.push(["Anexar sem entregar", "attach", "send"]);
  if ((st === "done" || st === "failed") && hasDir) items.push(["Revisar como professor", "review-task", "cap"]);
  if (st === "done") items.push(["Refazer do zero", "retry", "redo"]);
  if (hasDir) {
    items.push(["Abrir a pasta", "folder", "folder"]);
    if (!resultIsPrimary) items.push(["Abrir resultado", "open-result", "ext"]);
  }
  if (t.run && st !== "running") items.push(["Retomar a conversa", "resume", "chat"]);
  if (!delivered) items.push(["Ver o prompt da IA", "see-prompt", "file"]);
  let tail = "";
  if (t.group === "ignored" || t.group === "archived") tail = `<button data-act="restore">${icon("back")}Voltar para a lista</button>`;
  else if (!delivered && st !== "running") tail = `<hr><button data-act="ignore" class="t-bad">${icon("ban")}Não vou entregar</button>`;

  const menu = S.menu ? `<div class="menu">${items.map(([l, a, ic]) => `<button data-act="${a}">${icon(ic)}${esc(l)}</button>`).join("")}${tail}</div>` : "";
  const waiting = st === "running" && t.run.waiting;
  if (waiting) items.unshift(["Abrir no Classroom", "classroom", "ext"]);
  return `${primary}${delivered || waiting ? "" : btn("Abrir no Classroom", "classroom", { ic: "ext" })}
    <div class="menu-wrap">${btn("Mais", "menu", { ic: "more" })}${menu}</div>`;
}

function runStatus(t) {
  const run = t.run;
  if (!run) {
    if (t.startAt > Date.now() && t.group !== "delivered")
      return `<p class="faint small" style="margin-top:14px">Ainda não comecei. Começo sozinho ${esc(relDue(t.startAt))}, se você não mandar antes.</p>`;
    return "";
  }
  const waiting = run.status === "running" && run.waiting;
  const [txt, tone] = waiting ? ["esperando você", "warn"] : run.status === "running" ? ["resolvendo", "info"] : run.status === "failed" ? ["falhou", "bad"] : ["resolvida", "ok"];
  const tool = { agy: "Gemini", codex: "Codex" }[run.tool] || "Claude";
  const asked = waiting ? `<div class="asked"><p><b>O Claude parou para te perguntar:</b></p>${(run.asked || []).map((q) =>
    `<div class="q-item"><p>${esc(q.question)}</p>${(q.options || []).length ? `<div class="actions" style="gap:6px">${q.options.map((o) => `<span class="chip dim">${esc(o)}</span>`).join("")}</div>` : ""}</div>`).join("")
    || '<p class="muted">Ele está esperando uma resposta sua na sessão.</p>'}
    <p class="faint small">Responda na janelinha do canto da tela (o botão "Responder ao Claude" abre de novo). Depois ele continua sozinho.</p></div>` : "";
  return `${asked}<div class="meta" style="margin-top:14px;align-items:center">${run.status === "running" && !waiting ? '<span class="spinner"></span>' : ""}
    <span class="chip ${tone}">${txt}</span><span>${tool} · ${ago(Math.max(run.finished || 0, run.started || 0))}</span>
    ${run.status === "running" && run.step ? `<span class="t-info">${esc(run.step)}</span>` : ""}</div>
    ${run.error ? `<p class="t-bad small" style="margin-top:8px">${esc(run.error)}</p>` : ""}`;
}

function reviewSummary(t) {
  const hist = reviewsOf(t.id);
  const r = hist[0]?.review || t.review;
  const running = S.taskReviewing === t.id;
  const canReview = t.run?.status === "done" && t.dir;
  if (!r && !running && !canReview) return "";
  let body = "";
  if (running) body += `<div class="meta" style="align-items:center"><span class="spinner"></span>Um professor sem contexto está lendo a entrega…</div><div class="progress"><i></i></div>`;
  if (!r) {
    if (!running) body += `<p class="muted">Esta entrega ainda não passou pelo revisor.</p><div class="actions" style="margin-top:12px">${btn("Revisar como professor", "review-task", { ic: "cap" })}</div>`;
  } else {
    const sus = r.suspeita_ia, ok = r.aprovado && sus <= 4 && !(r.problemas || []).length;
    body += `<div style="display:flex;gap:18px;align-items:center;${running ? "margin-top:14px" : ""}">
      <div class="big t-${susTone(sus)}" style="font-size:44px">${sus}<small>/10</small></div>
      <div style="display:flex;flex-direction:column;gap:6px"><span class="faint small">suspeita de IA</span>
      <div class="actions" style="gap:6px"><span class="chip ${ok ? "ok" : "warn"}">${ok ? "pode entregar" : "precisa de ajuste"}</span>
      ${(r.problemas || []).length ? `<span class="chip warn">${r.problemas.length} problema(s)</span>` : ""}
      ${hist.length > 1 ? `<span class="chip dim">${hist.length} revisões</span>` : ""}</div></div></div>
      ${r.resumo ? `<p style="margin-top:12px">${esc(r.resumo)}</p>` : ""}
      <div class="actions" style="margin-top:14px">${hist[0] ? btn("Ver o parecer completo", "open-review", { attrs: `data-ref="${esc(refOf(hist[0]))}"` }) : ""}
      ${!running && t.dir ? btn("Revisar de novo", "review-task", { kind: "ghost", ic: "redo" }) : ""}</div>`;
  }
  return `<section class="card"><h2>Revisor</h2>${body}</section>`;
}

function prose(text) {
  const d = (text || "").trim();
  if (!d) return `<p class="faint">O Classroom não tem texto: o enunciado deve estar no material.</p>`;
  return `<div class="prose">${d.split(/\n\s*\n/).map((p) => {
    p = p.trim();
    const short = !p.includes("\n") && p.length < 60 && !/[.?:]$/.test(p);
    return `<p class="${short ? "sub" : ""}">${esc(p).replace(/\n/g, "<br>")}</p>`;
  }).join("")}</div>`;
}

function materials(t) {
  const m = t.materials || [];
  if (!m.length) return "";
  const ic = { youtube: "play", drive: "file", form: "page" };
  return `<section class="card"><h2>Material</h2><div class="actions">${m.map((x) =>
    btn(x.title || x.url, "material", { ic: ic[x.kind] || "ext", attrs: `data-url="${esc(x.url)}"`, title: x.url })).join("")}</div></section>`;
}

function resolution(t) {
  const dec = (t.decisoes || "").trim(), files = t.files || [], readme = (t.readme || "").trim();
  if (!dec && !files.length && !readme && !t.dir) return "";
  return `<section class="card"><h2>Resolução</h2>
    ${t.dir ? `<p class="faint small" style="margin-bottom:10px">${icon("folder").replace("<svg", '<svg style="width:14px;height:14px;vertical-align:-2px"')} ${esc(t.dir)}${t.ownRepo ? " (repositório próprio)" : ""}</p>` : ""}
    ${dec ? `<details ${t.decisions > 0 ? "open" : ""}><summary>Decisões${t.decisions > 0 ? ' <span class="chip warn">há perguntas para você</span>' : ""}</summary><div>${esc(dec)}</div></details>` : ""}
    ${files.length ? `<details ${files.length <= 12 ? "open" : ""}><summary>O que o professor recebe <span class="faint small">${files.length} arquivo(s)</span></summary><div class="files">${files.map((f) =>
      `<button class="file-row" data-act="view-file" data-f="${esc(f)}">${icon(fileIcon(f))}<span>${esc(f)}</span><small>${esc(fileKindLabel(f))}</small></button>`).join("")}</div></details>` : ""}
    ${readme ? `<details><summary>README</summary><div>${esc(readme)}</div></details>` : ""}
  </section>`;
}

// ── Revisor ───────────────────────────────────────────────────────────────
function reviewerView() {
  if (S.rsel) {
    const e = S.reviews.find((x) => refOf(x) === S.rsel);
    if (e) return entryView(e);
  }
  return formView();
}

function formView() {
  if (S.reviewing) {
    const secs = Math.floor((Date.now() - S.reviewing) / 1000);
    return `<div><h1>Revisando…</h1><p class="muted" style="margin-top:6px">Um professor desconfiado está lendo o trabalho.</p></div>
      <section class="card"><div class="meta" style="align-items:center"><span class="spinner"></span><span id="elapsed">${secs} s</span><span class="faint">costuma levar de 1 a 3 minutos · pode usar o resto da janela</span></div><div class="progress"><i></i></div></section>`;
  }
  const f = S.form;
  const opts = all().map((t) => `<option value="${esc(t.id)}" ${f.enun === t.id ? "selected" : ""}>${esc(t.title)} · ${esc(t.course)}</option>`).join("");
  const picked = f.files.length
    ? `<div class="picked">${groupPicked().map(([name, n], i) => `<div>${icon(n > 1 ? "folder" : "file")}<span>${esc(name)}</span>${n > 1 ? `<em>${n} arquivos</em>` : ""}${btn("Tirar", "unpick", { kind: "ghost", attrs: `data-name="${esc(name)}"` })}</div>`).join("")}</div>`
    : "";
  const ready = f.mode === "text" ? f.text.trim() : f.files.length;
  return `<div><h1>Nova revisão</h1><p class="muted" style="margin-top:6px;max-width:68ch">Mande um trabalho seu ou de alguém. Um professor desconfiado, sem saber quem fez, corrige e aponta o que parece IA. Nada do original é alterado.</p></div>
  <section class="card"><h2>O que revisar</h2>
    <div class="seg"><button data-act="mode" data-m="files" class="${f.mode === "files" ? "on" : ""}">Arquivos ou pasta</button><button data-act="mode" data-m="text" class="${f.mode === "text" ? "on" : ""}">Texto</button></div>
    ${f.mode === "text"
      ? `<label class="field"><textarea id="f-text" placeholder="Cole aqui a resposta, o código ou o texto inteiro.">${esc(f.text)}</textarea></label>`
      : `<div class="drop" id="drop">${icon("upload")}<div><b>Solte aqui</b> <span class="muted">um .zip, uma pasta ou arquivos soltos</span></div>
         <div class="actions">${btn("Escolher arquivos", "pick-files", { ic: "file" })}${btn("Escolher pasta", "pick-folder", { ic: "folder" })}</div></div>${picked}`}
  </section>
  <section class="card"><h2>Enunciado <span class="n">opcional</span></h2>
    <p class="hint">Com o enunciado, o revisor confere questão por questão e estima a nota.</p>
    <label class="field"><select id="f-enun"><option value="">Sem enunciado</option><option value="__paste" ${f.enun === "__paste" ? "selected" : ""}>Colar o enunciado</option><optgroup label="Usar o de uma atividade">${opts}</optgroup></select></label>
    ${f.enun === "__paste" ? `<label class="field"><textarea id="f-enun-text" placeholder="Cole o enunciado da atividade.">${esc(f.enunText)}</textarea></label>` : ""}
    ${f.enun && f.enun !== "__paste" ? `<p class="hint" style="margin-top:8px">Vai junto o texto do Classroom e os anexos guardados da atividade (o PDF da prova, por exemplo).</p>` : ""}
  </section>
  <section class="card"><h2>Nome para achar depois</h2>
    <input class="input" id="f-title" placeholder="Ex.: prova 2 do colega. Vazio usa o nome do arquivo." value="${esc(f.title)}">
    <p class="hint" style="margin-top:8px">Revisões com o mesmo nome ficam juntas no histórico, para comparar.</p>
  </section>
  <div class="actions">${btn("Revisar como professor", "submit-review", { kind: "primary", ic: "cap", attrs: ready ? "" : "disabled", title: ready ? "" : f.mode === "text" ? "Cole um texto primeiro" : "Escolha um arquivo ou pasta primeiro" })}</div>`;
}

// arquivos escolhidos, agrupados pela pasta de cima
function groupPicked() {
  const m = new Map();
  for (const x of S.form.files) { const top = x.rel.split("/")[0]; m.set(top, (m.get(top) || 0) + 1); }
  return [...m.entries()];
}

function entryView(e) {
  const r = e.review || {}, avulsa = e.source === "avulsa", inputs = e.inputs || {};
  const sus = r.suspeita_ia, ok = r.aprovado && sus <= 4 && !(r.problemas || []).length;
  const meta = [e.course, absDate(e.when), e.model, inputs.enunciado_task || inputs.enunciado ? "com enunciado" : avulsa ? "sem enunciado" : ""].filter(Boolean);
  const sibs = reviewsOf(e.key);
  const segs = Array.from({ length: 10 }, (_, i) => `<span class="${i + 1 > sus ? "" : i + 1 <= 4 ? "ok" : "hit"}" style="animation-delay:${i * 30}ms"></span>`).join("");
  const busy = S.reviewing || S.taskReviewing;
  const finds = (title, items, cls) => (items || []).length
    ? `<section class="card ${cls}"><h2>${title} <span class="n">${items.length}</span></h2><div class="finds">${items.map((it) => {
        const [ref, txt] = splitRef(it);
        return `<div class="find"><span class="ref">${esc(ref || "—")}</span><div>${esc(txt)}</div></div>`;
      }).join("")}</div></section>`
    : "";
  return `
  <div><div class="eyebrow">${avulsa ? "Revisão avulsa" : "Entrega da atividade"}</div><h1 style="margin-top:4px">${esc(e.title)}</h1>
    <div class="meta" style="margin-top:6px">${meta.map((m) => `<span>${esc(m)}</span>`).join("")}</div>
    ${inputs.paths?.length ? `<p class="faint small" style="margin-top:4px">${esc(inputs.paths.join(", "))}</p>` : ""}</div>
  <div class="actions">${btn("Gerar página para compartilhar", "make-page", { kind: "primary", ic: "page", title: "Cria um HTML com o parecer e abre no navegador" })}
    ${btn("Revisar de novo", "rerun", { ic: "redo", attrs: busy ? "disabled" : "", title: busy ? "Já tem uma revisão rodando" : "" })}
    ${btn("Abrir a pasta", "review-folder", { kind: "ghost", ic: "folder" })}
    ${!avulsa && find(e.key) ? btn("Ver a atividade", "goto-task", { kind: "ghost", ic: "back", attrs: `data-id="${esc(e.key)}"` }) : ""}</div>
  <section class="card">
    <div class="score">
      ${r.nota_estimada != null ? `<div><div class="eyebrow">Nota estimada</div><div class="big t-ok">${gradeTxt(r.nota_estimada)}<small>/10</small></div></div>` : ""}
      <div><div class="eyebrow">Suspeita de IA</div><div class="big t-${susTone(sus)}">${sus}<small>/10</small></div></div>
      <span class="chip ${ok ? "ok" : "bad"}" style="margin-bottom:8px">${ok ? "Pode entregar" : "Voltaria para ajuste"}</span>
    </div>
    ${r.resumo ? `<p style="margin-top:14px;max-width:72ch">${esc(r.resumo)}</p>` : ""}
    <div class="meter"><div class="track">${segs}</div><div class="limit"><b>limite 4</b></div><div class="ends"><span>parece aluno</span><span>IA escancarada</span></div></div>
  </section>
  ${sibs.length > 1 ? `<section class="card"><h2>Revisões deste trabalho <span class="n">${sibs.length}</span></h2><div class="history-pills">${sibs.map((x) => {
      const rv = x.review || {};
      return `<button class="hpill ${refOf(x) === refOf(e) ? "on" : ""}" data-act="open-review" data-ref="${esc(refOf(x))}">${shortDate(x.when)} · IA ${rv.suspeita_ia}/10${rv.nota_estimada != null ? " · nota " + gradeTxt(rv.nota_estimada) : ""}</button>`;
    }).join("")}</div></section>` : ""}
  ${(r.por_questao || []).length ? `<section class="card"><h2>Questão por questão</h2><div class="qs">${r.por_questao.map((q) =>
      `<div class="q"><b>Q${esc(q.q)}<span class="chip ${q.ok ? "ok" : "warn"}">${q.ok ? "certa" : "desconto"}</span></b><p>${esc(q.obs)}</p></div>`).join("")}</div></section>` : ""}
  ${finds("O que denuncia IA", r.indicios_ia, "ai")}
  ${finds("O que parece de gente", r.indicios_humano, "hu")}
  ${finds("Problemas que o professor anotaria", r.problemas, "pr")}
  <p class="faint small">A suspeita vai de 0 (parece aluno) a 10 (IA escancarada) e é uma estimativa, não uma prova.</p>`;
}

async function submitReview() {
  const f = S.form;
  const fd = new FormData();
  if (f.mode === "text") fd.append("text", f.text);
  else for (const x of f.files) { fd.append("files", x.file, x.file.name); fd.append("rel", x.rel); }
  fd.append("title", f.title.trim());
  if (f.enun === "__paste") fd.append("enunciado", f.enunText);
  else if (f.enun) fd.append("enunciado_task", f.enun);
  S.reviewing = Date.now();
  S.rsel = null;
  renderSide(); renderMain();
  const tick = setInterval(() => { const el = $("#elapsed"); if (el) el.textContent = Math.floor((Date.now() - S.reviewing) / 1000) + " s"; }, 1000);
  try {
    const e = await api("review/adhoc", { body: fd });
    toast(`Parecer pronto: suspeita de IA ${e.review.suspeita_ia}/10.`);
    S.form = { mode: "files", files: [], text: "", enun: "", enunText: "", title: "" };
    S.rsel = refOf(e);
  } catch (err) {
    toast("O revisor não terminou: " + err.message, true);
  }
  clearInterval(tick);
  S.reviewing = null;
  await loadReviews();
  if (S.tab === "revisor") { renderSide(); renderMain(); }
}

async function rerun(ref) {
  const e = S.reviews.find((x) => refOf(x) === ref);
  if (!e) return;
  S.reviewing = Date.now();
  S.rsel = null;
  renderSide(); renderMain();
  const tick = setInterval(() => { const el = $("#elapsed"); if (el) el.textContent = Math.floor((Date.now() - S.reviewing) / 1000) + " s"; }, 1000);
  try {
    const r = await api("review/rerun", { json: { ref } });
    if (r.review) { S.rsel = refOf(r); toast(`Parecer pronto: suspeita de IA ${r.review.suspeita_ia}/10.`); }
    else toast(r.output || "Parecer pronto.");
  } catch (err) { toast("O revisor não terminou: " + err.message, true); S.rsel = ref; }
  clearInterval(tick);
  S.reviewing = null;
  await loadReviews();
  if (!S.rsel) S.rsel = refOf(reviewsOf(e.key)[0] || e);
  if (S.tab === "revisor") { renderSide(); renderMain(); }
}

// leitura de pastas soltas na janela (o navegador entrega uma árvore de entradas)
async function readEntry(entry, prefix, out) {
  if (entry.isFile) {
    const file = await new Promise((res, rej) => entry.file(res, rej));
    out.push({ file, rel: prefix + file.name });
  } else if (entry.isDirectory) {
    const reader = entry.createReader();
    let batch;
    do {
      batch = await new Promise((res, rej) => reader.readEntries(res, rej));
      for (const child of batch) await readEntry(child, prefix + entry.name + "/", out);
    } while (batch.length);
  }
}
async function addDropped(dt) {
  const out = [];
  const entries = [...dt.items].map((it) => it.webkitGetAsEntry && it.webkitGetAsEntry()).filter(Boolean);
  if (entries.length) for (const en of entries) await readEntry(en, "", out);
  else for (const f of dt.files) out.push({ file: f, rel: f.name });
  addFiles(out);
}
const SKIP = /(^|\/)(\.git|node_modules|__pycache__|\.venv|venv|target|\.idea)(\/|$)/;
function addFiles(list) {
  const seen = new Set(S.form.files.map((x) => x.rel));
  for (const x of list) if (!SKIP.test(x.rel) && !seen.has(x.rel)) S.form.files.push(x);
  S.form.mode = "files";
  if (S.tab !== "revisor" || S.rsel) { S.tab = "revisor"; S.rsel = null; renderTabs(); renderSide(); }
  renderMain();
}

// ── Ajustes ───────────────────────────────────────────────────────────────
const BOOLS = ["auto_resolve", "notify", "island", "auto_send", "push", "pessoal_sync", "serio"];
const TEXTS = ["model", "chrome_profile", "interval", "ignore_courses", "nome"];
async function loadSettings() {
  try {
    const [cfg, extra] = await Promise.all([api("config"), api("extra")]);
    S.cfgRaw = cfg;
    S.cfg = Object.fromEntries([...BOOLS, ...TEXTS].map((k) => [k, cfg[k]]));
    S.cfgOrig = { ...S.cfg };
    S.extra = S.extraSaved = extra.text;
    S.extraPath = extra.path;
  } catch (e) { toast(e.message, true); }
  if (S.tab === "ajustes") renderMain();
}
const changes = () => (S.cfg ? [...BOOLS, ...TEXTS].filter((k) => S.cfg[k] !== S.cfgOrig[k]) : []);
function settingsView() {
  if (!S.cfg) return '<div class="skel" style="height:200px"></div><div class="skel" style="height:160px"></div>';
  const c = S.cfg, raw = S.cfgRaw;
  const sw = (k, label) => `<label class="switch"><input type="checkbox" data-cfg="${k}" ${c[k] ? "checked" : ""}><span>${esc(label)}</span></label>`;
  const tx = (k, label, ph = "", extra = "") => `<span>${esc(label)}</span><div style="display:flex;gap:10px;align-items:center"><input class="input" data-cfg="${k}" value="${esc(c[k])}" placeholder="${esc(ph)}">${extra}</div>`;
  const pending = all().filter((t) => t.group !== "delivered");
  const ch = changes();
  return `<div><h1>Ajustes</h1></div>
  <section class="card"><h2>Resolução</h2>
    ${sw("auto_resolve", "Começar sozinho na metade do prazo, se eu não mandar antes")}
    <p class="hint">O Claude resolve; Gemini ou Codex só entram a menos de ${raw.fallback_hours} h do prazo. O revisor faz até ${raw.review_rounds} rodadas de correção.</p>
    <div class="grid2">${tx("model", "Modelo do Claude")}${tx("ignore_courses", "Matérias ignoradas", "Inglês, Metodologia")}</div>
  </section>
  <section class="card"><h2>Entrega</h2>
    ${sw("auto_send", "Entregar sozinho faltando 30 min, se ninguém respondeu")}
    ${sw("push", "Publicar no GitHub ao entregar (commit e push da pasta)")}
    <div class="grid2">${tx("chrome_profile", "Perfil do Chrome da escola", "automático", `<span class="faint small" style="white-space:nowrap">${raw.chrome_detected ? "detectado: " + esc(raw.chrome_detected) : "nenhum detectado"}</span>`)}${tx("nome", "Nome nos documentos")}</div>
  </section>
  <section class="card"><h2>Monitor e avisos</h2>
    <div class="grid2" style="margin:0 0 6px">${tx("interval", "Intervalo entre verificações", "5m")}</div>
    ${sw("notify", "Notificações de desktop")}
    ${sw("island", "Usar a Dynamic Island (cala as notificações comuns)")}
    ${sw("pessoal_sync", "Mandar para o painel pessoal")}
    ${sw("serio", "Modo sério (sem frases e memes)")}
  </section>
  <section class="card"><h2>Instruções extras para a IA</h2>
    <p class="hint">Entram em todos os prompts de resolução, acima das regras gerais.</p>
    <label class="field"><textarea id="extra" placeholder="Ex.: nas atividades do professor Irlan, sempre usar Bootstrap.">${esc(S.extra)}</textarea></label>
    <div class="actions" style="margin-top:12px">${btn("Salvar instruções", "save-extra", { kind: "primary", attrs: S.extra === S.extraSaved ? "disabled" : "" })}<span class="faint small" style="font-family:var(--mono)">${esc(S.extraPath)}</span></div>
  </section>
  <section class="card"><h2>Prompt completo de uma atividade</h2>
    <select id="prompt-task"><option value="">Escolha uma atividade</option>${pending.map((t) => `<option value="${esc(t.id)}" ${S.promptTask === t.id ? "selected" : ""}>${esc(t.title)} · ${esc(t.course)}</option>`).join("")}</select>
    ${S.promptLoading ? '<div class="meta" style="margin-top:12px;align-items:center"><span class="spinner"></span>Montando o prompt…</div>' : ""}
    ${S.promptText ? `<label class="field"><textarea class="code" readonly>${esc(S.promptText)}</textarea></label>` : ""}
  </section>
  ${ch.length ? `<div class="savebar"><span class="t-warn">${ch.length === 1 ? "1 mudança não salva" : ch.length + " mudanças não salvas"}</span>${btn("Desfazer", "undo-cfg", { kind: "ghost" })}${btn("Salvar ajustes", "save-cfg", { kind: "primary" })}</div>` : ""}`;
}
async function loadPrompt(id) {
  S.promptTask = id; S.promptText = ""; S.promptLoading = !!id;
  renderMain();
  if (!id) return;
  try { S.promptText = (await api("prompt/" + encodeURIComponent(id))).text; } catch (e) { S.promptText = e.message; }
  S.promptLoading = false;
  if (S.tab === "ajustes") renderMain();
}

// ── Eventos ───────────────────────────────────────────────────────────────
function setTab(tab) {
  S.tab = tab; S.menu = false;
  renderTabs(); renderSide(); renderMain();
  if (tab === "revisor") loadReviews();
  if (tab === "ajustes" && !S.cfg) loadSettings();
}

document.addEventListener("click", async (ev) => {
  const tabBtn = ev.target.closest("#tabs button");
  if (tabBtn) return setTab(tabBtn.dataset.tab);
  const el = ev.target.closest("[data-act]");
  if (!el) { if (S.menu) { S.menu = false; renderMain(); } return; }
  if (el.disabled) return;
  const a = el.dataset.act, t = find(S.sel), id = t?.id;
  if (a !== "menu" && S.menu) S.menu = false;
  switch (a) {
    case "sync": return act(["vigiar", "sync"], "Sincronizando com o Classroom…");
    case "google-login": return act(["google", "login"], "Abrindo o login do Google…");
    case "start-monitor": return act(["vigiar", "service", "install"], "Iniciando o monitor…");
    case "filter": S.filter = el.dataset.f; S.sel = null; renderFilters(); renderList(true); return renderMain();
    case "select": S.sel = el.dataset.id; S.menu = false; renderList(); return renderMain();
    case "menu": S.menu = !S.menu; return renderMain();
    case "start": return act(["vigiar", "agora", id], "A resolução começou em segundo plano…");
    case "live": return act(["vigiar", "live", id], t?.run?.live ? "Abrindo a sessão do Claude…" : "Abrindo a transcrição ao vivo…");
    case "close-window":
      // o Chrome só deixa a página se fechar em alguns casos; o supaco fecha o Chrome da janela
      try { await api("close", { json: {} }); } catch { /* o servidor pode cair junto */ }
      window.close();
      return;
    case "answer": return act(["vigiar", "responder", id], "Abrindo as perguntas no canto da tela…");
    case "view-file": return openViewer(id, el.dataset.f);
    case "viewer-close": return closeViewer();
    case "viewer-open": try { await api("file/open", { json: { task: S.viewer.task, f: S.viewer.f } }); } catch (e) { toast(e.message, true); } return;
    case "stop": return act(["vigiar", "stop", id], "Parando…");
    case "decide": return act(["vigiar", "decidir", id], "Abrindo a conversa com as perguntas…");
    case "deliver": return act(["entregar", id, "--enviar"], "Entregando: o Classroom abre no perfil da escola…");
    case "attach": return act(["entregar", id], "Abrindo a entrega para conferir…");
    case "retry": return act(["vigiar", "retry", id], "Refazendo…");
    case "classroom": return act(["vigiar", "classroom", id], "Abrindo no perfil da escola…");
    case "material": return act(["vigiar", "classroom", el.dataset.url], "Abrindo no perfil da escola…");
    case "folder": return act(["vigiar", "nemo", id], "Abrindo a pasta…");
    case "open-result": return act(["vigiar", "abrir", id], "Abrindo o resultado…");
    case "resume": return act(["vigiar", "retomar", id], "Abrindo a conversa da resolução…");
    case "restore": return act(["vigiar", "restaurar", id], "Voltando para a lista…", true);
    case "ignore": S.sel = null; return act(["vigiar", "ignorar", id], "Tirando da lista…", true);
    case "review-task": return reviewTask(id);
    case "see-prompt": setTab("ajustes"); if (!S.cfg) await loadSettings(); return loadPrompt(id);
    case "open-review": S.rsel = el.dataset.ref; if (S.tab !== "revisor") return setTab("revisor"); renderSide(); return renderMain();
    case "goto-task": {
      const task = find(el.dataset.id);
      if (task) { S.sel = task.id; S.filter = (FILTERS.find((f) => f.groups.includes(task.group)) || FILTERS[0]).id; }
      return setTab("atividades");
    }
    case "new-review": S.rsel = null; renderSide(); return renderMain();
    case "mode": S.form.mode = el.dataset.m; return renderMain();
    case "pick-files": return $("#pick-files").click();
    case "pick-folder": return $("#pick-folder").click();
    case "unpick": S.form.files = S.form.files.filter((x) => x.rel.split("/")[0] !== el.dataset.name); return renderMain();
    case "submit-review": return submitReview();
    case "rerun": return rerun(S.rsel);
    case "make-page":
      try { const r = await api("review/page", { json: { ref: S.rsel } }); toast("Página pronta, aberta no navegador: " + r.path); } catch (e) { toast(e.message, true); }
      return;
    case "review-folder":
      try { await api("review/folder", { json: { ref: S.rsel } }); } catch (e) { toast(e.message, true); }
      return;
    case "undo-cfg": S.cfg = { ...S.cfgOrig }; return renderMain();
    case "save-cfg": {
      const ch = changes();
      const errs = [];
      for (const k of ch) {
        const v = BOOLS.includes(k) ? (S.cfg[k] ? "on" : "off") : S.cfg[k];
        try { await api("config", { json: { key: k, value: v } }); } catch (e) { errs.push(`${k}: ${e.message}`); }
      }
      toast(errs.length ? "Não salvei tudo. " + errs.join(" · ") : ch.length === 1 ? "1 ajuste salvo." : `${ch.length} ajustes salvos.`, !!errs.length);
      await loadSettings();
      return loadData();
    }
    case "save-extra":
      try { await api("extra", { json: { text: S.extra } }); S.extraSaved = S.extra; toast("Instruções salvas. Valem a partir da próxima resolução."); } catch (e) { toast(e.message, true); }
      if (S.promptTask) loadPrompt(S.promptTask); else renderMain();
      return;
  }
});

document.addEventListener("input", (ev) => {
  const el = ev.target;
  if (el.id === "search") { S.q = el.value; renderList(); return renderMain(); }
  if (el.id === "f-text") { const had = !!S.form.text.trim(); S.form.text = el.value; if (had !== !!el.value.trim()) refreshSubmit(); return; }
  if (el.id === "f-enun-text") { S.form.enunText = el.value; return; }
  if (el.id === "f-title") { S.form.title = el.value; return; }
  if (el.id === "extra") { S.extra = el.value; const b = $('[data-act="save-extra"]'); if (b) b.disabled = S.extra === S.extraSaved; return; }
  if (el.dataset.cfg && el.type !== "checkbox") { S.cfg[el.dataset.cfg] = el.value; return refreshSavebar(); }
});
document.addEventListener("change", (ev) => {
  const el = ev.target;
  if (el.id === "f-enun") { S.form.enun = el.value; return renderMain(); }
  if (el.id === "prompt-task") return loadPrompt(el.value);
  if (el.dataset.cfg && el.type === "checkbox") { S.cfg[el.dataset.cfg] = el.checked; return refreshSavebar(); }
  if (el.id === "pick-files" || el.id === "pick-folder") {
    addFiles([...el.files].map((f) => ({ file: f, rel: f.webkitRelativePath || f.name })));
    el.value = "";
  }
});
// o botão de revisar e a barra de salvar mudam sem redesenhar o campo em que se digita
function refreshSubmit() { const b = $('[data-act="submit-review"]'); if (b) b.disabled = !S.form.text.trim(); }
function refreshSavebar() {
  const bar = $(".savebar"), n = changes().length;
  if (!!bar !== !!n) { const y = $("#main").scrollTop; renderMain(); $("#main").scrollTop = y; return; }
  if (bar) bar.querySelector(".t-warn").textContent = n === 1 ? "1 mudança não salva" : `${n} mudanças não salvas`;
}

// arrastar e soltar em qualquer lugar da janela leva para a revisão
let dragDepth = 0;
window.addEventListener("dragenter", (e) => { if (e.dataTransfer?.types.includes("Files")) { dragDepth++; $("#drop")?.classList.add("over"); } });
window.addEventListener("dragleave", () => { if (--dragDepth <= 0) { dragDepth = 0; $("#drop")?.classList.remove("over"); } });
window.addEventListener("dragover", (e) => e.preventDefault());
window.addEventListener("drop", (e) => {
  e.preventDefault(); dragDepth = 0; $("#drop")?.classList.remove("over");
  if (S.reviewing) return toast("Espere a revisão atual terminar.", true);
  if (e.dataTransfer?.files.length) addDropped(e.dataTransfer);
});
document.addEventListener("keydown", (e) => {
  if (e.key === "Escape" && S.menu) { S.menu = false; renderMain(); }
});

// ── Início ────────────────────────────────────────────────────────────────
// #revisor, #revisor/<chave/id> e #ajustes abrem direto naquela tela
{
  const [tab, ...rest] = decodeURIComponent(location.hash.slice(1)).split("/");
  if (tab === "revisor" || tab === "ajustes") S.tab = tab;
  if (tab === "revisor" && rest.length >= 2) S.rsel = rest.join("/");
  if (tab === "ajustes") loadSettings();
}
renderTabs(); renderStatus(); renderSide(); renderMain();
loadData();
loadReviews();
setInterval(loadData, 15000);
setInterval(() => api("ping").catch(() => {}), 5000);
setInterval(() => { if (S.data) renderStatus(); }, 30000);
document.addEventListener("visibilitychange", () => { if (!document.hidden) loadData(); });

// ── Visualizador de arquivos da entrega ──────────────────────────────────
const EXT_IMG = ["png", "jpg", "jpeg", "gif", "webp", "svg", "bmp", "avif"];
const EXT_OFFICE = ["docx", "doc", "odt", "pptx", "ppt", "odp", "xlsx", "xls", "ods", "zip", "rar", "7z"];
const extOf = (f) => (f.split("/").pop().match(/\.([^.]+)$/)?.[1] || "").toLowerCase();
function fileIcon(f) { const e = extOf(f); return e === "pdf" ? "page" : EXT_IMG.includes(e) ? "eye" : "file"; }
function fileKindLabel(f) {
  const e = extOf(f);
  if (e === "pdf") return "PDF";
  if (EXT_IMG.includes(e)) return "imagem";
  if (EXT_OFFICE.includes(e)) return e.toUpperCase();
  return e ? e : "texto";
}
const fileURL = (task, f) => `/api/file?task=${encodeURIComponent(task)}&f=${encodeURIComponent(f)}&t=${encodeURIComponent(TOKEN)}`;

async function openViewer(task, f) {
  S.viewer = { task, f };
  const e = extOf(f);
  let body;
  if (e === "pdf") body = `<iframe src="${fileURL(task, f)}#view=FitH" title="${esc(f)}"></iframe>`;
  else if (EXT_IMG.includes(e)) body = `<div class="img-wrap"><img src="${fileURL(task, f)}" alt="${esc(f)}"></div>`;
  else if (EXT_OFFICE.includes(e)) body = noPreview(f, "Esse tipo de arquivo não abre aqui dentro.");
  else body = `<div class="viewer-loading"><span class="spinner"></span> Carregando…</div>`;
  renderViewer(f, body);
  if (e === "pdf" || EXT_IMG.includes(e) || EXT_OFFICE.includes(e)) return;
  try {
    const r = await api(`file?task=${encodeURIComponent(task)}&f=${encodeURIComponent(f)}&as=text`);
    if (S.viewer?.f !== f) return;
    if (r.binary) return renderViewer(f, noPreview(f, "Não é um arquivo de texto."));
    const lines = (r.text || "").replace(/\r\n?/g, "\n").replace(/\n$/, "").split("\n");
    const code = lines.map((l, i) => `<tr><td>${i + 1}</td><td>${esc(l) || " "}</td></tr>`).join("");
    renderViewer(f, `<div class="code-wrap"><table class="code">${code}</table>${r.truncated ? '<p class="faint small" style="padding:10px 14px">Arquivo grande: mostrando só o começo.</p>' : ""}</div>`);
  } catch (err) { renderViewer(f, noPreview(f, err.message)); }
}

function noPreview(f, why) {
  return `<div class="viewer-empty"><p>${esc(why)}</p>${btn("Abrir no aplicativo padrão", "viewer-open", { kind: "primary", ic: "ext" })}</div>`;
}

function renderViewer(f, body) {
  let el = $("#viewer");
  if (!el) { el = document.createElement("div"); el.id = "viewer"; document.body.appendChild(el); }
  el.innerHTML = `<div class="viewer-box" role="dialog" aria-label="${esc(f)}">
    <header><b title="${esc(f)}">${esc(f)}</b><span class="faint small">${esc(fileKindLabel(f))}</span>
      <div class="actions" style="margin-left:auto">${btn("Abrir fora", "viewer-open", { ic: "ext" })}${btn("Fechar", "viewer-close", { kind: "ghost" })}</div></header>
    <div class="viewer-body">${body}</div></div>`;
  el.onclick = (ev) => { if (ev.target === el) closeViewer(); };
}

function closeViewer() { S.viewer = null; $("#viewer")?.remove(); }
document.addEventListener("keydown", (ev) => { if (ev.key === "Escape" && S.viewer) closeViewer(); });
