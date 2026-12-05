/* Runs before the first paint (a plain script in <head>, allowed by a strict script policy).
 * The site is light unless the visitor picked dark here before. */
(function () {
  var saved = null;
  try {
    saved = localStorage.getItem("postern-site-theme");
  } catch (e) {
    saved = null;
  }
  document.documentElement.dataset.theme = saved === "dark" ? "dark" : "light";
})();
