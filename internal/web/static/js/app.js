/* Fungsi bersama semua halaman: realtime (SSE), format angka/waktu, dialog, toast. */
(function () {
  "use strict";
  const body = document.body;
  const csrf = body.dataset.csrf || "";
  const listeners = {};
  const nf = {};

  function fmt(n, dec) {
    if (n === null || n === undefined || Number.isNaN(n)) return "-";
    const k = String(dec);
    if (!nf[k]) nf[k] = new Intl.NumberFormat("id-ID", { minimumFractionDigits: dec, maximumFractionDigits: dec });
    return nf[k].format(n);
  }

  // Zona waktu tampilan pengguna (diatur Administrator): WIB, WITA, atau WIT.
  const tz = { iana: document.body.dataset.tz || "Asia/Jakarta", code: document.body.dataset.tzcode || "WIB", off: Number(document.body.dataset.tzoff || 7) };
  tz.iso = `+${String(tz.off).padStart(2, "0")}:00`;
  const dtf = new Intl.DateTimeFormat("id-ID", {
    timeZone: tz.iana, day: "2-digit", month: "2-digit", year: "numeric",
    hour: "2-digit", minute: "2-digit", second: "2-digit", hour12: false,
  });
  function parts(d) {
    const o = {};
    dtf.formatToParts(d).forEach((p) => { o[p.type] = p.value; });
    if (o.hour === "24") o.hour = "00";
    return o;
  }
  function fmtTime(d) {
    if (!d) return "-";
    if (!(d instanceof Date)) d = new Date(d);
    const p = parts(d);
    return `${p.day}-${p.month}-${p.year} ${p.hour}.${p.minute}.${p.second}`;
  }
  function fmtShort(d) {
    if (!(d instanceof Date)) d = new Date(d);
    const p = parts(d);
    return `${p.day}-${p.month} ${p.hour}.${p.minute}`;
  }
  function timeAgo(d) {
    if (!d) return "belum ada data";
    const s = Math.max(0, Math.round((Date.now() - new Date(d).getTime()) / 1000));
    if (s < 5) return "baru saja";
    if (s < 60) return `${s} detik lalu`;
    const m = Math.floor(s / 60);
    if (m < 60) return `${m} menit lalu`;
    const h = Math.floor(m / 60);
    if (h < 24) return `${h} jam lalu`;
    return `${Math.floor(h / 24)} hari lalu`;
  }
  function esc(s) {
    return String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
  }

  // ---- Permintaan ke server ----
  async function api(url, opts = {}) {
    const o = Object.assign({ headers: {} }, opts);
    o.headers["Accept"] = "application/json";
    if (o.body && typeof o.body !== "string") {
      o.body = JSON.stringify(o.body);
      o.headers["Content-Type"] = "application/json";
    }
    if (o.method && o.method !== "GET") o.headers["X-CSRF-Token"] = csrf;
    let res;
    try {
      res = await fetch(url, o);
    } catch (e) {
      throw new Error("Tidak bisa terhubung ke server. Periksa koneksi internet.");
    }
    if (res.status === 401) {
      location.href = "/login?next=" + encodeURIComponent(location.pathname + location.search);
      throw new Error("Sesi berakhir");
    }
    let data = null;
    try { data = await res.json(); } catch (e) { /* bukan JSON */ }
    if (!res.ok) throw new Error((data && data.error) || "Terjadi kesalahan (" + res.status + ")");
    return data;
  }

  // ---- Toast ----
  function toast(msg, type) {
    const root = document.getElementById("toasts");
    if (!root) return;
    const el = document.createElement("div");
    el.className = "toast" + (type ? " " + type : "");
    el.setAttribute("role", type === "err" ? "alert" : "status");
    el.textContent = msg;
    root.appendChild(el);
    setTimeout(() => el.remove(), type === "err" ? 7000 : 4000);
  }

  // ---- Dialog konfirmasi ----
  function confirmDialog(text, opt = {}) {
    const dlg = document.getElementById("confirm-dialog");
    if (!dlg || !dlg.showModal) return Promise.resolve(window.confirm(text));
    document.getElementById("confirm-title").textContent = opt.title || "Konfirmasi";
    document.getElementById("confirm-text").textContent = text;
    const ok = document.getElementById("confirm-ok");
    ok.textContent = opt.okText || "Ya, lanjutkan";
    ok.className = "btn " + (opt.danger ? "btn-danger" : "btn-primary");
    return new Promise((resolve) => {
      dlg.returnValue = "cancel";
      dlg.addEventListener("close", function h() {
        dlg.removeEventListener("close", h);
        resolve(dlg.returnValue === "ok");
      });
      dlg.showModal();
      ok.focus();
    });
  }

  document.addEventListener("submit", async (e) => {
    const f = e.target;
    const by = e.submitter;
    // Tombol boleh punya konfirmasi sendiri; tombol tanpa formaction memakai konfirmasi form.
    const msg = by && by.hasAttribute("formaction") ? by.dataset.confirm : (by && by.dataset.confirm) || f.dataset.confirm;
    if (!(f instanceof HTMLFormElement) || !msg || f.dataset.confirmed) { delete f.dataset.confirmed; return; }
    e.preventDefault();
    if (f.dataset.danger !== undefined && !f.checkValidity()) { f.reportValidity(); return; }
    const ok = await confirmDialog(msg, { danger: f.dataset.danger !== undefined, okText: f.dataset.danger !== undefined ? "Ya, hapus" : "Ya, lanjutkan" });
    if (ok) { f.dataset.confirmed = "1"; f.requestSubmit ? f.requestSubmit(by) : f.submit(); }
  });
  document.querySelectorAll("select[data-autosubmit]").forEach((s) => s.addEventListener("change", () => s.form.submit()));
  document.querySelectorAll(".flash-close").forEach((b) => b.addEventListener("click", () => b.closest(".flash").remove()));

  // ---- Tabel bertumpuk di layar kecil: beri tiap sel judul kolomnya ----
  function labelTable(t) {
    const heads = [...t.querySelectorAll("thead th")].map((th) => th.textContent.trim());
    t.querySelectorAll("tbody tr").forEach((tr) => {
      [...tr.children].forEach((td, i) => { if (heads[i] && !td.hasAttribute("colspan")) td.dataset.label = heads[i]; });
    });
  }
  document.querySelectorAll("table.table-stack").forEach((t) => {
    labelTable(t);
    const body = t.querySelector("tbody");
    if (body) new MutationObserver(() => labelTable(t)).observe(body, { childList: true });
  });

  // ---- Daftar pengguna/stasiun: cari teks + saring per atribut data-* baris ----
  document.querySelectorAll("[data-list-filter]").forEach((bar) => {
    const table = bar.parentElement.querySelector("table");
    const count = bar.parentElement.querySelector("[data-filter-count]");
    if (!table) return;
    const rows = [...table.querySelectorAll("tbody tr[data-status]")];
    const empty = table.querySelector("tr.filter-empty");
    const unit = count ? count.textContent.replace(/^\d+\s*/, "") : "";
    const q = bar.querySelector("[data-filter-q]");
    const selects = [...bar.querySelectorAll("[data-filter-by]")];
    const apply = () => {
      const words = q.value.trim().toLowerCase().split(/\s+/).filter(Boolean);
      let shown = 0;
      rows.forEach((tr) => {
        const text = tr.textContent.toLowerCase();
        const ok = words.every((w) => text.includes(w)) &&
          selects.every((sel) => !sel.value || tr.dataset[sel.dataset.filterBy] === sel.value);
        tr.hidden = !ok;
        if (ok) shown++;
      });
      if (empty) empty.hidden = shown > 0 || rows.length === 0;
      if (count) count.textContent = (shown === rows.length ? rows.length : `${shown} dari ${rows.length}`) + " " + unit;
    };
    bar.addEventListener("input", apply);
    bar.addEventListener("change", apply);
  });

  // ---- Form pengguna: pilihan stasiun hanya untuk Operator ----
  const roleRadios = document.querySelectorAll("input[name=role]");
  roleRadios.forEach((r) => r.addEventListener("change", () => {
    document.querySelectorAll("[data-operator-only]").forEach((el) => { el.hidden = r.value !== "operator" || !r.checked; });
  }));

  // ---- Animasi masuk: kartu muncul bergantian saat halaman dibuka ----
  if (!window.matchMedia("(prefers-reduced-motion: reduce)").matches) {
    const items = document.querySelectorAll(".content .page-title, .content .card, .content .tabs, .content .toolbar, .content .empty-state");
    let i = 0;
    items.forEach((el) => {
      if (el.closest("[hidden]") || el.offsetParent === null) return;
      el.style.animationDelay = Math.min(i++ * 55, 440) + "ms";
      el.classList.add("anim-in");
      el.addEventListener("animationend", () => { el.classList.remove("anim-in"); el.style.animationDelay = ""; }, { once: true });
    });
  }

  // ---- Pengaturan identitas: pratinjau logo sebelum disimpan ----
  const logoIn = document.getElementById("brand-logo");
  const bp = document.getElementById("brand-preview");
  if (logoIn && bp) {
    logoIn.addEventListener("change", () => {
      const f = logoIn.files && logoIn.files[0];
      if (!f) return;
      if (f.size > 1048576) { toast("Ukuran logo maksimal 1 MB.", "err"); logoIn.value = ""; return; }
      const rd = new FileReader();
      rd.onload = () => bp.querySelectorAll(".bp-logo").forEach((el) => el.style.setProperty("--logo", `url("${rd.result}")`));
      rd.readAsDataURL(f);
    });
    document.querySelectorAll('input[name=brand_logo_mode]').forEach((r) => r.addEventListener("change", () => { bp.dataset.mode = r.value; }));
    // Form pengguna: pratinjau ikut pilihan logo bawaan / logo sendiri.
    const choices = document.querySelectorAll("input[name=logo_choice]");
    if (choices.length) {
      let custom = logoIn.dataset.custom || bp.dataset.default;
      const modeOf = () => (document.querySelector("input[name=brand_logo_mode]:checked") || {}).value || "mono";
      const show = (url, mode) => { bp.dataset.mode = mode; bp.querySelectorAll(".bp-logo").forEach((el) => el.style.setProperty("--logo", `url("${url}")`)); };
      const refresh = () => {
        const own = document.querySelector("input[name=logo_choice]:checked").value === "custom";
        show(own ? custom : bp.dataset.default, own ? modeOf() : bp.dataset.defaultMode);
      };
      choices.forEach((c) => c.addEventListener("change", refresh));
      document.querySelectorAll("input[name=brand_logo_mode]").forEach((r) => r.addEventListener("change", refresh));
      logoIn.addEventListener("change", () => {
        const f = logoIn.files && logoIn.files[0];
        if (!f || f.size > 1048576) return;
        const rd = new FileReader();
        rd.onload = () => { custom = rd.result; document.querySelector("input[name=logo_choice][value=custom]").checked = true; refresh(); };
        rd.readAsDataURL(f);
      });
    }
    const nameIn = document.querySelector('input[name=brand_name]');
    if (nameIn) nameIn.addEventListener("input", () => bp.querySelectorAll(".bp-text strong").forEach((el) => { el.textContent = nameIn.value.trim() || "Nama aplikasi"; }));
  }

  // ---- Menu akun: tutup saat klik di luar atau tekan Esc ----
  const um = document.getElementById("user-menu");
  if (um) {
    document.addEventListener("click", (e) => { if (um.open && !um.contains(e.target)) um.open = false; });
    document.addEventListener("keydown", (e) => { if (e.key === "Escape") um.open = false; });
  }

  // ---- Jam & umur data ----
  const clock = document.getElementById("clock");
  function tick() {
    if (clock) { const p = parts(new Date()); clock.textContent = `${p.hour}.${p.minute}.${p.second} ${tz.code}`; }
    document.querySelectorAll("[data-age]").forEach((el) => {
      const v = el.dataset.age;
      el.textContent = v ? `${fmtTime(v)} (${timeAgo(v)})` : "Belum ada data";
    });
  }
  tick();
  setInterval(tick, 1000);

  // ---- Realtime (Server-Sent Events) ----
  function on(type, fn) { (listeners[type] = listeners[type] || []).push(fn); }
  function emit(type, data) { (listeners[type] || []).forEach((fn) => { try { fn(data); } catch (e) { console.error(e); } }); }

  const banner = document.getElementById("conn-banner");
  let es = null, bannerTimer = null, wasDown = false;
  function connect() {
    if (!csrf) return; // halaman tanpa login
    es = new EventSource("/events");
    es.onopen = () => {
      clearTimeout(bannerTimer);
      if (banner) banner.hidden = true;
      if (wasDown) emit("reconnect", null);
      wasDown = false;
    };
    es.onmessage = (ev) => {
      let m;
      try { m = JSON.parse(ev.data); } catch (e) { return; }
      emit(m.type, m.data);
    };
    es.onerror = () => {
      wasDown = true;
      clearTimeout(bannerTimer);
      bannerTimer = setTimeout(() => { if (banner && es.readyState !== 1) banner.hidden = false; }, 5000);
    };
  }
  connect();

  on("alarms", (d) => {
    const el = document.getElementById("alarm-count");
    if (!el) return;
    el.textContent = d.active;
    el.hidden = !d.active;
  });

  function pageData() {
    const el = document.getElementById("page-data");
    if (!el) return {};
    try { return JSON.parse(el.textContent); } catch (e) { return {}; }
  }

  // Status stasiun: satu definisi untuk semua tampilan.
  function statusClass(s) {
    if (!s.online) return "offline";
    return s.alert || "online";
  }

  // Tombol acak: data-gen="#id" mengisi input itu dengan password acak (tanpa huruf yang mirip).
  document.addEventListener("click", (e) => {
    const b = e.target.closest("[data-gen]");
    const el = b && document.querySelector(b.dataset.gen);
    if (!el) return;
    const abc = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnpqrstuvwxyz23456789";
    el.value = Array.from(crypto.getRandomValues(new Uint8Array(20)), (x) => abc[x % abc.length]).join("");
    el.dispatchEvent(new Event("input", { bubbles: true }));
  });

  // Tombol mata: data-reveal="ID" menampilkan password #mp-ID dan daftar topik #mt-ID.
  document.addEventListener("click", (e) => {
    const b = e.target.closest("[data-reveal]");
    if (!b) return;
    const on = b.getAttribute("aria-pressed") !== "true";
    b.setAttribute("aria-pressed", String(on));
    const pw = document.getElementById("mp-" + b.dataset.reveal), list = document.getElementById("mt-" + b.dataset.reveal);
    if (pw) pw.type = on ? "text" : "password";
    if (list) list.hidden = !on;
  });

  // Tombol salin: data-copy="#id" menyalin teks elemen itu.
  document.addEventListener("click", (e) => {
    const b = e.target.closest("[data-copy]");
    if (!b) return;
    const el = document.querySelector(b.dataset.copy);
    if (el && navigator.clipboard) navigator.clipboard.writeText((el.value ?? el.textContent).trim()).then(() => toast("Tersalin", "ok"), () => toast("Gagal menyalin, pilih teks lalu salin manual", "err"));
  });

  // Animasi AWLR mini: saluran, sensor di lengan tiang, muka air bergelombang setinggi elevasi.
  // max = tinggi sensor ke dasar (+ koreksi), jadi skala gambar sebanding dengan meter sebenarnya.
  let sceneId = 0;
  function awlrScene(elev, max) {
    const top = 48, base = 100, face = 26, clip = "as-clip-" + (++sceneId);
    const scale = (base - face) / (max > 0 ? max : 5);
    const y = elev == null ? null : Math.max(top, Math.min(base - 4, base - elev * scale)); // min 4 px agar air tipis tetap terlihat // berhenti di bibir saluran
    let wave = "M20 0";
    for (let x = 20; x < 300; x += 40) wave += " q10 -4 20 0 t20 0";
    const water = y == null ? "" : `<clipPath id="${clip}"><path d="M24 0 H246 L210 100 H60 Z"/></clipPath><g clip-path="url(#${clip})"><g transform="translate(0 ${y.toFixed(1)})"><g class="as-wave"><path class="as-water" d="${wave} V70 H20 Z"/><path class="as-surface" d="${wave}"/></g></g></g>`;
    const beam = y == null ? "" : `<path class="as-beam" d="M150 ${face} V${y.toFixed(1)}"/><ellipse class="as-ripple" cx="150" cy="${y.toFixed(1)}" rx="14" ry="2.5"/>`;
    const label = elev == null ? "Menunggu data" : `Elevasi ${fmt(elev, 2)} m`;
    return `<svg class="awlr-scene" viewBox="0 0 300 110" role="img" aria-label="Animasi AWLR: ${label}">
      ${water}
      <path class="as-wall" d="M0 44 H40 L60 100 H210 L230 44 H300 V110 H0 Z"/>
      <path class="as-ground" d="M0 100.5 H300"/>
      ${beam}
      <path class="as-pole" d="M262 44 V8 M262 14 H150 M262 30 L238 14"/>
      <rect class="as-box" x="254" y="20" width="16" height="16" rx="2"/>
      <rect class="as-sensor" x="141" y="12" width="18" height="14" rx="3"/>
      <circle class="as-led" cx="154" cy="17" r="1.6"/>
      <text class="as-txt" x="6" y="16">${esc(label)}</text>
      <text class="as-sub" x="6" y="28">0 sampai ${fmt(max > 0 ? max : 0, 2)} m</text>
    </svg>`;
  }

  // Panel geser (grafik / animasi). Posisi slide diingat per kunci agar tidak kembali ke awal saat dirender ulang.
  const swipePos = new Map();
  function swipe(key, slides, labels) {
    const at = Math.min(swipePos.get(key) || 0, slides.length - 1);
    return `<span class="swipe" data-swipe="${esc(key)}"><span class="swipe-track">${slides.map((h) => `<span class="swipe-slide">${h}</span>`).join("")}</span>
      <span class="swipe-dots">${labels.map((l, i) => `<span class="swipe-dot${i === at ? " on" : ""}" data-go="${i}" title="${esc(l)}" aria-label="${esc(l)}" role="button" tabindex="0"></span>`).join("")}</span></span>`;
  }
  function swipeRestore(root) {
    root.querySelectorAll(".swipe").forEach((sw) => {
      const t = sw.querySelector(".swipe-track"), i = swipePos.get(sw.dataset.swipe) || 0;
      if (i) t.scrollLeft = i * t.clientWidth;
    });
  }
  function swipeGo(dot) {
    const sw = dot.closest(".swipe"), t = sw.querySelector(".swipe-track");
    t.scrollTo({ left: Number(dot.dataset.go) * t.clientWidth, behavior: "smooth" });
  }
  document.addEventListener("scroll", (e) => {
    const t = e.target;
    if (!t.classList || !t.classList.contains("swipe-track")) return;
    const sw = t.parentElement, i = Math.round(t.scrollLeft / (t.clientWidth || 1));
    swipePos.set(sw.dataset.swipe, i);
    sw.querySelectorAll(".swipe-dot").forEach((d) => d.classList.toggle("on", Number(d.dataset.go) === i));
  }, true);
  // capture: titik geser di dalam kartu tombol tidak ikut memilih kartunya
  document.addEventListener("click", (e) => {
    const d = e.target.closest && e.target.closest(".swipe-dot");
    if (!d) return;
    e.preventDefault(); e.stopPropagation();
    swipeGo(d);
  }, true);
  document.addEventListener("keydown", (e) => {
    if ((e.key === "Enter" || e.key === " ") && e.target.classList && e.target.classList.contains("swipe-dot")) { e.preventDefault(); e.stopPropagation(); swipeGo(e.target); }
  }, true);

  window.App = { tz, csrf, fmt, fmtTime, fmtShort, timeAgo, esc, api, toast, confirm: confirmDialog, on, pageData, statusClass, awlrScene, swipe, swipeRestore, isAdmin: body.dataset.role === "admin" };
})();
