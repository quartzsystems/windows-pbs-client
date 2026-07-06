"use strict";

// --- token bootstrap -------------------------------------------------------
// The tray opens the dashboard as http://127.0.0.1:PORT/#token=XYZ. We stash
// the token in sessionStorage and strip it from the URL. All /api calls send it
// as X-Api-Token, which also blocks cross-site requests (browsers can't set it).
(function () {
  const m = location.hash.match(/token=([A-Za-z0-9._-]+)/);
  if (m) {
    sessionStorage.setItem("pbsToken", m[1]);
    history.replaceState(null, "", location.pathname);
  }
})();
const TOKEN = sessionStorage.getItem("pbsToken") || "";

async function api(path, opts = {}) {
  opts.headers = Object.assign({ "X-Api-Token": TOKEN }, opts.headers || {});
  if (opts.body && typeof opts.body !== "string") {
    opts.headers["Content-Type"] = "application/json";
    opts.body = JSON.stringify(opts.body);
  }
  const res = await fetch(path, opts);
  if (res.status === 204) return null;
  const text = await res.text();
  const data = text ? JSON.parse(text) : null;
  if (!res.ok) throw new Error((data && data.error) || res.statusText);
  return data;
}

// --- helpers ---------------------------------------------------------------
function el(id) { return document.getElementById(id); }
function esc(s) { return String(s == null ? "" : s).replace(/[&<>"']/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c])); }
function fmtTime(iso) {
  if (!iso) return "—";
  const d = new Date(iso);
  if (isNaN(d)) return "—";
  return d.toLocaleString([], { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" });
}
function relFuture(iso) {
  if (!iso) return "—";
  const diff = new Date(iso) - Date.now();
  if (diff < 0) return "due";
  const mins = Math.round(diff / 60000);
  if (mins < 60) return `in ${mins} min`;
  const hrs = Math.round(mins / 60);
  if (hrs < 48) return `in ${hrs} h`;
  return `in ${Math.round(hrs / 24)} d`;
}
let toastTimer;
function toast(msg, isErr) {
  const t = el("toast"); t.textContent = msg; t.className = "toast" + (isErr ? " err" : "");
  clearTimeout(toastTimer); toastTimer = setTimeout(() => t.classList.add("hidden"), 3500);
}

// --- status polling & rendering -------------------------------------------
let PAUSED = false;
async function refresh() {
  let s;
  try { s = await api("/api/status"); }
  catch (e) { el("statusText").textContent = "API error: " + e.message; el("statusDot").className = "dot err"; return; }
  PAUSED = s.paused;

  const dot = el("statusDot"), txt = el("statusText");
  if (s.running) {
    dot.className = "dot run"; txt.textContent = "Backup running";
  } else if (s.paused) {
    dot.className = "dot paused"; txt.textContent = "Schedule paused";
  } else {
    dot.className = "dot ok"; txt.textContent = "Idle";
  }
  el("pauseBtn").textContent = s.paused ? "Resume schedule" : "Pause schedule";

  const banner = el("runningBanner");
  if (s.running && s.current) {
    banner.classList.remove("hidden");
    el("runningName").textContent = "Backing up: " + s.current.jobName;
    const mb = (s.current.bytes / 1048576).toFixed(1);
    el("runningDetail").textContent =
      `${s.current.newChunks} new / ${s.current.reusedChunks} reused chunks · ${mb} MB scanned`;
  } else {
    banner.classList.add("hidden");
  }

  renderJobs(s.jobs || []);
}

function renderJobs(jobs) {
  const body = el("jobsBody");
  el("emptyState").classList.toggle("hidden", jobs.length > 0);
  el("jobsTable").classList.toggle("hidden", jobs.length === 0);
  body.innerHTML = "";
  for (const j of jobs) {
    const tr = document.createElement("tr");
    tr.innerHTML = `
      <td><div class="name">${esc(j.name)}</div>${j.enabled ? "" : '<span class="pill off">disabled</span>'}</td>
      <td><span class="path">${esc(j.backupdir)}</span></td>
      <td>${esc(j.datastore)}</td>
      <td>${scheduleLabel(j.schedule)}</td>
      <td>${j.schedule ? `${fmtTime(j.nextRun)}<div class="muted">${relFuture(j.nextRun)}</div>` : '<span class="muted">manual</span>'}</td>
      <td>${lastResultPill(j.lastResult)}</td>
      <td><div class="row-actions">
        <button class="btn small primary" data-run="${j.id}">Run</button>
        <button class="btn small" data-logs="${j.id}" data-name="${esc(j.name)}">Logs</button>
        <button class="btn small" data-edit="${j.id}">Edit</button>
        <button class="btn small danger" data-del="${j.id}">Delete</button>
      </div></td>`;
    body.appendChild(tr);
  }
  body.querySelectorAll("[data-run]").forEach(b => b.onclick = () => runJob(b.dataset.run));
  body.querySelectorAll("[data-edit]").forEach(b => b.onclick = () => editJob(b.dataset.edit));
  body.querySelectorAll("[data-del]").forEach(b => b.onclick = () => deleteJob(b.dataset.del));
  body.querySelectorAll("[data-logs]").forEach(b => b.onclick = () => openLogs(b.dataset.logs, b.dataset.name));
}

function lastResultPill(r) {
  if (!r) return '<span class="pill none">never run</span>';
  const when = fmtTime(r.endedAt);
  if (r.success) return `<span class="pill ok">✓ success</span><div class="muted">${when}</div>`;
  return `<span class="pill err" title="${esc(r.error || "")}">✗ failed</span><div class="muted">${when}</div>`;
}

// --- schedule <-> cron -----------------------------------------------------
const WEEK = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
function scheduleLabel(cron) {
  if (!cron) return '<span class="muted">manual</span>';
  let m;
  if ((m = cron.match(/^(\d+) \* \* \* \*$/))) return `Hourly :${pad(m[1])}`;
  if ((m = cron.match(/^(\d+) (\d+) \* \* \*$/))) return `Daily ${pad(m[2])}:${pad(m[1])}`;
  if ((m = cron.match(/^(\d+) (\d+) \* \* (\d+)$/))) return `${WEEK[+m[3]] || "?"} ${pad(m[2])}:${pad(m[1])}`;
  return `<code>${esc(cron)}</code>`;
}
function pad(n) { return String(n).padStart(2, "0"); }

function buildCron() {
  const f = el("jobForm");
  const freq = f.freq.value;
  if (freq === "manual") return "";
  if (freq === "custom") return f.cron.value.trim();
  if (freq === "hourly") return `${+f.minute.value || 0} * * * *`;
  const [hh, mm] = (f.time.value || "02:00").split(":").map(Number);
  if (freq === "weekly") return `${mm} ${hh} * * ${f.weekday.value}`;
  return `${mm} ${hh} * * *`; // daily
}

function applyCronToForm(cron) {
  const f = el("jobForm");
  let m;
  if (!cron) { f.freq.value = "manual"; }
  else if ((m = cron.match(/^(\d+) \* \* \* \*$/))) { f.freq.value = "hourly"; f.minute.value = m[1]; }
  else if ((m = cron.match(/^(\d+) (\d+) \* \* \*$/))) { f.freq.value = "daily"; f.time.value = `${pad(m[2])}:${pad(m[1])}`; }
  else if ((m = cron.match(/^(\d+) (\d+) \* \* (\d+)$/))) { f.freq.value = "weekly"; f.time.value = `${pad(m[2])}:${pad(m[1])}`; f.weekday.value = m[3]; }
  else { f.freq.value = "custom"; f.cron.value = cron; }
  onFreqChange();
}

function onFreqChange() {
  const freq = el("freqSelect").value;
  el("timeWrap").classList.toggle("hidden", !(freq === "daily" || freq === "weekly"));
  el("weekdayWrap").classList.toggle("hidden", freq !== "weekly");
  el("minuteWrap").classList.toggle("hidden", freq !== "hourly");
  el("cronWrap").classList.toggle("hidden", freq !== "custom");
  const cron = buildCron();
  el("schedulePreview").innerHTML = cron ? `Runs: ${scheduleLabel(cron)} &nbsp;<code>${esc(cron)}</code>` : "Runs only when triggered manually.";
}

// --- editor ----------------------------------------------------------------
let JOBS_CACHE = [];
function openEditor(job) {
  const f = el("jobForm");
  f.reset();
  el("testResult").textContent = "";
  el("editorTitle").textContent = job ? "Edit job" : "New job";
  f.id.value = job ? job.id : "";
  if (job) {
    f.name.value = job.name || "";
    f.baseurl.value = job.baseurl || "";
    f.datastore.value = job.datastore || "";
    f.authid.value = job.authid || "";
    f.namespace.value = job.namespace || "";
    f["backup-id"].value = job["backup-id"] || "";
    f.certfingerprint.value = job.certfingerprint || "";
    f.backupdir.value = job.backupdir || "";
    f.usevss.checked = job.usevss !== false;
    f.enabled.checked = job.enabled !== false;
    f.secret.placeholder = job.hasSecret ? "(unchanged — leave blank to keep)" : "";
    applyCronToForm(job.schedule || "");
  } else {
    f.usevss.checked = true; f.enabled.checked = true;
    applyCronToForm("0 2 * * *");
  }
  el("editorOverlay").classList.remove("hidden");
}
function editJob(id) { openEditor(JOBS_CACHE.find(j => j.id === id)); }
function closeEditor() { el("editorOverlay").classList.add("hidden"); }

function formPayload() {
  const f = el("jobForm");
  const p = {
    id: f.id.value || "",
    name: f.name.value.trim(),
    enabled: f.enabled.checked,
    schedule: buildCron(),
    baseurl: f.baseurl.value.trim(),
    certfingerprint: f.certfingerprint.value.trim(),
    authid: f.authid.value.trim(),
    secret: f.secret.value,           // blank => keep existing on the server
    datastore: f.datastore.value.trim(),
    namespace: f.namespace.value.trim(),
    "backup-id": f["backup-id"].value.trim(),
    backupdir: f.backupdir.value,
    usevss: f.usevss.checked,
  };
  return p;
}

async function saveJob(ev) {
  ev.preventDefault();
  const p = formPayload();
  try {
    if (p.id) await api(`/api/jobs/${p.id}`, { method: "PUT", body: p });
    else await api("/api/jobs", { method: "POST", body: p });
    closeEditor(); toast("Job saved"); refresh();
  } catch (e) { toast(e.message, true); }
}

async function testConnection() {
  const p = formPayload();
  const out = el("testResult");
  out.textContent = "Testing…"; out.className = "test-result";
  try {
    const r = await api("/api/test", { method: "POST", body: p });
    if (r.ok) { out.textContent = "✓ Connected"; out.className = "test-result ok"; }
    else { out.textContent = "✗ " + r.error; out.className = "test-result err"; }
  } catch (e) { out.textContent = "✗ " + e.message; out.className = "test-result err"; }
}

async function runJob(id) {
  try { await api(`/api/jobs/${id}/run`, { method: "POST" }); toast("Backup started"); refresh(); }
  catch (e) { toast(e.message, true); }
}
async function deleteJob(id) {
  const j = JOBS_CACHE.find(x => x.id === id);
  if (!confirm(`Delete job "${j ? j.name : id}"? This does not remove backups already on the server.`)) return;
  try { await api(`/api/jobs/${id}`, { method: "DELETE" }); toast("Job deleted"); refresh(); }
  catch (e) { toast(e.message, true); }
}
async function togglePause() {
  try { await api("/api/schedule/pause", { method: "POST", body: { paused: !PAUSED } }); refresh(); }
  catch (e) { toast(e.message, true); }
}

// --- logs ------------------------------------------------------------------
async function openLogs(id, name) {
  el("logsJobName").textContent = name;
  el("logContent").textContent = "Select a run to view its log.";
  const list = el("logsList"); list.innerHTML = "<li class='muted'>Loading…</li>";
  el("logsOverlay").classList.remove("hidden");
  try {
    const logs = await api(`/api/jobs/${id}/logs`);
    if (!logs || !logs.length) { list.innerHTML = "<li class='muted'>No runs yet.</li>"; return; }
    list.innerHTML = "";
    logs.forEach(lg => {
      const li = document.createElement("li");
      li.textContent = fmtTime(lg.modified);
      li.onclick = async () => {
        list.querySelectorAll("li").forEach(x => x.classList.remove("active"));
        li.classList.add("active");
        el("logContent").textContent = "Loading…";
        const txt = await fetch(`/api/logs/${encodeURIComponent(lg.name)}`, { headers: { "X-Api-Token": TOKEN } }).then(r => r.text());
        el("logContent").textContent = txt;
      };
      list.appendChild(li);
    });
    list.firstChild.click();
  } catch (e) { list.innerHTML = `<li class='muted'>${esc(e.message)}</li>`; }
}
function closeLogs() { el("logsOverlay").classList.add("hidden"); }

// --- wire up ---------------------------------------------------------------
window.openEditor = openEditor;
window.closeEditor = closeEditor;
window.closeLogs = closeLogs;
el("newJobBtn").onclick = () => openEditor();
el("pauseBtn").onclick = togglePause;
el("jobForm").onsubmit = saveJob;
el("testBtn").onclick = testConnection;
el("freqSelect").onchange = onFreqChange;
["time", "minute", "weekday", "cron"].forEach(n => {
  const inp = document.querySelector(`[name=${n}]`);
  if (inp) inp.addEventListener("input", onFreqChange);
});

// Keep a cache of full job views for the editor.
const origRender = renderJobs;
renderJobs = function (jobs) { JOBS_CACHE = jobs; origRender(jobs); };

refresh();
setInterval(refresh, 3000);
