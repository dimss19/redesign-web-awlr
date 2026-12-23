/* Form stasiun: titik koordinat, jenis stasiun, dan batas siaga. */
(function () {
  "use strict";
  const A = window.App;
  const pd = A.pageData();

  // ---- Lokasi: baca koordinat dari angka atau link Google Maps (pratinjau; server membaca ulang saat simpan) ----
  const coordIn = document.getElementById("f-coord");
  const coordRead = document.getElementById("coord-read");
  const num = (v) => parseFloat(String(v).replace(",", "."));
  function parseCoord(raw) {
    let s = raw.trim();
    try { s = decodeURIComponent(s); } catch (e) { /* biarkan */ }
    const pats = [/!3d(-?\d+(?:\.\d+)?)!4d(-?\d+(?:\.\d+)?)/, /@(-?\d+(?:\.\d+)?),(-?\d+(?:\.\d+)?)/,
      /[?&](?:q|query|ll|destination|center|sll)=(?:loc:)?(-?\d+(?:\.\d+)?)\s*,\s*(-?\d+(?:\.\d+)?)/,
      /^\(?\s*(-?\d+(?:\.\d+)?)\s*[,;]\s*(-?\d+(?:\.\d+)?)\s*\)?$/, /^\(?\s*(-?\d+(?:\.\d+)?)\s+(-?\d+(?:\.\d+)?)\s*\)?$/,
      /^(-?\d+,\d+)\s*[;\s]\s*(-?\d+,\d+)$/];
    for (const p of pats) { const m = s.match(p); if (m) return [num(m[1]), num(m[2])]; }
    const d = s.match(/(\d+(?:\.\d+)?)°\s*(?:(\d+(?:\.\d+)?)['′]\s*)?(?:(\d+(?:\.\d+)?)(?:"|″)?\s*)?([NSUnsu])\s*,?\s*(\d+(?:\.\d+)?)°\s*(?:(\d+(?:\.\d+)?)['′]\s*)?(?:(\d+(?:\.\d+)?)(?:"|″)?\s*)?([EWTBewtb])/);
    if (d) {
      const v = (a, b, c, h) => (num(a) + (num(b) || 0) / 60 + (num(c) || 0) / 3600) * (/[SWB]/i.test(h) ? -1 : 1);
      return [v(d[1], d[2], d[3], d[4]), v(d[5], d[6], d[7], d[8])];
    }
    return null;
  }
  function showCoord() {
    const raw = coordIn.value.trim();
    if (!raw) { coordRead.hidden = true; return; }
    coordRead.hidden = false;
    const c = parseCoord(raw);
    if (c && Math.abs(c[0]) <= 90 && Math.abs(c[1]) <= 180) {
      const t = `${c[0].toFixed(6)}, ${c[1].toFixed(6)}`;
      coordRead.className = "coord-read ok";
      coordRead.innerHTML = `Terbaca: <b class="mono">${t}</b> <a href="https://www.google.com/maps?q=${encodeURIComponent(t)}" target="_blank" rel="noopener">Cek di Google Maps</a>`;
    } else if (/^https?:\/\/(maps\.app\.goo\.gl|goo\.gl|g\.co)\//i.test(raw)) {
      coordRead.className = "coord-read";
      coordRead.textContent = "Link pendek Google Maps: koordinat dibaca otomatis saat disimpan.";
    } else {
      coordRead.className = "coord-read bad";
      coordRead.textContent = "Belum terbaca. Contoh: -7.785600, 112.038300 atau link Google Maps.";
    }
  }
  coordIn.addEventListener("input", showCoord);
  showCoord();

  const kindVal = () => document.querySelector("input[name=kind]:checked").value;
  // Jenis stasiun: bagian pintu hanya untuk AWLR Pintu Otomatis
  document.querySelectorAll("input[name=kind]").forEach((r) => r.addEventListener("change", () => {
    document.querySelectorAll("[data-gate-only]").forEach((el) => { el.hidden = kindVal() !== "gate"; });
  }));

  // Batas siaga
  const alertSw = document.getElementById("f-alert");
  const levels = document.getElementById("levels");
  alertSw.addEventListener("change", () => { levels.hidden = !alertSw.checked; });
  document.querySelectorAll("[data-level-toggle]").forEach((cb) => {
    const input = document.querySelector(`[data-level-input="${cb.dataset.levelToggle}"]`);
    const sync = () => { input.disabled = !cb.checked; };
    cb.addEventListener("change", () => { sync(); if (cb.checked) input.focus(); });
    sync();
  });

  // Pratinjau topik MQTT
  // Sungai kering: isian tinggi sensor tidak diperlukan.
  const measured = document.querySelector("[data-measured]");
  document.querySelectorAll('input[name="dry"]').forEach((r) => r.addEventListener("change", () => {
    if (measured) measured.hidden = document.querySelector('input[name="dry"]:checked').value === "1";
  }));

  // Pratinjau kode AWLR-LOKASI-NN dari dua isian.
  const lok = document.getElementById("f-lok"), no = document.getElementById("f-no"), code = document.getElementById("code-preview");
  const upd = () => {
    const n = parseInt(no.value, 10);
    if (code) code.textContent = `AWLR-${lok.value.trim().toUpperCase() || "LOKASI"}-${n > 0 ? String(n).padStart(2, "0") : "01"}`;
  };
  lok.addEventListener("input", upd); no.addEventListener("input", upd);

  // Input nonaktif tidak ikut terkirim; aktifkan sebentar agar nilainya tetap tersimpan.
  document.getElementById("station-form").addEventListener("submit", () => {
    document.querySelectorAll("[data-level-input]").forEach((i) => { i.disabled = false; });
  });
})();
