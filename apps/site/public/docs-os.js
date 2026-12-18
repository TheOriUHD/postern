/* Docs pages only, before the first paint: marks that scripts run (the mobile menu needs it)
 * and applies the saved install method, so a page never flashes the other methods' commands.
 * Without scripts every method is shown under its name. */
(function () {
  var root = document.documentElement;
  var methods = ["docker", "debian", "fedora", "raspi", "windows", "desktop"];
  var saved = null;
  try {
    saved = localStorage.getItem("postern-docs-os");
  } catch (e) {
    saved = null;
  }
  root.classList.add("js");
  root.dataset.os = methods.indexOf(saved) >= 0 ? saved : "docker";
})();
