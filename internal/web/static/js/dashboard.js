/* Dashboard: peta OSM dengan titik stasiun dan panel daftar. */
(function () {
  "use strict";
  const A = window.App;
  const stations = new Map();
  (A.pageData().Stations || []).forEach((s) => stations.set(s.code, s));
  const markers = new Map();
  const markerLinks = L.layerGroup();
  let kindFilter = "";
  let selected = null;

  const canHover = window.matchMedia("(hover: hover) and (pointer: fine)").matches;
  const isMobile = () => window.innerWidth < 900;
  const panels = {};
  const map = L.map("map", { zoomControl: false, attributionControl: true }).setView([-2.5, 118], 5);
  markerLinks.addTo(map);
  L.control.zoom({ position: window.innerWidth < 900 ? "topright" : "bottomleft" }).addTo(map);
  if (window.innerWidth < 900) document.getElementById("map-legend").open = false;
  L.tileLayer("https://tile.openstreetmap.org/{z}/{x}/{y}.png", {
    maxZoom: 19,
    attribution: '&copy; <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a>',
  }).addTo(map);


  const notification = document.getElementById("latest-alarm");
  const notificationEmpty = document.getElementById("notification-empty");
  const clockFormat = new Intl.DateTimeFormat("id-ID", { timeZone: A.tz.iana, hour: "2-digit", minute: "2-digit", second: "2-digit", hourCycle: "h23" });
  const dateFormat = new Intl.DateTimeFormat("id-ID", { timeZone: A.tz.iana, weekday: "long", day: "numeric", month: "long", year: "numeric" });
  function updateNotificationClock() {
    const now = new Date();
    document.getElementById("notification-clock").textContent = clockFormat.format(now).replace(/\./g, ":");
    document.getElementById("notification-date").textContent = dateFormat.format(now);
  }
  updateNotificationClock();
  setInterval(updateNotificationClock, 1000);
  let latestAlarmID = null;
  let alarmRequest = 0;
  async function refreshNotification() {
    const request = ++alarmRequest;
    try {
      const data = await A.api("/api/alarms/latest");
      if (request !== alarmRequest) return;
      const alarm = data.latest;
      notificationEmpty.hidden = !!alarm;
      if (!alarm) {
        notification.hidden = true;
        latestAlarmID = null;
        return;
      }
      if (latestAlarmID === alarm.ID) return;
      latestAlarmID = alarm.ID;
      const severity = { waspada: "Waspada", siaga: "Siaga", awas: "Awas", kritis: "Kritis" };
      const level = Object.hasOwn(severity, alarm.Severity) ? alarm.Severity : "info";
      notification.dataset.severity = level;
      notification.innerHTML = `<div class="map-notification-card sl-card">
          <div class="sl-top"><span class="sl-kind notification-kind pin-${level}"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M18 8a6 6 0 0 0-12 0c0 7-3 7-3 9h18c0-2-3-2-3-9M10 21h4"/></svg></span>
            <span class="sl-title"><strong>${A.esc(alarm.StationName)}</strong><small>${A.esc(alarm.StationCode)}</small></span><span class="badge badge-${level}">${severity[level] || "Info"}</span></div>
          <p class="map-notification-message">${A.esc(alarm.Message)}</p>
          <div class="sl-foot"><span>${A.esc(A.fmtTime(alarm.TriggeredAt))}</span></div>
        </div>`;
      notification.hidden = false;
    } catch (e) { /* Pertahankan notifikasi terakhir saat koneksi terganggu. */ }
  }
  A.on("alarms", refreshNotification);
  A.on("reconnect", refreshNotification);
  refreshNotification();

  const ICON_AWLR = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M17 21V6a3 3 0 0 0-3-3H7a3 3 0 0 0-3 3v2M13 21h8"/><rect x="2" y="8" width="7" height="3" rx="1.5"/></svg>';
  const ICON_GATE = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4.5 3v18M19.5 3v18"/><rect x="7.5" y="4.5" width="9" height="8" rx="1"/><path d="M7.5 8.5h9"/><path d="M4.5 17.5c1.3-1.1 2.5-1.1 3.8 0s2.5 1.1 3.7 0 2.5-1.1 3.7 0 2.5 1.1 3.8 0"/></svg>';
  const kindIcon = (s) => (s.kind === "gate" ? ICON_GATE : ICON_AWLR);

  // Zoom jauh: penanda jadi titik kecil di koordinat asli, tanpa label dan tanpa dipisah.
  const DOT_ZOOM = 10;
  const dotMode = () => map.getZoom() < DOT_ZOOM;
  function iconFor(s) {
    const cls = A.statusClass(s);
    if (dotMode()) return L.divIcon({
      className: "map-marker map-dot" + (selected === s.code ? " selected" : ""),
      html: `<span class="mdot pin-${cls}" title="${A.esc(s.name)}"></span><span class="mk-label mk-dotlabel"><span class="mk-name">${A.esc(s.name)}</span></span>`,
      iconSize: [16, 16], iconAnchor: [8, 8], popupAnchor: [0, -8],
    });
    return L.divIcon({
      className: "map-marker" + (selected === s.code ? " selected" : ""),
      html: `<span class="pin pin-${cls}" title="${A.esc(s.name)}">${kindIcon(s)}</span><span class="mk-label mk-${cls}"><span class="mk-name">${A.esc(s.name)}</span><span class="mk-val">${s.elevation == null ? "-" : A.fmt(s.elevation, 2) + " m"}</span></span>`,
      iconSize: [34, 42], iconAnchor: [17, 42], popupAnchor: [0, -40],
    });
  }

  function badges(s) {
    let h = s.online ? '<span class="badge badge-online">Online</span>' : '<span class="badge badge-offline">Offline</span>';
    if (s.thresholds && s.thresholds.length) h += `<span class="badge badge-${s.alert || "normal"}">${A.esc(s.alertLabel)}</span>`;
    return h;
  }

  // Grafik mini 24 jam di popup (disimpan sebentar agar tidak memuat ulang terus).
  const charts = new Map();
  function sparkSvg(d) {
    const pts = [];
    (d.ts || []).forEach((t, i) => { const v = d.elevation[i]; if (v != null) pts.push([t, v]); });
    if (pts.length < 2) return '<div class="pop-chart-empty">Belum ada data 24 jam terakhir</div>';
    const W = 268, H = 74, pt = 6, pb = 4;
    let lo = Math.min(...pts.map((p) => p[1])), hi = Math.max(...pts.map((p) => p[1]));
    if (hi - lo < 0.05) { lo -= 0.05; hi += 0.05; }
    const t0 = d.from, t1 = d.to;
    const x = (t) => ((t - t0) / (t1 - t0)) * W;
    const y = (v) => pt + (1 - (v - lo) / (hi - lo)) * (H - pt - pb);
    const line = pts.map((p, i) => (i ? "L" : "M") + x(p[0]).toFixed(1) + " " + y(p[1]).toFixed(1)).join(" ");
    const area = line + ` L${x(pts[pts.length - 1][0]).toFixed(1)} ${H} L${x(pts[0][0]).toFixed(1)} ${H} Z`;
    const last = pts[pts.length - 1];
    return `<svg class="pop-spark" viewBox="0 0 ${W} ${H}" preserveAspectRatio="none" aria-hidden="true">
        <path class="ps-area" d="${area}"/><path class="ps-line" d="${line}" vector-effect="non-scaling-stroke"/>
        <circle class="ps-dot" cx="${x(last[0]).toFixed(1)}" cy="${y(last[1]).toFixed(1)}" r="3"/></svg>
      <div class="pop-chart-scale"><span>24 jam lalu</span><span>min ${A.fmt(lo, 2)} &middot; maks ${A.fmt(hi, 2)} m</span><span>sekarang</span></div>`;
  }
  async function loadChart(code) {
    const c = charts.get(code);
    if (c && Date.now() - c.at < 60000) return;
    try {
      const d = await A.api(`/api/stations/${encodeURIComponent(code)}/series`);
      charts.set(code, { html: sparkSvg(d), at: Date.now() });
    } catch (e) {
      charts.set(code, { html: '<div class="pop-chart-empty">Grafik gagal dimuat</div>', at: Date.now() - 50000 });
    }
    const m = markers.get(code);
    if (m && m.isPopupOpen()) {
      const el = m.getPopup().getElement() && m.getPopup().getElement().querySelector(".pop-chart");
      if (el) { el.innerHTML = charts.get(code).html; el.classList.add("is-ready"); }
    }
  }

  function popupHtml(s) {
    const elev = s.elevation === null || s.elevation === undefined ? "-" : A.fmt(s.elevation, 2);
    let gate = "";
    if (s.gate) gate = `<div class="pop-row"><span>Posisi pintu</span><span>${s.gate.position == null ? "-" : A.fmt(s.gate.position, 0) + "%"} &middot; ${A.esc(s.gate.mode || "-")}</span></div>`;
    const c = charts.get(s.code);
    return `<div class="pop">
      <div class="pop-head"><span class="pop-kind pin-${A.statusClass(s)}">${kindIcon(s)}</span>
        <div><h4>${A.esc(s.name)}</h4>${s.location ? `<div class="pop-meta">${A.esc(s.location)}</div>` : ""}</div></div>
      <div class="pop-badges">${badges(s)}</div>
      <div class="pop-elev"><div><div class="muted" style="font-size:12px">Elevasi muka air</div>
        <div class="pop-val">${elev}<small>m</small></div></div>
        <span class="muted" style="font-size:12px">${A.esc(A.timeAgo(s.lastSeen))}</span></div>
      <div class="pop-chart ${c ? "is-ready" : ""}">${c ? c.html : '<div class="skeleton pop-chart-sk"></div>'}</div>
      ${gate}
      <a class="btn btn-primary btn-sm" href="/monitoring/${encodeURIComponent(s.code)}">Buka Monitoring</a>
    </div>`;
  }

  function upsertMarker(s) {
    let m = markers.get(s.code);
    if (!m) {
      m = L.marker([s.lat, s.lng], { icon: iconFor(s), title: s.name, riseOnHover: true, keyboard: true });
      m.bindPopup(() => popupHtml(stations.get(s.code)), { maxWidth: 320, minWidth: Math.min(290, window.innerWidth - 60), autoPanPaddingTopLeft: L.point(12, 64), autoPanPaddingBottomRight: L.point(12, 24) });
      let hoverTimer;
      const cancelClose = () => clearTimeout(hoverTimer);
      const scheduleClose = () => { cancelClose(); hoverTimer = setTimeout(() => m.closePopup(), 500); };
      // Di layar sentuh, ketukan memicu mouseover lalu klik (yang menutup lagi popup), jadi buka-saat-hover hanya untuk mouse.
      if (canHover) {
        m.on("mouseover", () => { cancelClose(); m.openPopup(); });
        m.on("mouseout", scheduleClose);
      }
      m.on("popupopen", () => {
        cancelClose();
        const el = m.getPopup().getElement();
        if (canHover) {
          el.addEventListener("mouseenter", cancelClose);
          el.addEventListener("mouseleave", scheduleClose);
        }
        select(s.code, false);
        loadChart(s.code);
      });
      m.on("dblclick", () => { location.href = `/monitoring/${encodeURIComponent(s.code)}`; });
      m.on("popupclose", () => { if (selected === s.code) select(null, false); });
      m.addTo(map);
      markers.set(s.code, m);
    } else {
      m.setIcon(iconFor(s));
      if (m.isPopupOpen()) m.getPopup().setContent(popupHtml(s));
    }
  }

  function select(code, fly) {
    const prev = selected;
    selected = code;
    [prev, code].forEach((c) => { if (c && markers.has(c)) markers.get(c).getElement()?.classList.toggle("selected", c === code); });
    renderList();
    if (code && fly) {
      const s = stations.get(code);
      if (isMobile()) panels.stations(true, false);
      map.flyTo([s.lat, s.lng], Math.max(map.getZoom(), 13), { duration: 0.6 });
      setTimeout(() => markers.get(code) && markers.get(code).openPopup(), 650);
    }
  }

  // ---- Panel daftar ----
  const listEl = document.getElementById("station-list");
  const searchEl = document.getElementById("f-search");
  const listNodes = new Map();

  function matches(s) {
    if (kindFilter && s.kind !== kindFilter) return false;
    const q = searchEl.value.trim().toLowerCase();
    if (!q) return true;
    return (s.name + " " + s.code + " " + (s.location || "")).toLowerCase().includes(q);
  }

  function severity(s) {
    if (!s.online) return 1;
    return { awas: 5, siaga: 4, waspada: 3 }[s.alert] || 2;
  }

  // ---- Grafik mini 24 jam untuk semua stasiun (satu permintaan) ----
  const sparks = new Map(); // code -> {ts:[], elevation:[]}
  async function loadSparks() {
    try {
      const d = await A.api("/api/sparklines");
      Object.entries(d.series || {}).forEach(([code, sp]) => sparks.set(code, sp));
      renderList();
    } catch (e) { /* dicoba lagi pada interval berikutnya */ }
  }
  // Tambahkan nilai terbaru agar ujung grafik ikut bergerak tanpa memuat ulang.
  function pushLive(s) {
    if (s.elevation == null) return;
    const sp = sparks.get(s.code);
    if (!sp) return;
    const now = Math.floor(Date.now() / 1000);
    const n = sp.ts.length;
    if (n && now - sp.ts[n - 1] < 1200) sp.elevation[n - 1] = s.elevation;
    else { sp.ts.push(now); sp.elevation.push(s.elevation); }
    const cut = now - 86400;
    while (sp.ts.length && sp.ts[0] < cut) { sp.ts.shift(); sp.elevation.shift(); }
  }

  // Tren: bandingkan nilai sekarang dengan kira-kira 1 jam lalu.
  function trendOf(s) {
    const sp = sparks.get(s.code);
    if (!sp || s.elevation == null || sp.ts.length < 2) return null;
    const target = Date.now() / 1000 - 3600;
    let old = null;
    for (let i = sp.ts.length - 1; i >= 0; i--) { if (sp.ts[i] <= target && sp.elevation[i] != null) { old = sp.elevation[i]; break; } }
    if (old == null) return null;
    const cm = (s.elevation - old) * 100;
    if (Math.abs(cm) < 1) return { dir: "flat", text: "Stabil 1 jam terakhir" };
    return { dir: cm > 0 ? "up" : "down", text: `${cm > 0 ? "Naik" : "Turun"} ${A.fmt(Math.abs(cm), 0)} cm / jam` };
  }

  const LVL = { waspada: "#d49b00", siaga: "#ea7317", awas: "#d7261e" };
  function listSpark(s) {
    const sp = sparks.get(s.code);
    if (!sp) return '<div class="sl-spark skeleton"></div>';
    const pts = [];
    sp.ts.forEach((t, i) => { if (sp.elevation[i] != null) pts.push([t, sp.elevation[i]]); });
    if (pts.length < 2) return '<div class="sl-spark sl-spark-empty">Belum ada data 24 jam</div>';
    const W = 300, H = 56;
    let lo = Math.min(...pts.map((p) => p[1])), hi = Math.max(...pts.map((p) => p[1]));
    const th = (s.thresholds || []);
    // Batas siaga terdekat di atas data ikut ditampilkan agar terlihat seberapa dekat.
    const next = th.find((t) => t.Value >= hi);
    if (next && next.Value - hi < Math.max(0.6, (hi - lo) * 1.5)) hi = next.Value;
    th.forEach((t) => { if (t.Value < hi && t.Value > lo - 0.05) lo = Math.min(lo, t.Value); });
    if (hi - lo < 0.1) { const m = (hi + lo) / 2; lo = m - 0.05; hi = m + 0.05; }
    const pad = (hi - lo) * 0.12; lo -= pad; hi += pad;
    const t1 = Date.now() / 1000, t0 = t1 - 86400;
    const x = (t) => Math.max(0, ((t - t0) / (t1 - t0)) * W);
    const y = (v) => (1 - (v - lo) / (hi - lo)) * H;
    const line = pts.map((p, i) => (i ? "L" : "M") + x(p[0]).toFixed(1) + " " + y(p[1]).toFixed(1)).join(" ");
    const area = line + ` L${x(pts[pts.length - 1][0]).toFixed(1)} ${H} L${x(pts[0][0]).toFixed(1)} ${H} Z`;
    const lines = th.filter((t) => t.Value > lo && t.Value < hi).map((t) =>
      `<line x1="0" x2="${W}" y1="${y(t.Value).toFixed(1)}" y2="${y(t.Value).toFixed(1)}" stroke="${LVL[t.Level]}" stroke-dasharray="4 3" stroke-width="1" vector-effect="non-scaling-stroke"/>`).join("");
    const last = pts[pts.length - 1];
    return `<svg class="sl-spark" viewBox="0 0 ${W} ${H}" preserveAspectRatio="none" aria-hidden="true">${lines}
      <path class="ps-area" d="${area}"/><path class="ps-line" d="${line}" vector-effect="non-scaling-stroke"/>
      <circle class="ps-dot" cx="${x(last[0]).toFixed(1)}" cy="${y(last[1]).toFixed(1)}" r="3" vector-effect="non-scaling-stroke"/></svg>`;
  }

  const ARROW = { up: '<svg viewBox="0 0 24 24"><path d="M12 19V5M5 12l7-7 7 7"/></svg>', down: '<svg viewBox="0 0 24 24"><path d="M12 5v14M5 12l7 7 7-7"/></svg>', flat: '<svg viewBox="0 0 24 24"><path d="M5 12h14"/></svg>' };

  function renderList() {
    const items = [...stations.values()].filter(matches).sort((a, b) => severity(b) - severity(a) || a.name.localeCompare(b.name));
    if (!items.length) {
      listEl.replaceChildren();
      listNodes.clear();
      const empty = document.createElement("li");
      empty.className = "empty";
      empty.innerHTML = `${stations.size ? "Tidak ada stasiun yang cocok dengan pencarian." : "Belum ada stasiun." + (A.isAdmin ? ' <a href="/stasiun/baru">Tambah stasiun</a>' : "")}`;
      listEl.appendChild(empty);
      return;
    }
    const visible = new Set();
    items.forEach((s, index) => {
      visible.add(s.code);
      const cls = A.statusClass(s);
      const status = s.online ? (s.alert ? s.alertLabel : (s.thresholds && s.thresholds.length ? "Normal" : "Online")) : "Offline";
      const tr = trendOf(s);
      const th = (s.thresholds || []).find((t) => s.elevation == null || t.Value > s.elevation);
      const toNext = th && s.elevation != null ? `${A.fmt((th.Value - s.elevation) * 100, 0)} cm lagi ke ${th.Label}` : "";
      const gate = s.gate && s.gate.position != null ? `<span>Pintu ${A.fmt(s.gate.position, 0)}%</span>` : "";
      const html = `<button type="button" data-code="${A.esc(s.code)}" class="sl-card ${selected === s.code ? "focus" : ""}">
        <span class="sl-top"><span class="sl-kind pin-${cls}">${kindIcon(s)}</span>
          <span class="sl-title"><strong>${A.esc(s.name)}</strong><small>${A.esc(s.location || "")}</small></span>
          <span class="sl-status st-${cls}">${A.esc(status)}</span></span>
        <span class="sl-mid">
          <span class="sl-big"><span class="sl-val">${s.elevation == null ? "-" : A.fmt(s.elevation, 2)}</span><small>m</small></span>
          ${tr ? `<span class="sl-trend tr-${tr.dir}">${ARROW[tr.dir]}${tr.text}</span>` : ""}
        </span>
        ${A.swipe("sl-" + s.code, [listSpark(s), A.awlrScene(s.elevation, s.scaleMax)], ["Grafik 24 jam", "Animasi AWLR"])}
        <span class="sl-foot"><span>${A.esc(A.timeAgo(s.lastSeen))}</span>${toNext ? `<span>${A.esc(toNext)}</span>` : ""}${gate}</span>
      </button>`;
      let li = listNodes.get(s.code);
      if (!li) { li = document.createElement("li"); listNodes.set(s.code, li); }
      const fresh = li.dataset.rendered !== html;
      if (fresh) { li.innerHTML = html; li.dataset.rendered = html; }
      if (listEl.children[index] !== li) listEl.insertBefore(li, listEl.children[index] || null);
      if (fresh) A.swipeRestore(li);
    });
    listNodes.forEach((li, code) => {
      if (!visible.has(code)) { li.remove(); listNodes.delete(code); }
    });
  }

  function renderSummary() {
    const all = [...stations.values()];
    const set = (k, v) => { document.querySelector(`[data-sum="${k}"]`).textContent = v; };
    set("total", all.length);
    set("online", all.filter((s) => s.online).length);
    set("offline", all.filter((s) => !s.online).length);
    set("alert", all.filter((s) => s.online && s.alert).length);
  }

  listEl.addEventListener("click", (e) => {
    const b = e.target.closest("button[data-code]");
    if (b) select(b.dataset.code, true);
  });
  listEl.addEventListener("dblclick", (e) => {
    const b = e.target.closest("button[data-code]");
    if (b) location.href = `/monitoring/${encodeURIComponent(b.dataset.code)}`;
  });
  searchEl.addEventListener("input", renderList);
  document.querySelectorAll(".chip[data-kind]").forEach((c) => c.addEventListener("click", () => {
    document.querySelectorAll(".chip[data-kind]").forEach((x) => x.classList.toggle("active", x === c));
    kindFilter = c.dataset.kind;
    renderList();
  }));
  function setupPanel(panelID, closeID, openID, startClosed = false, onOpen = null) {
    const panel = document.getElementById(panelID);
    const close = document.getElementById(closeID);
    const open = document.getElementById(openID);
    function setClosed(closed, focus = true) {
      if (!closed && onOpen && focus) onOpen(); // hanya saat dibuka pengguna, bukan saat awal
      panel.hidden = closed;
      open.hidden = !closed;
      close.setAttribute("aria-expanded", String(!closed));
      open.setAttribute("aria-expanded", String(!closed));
      if (focus) (closed ? open : close).focus();
    }
    close.addEventListener("click", () => setClosed(true));
    open.addEventListener("click", () => setClosed(false));
    setClosed(startClosed, false);
    return setClosed;
  }
  // Di HP hanya satu panel terbuka, supaya peta tetap terlihat.
  panels.stations = setupPanel("map-panel", "panel-toggle", "station-open", false, () => { if (isMobile()) panels.notif(true, false); });
  panels.notif = setupPanel("notification-panel", "notification-toggle", "notification-open", isMobile(), () => { if (isMobile()) panels.stations(true, false); });

  // ---- Lebar panel bisa digeser (desktop), disimpan di browser ----
  const mapPage = document.querySelector(".map-page");
  document.querySelectorAll(".panel-resize").forEach((h) => {
    const v = h.dataset.var, key = "awlr-" + v;
    const saved = parseInt(localStorage.getItem(key), 10);
    if (saved) mapPage.style.setProperty(v, saved + "px");
    h.addEventListener("pointerdown", (e) => {
      e.preventDefault();
      h.setPointerCapture(e.pointerId);
      const panel = h.parentElement, startX = e.clientX, startW = panel.offsetWidth, dir = h.dataset.dir === "left" ? -1 : 1;
      const move = (ev) => {
        const w = Math.max(300, Math.min(Math.round(startW + dir * (ev.clientX - startX)), Math.round(window.innerWidth * 0.45)));
        mapPage.style.setProperty(v, w + "px");
      };
      const up = () => {
        h.removeEventListener("pointermove", move);
        localStorage.setItem(key, parseInt(getComputedStyle(mapPage).getPropertyValue(v), 10));
        map.invalidateSize();
      };
      h.addEventListener("pointermove", move);
      h.addEventListener("pointerup", up, { once: true });
    });
    h.addEventListener("dblclick", () => { mapPage.style.removeProperty(v); localStorage.removeItem(key); });
  });

  // ---- Dialog semua stasiun: kotak atau tabel, dengan halaman ----
  const allDlg = document.getElementById("all-stations");
  const allBody = document.getElementById("all-body");
  const allPager = document.getElementById("all-pager");
  let allView = localStorage.getItem("awlr-all-view") === "table" ? "table" : "grid";
  let allPage = 1;
  const PER_PAGE = 12;
  function renderAllDialog() {
    if (!allDlg.open) return;
    const q = document.getElementById("all-search").value.trim().toLowerCase();
    const items = [...stations.values()]
      .filter((s) => !q || (s.name + " " + s.code + " " + (s.location || "")).toLowerCase().includes(q))
      .sort((a, b) => severity(b) - severity(a) || a.name.localeCompare(b.name));
    const pages = Math.max(1, Math.ceil(items.length / PER_PAGE));
    allPage = Math.min(allPage, pages);
    const rows = items.slice((allPage - 1) * PER_PAGE, allPage * PER_PAGE);
    document.querySelectorAll("#all-view .seg-btn").forEach((b) => b.classList.toggle("active", b.dataset.view === allView));
    document.getElementById("all-count").textContent = `${items.length} stasiun`;
    const info = (s) => {
      const cls = A.statusClass(s);
      const status = s.online ? (s.alert ? s.alertLabel : (s.thresholds && s.thresholds.length ? "Normal" : "Online")) : "Offline";
      return { cls, status, elev: s.elevation == null ? "-" : A.fmt(s.elevation, 2), url: `/monitoring/${encodeURIComponent(s.code)}` };
    };
    if (!rows.length) {
      allBody.innerHTML = '<p class="empty-inline">Tidak ada stasiun yang cocok.</p>';
    } else if (allView === "table") {
      allBody.innerHTML = `<div class="table-wrap"><table class="table table-stack"><thead><tr><th>Stasiun</th><th>Lokasi</th><th>Jenis</th><th class="num">Elevasi</th><th>Status</th><th>Data terakhir</th></tr></thead><tbody>${rows.map((s) => {
        const i = info(s);
        return `<tr><td data-label="Stasiun"><a href="${i.url}"><strong>${A.esc(s.name)}</strong></a></td><td data-label="Lokasi">${A.esc(s.location || "-")}</td><td data-label="Jenis">${s.kind === "gate" ? "Pintu" : "Monitoring"}</td><td data-label="Elevasi" class="num">${i.elev} m</td><td data-label="Status"><span class="sl-status st-${i.cls}">${A.esc(i.status)}</span></td><td data-label="Data terakhir">${A.esc(A.timeAgo(s.lastSeen))}</td></tr>`;
      }).join("")}</tbody></table></div>`;
    } else {
      allBody.innerHTML = `<div class="all-grid">${rows.map((s) => {
        const i = info(s);
        return `<a class="sl-card all-card" href="${i.url}"><span class="sl-top"><span class="sl-kind pin-${i.cls}">${kindIcon(s)}</span><span class="sl-title"><strong>${A.esc(s.name)}</strong><small>${A.esc(s.location || "")}</small></span><span class="sl-status st-${i.cls}">${A.esc(i.status)}</span></span><span class="sl-big"><span class="sl-val">${i.elev}</span><small>m</small></span><span class="sl-foot"><span>${A.esc(s.code)}</span><span>${A.esc(A.timeAgo(s.lastSeen))}</span></span></a>`;
      }).join("")}</div>`;
    }
    allPager.hidden = pages < 2;
    allPager.innerHTML = `<button type="button" class="btn btn-ghost btn-sm" data-page="${allPage - 1}" ${allPage < 2 ? "disabled" : ""}>Sebelumnya</button><span class="pager-info">Halaman ${allPage} dari ${pages}</span><button type="button" class="btn btn-ghost btn-sm" data-page="${allPage + 1}" ${allPage >= pages ? "disabled" : ""}>Berikutnya</button>`;
  }
  document.getElementById("show-all").addEventListener("click", () => { allPage = 1; allDlg.showModal(); renderAllDialog(); });
  document.getElementById("all-close").addEventListener("click", () => allDlg.close());
  allDlg.addEventListener("click", (e) => { if (e.target === allDlg) allDlg.close(); });
  document.getElementById("all-search").addEventListener("input", () => { allPage = 1; renderAllDialog(); });
  document.getElementById("all-view").addEventListener("click", (e) => {
    const b = e.target.closest("[data-view]");
    if (!b) return;
    allView = b.dataset.view;
    localStorage.setItem("awlr-all-view", allView);
    renderAllDialog();
  });
  allPager.addEventListener("click", (e) => { const b = e.target.closest("[data-page]"); if (b && !b.disabled) { allPage = +b.dataset.page; renderAllDialog(); } });

  // Pisahkan penanda yang terlalu dekat, dengan garis menuju koordinat aslinya.
  let lastDot = null;
  function layoutMarkers() {
    const occupied = [];
    markerLinks.clearLayers();
    const dots = dotMode();
    if (dots !== lastDot) { lastDot = dots; markers.forEach((m, code) => stations.has(code) && m.setIcon(iconFor(stations.get(code)))); }
    if (dots) {
      markers.forEach((m, code) => { const s = stations.get(code); if (s && !m.getLatLng().equals([s.lat, s.lng])) m.setLatLng([s.lat, s.lng]); });
      return;
    }
    const items = [...stations.values()].sort((a, b) => a.name.localeCompare(b.name));
    for (const s of items) {
      const marker = markers.get(s.code);
      if (!marker) continue;
      const origin = map.latLngToLayerPoint([s.lat, s.lng]);
      let point = origin;
      const fits = (p) => occupied.every((q) => Math.abs(p.x - q.x) >= 76 || Math.abs(p.y - q.y) >= 72);
      for (let ring = 1; !fits(point); ring++) {
        for (let i = 0; i < 8 * ring; i++) {
          const angle = i * Math.PI / (4 * ring);
          const candidate = origin.add(L.point(Math.cos(angle) * 84 * ring, Math.sin(angle) * 84 * ring));
          if (fits(candidate)) { point = candidate; break; }
        }
      }
      occupied.push(point);
      const position = map.layerPointToLatLng(point);
      if (!marker.getLatLng().equals(position)) marker.setLatLng(position);
      if (!point.equals(origin)) {
        L.polyline([[s.lat, s.lng], position], { color: "#64748b", weight: 1.5, dashArray: "3 3", interactive: false }).addTo(markerLinks);
      }
    }
  }
  map.on("zoomend", layoutMarkers);

  function renderAll() {
    stations.forEach(upsertMarker);
    markers.forEach((m, code) => { if (!stations.has(code)) { map.removeLayer(m); markers.delete(code); } });
    layoutMarkers();
    renderList();
    renderSummary();
  }

  renderAll();
  if (stations.size) {
    const b = L.latLngBounds([...stations.values()].map((s) => [s.lat, s.lng]));
    map.fitBounds(b.pad(0.3), { maxZoom: 13 });
  }
  layoutMarkers();

  // ---- Realtime ----
  A.on("station", (s) => { const previous = stations.get(s.code); stations.set(s.code, s); pushLive(s); upsertMarker(s); if (!previous || previous.lat !== s.lat || previous.lng !== s.lng) layoutMarkers(); renderList(); renderSummary(); renderAllDialog(); });
  A.on("station_removed", (d) => { stations.delete(d.code); renderAll(); });
  A.on("reconnect", async () => {
    try {
      const list = await A.api("/api/stations");
      stations.clear();
      list.forEach((s) => stations.set(s.code, s));
      renderAll();
    } catch (e) { /* dicoba lagi saat event berikutnya */ }
  });
  setInterval(renderList, 15000); // perbarui teks "x menit lalu"
  loadSparks();
  setInterval(loadSparks, 5 * 60 * 1000);
})();
