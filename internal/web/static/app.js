(() => {
  const state = {
    selected: "", // "" means ALL processes
    processes: [],
    logs: [],
    prettyJSON: true,
    follow: true,
    search: "",
    minLevel: 0,
    activeTab: "logs",
  };

  const levelMap = { "": 0, debug: 1, info: 2, warn: 3, error: 4 };
  const levelNames = ["", "DEBUG", "INFO", "WARN", "ERROR"];

  const $ = (id) => document.getElementById(id);

  function fmtBytes(b) {
    if (!b) return "0B";
    if (b >= 1073741824) return (b / 1073741824).toFixed(1) + "GB";
    if (b >= 1048576) return (b / 1048576).toFixed(1) + "MB";
    if (b >= 1024) return Math.round(b / 1024) + "KB";
    return b + "B";
  }

  function fmtMs(ms) {
    if (ms < 1000) return ms + "ms";
    return (ms / 1000).toFixed(1) + "s";
  }

  function escHtml(s) {
    return String(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
  }

  async function apiPost(path) {
    await fetch(path, { method: "POST" });
    await refreshProcesses();
  }

  async function refreshInfo() {
    const res = await fetch("/api/info");
    const info = await res.json();
    $("project-name").textContent = info.project + " (v" + info.version + ")";
    document.title = `devrun — ${info.project}`;
  }

  async function refreshProcesses() {
    const res = await fetch("/api/processes");
    state.processes = await res.json();
    renderSummary();
    renderSidebar();
    if (state.activeTab === "dag") renderDAG();
    if (state.activeTab === "waterfall") renderWaterfall();
  }

  async function refreshLogs() {
    const params = new URLSearchParams({ tail: "500" });
    if (state.selected) params.set("process", state.selected);
    const res = await fetch("/api/logs?" + params.toString());
    state.logs = await res.json();
    renderLogs();
  }

  function renderSummary() {
    let ready = 0, run = 0, done = 0, fail = 0;
    for (const p of state.processes) {
      if (p.status === "ready") ready++;
      else if (p.status === "running" || p.status === "starting") run++;
      else if (p.status === "completed") done++;
      else if (p.status === "failed") fail++;
    }
    $("summary-pills").innerHTML = `
      <span><i class="dot ready"></i>${ready} ready</span>
      <span><i class="dot starting"></i>${run} run</span>
      <span><i class="dot completed"></i>${done} done</span>
      <span><i class="dot failed"></i>${fail} fail</span>
    `;
  }

  function renderSidebar() {
    const list = $("process-list");
    const groups = new Map();
    for (const p of state.processes) {
      const g = p.group || "default";
      if (!groups.has(g)) groups.set(g, []);
      groups.get(g).push(p);
    }

    let html = "";
    for (const [g, procs] of groups.entries()) {
      html += `<div class="group-label">${escHtml(g)}</div>`;
      for (const p of procs) {
        const sel = state.selected === p.name ? "selected" : "";
        const ports = (p.ports || [])
          .map((port) => `<a class="port-link" href="http://localhost:${port}" target="_blank" onclick="event.stopPropagation()">:${port}</a>`)
          .join("");
        html += `
          <div class="proc-card ${sel}" data-proc="${escHtml(p.name)}">
            <div class="proc-row-top">
              <div class="proc-name-wrap">
                <i class="dot ${escHtml(p.status)}"></i>
                <span>${escHtml(p.name)}</span>
              </div>
              <div class="proc-actions">
                <button class="icon-btn" data-act="start" data-proc="${escHtml(p.name)}" title="Start">▶</button>
                <button class="icon-btn" data-act="restart" data-proc="${escHtml(p.name)}" title="Restart">↻</button>
                <button class="icon-btn" data-act="stop" data-proc="${escHtml(p.name)}" title="Stop">■</button>
              </div>
            </div>
            <div class="proc-meta">
              <span>${escHtml(p.status)}</span>
              <span>${(p.cpu_percent || 0).toFixed(1)}%</span>
              <span>${fmtBytes(p.mem_bytes)}</span>
              ${ports}
            </div>
          </div>
        `;
      }
    }
    list.innerHTML = html;

    list.querySelectorAll(".proc-card").forEach((el) => {
      el.addEventListener("click", () => {
        state.selected = el.dataset.proc;
        $("active-proc-title").textContent = state.selected.toUpperCase();
        renderSidebar();
        refreshLogs();
      });
    });

    list.querySelectorAll(".icon-btn").forEach((btn) => {
      btn.addEventListener("click", (e) => {
        e.stopPropagation();
        const act = btn.dataset.act;
        const proc = btn.dataset.proc;
        apiPost(`/api/processes/${encodeURIComponent(proc)}/${act}`);
      });
    });
  }

  function formatLogLine(e) {
    const ts = new Date(e.timestamp).toLocaleTimeString([], { hour12: false });
    const procTag = state.selected === "" ? `<span class="log-proc">${escHtml(e.process)}</span>` : "";

    if (e.stream === "system") {
      return `<div class="log-line"><span class="log-ts">${ts}</span>${procTag}<span class="log-sys">» ${escHtml(e.message)}</span></div>`;
    }

    const lvlName = levelNames[e.level] || "";
    const lvlBadge = lvlName ? `<span class="lvl lvl-${lvlName}">${lvlName}</span>` : "";

    if (e.is_json && state.prettyJSON) {
      const fields = (e.fields || [])
        .map((f) => `<span class="log-field-k">${escHtml(f.key)}=</span><span class="log-field-v">${escHtml(f.value)}</span>`)
        .join("");
      return `<div class="log-line"><span class="log-ts">${ts}</span>${procTag}${lvlBadge}${escHtml(e.message)}${fields}</div>`;
    }

    return `<div class="log-line"><span class="log-ts">${ts}</span>${procTag}${lvlBadge}${escHtml(e.raw)}</div>`;
  }

  function matchesFilters(e) {
    if (state.selected && e.process !== state.selected) return false;
    if (state.minLevel && (e.level || 0) < state.minLevel) return false;
    if (state.search) {
      try {
        const re = new RegExp(state.search, "i");
        if (!re.test(e.raw) && !re.test(e.message)) return false;
      } catch {
        const q = state.search.toLowerCase();
        if (!e.raw.toLowerCase().includes(q) && !e.message.toLowerCase().includes(q)) return false;
      }
    }
    return true;
  }

  function renderLogs() {
    const el = $("log-container");
    const filtered = state.logs.filter(matchesFilters);
    el.innerHTML = filtered.map(formatLogLine).join("") || `<div class="log-sys">No logs matching filter...</div>`;
    if (state.follow) el.scrollTop = el.scrollHeight;
  }

  async function renderDAG() {
    const res = await fetch("/api/dag");
    const dag = await res.json();
    const container = $("dag-container");

    // Compute topological depth (layer) for each node.
    const depth = {};
    for (const name of dag.order) depth[name] = 0;
    for (const name of dag.order) {
      for (const e of dag.edges || []) {
        if (e.to === name) depth[name] = Math.max(depth[name], (depth[e.from] || 0) + 1);
      }
    }

    const layers = {};
    for (const n of dag.nodes) {
      const d = depth[n.name] || 0;
      if (!layers[d]) layers[d] = [];
      layers[d].push(n);
    }

    const nodeW = 160, nodeH = 56, gapX = 90, gapY = 28;
    const pos = {};
    const maxLayer = Math.max(0, ...Object.keys(layers).map(Number));
    let maxRows = 1;
    for (let l = 0; l <= maxLayer; l++) {
      const col = layers[l] || [];
      maxRows = Math.max(maxRows, col.length);
      col.forEach((n, idx) => {
        pos[n.name] = { x: 30 + l * (nodeW + gapX), y: 30 + idx * (nodeH + gapY), node: n };
      });
    }

    const svgW = Math.max(600, 80 + (maxLayer + 1) * (nodeW + gapX));
    const svgH = Math.max(300, 80 + maxRows * (nodeH + gapY));

    const statusColors = {
      ready: "#9ece6a", running: "#7dcfff", starting: "#e0af68",
      completed: "#7dcfff", failed: "#f7768e", waiting: "#565f89", stopped: "#565f89",
    };

    let edgesSvg = "";
    for (const e of dag.edges || []) {
      const a = pos[e.from], b = pos[e.to];
      if (!a || !b) continue;
      const x1 = a.x + nodeW, y1 = a.y + nodeH / 2;
      const x2 = b.x, y2 = b.y + nodeH / 2;
      const mx = (x1 + x2) / 2;
      edgesSvg += `
        <path d="M ${x1} ${y1} C ${mx} ${y1}, ${mx} ${y2}, ${x2} ${y2}" fill="none" stroke="#565f89" stroke-width="2" marker-end="url(#arrow)" />
        <text x="${mx}" y="${(y1 + y2) / 2 - 6}" fill="#787c99" font-size="10" text-anchor="middle" font-family="monospace">${escHtml(e.condition)}</text>
      `;
    }

    let nodesSvg = "";
    for (const n of dag.nodes) {
      const p = pos[n.name];
      const col = statusColors[n.status] || "#565f89";
      nodesSvg += `
        <g class="dag-node" data-proc="${escHtml(n.name)}" style="cursor:pointer">
          <rect x="${p.x}" y="${p.y}" width="${nodeW}" height="${nodeH}" rx="8" fill="#24283b" stroke="${col}" stroke-width="2" />
          <circle cx="${p.x + 16}" cy="${p.y + 22}" r="4.5" fill="${col}" />
          <text x="${p.x + 28}" y="${p.y + 26}" fill="#c0caf5" font-size="13" font-weight="600" font-family="sans-serif">${escHtml(n.name)}</text>
          <text x="${p.x + 16}" y="${p.y + 44}" fill="#787c99" font-size="11" font-family="monospace">${escHtml(n.status)} · ${escHtml(n.group)}</text>
        </g>
      `;
    }

    container.innerHTML = `
      <svg width="${svgW}" height="${svgH}" xmlns="http://www.w3.org/2000/svg">
        <defs>
          <marker id="arrow" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse">
            <path d="M 0 0 L 10 5 L 0 10 z" fill="#565f89" />
          </marker>
        </defs>
        ${edgesSvg}
        ${nodesSvg}
      </svg>
    `;

    container.querySelectorAll(".dag-node").forEach((g) => {
      g.addEventListener("click", () => {
        state.selected = g.dataset.proc;
        $("active-proc-title").textContent = state.selected.toUpperCase();
        switchTab("logs");
        renderSidebar();
        refreshLogs();
      });
    });
  }

  async function renderWaterfall() {
    const res = await fetch("/api/timeline");
    const items = await res.json();
    const maxEnd = Math.max(1, ...items.map((i) => i.offset_ms + i.total_ms));

    $("waterfall-container").innerHTML = items.map((i) => {
      const waitLeft = (i.offset_ms / maxEnd) * 100;
      const waitW = Math.max(i.wait_ms > 0 ? 1 : 0, (i.wait_ms / maxEnd) * 100);
      const startLeft = ((i.offset_ms + i.wait_ms) / maxEnd) * 100;
      const startW = Math.max(i.startup_ms > 0 ? 1 : 0, (i.startup_ms / maxEnd) * 100);
      return `
        <div class="wf-row">
          <div><i class="dot ${escHtml(i.status)}"></i> ${escHtml(i.name)}</div>
          <div class="wf-track">
            <div class="wf-bar-wait" style="left:${waitLeft}%;width:${waitW}%"></div>
            <div class="wf-bar-start ${escHtml(i.status)}" style="left:${startLeft}%;width:${startW}%"></div>
          </div>
          <div class="wf-meta">w:${fmtMs(i.wait_ms)} s:${fmtMs(i.startup_ms)}</div>
        </div>
      `;
    }).join("");
  }

  function switchTab(tab) {
    state.activeTab = tab;
    document.querySelectorAll(".tab").forEach((t) => t.classList.toggle("active", t.dataset.tab === tab));
    document.querySelectorAll(".tab-panel").forEach((p) => p.classList.toggle("active", p.id === "tab-" + tab));
    if (tab === "dag") renderDAG();
    if (tab === "waterfall") renderWaterfall();
  }

  function connectSSE() {
    const badge = $("conn-badge");
    const es = new EventSource("/api/events");
    es.onopen = () => {
      badge.textContent = "Live";
      badge.classList.add("live");
    };
    es.onmessage = (msg) => {
      const ev = JSON.parse(msg.data);
      if (ev.type === 0 && ev.log) {
        state.logs.push(ev.log);
        if (state.logs.length > 2000) state.logs.shift();
        if (matchesFilters(ev.log)) {
          const el = $("log-container");
          el.insertAdjacentHTML("beforeend", formatLogLine(ev.log));
          if (state.follow) el.scrollTop = el.scrollHeight;
        }
      } else if (ev.type === 1) {
        refreshProcesses();
      }
    };
    es.onerror = () => {
      badge.textContent = "Reconnecting...";
      badge.classList.remove("live");
    };
  }

  // Event bindings
  document.querySelectorAll(".tab").forEach((t) => t.addEventListener("click", () => switchTab(t.dataset.tab)));
  $("btn-all-logs").addEventListener("click", () => {
    state.selected = "";
    $("active-proc-title").textContent = "ALL PROCESSES";
    renderSidebar();
    refreshLogs();
  });
  $("btn-restart-all").addEventListener("click", () => apiPost("/api/restart-all"));
  $("btn-clear-logs").addEventListener("click", async () => {
    await apiPost(state.selected ? `/api/processes/${encodeURIComponent(state.selected)}/clear` : "/api/clear-all");
    state.logs = [];
    renderLogs();
  });
  $("search-input").addEventListener("input", (e) => { state.search = e.target.value; renderLogs(); });
  $("level-select").addEventListener("change", (e) => { state.minLevel = levelMap[e.target.value] || 0; renderLogs(); });
  $("chk-pretty").addEventListener("change", (e) => { state.prettyJSON = e.target.checked; renderLogs(); });
  $("chk-follow").addEventListener("change", (e) => { state.follow = e.target.checked; });

  // Bootstrap
  refreshInfo();
  refreshProcesses();
  refreshLogs();
  connectSSE();
  setInterval(refreshProcesses, 2000);
})();
