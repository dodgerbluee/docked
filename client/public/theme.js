// Paint the chosen theme before the app loads. Keep in step with applyTheme in useTheme.js.
(function () {
  var theme = null;
  try {
    theme = localStorage.getItem("theme");
    if (!theme && localStorage.getItem("darkMode") === "true") theme = "dark";
  } catch (e) {}
  var dark =
    theme === "dark" || (theme !== "light" && matchMedia("(prefers-color-scheme: dark)").matches);
  document.documentElement.dataset.theme = dark ? "dark" : "light";
  if (dark) {
    document.body.classList.add("dark-mode");
    document.querySelector('meta[name="theme-color"]').content = "#1a1a2e";
  }
})();
