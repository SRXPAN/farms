'use strict';
// Run before stylesheets to avoid a flash of light on a dark desktop.
try {
  if (localStorage.getItem('fastcore.theme') === 'dark') document.documentElement.dataset.theme = 'dark';
} catch { /* Storage can be disabled. Switching is still available for this session. */ }
