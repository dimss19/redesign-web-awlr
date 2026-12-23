/* Monitoring stasiun: grafik elevasi, tabel riwayat, pintu air 3D, kendali, kalibrasi. */
(function () {
  "use strict";
  const A = window.App;
  const pd = A.pageData();
  const code = pd.code;
  let st = pd.station;
  const isGate = pd.isGate;
  const cssVar = (n) => getComputedStyle(document.documentElement).getPropertyValue(n).trim();

  // ================= Tab =================
  const tabs = document.querySelectorAll(".tab[data-tab]");
  function showTab(name) {
    tabs.forEach((t) => { t.classList.toggle("active", t.dataset.tab === name); t.setAttribute("aria-selected", t.dataset.tab === name); });
    document.querySelectorAll(".tab-panel").forEach((p) => {
      const show = p.dataset.panel === name;
      if (show && p.hidden) { p.classList.remove("panel-in"); void p.offsetWidth; p.classList.add("panel-in"); }
      p.hidden = !show;
    });
    const url = new URL(location.href);
    if (name === "grafik") url.searchParams.delete("tab"); else url.searchParams.set("tab", name);
    history.replaceState(null, "", url);
    if (name === "grafik") resizeChart();
    if (name === "pintu") g3dFit();
  }
  tabs.forEach((t) => t.addEventListener("click", () => showTab(t.dataset.tab)));

  // ================= Pindah stasiun =================
  const monSelect = document.getElementById("mon-select");
  if (monSelect) monSelect.addEventListener("change", (e) => { location.href = "/monitoring/" + encodeURIComponent(e.target.value); });

  // ================= Header & nilai langsung =================
  function setLive(key, val, dec) {
    document.querySelectorAll(`[data-live="${key}"]`).forEach((el) => {
      const d = el.closest(".tab-panel[data-panel=kalibrasi]") ? 3 : dec;
      const txt = val == null ? "-" : A.fmt(val, d);
      if (el.textContent !== txt && el.textContent !== "") {
        el.classList.remove("val-flash"); void el.offsetWidth; el.classList.add("val-flash");
      }
      el.textContent = txt;
    });
  }
  function renderHeader() {
    document.getElementById("st-status").innerHTML = st.online ? '<span class="badge badge-online">Online</span>' : '<span class="badge badge-offline">Offline</span>';
    const age = document.querySelector("#st-age [data-age]");
    if (age) age.dataset.age = st.lastSeen || "";
    setLive("elevation", st.elevation, 2);
    setLive("distance", st.distance, 2);
    setLive("battery", st.battery, 2);
    setLive("signal", st.signal, 0);
    if (st.gate) setLive("gatePosition", st.gate.position, 0);
    document.querySelector(".overview").classList.toggle("is-stale", !st.online);
    renderGauge();
    calibPreview();
  }

  // Gauge elevasi (busur 240 derajat): 0 sampai tinggi sensor ke dasar (+ koreksi).
  let gaugeShown = null;
  function renderGauge() {
    const max = Math.max(0.1, (pd.sensorHeight || 0) + (pd.offset || 0));
    const v = st.elevation; // busur tetap 0-100%, angka boleh minus
    const pct = v == null ? 0 : Math.max(0, Math.min(100, (v / max) * 100));
    // rAF agar busur beranimasi dari posisi sebelumnya (juga saat halaman baru dibuka)
    requestAnimationFrame(() => document.getElementById("gauge-fill").setAttribute("stroke-dasharray", `${pct} 100`));
    document.getElementById("gauge-card").dataset.state = !st.online ? "offline" : (st.alert || "normal");
    document.getElementById("age-dot").className = "dot dot-" + (st.online ? "online" : "offline");
    document.getElementById("gauge-max").textContent = A.fmt(max, 2) + " m";
    const scene = A.awlrScene(v, max), sceneEl = document.getElementById("gauge-scene");
    if (sceneEl.dataset.html !== scene) { sceneEl.innerHTML = scene; sceneEl.dataset.html = scene; }
    const pill = document.getElementById("gauge-pill");
    if (st.thresholds && st.thresholds.length) {
      pill.textContent = st.alertLabel || "Normal";
      pill.className = "gauge-pill lvl-" + (st.alert || "normal");
    } else {
      pill.textContent = v == null ? "Menunggu sinyal" : A.fmt(v * 100, 1) + " cm";
      pill.className = "gauge-pill";
    }
    // angka berjalan halus dari nilai lama ke nilai baru
    const el = document.getElementById("gauge-num");
    if (v == null) { el.textContent = "- -"; gaugeShown = null; return; }
    const from = gaugeShown == null ? 0 : gaugeShown, to = v, t0 = performance.now(), dur = 700;
    gaugeShown = v;
    (function step(now) {
      const k = Math.min(1, (now - t0) / dur), e = 1 - Math.pow(1 - k, 3);
      el.textContent = A.fmt(from + (to - from) * e, 2);
      if (k < 1) requestAnimationFrame(step);
    })(t0);
  }


  A.on("station", (s) => {
    if (s.code !== code) return;
    st = s;
    renderHeader();
    if (isGate) renderGate();
  });
  A.on("station_removed", (d) => { if (d.code === code) { A.toast("Stasiun ini telah dihapus.", "err"); setTimeout(() => { location.href = "/monitoring"; }, 2500); } });

  // ================= Grafik =================
  const chartEl = document.getElementById("chart");
  const tipEl = document.getElementById("chart-tip");
  const emptyEl = document.getElementById("chart-empty");
  let plot = null;
  let range = { preset: 24, from: null, to: null };
  let series = { ts: [], elevation: [] };
  let bucketMinutes = 0;
  const LEVEL_COLOR = { waspada: "#c28a00", siaga: "#e0660f", awas: "#d4271b" };

  function computeRange() {
    if (range.preset) {
      const to = new Date();
      return { from: new Date(to.getTime() - range.preset * 3600e3), to };
    }
    return { from: range.from, to: range.to };
  }
  function qs() {
    const r = computeRange();
    return `from=${encodeURIComponent(r.from.toISOString())}&to=${encodeURIComponent(r.to.toISOString())}`;
  }

  function rangeLabel() {
    const names = { 6: "6 jam terakhir", 24: "24 jam terakhir", 168: "7 hari terakhir", 720: "30 hari terakhir" };
    if (range.preset) return names[range.preset];
    const r = computeRange();
    return `${A.fmtTime(r.from).slice(0, 10)} sampai ${A.fmtTime(new Date(r.to.getTime() - 1000)).slice(0, 10)}`;
  }

  function stats() {
    const v = series.elevation.filter((x) => x != null);
    const set = (k, t) => { document.querySelector(`[data-stat="${k}"]`).textContent = t; };
    if (!v.length) { ["min", "max", "avg"].forEach((k) => set(k, "-")); set("count", "0"); return; }
    let mn = Infinity, mx = -Infinity, sum = 0;
    v.forEach((x) => { mn = Math.min(mn, x); mx = Math.max(mx, x); sum += x; });
    set("min", A.fmt(mn, 2) + " m");
    set("max", A.fmt(mx, 2) + " m");
    set("avg", A.fmt(sum / v.length, 2) + " m");
    set("count", A.fmt(v.length, 0));
  }

  function thresholdsPlugin() {
    return {
      hooks: {
        draw: (u) => {
          const thr = st.thresholds || [];
          if (!thr.length) return;
          const ctx = u.ctx;
          const { left, width } = u.bbox;
          ctx.save();
          ctx.font = `600 ${11 * devicePixelRatio}px Inter, sans-serif`;
          thr.forEach((t) => {
            const y = Math.round(u.valToPos(t.Value, "y", true));
            if (y < u.bbox.top || y > u.bbox.top + u.bbox.height) return;
            ctx.strokeStyle = LEVEL_COLOR[t.Level];
            ctx.lineWidth = 1.5 * devicePixelRatio;
            ctx.setLineDash([6 * devicePixelRatio, 4 * devicePixelRatio]);
            ctx.beginPath(); ctx.moveTo(left, y); ctx.lineTo(left + width, y); ctx.stroke();
            const label = `${t.Label} ${A.fmt(t.Value, 2)} m`;
            const tw = ctx.measureText(label).width;
            ctx.setLineDash([]);
            ctx.lineJoin = "round";
            ctx.lineWidth = 3 * devicePixelRatio;
            ctx.strokeStyle = cssVar("--surface");
            ctx.strokeText(label, left + width - tw - 8 * devicePixelRatio, y - 5 * devicePixelRatio);
            ctx.fillStyle = LEVEL_COLOR[t.Level];
            ctx.fillText(label, left + width - tw - 8 * devicePixelRatio, y - 5 * devicePixelRatio);
          });
          ctx.restore();
        },
      },
    };
  }

  function tooltipPlugin() {
    return {
      hooks: {
        setCursor: (u) => {
          const i = u.cursor.idx;
          if (i == null || u.data[1][i] == null) { tipEl.hidden = true; return; }
          const ts = new Date(u.data[0][i] * 1000);
          tipEl.innerHTML = `${A.esc(A.fmtTime(ts))}<br><b>${A.fmt(u.data[1][i], 3)} m</b>${bucketMinutes ? ` <span style="opacity:.7">(rata-rata ${bucketMinutes} menit)</span>` : ""}`;
          tipEl.hidden = false;
          const x = u.valToPos(u.data[0][i], "x") + u.over.offsetLeft;
          const y = u.valToPos(u.data[1][i], "y") + u.over.offsetTop;
          const w = tipEl.offsetWidth;
          tipEl.style.left = Math.min(Math.max(4, x - w / 2), chartEl.clientWidth - w - 4) + "px";
          tipEl.style.top = Math.max(4, y - tipEl.offsetHeight - 14) + "px";
        },
      },
    };
  }

  function yRange(u, mn, mx) {
    const vals = [mn, mx];
    (st.thresholds || []).forEach((t) => vals.push(t.Value));
    let lo = Math.min(...vals.filter((v) => v != null && isFinite(v)));
    let hi = Math.max(...vals.filter((v) => v != null && isFinite(v)));
    if (!isFinite(lo) || !isFinite(hi)) { lo = 0; hi = 1; }
    const pad = Math.max((hi - lo) * 0.12, 0.1);
    return [lo - pad, hi + pad];
  }

  function buildPlot() {
    const axisC = cssVar("--muted"), gridC = cssVar("--border");
    const lineC = document.documentElement.dataset.theme === "dark" ? "#6ea2ff" : "#1d5fd1";
    const opts = {
      width: chartEl.clientWidth || 600,
      height: 360,
      cursor: { drag: { x: true, y: false }, points: { size: 9, fill: lineC } },
      legend: { show: false },
      plugins: [thresholdsPlugin(), tooltipPlugin()],
      scales: { x: { time: true }, y: { range: yRange } },
      axes: [
        { stroke: axisC, grid: { stroke: gridC, width: 1 }, ticks: { stroke: gridC },
          values: (u, vals) => vals.map((v) => { const d = new Date(v * 1000); return (computeRange().to - computeRange().from) > 2 * 86400e3 ? A.fmtShort(d).slice(0, 5) : A.fmtShort(d).slice(6); }) },
        { stroke: axisC, grid: { stroke: gridC, width: 1 }, ticks: { stroke: gridC }, size: 64,
          values: (u, vals) => vals.map((v) => A.fmt(v, 2) + " m") },
      ],
      series: [
        {},
        { label: "Elevasi", stroke: lineC, width: 2, fill: lineC + "18", spanGaps: false, points: { show: false } },
      ],
    };
    plot = new uPlot(opts, [series.ts, series.elevation], chartEl);
    chartEl.addEventListener("mouseleave", () => { tipEl.hidden = true; });
  }

  // Ganti tema: gambar ulang grafik dengan warna tema baru.
  document.addEventListener("themechange", () => {
    if (!plot) return;
    const sc = plot.scales.x;
    plot.destroy(); plot = null;
    buildPlot();
    plot.setData([series.ts, series.elevation]);
    if (sc.min != null) plot.setScale("x", { min: sc.min, max: sc.max });
  });

  function resizeChart() {
    if (plot && chartEl.clientWidth) plot.setSize({ width: chartEl.clientWidth, height: 360 });
  }
  window.addEventListener("resize", () => { resizeChart(); g3dFit(); });

  async function loadSeries() {
    try {
      const d = await A.api(`/api/stations/${encodeURIComponent(code)}/series?${qs()}`);
      series = { ts: d.ts, elevation: d.elevation };
      bucketMinutes = d.bucketMinutes;
      document.getElementById("bucket-note").textContent = bucketMinutes ? `Rentang panjang ditampilkan sebagai rata-rata per ${bucketMinutes >= 60 ? bucketMinutes / 60 + " jam" : bucketMinutes + " menit"} agar grafik tetap ringan.` : "";
      if (!plot) buildPlot();
      plot.setData([series.ts, series.elevation]);
      plot.setScale("x", { min: d.from, max: d.to });
      emptyEl.hidden = series.ts.length > 0;
      stats();
    } catch (e) {
      A.toast(e.message, "err");
    }
  }

  // ================= Tabel riwayat =================
  let histPage = 1;
  let histPages = 1;
  const histBody = document.getElementById("hist-body");
  const cols = isGate ? 6 : 5;
  async function loadHistory() {
    try {
      const d = await A.api(`/api/stations/${encodeURIComponent(code)}/history?${qs()}&page=${histPage}`);
      histPages = Math.max(1, d.pages);
      document.getElementById("hist-total").textContent = `Total ${A.fmt(d.total, 0)} baris.`;
      if (!d.rows.length) {
        histBody.innerHTML = `<tr><td colspan="${cols}" class="muted center">Belum ada data pada rentang ini.</td></tr>`;
      } else {
        const n = (v, dec) => (v == null ? '<span class="muted">-</span>' : A.fmt(v, dec));
        histBody.innerHTML = d.rows.map((r) => `<tr><td>${A.fmtTime(new Date(r.ts * 1000))}</td><td class="num"><strong>${n(r.elevation == null ? null : r.elevation, 3)}</strong></td><td class="num">${n(r.distance == null ? null : Math.max(0, r.distance), 3)}</td><td class="num">${n(r.battery, 2)}</td><td class="num">${n(r.signal, 0)}</td>${isGate ? `<td class="num">${n(r.gatePosition, 1)}</td>` : ""}</tr>`).join("");
      }
      document.getElementById("hist-pager").hidden = d.pages <= 1;
      document.getElementById("hist-info").textContent = `Halaman ${d.page} dari ${histPages}`;
      document.getElementById("hist-prev").disabled = histPage <= 1;
      document.getElementById("hist-next").disabled = histPage >= histPages;
    } catch (e) {
      histBody.innerHTML = `<tr><td colspan="${cols}" class="muted center">${A.esc(e.message)}</td></tr>`;
    }
  }
  document.getElementById("hist-prev").addEventListener("click", () => { if (histPage > 1) { histPage--; loadHistory(); } });
  document.getElementById("hist-next").addEventListener("click", () => { if (histPage < histPages) { histPage++; loadHistory(); } });

  // ---- Unduh laporan: periode harian / mingguan / bulanan / tahunan / rentang (zona pengguna) ----
  const dl = document.getElementById("dl-dialog");
  const dlForm = document.getElementById("dl-form");
  const MONTHS = ["Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"];
  const pad = (v) => String(v).padStart(2, "0");
  const todayLocal = () => new Date(Date.now() + A.tz.off * 3600e3).toISOString().slice(0, 10);
  let period = "grafik"; // bawaan: rentang yang sedang tampil di grafik
  (() => {
    const t = todayLocal(), y = +t.slice(0, 4), m = +t.slice(5, 7);
    document.getElementById("dl-month").innerHTML = MONTHS.map((n, i) => `<option value="${i + 1}" ${i + 1 === m ? "selected" : ""}>${n}</option>`).join("");
    document.getElementById("dl-year").innerHTML = [0, 1, 2, 3, 4].map((k) => `<option>${y - k}</option>`).join("");
    ["dl-date", "dl-to"].forEach((id) => { document.getElementById(id).value = t; document.getElementById(id).max = t; });
    const f = new Date(Date.parse(t) - 6 * 864e5).toISOString().slice(0, 10);
    document.getElementById("dl-from").value = f;
    document.getElementById("dl-from").max = t;
  })();
  // Batas periode sebagai tanggal kalender zona pengguna, "sampai" inklusif.
  function dlRange() {
    const v = (id) => document.getElementById(id).value;
    const d = (s) => new Date(s + "T00:00:00Z");
    const iso = (x) => x.toISOString().slice(0, 10);
    let a, b;
    if (period === "grafik") { const g = computeRange(); return { from: g.from.toISOString(), to: g.to.toISOString(), label: rangeLabel(), days: (g.to - g.from) / 864e5 }; }
    if (period === "harian") { a = b = d(v("dl-date")); }
    else if (period === "mingguan") { const x = d(v("dl-date")); a = new Date(x - ((x.getUTCDay() + 6) % 7) * 864e5); b = new Date(+a + 6 * 864e5); }
    else if (period === "bulanan") { const y = +v("dl-year"), m = +v("dl-month"); a = new Date(Date.UTC(y, m - 1, 1)); b = new Date(Date.UTC(y, m, 0)); }
    else if (period === "tahunan") { const y = +v("dl-year"); a = new Date(Date.UTC(y, 0, 1)); b = new Date(Date.UTC(y, 11, 31)); }
    else { a = d(v("dl-from")); b = d(v("dl-to")); }
    if (isNaN(a) || isNaN(b)) return null;
    return { a: iso(a), b: iso(b), days: Math.round((b - a) / 864e5) + 1 };
  }
  function dlRefresh() {
    dl.querySelectorAll(".dl-period .seg-btn").forEach((b) => b.classList.toggle("active", b.dataset.period === period));
    dl.querySelectorAll("[data-for]").forEach((el) => { el.hidden = !el.dataset.for.split(" ").includes(period); });
    const r = dlRange();
    const fmt = (s) => { const [y, m, dd] = s.split("-"); return `${+dd} ${MONTHS[+m - 1]} ${y}`; };
    const out = document.getElementById("dl-summary");
    if (r && r.label) { out.classList.remove("err"); out.textContent = `Periode: ${r.label}, sama dengan grafik di atas.`; return r; }
    if (!r || r.days < 1) { out.textContent = "Tanggal akhir harus setelah tanggal awal."; out.classList.add("err"); return null; }
    if (r.days > 366) { out.textContent = "Rentang maksimal 1 tahun."; out.classList.add("err"); return null; }
    out.classList.remove("err");
    out.textContent = `Periode: ${fmt(r.a)}${r.a === r.b ? "" : " sampai " + fmt(r.b)} (${r.days} hari), pukul 00.00 sampai 23.59 ${A.tz.code}.`;
    return r;
  }
  document.getElementById("dl-open").addEventListener("click", () => { dlRefresh(); dl.showModal(); });
  dl.querySelectorAll("[data-close]").forEach((b) => b.addEventListener("click", () => dl.close()));
  dl.addEventListener("click", (e) => { if (e.target === dl) dl.close(); });
  dl.querySelector(".dl-period").addEventListener("click", (e) => { const b = e.target.closest("[data-period]"); if (b) { period = b.dataset.period; dlRefresh(); } });
  dlForm.addEventListener("input", dlRefresh);
  dlForm.addEventListener("submit", (e) => {
    e.preventDefault();
    const r = dlRefresh();
    if (!r) return;
    const p = new URLSearchParams({
      format: dlForm.format.value, periode: r.label ? "rentang" : period, interval: document.getElementById("dl-interval").value,
      from: r.from || `${r.a}T00:00:00${A.tz.iso}`, to: r.to || `${r.b}T23:59:59${A.tz.iso}`,
    });
    location.href = `/monitoring/${encodeURIComponent(code)}/ekspor?${p}`;
    dl.close();
    A.toast && A.toast("Menyiapkan file unduhan...");
  });

  function applyRange() {
    document.getElementById("range-label").textContent = rangeLabel();
    histPage = 1;
    loadSeries();
    loadHistory();
  }

  // Preset & tanggal kustom
  const fromIn = document.getElementById("r-from");
  const toIn = document.getElementById("r-to");
  function isoDate(d) { const p = A.fmtTime(d); return `${p.slice(6, 10)}-${p.slice(3, 5)}-${p.slice(0, 2)}`; }
  function syncDateInputs() { const r = computeRange(); fromIn.value = isoDate(r.from); toIn.value = isoDate(r.to); }
  document.querySelectorAll("[data-preset]").forEach((b) => b.addEventListener("click", () => {
    document.querySelectorAll("[data-preset]").forEach((x) => x.classList.toggle("active", x === b));
    range = { preset: Number(b.dataset.preset) };
    syncDateInputs();
    applyRange();
  }));
  document.getElementById("range-form").addEventListener("submit", (e) => {
    e.preventDefault();
    if (!fromIn.value || !toIn.value) return;
    const from = new Date(fromIn.value + "T00:00:00" + A.tz.iso);
    const to = new Date(toIn.value + "T00:00:00" + A.tz.iso);
    to.setDate(to.getDate() + 1);
    if (from >= to) { A.toast("Tanggal awal harus sebelum atau sama dengan tanggal akhir.", "err"); return; }
    if (to - from > 366 * 86400e3) { A.toast("Rentang maksimal 1 tahun.", "err"); return; }
    document.querySelectorAll("[data-preset]").forEach((x) => x.classList.remove("active"));
    range = { preset: 0, from, to };
    applyRange();
  });

  // Data baru langsung masuk ke grafik bila sedang melihat rentang terkini.
  let histTimer = null;
  A.on("reading", (r) => {
    if (r.station !== code || !range.preset || bucketMinutes) return;
    const t = Math.floor(new Date(r.ts).getTime() / 1000);
    if (series.ts.length && t <= series.ts[series.ts.length - 1]) return;
    series.ts.push(t);
    series.elevation.push(r.elevation == null ? null : r.elevation);
    const cut = t - range.preset * 3600;
    while (series.ts.length && series.ts[0] < cut) { series.ts.shift(); series.elevation.shift(); }
    if (plot) {
      plot.setData([series.ts, series.elevation], false);
      plot.setScale("x", { min: cut, max: t });
    }
    emptyEl.hidden = true;
    stats();
    if (histPage === 1) { clearTimeout(histTimer); histTimer = setTimeout(loadHistory, 800); }
  });
  A.on("reconnect", () => { applyRange(); });

  syncDateInputs();
  applyRange();

  // ================= Pintu air =================
  let commands = pd.commands || [];
  let busy = false;

  // Hasil Simpan Aturan dari server (?aturan=terkirim|gagal), lalu bersihkan URL.
  (() => {
    const url = new URL(location.href);
    const res = url.searchParams.get("aturan");
    const el = document.getElementById("sp-result");
    if (!res || !el) return;
    const ok = res === "terkirim";
    el.textContent = ok ? "Terkirim" : "Gagal";
    el.classList.add(ok ? "ok" : "err");
    el.hidden = false;
    url.searchParams.delete("aturan");
    history.replaceState(null, "", url);
  })();

  function renderGate() {
    if (!isGate) return;
    const g = st.gate || {};
    const set = (k, v) => document.querySelectorAll(`[data-gate="${k}"]`).forEach((el) => { el.textContent = v; });
    set("position", g.position == null ? "-" : A.fmt(g.position, 0) + "%");
    set("moving", g.motor === "OPEN" ? "Sedang membuka" : g.motor === "CLOSE" ? "Sedang menutup" : "");

    // Aturan tombol (sama dengan pemeriksaan di server)
    let reason = "";
    const moveOK = st.online && g.mode === "REMOTE" && g.interlockOk;
    if (!st.online) reason = "Stasiun offline. Kendali dinonaktifkan sampai perangkat kembali mengirim data.";
    else if (!g.mode) reason = "Menunggu kabar dari alat di lapangan.";
    else if (g.mode === "LOCAL") reason = "Pintu sedang mode LOCAL, dikendalikan dari panel di lapangan. Web hanya memantau.";
    else if (g.mode === "AUTO") reason = "Pintu sedang diatur otomatis. Pilih \"Manual\" di kanan atas kalau ingin menggerakkan pintu sendiri.";
    else if (!g.interlockOk) reason = "Alat di lapangan belum siap: " + (g.interlockReason || "") + ".";
    const note = document.getElementById("lock-note");
    note.hidden = !reason;
    note.querySelector("span").textContent = reason;

    const canMode = st.online && g.mode && g.mode !== "LOCAL";
    document.querySelectorAll("[data-mode]").forEach((b) => {
      b.classList.toggle("active", b.dataset.mode === g.mode);
      b.disabled = busy || !canMode;
    });
    document.querySelectorAll("[data-cmd]").forEach((b) => {
      const c = b.dataset.cmd;
      b.disabled = busy || (c === "STOP" ? !st.online : !moveOK);
    });
    const tr = document.getElementById("target-range");
    const ti = document.getElementById("target");
    tr.disabled = ti.disabled = !moveOK;
    if (document.activeElement !== tr && document.activeElement !== ti && g.position != null && !targetTouched) {
      tr.value = ti.value = Math.round(g.position);
    }
    g3dSet(g.position ?? 0, g.motor);
  }

  let targetTouched = false;
  if (isGate) {
    const tr = document.getElementById("target-range");
    const ti = document.getElementById("target");
    tr.addEventListener("input", () => { ti.value = tr.value; targetTouched = true; });
    ti.addEventListener("input", () => { tr.value = ti.value; targetTouched = true; });
  }

  function renderCommands() {
    const body = document.getElementById("cmd-body");
    if (!body) return;
    if (!commands.length) { body.innerHTML = '<tr><td colspan="4" class="muted center">Belum ada perintah.</td></tr>'; return; }
    body.innerHTML = commands.map((c) => `<tr><td>${A.fmtTime(c.createdAt)}</td><td>${A.esc(c.label)}</td><td>${A.esc(c.user)}</td>
      <td><span class="cmd-status cmd-${A.esc(c.status)}">${A.esc(c.statusLabel)}</span>${c.reason ? `<div class="help">${A.esc(c.reason)}</div>` : ""}</td></tr>`).join("");
  }

  async function send(cmd, value, confirmText) {
    if (confirmText && !(await A.confirm(confirmText, { title: "Konfirmasi perintah", okText: "Ya, kirim" }))) return;
    busy = true; renderGate();
    try {
      const c = await A.api(`/api/stations/${encodeURIComponent(code)}/command`, { method: "POST", body: { command: cmd, value } });
      upsertCommand(c);
      A.toast(c.label + ": terkirim, menunggu alat di lapangan.");
      targetTouched = false;
    } catch (e) {
      A.toast(e.message, "err");
    } finally {
      busy = false; renderGate();
    }
  }

  function upsertCommand(c) {
    const i = commands.findIndex((x) => x.id === c.id);
    if (i >= 0) commands[i] = Object.assign({}, commands[i], c, { user: c.user && c.user !== "-" ? c.user : commands[i].user });
    else commands.unshift(c);
    commands = commands.slice(0, 10);
    renderCommands();
  }

  if (isGate) {
    document.querySelectorAll("[data-mode]").forEach((b) => b.addEventListener("click", () => {
      const m = b.dataset.mode;
      if (st.gate && st.gate.mode === m) return;
      const txt = m === "AUTO" ? "Pindah ke Otomatis? Pintu akan dibuka dan ditutup sendiri mengikuti tinggi air." : "Pindah ke Manual? Pintu hanya bergerak kalau Anda menekan tombol di halaman ini.";
      send("SET_MODE", m, txt);
    }));
    document.querySelectorAll("[data-cmd]").forEach((b) => b.addEventListener("click", () => {
      const c = b.dataset.cmd;
      if (c === "STOP") return send("STOP", null, null);
      if (c === "OPEN") return send("OPEN", null, `Buka pintu ${st.name} sampai batas maksimum?`);
      if (c === "CLOSE") return send("CLOSE", null, `Tutup pintu ${st.name} sampai batas minimum?`);
      const v = Number(document.getElementById("target").value);
      if (!Number.isFinite(v)) { A.toast("Isi posisi target dengan angka.", "err"); return; }
      return send("SET_POSITION", v, `Gerakkan pintu ${st.name} ke posisi ${A.fmt(v, 0)}%?`);
    }));
    A.on("command", (c) => {
      if (c.station !== code) return;
      upsertCommand(c);
      if (c.status === "DONE") A.toast(c.label + ": selesai.", "ok");
      if (["REJECTED", "FAILED", "TIMEOUT"].includes(c.status)) A.toast(`${c.label}: ${c.statusLabel.toLowerCase()}${c.reason ? " - " + c.reason : ""}.`, "err");
    });
    A.on("reconnect", async () => { try { commands = await A.api(`/api/stations/${encodeURIComponent(code)}/commands`); renderCommands(); } catch (e) { /* abaikan */ } });
  }

  // ================= Model 3D pintu air (CSS 3D) =================
  const view = { rx: -22, ry: -38 };
  const DEFAULT_VIEW = { rx: -22, ry: -38 };
  let world = null, leafEl = null, waterDown = null, stemEl = null;
  const CH_W = 170, CH_L = 460, WALL_H = 105, WALL_T = 18, FLOOR_T = 14, LEAF_H = 100, LEAF_T = 12, POST_H = 230;

  function makeBox(el, w, h, d) {
    el.innerHTML = "";
    const faces = [
      ["front", w, h, `translateZ(${d / 2}px)`],
      ["back", w, h, `rotateY(180deg) translateZ(${d / 2}px)`],
      ["right", d, h, `rotateY(90deg) translateZ(${w / 2}px)`],
      ["left", d, h, `rotateY(-90deg) translateZ(${w / 2}px)`],
      ["top", w, d, `rotateX(90deg) translateZ(${h / 2}px)`],
      ["bottom", w, d, `rotateX(-90deg) translateZ(${h / 2}px)`],
    ];
    faces.forEach(([n, fw, fh, tf]) => {
      const f = document.createElement("div");
      f.className = "face " + n;
      f.style.width = fw + "px";
      f.style.height = fh + "px";
      f.style.transform = `translate(${-fw / 2}px, ${-fh / 2}px) ${tf}`;
      el.appendChild(f);
    });
  }
  // x = arah aliran (hulu ke hilir), y = ke atas, z = melintang saluran. Posisi = titik tengah kotak.
  function place(el, x, y, z) { el.style.transform = `translate3d(${x}px, ${-y}px, ${z}px)`; }
  function box(name, w, h, d, x, y, z) {
    const el = world.querySelector(`[data-box="${name}"]`);
    makeBox(el, w, h, d);
    place(el, x, y, z);
    return el;
  }

  function g3dInit() {
    world = document.getElementById("g3d-world");
    if (!world) return;
    box("floor", CH_L, FLOOR_T, CH_W + WALL_T * 2, 0, -FLOOR_T / 2, 0);
    box("wall-l", CH_L, WALL_H, WALL_T, 0, WALL_H / 2, -(CH_W / 2 + WALL_T / 2));
    box("wall-r", CH_L, WALL_H, WALL_T, 0, WALL_H / 2, CH_W / 2 + WALL_T / 2);
    box("water-up", CH_L / 2 - 14, 80, CH_W - 2, -(CH_L / 4 + 7), 40, 0);
    waterDown = world.querySelector('[data-box="water-down"]');
    box("post-l", 18, POST_H, 18, 0, POST_H / 2, -(CH_W / 2 + 9));
    box("post-r", 18, POST_H, 18, 0, POST_H / 2, CH_W / 2 + 9);
    box("beam", 26, 22, CH_W + 54, 0, POST_H + 11, 0);
    box("motor", 46, 34, 52, 0, POST_H + 22 + 17, 0);
    stemEl = world.querySelector('[data-box="stem"]');
    leafEl = world.querySelector('[data-box="leaf"]');
    makeBox(leafEl, LEAF_T, LEAF_H, CH_W - 4);
    applyView();
    g3dFit();
    g3dSet(st.gate && st.gate.position != null ? st.gate.position : 0, st.gate && st.gate.motor);

    const host = document.getElementById("g3d");
    let drag = null;
    host.addEventListener("pointerdown", (e) => { if (e.target.closest("button")) return; // tombol di atas gambar tetap bisa diklik
      drag = { x: e.clientX, y: e.clientY, rx: view.rx, ry: view.ry }; host.setPointerCapture(e.pointerId); });
    host.addEventListener("pointermove", (e) => {
      if (!drag) return;
      view.ry = drag.ry + (e.clientX - drag.x) * 0.4;
      view.rx = Math.max(-75, Math.min(5, drag.rx - (e.clientY - drag.y) * 0.3));
      applyView();
    });
    const end = () => { drag = null; };
    host.addEventListener("pointerup", end);
    host.addEventListener("pointercancel", end);
    document.getElementById("g3d-reset").addEventListener("click", () => { Object.assign(view, DEFAULT_VIEW); applyView(); });
  }

  let scale = 1;
  function applyView() {
    if (world) world.style.transform = `scale(${scale}) rotateX(${view.rx}deg) rotateY(${view.ry}deg)`;
  }
  function g3dFit() {
    const host = document.getElementById("g3d");
    if (!host || !host.clientWidth) return;
    scale = Math.min(0.78, host.clientWidth / 640);
    applyView();
  }

  function g3dSet(pos, motor) {
    if (!leafEl) return;
    const p = Math.max(0, Math.min(100, Number(pos) || 0));
    const lift = (p / 100) * (POST_H - LEAF_H - 20);
    place(leafEl, 0, LEAF_H / 2 + lift, 0);
    // batang ulir dari motor ke daun pintu
    const top = POST_H;
    const bottom = LEAF_H + lift;
    const len = Math.max(4, top - bottom);
    makeBox(stemEl, 6, len, 6);
    place(stemEl, 0, bottom + len / 2, 0);
    // air hilir naik sesuai bukaan
    const dh = 14 + (p / 100) * 64;
    makeBox(waterDown, CH_L / 2 - 14, dh, CH_W - 2);
    place(waterDown, CH_L / 4 + 7, dh / 2, 0);
    waterDown.style.setProperty("--flow-speed", p > 0 ? Math.max(1.2, 6 - p / 20) + "s" : "0s");
    waterDown.querySelectorAll(".face.top").forEach((f) => { f.style.animationPlayState = p > 0 ? "running" : "paused"; });
  }

  if (isGate) { g3dInit(); renderGate(); renderCommands(); }

  // ================= Kalibrasi =================
  const calibForm = document.getElementById("calib-form");
  function num(v) { const text = String(v).trim().replace(",", "."); const n = Number(text); return text && Number.isFinite(n) ? n : null; }
  const cmInput = document.getElementById("c-cm");
  const heightInput = document.getElementById("c-height");
  const refInput = document.getElementById("c-ref");
  const useReference = document.getElementById("c-use-reference");
  const methodInput = document.getElementById("c-method");
  let manualDraft = null;
  function calibPreview() {
    const after = document.getElementById("c-after");
    document.getElementById("c-now").textContent = st.elevation == null ? "-" : A.fmt(st.elevation, 3) + " m";
    const height = useReference.checked ? pd.sensorHeight : num(heightInput.value);
    const distance = st.distance;
    let correction = num(cmInput.value);
    if (useReference.checked) {
      const reference = num(refInput.value);
      correction = reference !== null && distance != null ? (reference - (height - distance)) * 100 : null;
      cmInput.value = correction === null ? "" : A.fmt(correction, 1);
    }
    const validHeight = height !== null && height > 0 && height <= 1000;
    const validCorrection = correction !== null && (useReference.checked || Math.abs(correction) <= 10000);
    const roundedOffset = correction === null ? 0 : Math.sign(correction) * Math.round(Math.abs(correction) * 10) / 1000;
    const elevation = validHeight && validCorrection && distance != null ? height - distance + roundedOffset : null;
    methodInput.value = useReference.checked ? "papan" : height === pd.sensorHeight ? "koreksi" : "manual";
    after.textContent = elevation === null ? "—" : A.fmt(elevation, 3) + " m";
    renderCalibVis(validHeight ? height : pd.sensorHeight, elevation);
  }
  function syncMethod() {
    const referenceMode = useReference.checked;
    if (referenceMode) {
      manualDraft = { height: heightInput.value, correction: cmInput.value };
      heightInput.value = String(pd.sensorHeight);
    } else if (manualDraft) {
      heightInput.value = manualDraft.height;
      cmInput.value = manualDraft.correction;
    }
    heightInput.disabled = referenceMode;
    cmInput.disabled = referenceMode;
    refInput.disabled = !referenceMode;
    refInput.required = referenceMode;
    document.getElementById("c-reference-field").hidden = !referenceMode;
    calibForm.querySelectorAll("[data-step]").forEach((button) => { button.disabled = referenceMode; });
    calibPreview();
  }
  useReference.addEventListener("change", syncMethod);
  calibForm.addEventListener("input", (e) => { if (e.target !== useReference) calibPreview(); });
  calibForm.addEventListener("click", (e) => {
    const b = e.target.closest("[data-step],[data-set]");
    if (!b) return;
    const cur = num(cmInput.value) || 0;
    const next = Math.max(-10000, Math.min(10000, Math.round((cur + Number(b.dataset.step)) * 10) / 10));
    cmInput.value = String(next).replace(".", ",");
    cmInput.classList.remove("val-flash"); void cmInput.offsetWidth; cmInput.classList.add("val-flash");
    calibPreview();
  });
  // ---- Diagram 2D sensor: tiang, sensor, dan sungai POSISI TETAP semua.
  // Yang bergerak hanya permukaan airnya, dihitung dari jarak/elevasi memakai skala
  // tinggi sensor yang tersimpan. Air dibatasi bibir sungai (bank) sebagai maksimumnya:
  // elevasi berapapun besarnya, gambar air berhenti penuh di bibir bank.
  const CV = { sensor: 132, base: 240, bank: 176, cx: 257 };
  let shown = null, targetKey = "", waterAnimation = 0, tickKey = "";
  function cvTicks(scale, height) {
    const key = String(height);
    if (key === tickKey) return;
    tickKey = key;
    const steps = [0.5, 1, 2, 5, 10, 20, 50, 100, 200, 500];
    const step = steps.find((s) => s >= height / 6) || 500;
    let html = "";
    for (let v = step; v < height; v += step) {
      html += `<path d="M294 ${CV.base - v * scale} H300"/>`;
    }
    document.getElementById("cv-ticks").innerHTML = html;
  }
  function paintWater(s) {
    const vis = document.getElementById("calib-vis");
    const $ = (id) => document.getElementById(id);
    // Hanya permukaan air yang bergerak. Tiang, sensor, sungai, dan dimensi tinggi: tetap.
    $("cv-surface").setAttribute("transform", `translate(0 ${s.water})`);
    $("cv-t-surface").setAttribute("y", Math.min(CV.base - 6, s.water + 4)); // di luar dinding kiri, sejajar muka air
    const spread = Math.min(30, 9 + Math.max(0, s.raw - CV.sensor) * 0.13);
    $("cv-cone").setAttribute("points", `${CV.cx - 9},${CV.sensor} ${CV.cx + 9},${CV.sensor} ${CV.cx + spread},${s.raw} ${CV.cx - spread},${s.raw}`);
    $("cv-beam-line").setAttribute("d", `M${CV.cx} ${CV.sensor} V${s.raw}`);
    $("cv-ripples").setAttribute("transform", `translate(${CV.cx} ${s.raw})`);
    const distSeg = s.raw - CV.sensor, elevSeg = CV.base - s.water;
    $("cv-d-dist").setAttribute("d", distSeg < 10 ? "" : `M214 ${CV.sensor} V${s.raw}`);
    $("cv-d-dist-t").setAttribute("d", distSeg < 10 ? "" : `M208 ${CV.sensor} H220 M208 ${s.raw} H220`);
    $("cv-d-elev").setAttribute("d", elevSeg < 14 ? "" : `M214 ${s.water} V${CV.base}`);
    $("cv-d-elev-t").setAttribute("d", elevSeg < 14 ? "" : `M208 ${CV.base} H220`);
    $("cv-raw-line").setAttribute("d", Math.abs(s.rawPhys - s.water) > 2 ? `M142 ${s.rawPhys} H372` : "");
    cvTicks(s.scale, s.height);
    // Label dimensi: jaga jarak minimum antarlabel walau segmennya tipis.
    let midD = (CV.sensor + s.raw) / 2;
    if (s.raw - CV.sensor < 30) midD = CV.sensor + 12; // jangan menabrak tulisan SENSOR
    let midE = (s.water + CV.base) / 2;
    if (elevSeg < 30) midE = CV.base - 22;
    midD = Math.max(46, Math.min(CV.base - 34, midD));
    midE = Math.max(midD + 26, Math.min(CV.base - 12, midE));
    const dry = s.elev != null && s.elev <= 0.02;
    if (dry) midE = CV.base + 16; // kering: label elevasi di bawah dasar, tanpa panah yg bertumpuk
    // kering: geser ke luar dinding kiri agar tidak menimpa tulisan DASAR SALURAN
    $("cv-t-elev").setAttribute("x", dry ? 116 : 206); $("cv-c-elev").setAttribute("x", dry ? 116 : 206);
    $("cv-t-dist").setAttribute("y", midD - 1); $("cv-c-dist").setAttribute("y", midD + 12);
    $("cv-t-elev").setAttribute("y", midE - 1); $("cv-c-elev").setAttribute("y", midE + 12);
    vis.classList.toggle("is-dry", s.elev != null && s.elev <= 0.02);
  }
  function cvDraw(height, elevation) {
    // Skala dari tinggi yang sedang DIPRATINJAU: panjang garis tinggi/jarak/elevasi
    // selalu sebanding dengan meternya. Sungai, tiang, dan sensor tetap di tempat;
    // hanya permukaan air (dan ujung dimensi jarak) yang bergerak di dalamnya.
    const scale = (CV.base - CV.sensor) / (height > 0 ? height : 5);
    const clampDraw = (y) => Math.max(CV.bank, Math.min(CV.base, y)); // batas maksimum gambar = bibir sungai
    // Elevasi 0 tetap digambar sebagai lapisan air tipis (3 px) agar riaknya terlihat.
    const water = Math.min(clampDraw(CV.base - elevation * scale), CV.base - 3);
    // Jarak bacaan selalu berakhir di permukaan air hasil pratinjau: elevasi 0 -> sampai dasar,
    // dan panjangnya sama dengan garis tinggi sensor (keduanya jarak sensor ke dasar).
    const raw = water;
    const rawPhys = clampDraw(CV.sensor + st.distance * scale);
    const to = { raw, rawPhys, water, scale, height, elev: elevation };
    const key = [raw, rawPhys, water].map((n) => n.toFixed(1)).join("|");
    if (key === targetKey) return;
    targetKey = key;
    if (!shown) shown = { ...to };
    cancelAnimationFrame(waterAnimation);
    const start = performance.now(), from = { ...shown };
    const animate = (now) => {
      const progress = Math.min(1, (now - start) / 450);
      const ease = 1 - Math.pow(1 - progress, 3);
      shown = { scale: to.scale, height: to.height, elev: to.elev };
      ["raw", "rawPhys", "water"].forEach((k) => { shown[k] = from[k] + (to[k] - from[k]) * ease; });
      paintWater(shown);
      if (progress < 1) waterAnimation = requestAnimationFrame(animate);
    };
    waterAnimation = requestAnimationFrame(animate);
  }
  function renderCalibVis(height, elevation) {
    const vis = document.getElementById("calib-vis");
    if (!vis) return;
    vis.classList.toggle("is-off", !st.online || st.distance == null);
    vis.classList.toggle("is-no-data", st.distance == null);
    document.getElementById("cv-t-dist").textContent = st.distance == null ? "- m" : A.fmt(st.distance, 2) + " m";
    document.getElementById("cv-t-height").textContent = A.fmt(height, 2) + " m";
    document.getElementById("cv-t-elev").textContent = elevation === null ? "- m" : A.fmt(elevation, 2) + " m";
    if (st.distance != null) cvDraw(height, elevation ?? (height - st.distance));
  }

  syncMethod();
  renderHeader();
})();
