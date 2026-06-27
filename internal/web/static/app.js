// frp-monitor 前端：登录、按 host 卡片看板、主机详情、标签编辑。原生 JS，每 10s 轮询。
const $ = (s) => document.querySelector(s);

async function api(path, opts = {}) {
  return fetch(path, { credentials: "same-origin", ...opts });
}

// 人类可读的字节数。
function fmtBytes(n) {
  n = n || 0;
  if (n < 1024) return n + "B";
  if (n < 1048576) return (n / 1024).toFixed(1) + "K";
  if (n < 1073741824) return (n / 1048576).toFixed(1) + "M";
  return (n / 1073741824).toFixed(1) + "G";
}

function showLogin() {
  $("#login").classList.remove("hidden");
  $("#app").classList.add("hidden");
}
function showApp() {
  $("#login").classList.add("hidden");
  $("#app").classList.remove("hidden");
}

// 拉取总览并渲染；401 时回到登录页。
async function loadOverview() {
  let res;
  try { res = await api("/api/overview"); } catch (e) { return; }
  if (res.status === 401) { showLogin(); return; }
  if (!res.ok) return;
  showApp();
  const data = await res.json();
  renderSummary(data.summary);
  renderHosts(data.hosts);
}

function renderSummary(s) {
  const frps = s.frps_reachable
    ? '<span class="ok">frps 正常</span>'
    : '<span class="bad">frps 不可达</span>';
  $("#summary").innerHTML =
    `HOST ${s.hosts} · 在线 ${s.proxies_online}/${s.proxies_total} · 离线 ${s.offline} · ${frps}`;
}

function renderHosts(hosts) {
  const el = $("#hosts");
  el.innerHTML = "";
  if (!hosts || hosts.length === 0) {
    el.innerHTML = '<p class="empty">暂无代理数据（等待首次采集，或 frps 未开启 dashboard）</p>';
    return;
  }
  for (const h of hosts) {
    const cls = h.online === h.total ? "all-on" : (h.online === 0 ? "all-off" : "partial");
    const card = document.createElement("div");
    card.className = "card " + cls;
    let rows = "";
    for (const p of h.proxies) {
      const dot = p.status === "online" ? "dot on" : "dot off";
      const owner = p.owner ? ` · ${p.owner}` : "";
      rows += `<div class="proxy">
        <span class="${dot}"></span>
        <span class="pname">${esc(p.name)}</span>
        <span class="ptype">${esc(p.type)}</span>
        <span class="pep">${esc(p.endpoint || "")}</span>
        <span class="ptraf">↑${fmtBytes(p.traffic_out)} ↓${fmtBytes(p.traffic_in)}</span>
        <span class="pconn">conn ${p.cur_conns}</span>
        <span class="powner">${esc(p.usage || "")}${esc(owner)}</span>
        <button class="edit" data-name="${esc(p.name)}">标签</button>
      </div>`;
    }
    card.innerHTML = `<div class="card-head" data-host="${esc(h.host)}">
        <b>${esc(h.host)}</b> <span class="ratio">${h.online}/${h.total} 在线</span></div>
      <div class="proxies">${rows}</div>`;
    el.appendChild(card);
  }
  el.querySelectorAll(".card-head").forEach((e) =>
    e.addEventListener("click", () => openHost(e.dataset.host)));
  el.querySelectorAll(".edit").forEach((e) =>
    e.addEventListener("click", (ev) => { ev.stopPropagation(); editLabel(e.dataset.name); }));
}

function esc(s) {
  return String(s).replace(/[&<>"']/g, (c) =>
    ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
}

// 打开主机详情，展示各代理 24h 在线率与最近事件。
async function openHost(host) {
  const res = await api("/api/hosts/" + encodeURIComponent(host));
  if (!res.ok) return;
  const data = await res.json();
  $("#detail-title").textContent = "主机：" + host;
  let ph = "";
  for (const p of data.host.proxies) {
    ph += `<div class="dproxy"><b>${esc(p.name)}</b> · ${esc(p.status)} · 24h 在线率 ${(p.uptime_24h * 100).toFixed(1)}%</div>`;
  }
  $("#detail-proxies").innerHTML = ph;
  let eh = "";
  for (const e of data.events) {
    eh += `<div class="devent">${new Date(e.created_at * 1000).toLocaleString()} [${esc(e.event_type)}] ${esc(e.proxy_name)} ${esc(e.detail || "")}</div>`;
  }
  $("#detail-events").innerHTML = eh || "<p>无事件</p>";
  $("#detail").classList.remove("hidden");
}

// 编辑业务标签（简单 prompt 录入）。
async function editLabel(name) {
  const owner = prompt("负责人（owner）", "");
  if (owner === null) return;
  const usage = prompt("用途（usage）", "");
  if (usage === null) return;
  const note = prompt("备注（note）", "");
  if (note === null) return;
  await api("/api/labels", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ proxy_name: name, owner, usage, note }),
  });
  loadOverview();
}

$("#login-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  const res = await api("/api/login", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ user: $("#user").value, password: $("#password").value }),
  });
  if (res.ok) { $("#login-error").textContent = ""; loadOverview(); }
  else { $("#login-error").textContent = "用户名或密码错误"; }
});

$("#logout").addEventListener("click", async () => {
  await api("/api/logout", { method: "POST" });
  showLogin();
});
$("#detail-close").addEventListener("click", () => $("#detail").classList.add("hidden"));

// 启动：首次加载 + 每 10s 轮询。
loadOverview();
setInterval(loadOverview, 10000);
