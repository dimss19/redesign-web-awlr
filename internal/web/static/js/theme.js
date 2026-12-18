/* Tema terang/gelap: dimuat di <head> agar halaman tidak berkedip saat dibuka. */
(function () {
  "use strict";
  var KEY = "awlr-tema";
  var root = document.documentElement;
  function preferred() {
    try { var t = localStorage.getItem(KEY); if (t === "dark" || t === "light") return t; } catch (e) { /* abaikan */ }
    return window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
  }
  root.dataset.theme = preferred();
  window.setTheme = function (t) {
    root.dataset.theme = t;
    try { localStorage.setItem(KEY, t); } catch (e) { /* abaikan */ }
    document.dispatchEvent(new CustomEvent("themechange", { detail: t }));
  };
  document.addEventListener("click", function (e) {
    var b = e.target.closest && e.target.closest("[data-theme-toggle]");
    if (b) window.setTheme(root.dataset.theme === "dark" ? "light" : "dark");
  });
})();
