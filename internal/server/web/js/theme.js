'use strict';
// Run before stylesheets to avoid a flash of the other theme.
try {
  document.documentElement.dataset.theme = localStorage.getItem('fastcore.theme') === 'dark' ? 'dark' : 'light';
} catch { /* Storage can be disabled. Switching is still available for this session. */ }
