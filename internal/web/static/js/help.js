// Tombol panduan "?": buka/tutup kotak langkah singkat.
(function () {
  function closeAll(except) {
    document.querySelectorAll(".help-btn[aria-expanded='true']").forEach((b) => {
      if (b === except) return;
      b.setAttribute("aria-expanded", "false");
      b.nextElementSibling.hidden = true;
    });
  }
  document.addEventListener("click", (e) => {
    const btn = e.target.closest(".help-btn");
    if (btn) {
      e.preventDefault();
      e.stopPropagation();
      const pop = btn.nextElementSibling;
      const open = pop.hidden;
      closeAll(btn);
      pop.hidden = !open;
      btn.setAttribute("aria-expanded", String(open));
      if (open) {
        pop.style.left = "0px";
        const r = pop.getBoundingClientRect();
        if (r.right > window.innerWidth - 12) pop.style.left = (window.innerWidth - 12 - r.right) + "px"; // jangan keluar layar
      }
      return;
    }
    const ask = e.target.closest(".help-ask");
    if (ask && window.Bot) {
      closeAll();
      window.Bot.ask(ask.dataset.ask);
      return;
    }
    if (!e.target.closest(".help-pop")) closeAll();
  });
  document.addEventListener("keydown", (e) => { if (e.key === "Escape") closeAll(); });
})();
