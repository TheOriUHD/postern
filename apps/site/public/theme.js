/* Runs before the first paint (a plain script in <head>, allowed by a strict script policy):
 * puts the saved theme, or the system's, on <html>, so the page never flashes the other one. */
(function () {
  var root = document.documentElement;
  var saved = null;
  try {
    saved = localStorage.getItem("postern-site-theme");
  } catch (e) {
    saved = null;
  }
  var dark = saved ? saved === "dark" : !!(window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches);
  root.dataset.theme = dark ? "dark" : "light";
})();
