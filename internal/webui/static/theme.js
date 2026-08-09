// Theme selection. An explicit choice stored in localStorage ("light" or
// "dark") overrides the OS preference; no stored choice means follow
// prefers-color-scheme. Loaded synchronously in <head> so the data-theme
// attribute is set before first paint (the page CSP forbids inline scripts).
(function () {
  "use strict";

  var root = document.documentElement;
  var stored = null;
  try {
    stored = localStorage.getItem("theme");
  } catch (err) {
    // Storage can be unavailable (private mode, disabled); fall back to auto.
  }
  if (stored === "light" || stored === "dark") {
    root.setAttribute("data-theme", stored);
  }

  var darkQuery = window.matchMedia("(prefers-color-scheme: dark)");

  function effectiveTheme() {
    var explicit = root.getAttribute("data-theme");
    if (explicit === "light" || explicit === "dark") {
      return explicit;
    }
    return darkQuery.matches ? "dark" : "light";
  }

  function updateButton(button) {
    var dark = effectiveTheme() === "dark";
    button.textContent = dark ? "☀" : "☾"; // ☀ / ☾
    button.setAttribute(
      "aria-label",
      dark ? "Switch to light mode" : "Switch to dark mode"
    );
  }

  document.addEventListener("DOMContentLoaded", function () {
    var button = document.getElementById("theme-toggle");
    if (!button) {
      return;
    }
    updateButton(button);
    button.addEventListener("click", function () {
      var next = effectiveTheme() === "dark" ? "light" : "dark";
      root.setAttribute("data-theme", next);
      try {
        localStorage.setItem("theme", next);
      } catch (err) {
        // Best effort; the choice still applies for this page view.
      }
      updateButton(button);
    });
    darkQuery.addEventListener("change", function () {
      updateButton(button);
    });
  });
})();
