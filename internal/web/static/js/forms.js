// Kenyamanan form di semua halaman (termasuk halaman masuk):
// ikon mata & peringatan Caps Lock pada password, syarat password baru, cek "ulangi password",
// status "Menyimpan..." agar tidak terkirim dua kali, peringatan perubahan belum disimpan,
// dan cek ukuran file sebelum diunggah.
(() => {
  const EYE = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M2 12s3.6-7 10-7 10 7 10 7-3.6 7-10 7S2 12 2 12z"/><circle cx="12" cy="12" r="3"/></svg>';
  const EYE_OFF = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M3 3l18 18M10.6 5.1A10.7 10.7 0 0 1 12 5c6.4 0 10 7 10 7a17.6 17.6 0 0 1-3.2 4.1M6.6 6.6C3.8 8.4 2 12 2 12s3.6 7 10 7c1.8 0 3.4-.5 4.8-1.3M9.9 9.9a3 3 0 0 0 4.2 4.2"/></svg>';
  const MIN = 8;

  function help(input, cls) {
    const el = document.createElement("span");
    el.className = "help " + cls;
    el.setAttribute("aria-live", "polite");
    input.closest(".pw-wrap").after(el);
    return el;
  }

  document.querySelectorAll('input[type="password"]').forEach((input) => {
    const wrap = document.createElement("span");
    wrap.className = "pw-wrap";
    input.before(wrap);
    wrap.append(input);
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "pw-eye";
    btn.innerHTML = EYE;
    btn.setAttribute("aria-label", "Tampilkan password");
    btn.title = "Tampilkan password";
    btn.addEventListener("click", () => {
      const show = input.type === "password";
      input.type = show ? "text" : "password";
      btn.innerHTML = show ? EYE_OFF : EYE;
      btn.setAttribute("aria-label", show ? "Sembunyikan password" : "Tampilkan password");
      btn.title = btn.getAttribute("aria-label");
      input.focus();
    });
    wrap.append(btn);

    const caps = help(input, "pw-caps");
    caps.hidden = true;
    caps.textContent = "Caps Lock menyala.";
    const onKey = (e) => { if (e.getModifierState) caps.hidden = !e.getModifierState("CapsLock"); };
    input.addEventListener("keydown", onKey);
    input.addEventListener("keyup", onKey);
    input.addEventListener("blur", () => { caps.hidden = true; });

    // Password baru: syarat & kekuatan, langsung saat mengetik.
    if (input.autocomplete === "new-password" && input.name !== "password2") {
      const meter = document.createElement("span");
      meter.className = "pw-meter";
      meter.innerHTML = "<i></i>";
      caps.after(meter);
      const hint = document.createElement("span");
      hint.className = "help pw-hint";
      meter.after(hint);
      const update = () => {
        const v = input.value;
        let score = 0;
        if (v.length >= MIN) score++;
        if (v.length >= 12) score++;
        if (/[a-z]/.test(v) && /[A-Z]/.test(v)) score++;
        if (/\d/.test(v) && /[^A-Za-z0-9]/.test(v)) score++;
        const lvl = v ? (v.length < MIN ? 0 : Math.max(1, score)) : -1;
        meter.dataset.level = lvl;
        hint.textContent = !v ? "" : v.length < MIN ? `Kurang ${MIN - v.length} karakter lagi.`
          : ["", "Cukup. Tambah angka atau simbol agar lebih kuat.", "Lumayan kuat.", "Kuat.", "Sangat kuat."][Math.min(lvl, 4)];
      };
      input.addEventListener("input", update);
    }
  });

  // "Ulangi password" harus sama dengan password baru.
  document.querySelectorAll('input[name="password2"]').forEach((again) => {
    const first = again.form && again.form.querySelector('input[name="password"]');
    if (!first) return;
    const msg = help(again, "pw-match");
    const check = () => {
      if (!again.value) { msg.textContent = ""; again.setCustomValidity(""); return; }
      const ok = again.value === first.value;
      msg.textContent = ok ? "Password sama." : "Belum sama dengan password baru.";
      msg.classList.toggle("err", !ok);
      msg.classList.toggle("ok", ok);
      again.setCustomValidity(ok ? "" : "Password belum sama.");
    };
    again.addEventListener("input", check);
    first.addEventListener("input", check);
  });

  // Cek ukuran & jenis file sebelum dikirim (batas server 1 MB untuk logo).
  document.querySelectorAll('input[type="file"]').forEach((input) => {
    const max = Number(input.dataset.max || 1048576);
    input.addEventListener("change", () => {
      const f = input.files[0];
      let err = "";
      if (f && f.size > max) err = `File ${(f.size / 1048576).toFixed(1)} MB terlalu besar. Maksimal ${(max / 1048576).toFixed(0)} MB.`;
      else if (f && input.accept && !input.accept.split(",").includes(f.type)) err = "Format file harus PNG atau JPG.";
      input.setCustomValidity(err);
      if (err) { input.reportValidity(); input.value = ""; }
    });
  });

  // Perubahan belum disimpan: ingatkan sebelum meninggalkan halaman.
  let dirty = null;
  document.querySelectorAll("form[data-unsaved]").forEach((f) => {
    f.addEventListener("input", () => { dirty = f; });
    f.addEventListener("change", () => { dirty = f; });
  });
  window.addEventListener("beforeunload", (e) => { if (dirty && !dirty.dataset.sending) { e.preventDefault(); e.returnValue = ""; } });

  // Tombol kirim: tampilkan "Menyimpan..." dan cegah klik ganda.
  // Dijalankan setelah handler lain, jadi form yang ditangani JS (preventDefault) tidak tersentuh.
  document.addEventListener("submit", (e) => {
    const f = e.target;
    f.dataset.sending = "1";
    setTimeout(() => {
      const by = e.submitter;
      if (e.defaultPrevented || (by && by.getAttribute("formtarget") === "_blank") || f.target === "_blank") { delete f.dataset.sending; return; }
      if (f.method !== "post") return;
      if (by && !by.disabled) {
        by.dataset.label = by.innerHTML;
        by.classList.add("is-busy");
        by.disabled = true;
        by.insertAdjacentHTML("afterbegin", '<span class="spin" aria-hidden="true"></span>');
      }
    }, 0);
  });
  // Kembali dengan tombol Back: pulihkan tombol.
  window.addEventListener("pageshow", () => {
    document.querySelectorAll("button.is-busy").forEach((b) => { b.innerHTML = b.dataset.label; b.disabled = false; b.classList.remove("is-busy"); });
    document.querySelectorAll("form[data-sending]").forEach((f) => delete f.dataset.sending);
  });
})();
