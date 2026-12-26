'use strict';
// Run before stylesheets to avoid a flash of the other theme.
try {
  document.documentElement.dataset.theme = localStorage.getItem('fastcore.theme') === 'light' ? 'light' : 'dark';
  const side = JSON.parse(localStorage.getItem('fastcore.side'));
  document.documentElement.dataset.side = side || (innerWidth < 1200 ? 'rail' : 'wide');
} catch { /* Storage can be disabled. Switching is still available for this session. */ }
