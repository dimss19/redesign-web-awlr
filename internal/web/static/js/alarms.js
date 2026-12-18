/* Halaman alarm: muat ulang isi halaman saat jumlah alarm berubah. */
(function () {
  "use strict";
  const A = window.App;
  let timer = null;
  async function refresh() {
    try {
      const res = await fetch(location.href, { headers: { Accept: "text/html" } });
      if (!res.ok) return;
      const doc = new DOMParser().parseFromString(await res.text(), "text/html");
      const fresh = doc.getElementById("alarm-page");
      const cur = document.getElementById("alarm-page");
      if (fresh && cur) {
        cur.replaceWith(fresh);
        fresh.querySelectorAll("select[data-autosubmit]").forEach((s) => s.addEventListener("change", () => s.form.submit()));
      }
    } catch (e) { /* dicoba lagi saat event berikutnya */ }
  }
  A.on("alarms", () => { clearTimeout(timer); timer = setTimeout(refresh, 500); });
  A.on("reconnect", refresh);
})();
