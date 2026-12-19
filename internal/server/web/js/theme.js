'use strict';
// Run before stylesheets to avoid a flash of light on a dark desktop.
try {
  document.documentElement.dataset.theme = localStorage.getItem('fastcore.theme') === 'light' ? 'light' : 'dark';
} catch { /* Storage can be disabled. Switching is still available for this session. */ }
