// TerraAI: bot kata kunci, jawaban dari /api/bot.
(function () {
  const fab = document.getElementById("bot-fab");
  const panel = document.getElementById("bot-panel");
  if (!fab || !panel || !window.App) return;
  const log = document.getElementById("bot-log");
  const form = document.getElementById("bot-form");
  const input = document.getElementById("bot-q");

  const avatar = document.getElementById("bot-avatar").querySelector("img").outerHTML;
  const firstName = (panel.dataset.user || "").trim().split(/\s+/)[0];

  function add(text, who) {
    const el = document.createElement("div");
    el.className = "bot-msg " + who;
    el.textContent = text; // textContent: tidak ada HTML dari jawaban yang dijalankan
    let row = el;
    if (who === "bot") {
      row = document.createElement("div");
      row.className = "bot-row";
      row.innerHTML = '<span class="bot-avatar sm">' + avatar + "</span>";
      row.appendChild(el);
    }
    log.appendChild(row);
    log.scrollTop = log.scrollHeight;
    return el;
  }

  function greeting() {
    const h = new Date().getHours();
    const part = h < 11 ? "pagi" : h < 15 ? "siang" : h < 18 ? "sore" : "malam";
    return "Selamat " + part + (firstName ? ", " + firstName : "") + "! Saya TerraAI, siap membantu memantau kondisi air. Ada yang ingin Anda ketahui hari ini?";
  }

  function chips(list) {
    if (!list || !list.length) return;
    const box = document.createElement("div");
    box.className = "bot-chips";
    list.forEach((c) => {
      const b = document.createElement("button");
      b.type = "button";
      b.textContent = c;
      b.addEventListener("click", () => ask(c));
      box.appendChild(b);
    });
    log.appendChild(box);
    log.scrollTop = log.scrollHeight;
  }

  let busy = false;
  let prev = "";
  async function ask(q) {
    q = q.trim();
    if (!q || busy) return;
    busy = true;
    add(q, "me");
    const wait = add("", "bot");
    wait.classList.add("typing");
    wait.setAttribute("aria-label", "TerraAI sedang mengetik");
    wait.innerHTML = "<i></i><i></i><i></i>";
    try {
      const d = await App.api("/api/bot", { method: "POST", body: { q, prev } });
      wait.classList.remove("typing");
      wait.textContent = d.text;
      chips(d.chips);
      prev = q;
    } catch (e) {
      wait.classList.remove("typing");
      wait.textContent = e.message || "Gagal menjawab.";
    }
    busy = false;
    log.scrollTop = log.scrollHeight;
  }

  function toggle(open) {
    panel.hidden = !open;
    fab.setAttribute("aria-expanded", String(open));
    if (open) {
      if (!log.childElementCount) {
        add(greeting(), "bot");
        chips(["Ringkasan semua stasiun", "Alarm aktif", "Stasiun offline", "Status pintu", "Bantuan"]);
      }
      input.focus();
    } else fab.focus();
  }

  window.Bot = { ask: (q) => { if (panel.hidden) toggle(true); ask(q); } };
  fab.addEventListener("click", () => toggle(panel.hidden));
  document.getElementById("bot-close").addEventListener("click", () => toggle(false));
  panel.addEventListener("keydown", (e) => { if (e.key === "Escape") toggle(false); });
  // klik di luar panel menutupnya, supaya tidak menghalangi halaman
  document.addEventListener("click", (e) => {
    if (!panel.hidden && !panel.contains(e.target) && !fab.contains(e.target) && e.target.isConnected) toggle(false);
  });
  form.addEventListener("submit", (e) => {
    e.preventDefault();
    const q = input.value;
    input.value = "";
    ask(q);
  });
})();
