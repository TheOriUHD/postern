// Applies the saved or system theme before the page paints.
(() => {
  const root = document.documentElement;
  let saved;
  try { saved = localStorage.getItem('postern-site-theme'); } catch {}
  const scheme = matchMedia('(prefers-color-scheme: dark)');
  const color = document.querySelector('meta[name=theme-color]');
  const light = color.content;
  // A page restored by back/forward may predate a change made on a later one.
  addEventListener('pageshow', () => {
    try { saved = localStorage.getItem('postern-site-theme') || undefined; } catch {}
    update();
  });
  function update() {
    const dark = saved ? saved === 'dark' : scheme.matches;
    root.dataset.theme = dark ? 'dark' : 'light';
    color.content = dark ? '#0c182b' : light;
  }
  update();
  scheme.addEventListener('change', update);
  document.addEventListener('click', event => {
    if (!event.target.closest('[data-theme-switch]')) return;
    saved = root.dataset.theme === 'dark' ? 'light' : 'dark';
    try { localStorage.setItem('postern-site-theme', saved); } catch {}
    update();
  });
})();
