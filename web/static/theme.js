// Apply before the first paint. Storage may be disabled in private windows.
(() => {
  const system = window.matchMedia('(prefers-color-scheme: dark)');
  const key = 'secret-message-theme';
  let preference = 'system';
  try {
    const saved = window.localStorage.getItem(key);
    if (saved === 'dark' || saved === 'light') preference = saved;
  } catch { /* Fall back to the system preference. */ }

  function apply() {
    const dark = preference === 'system' ? system.matches : preference === 'dark';
    document.documentElement.dataset.theme = dark ? 'dark' : 'light';
  }
  apply();
  system.addEventListener('change', apply);
  document.addEventListener('DOMContentLoaded', () => {
    const picker = document.getElementById('theme-select');
    picker.value = preference;
    picker.addEventListener('change', () => {
      preference = picker.value;
      apply();
      try {
        if (preference === 'system') window.localStorage.removeItem(key);
        else window.localStorage.setItem(key, preference);
      } catch { /* The selection still works on this page. */ }
    });
  });
})();
