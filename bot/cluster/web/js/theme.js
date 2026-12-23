'use strict';

// Read in the head, so that the page is drawn in its theme from the start.
{
  const media = matchMedia('(prefers-color-scheme: dark)');
  let pick = 'system';
  try {
    pick = localStorage.getItem('fm.dashboard.theme') || pick;
  } catch {}
  const apply = () => {
    document.documentElement.dataset.theme = pick === 'system' ? (media.matches ? 'dark' : 'light') : pick;
  };
  media.addEventListener('change', apply);
  apply();
  addEventListener('DOMContentLoaded', () => {
    const select = document.getElementById('theme');
    select.value = pick;
    select.addEventListener('change', () => {
      pick = select.value;
      try {
        localStorage.setItem('fm.dashboard.theme', pick);
      } catch {}
      apply();
    });
  });
}
