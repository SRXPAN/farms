'use strict';
// Goal-dependent readiness evaluator (UX1): keeps overview, compass, and wizard aligned without blaming missing optional LLM.
(() => {
  const { el, box, btn, small, icon, data: D } = FW;
  let seq = 0;
  const cache = new Map();

  FW.readiness = {
    async load(goal = 'own_text', brand = '', language = '') {
      const key = `${goal}|${brand}|${language}`;
      const mySeq = ++seq;
      const params = new URLSearchParams({ goal });
      if (brand) params.set('brand', brand);
      if (language) params.set('language', language);
      const view = await FW.get('readiness?' + params.toString());
      if (mySeq !== seq && view.scope_key !== key) return cache.get(key) || view;
      cache.set(key, view);
      D.readiness = view;
      FW.emit('readiness', view);
      return view;
    },
    cached(goal = 'own_text', brand = '', language = '') {
      return cache.get(`${goal}|${brand}|${language}`) || null;
    },
    badge(view) {
      if (!view) return null;
      const tone = view.status === 'ready' ? 'ok' : view.status === 'blocked' ? 'warn' : '';
      const glyph = view.status === 'ready' ? 'check' : view.status === 'blocked' ? 'alert' : 'refresh';
      return el('span', { class: 'ux-ready-pill ' + tone }, icon(glyph, 14), view.title);
    },
    card(view, onBack = null) {
      if (!view) return null;
      const a = view.next_action || {};
      const run = () => {
        if (a.route) FW.go(a.route);
        else if (a.tab) FW.openSystemTab(a.tab, a.key || '');
      };
      return box('ux-ready-card',
        box('grow', el('strong', {}, view.title), view.reason && small(view.reason), view.optional_note && small(view.optional_note)),
        box('row', onBack && btn('Назад', onBack, 'left', 'small ghost'), a.label && btn(a.label, run, null, view.status === 'ready' ? 'small primary' : 'small')));
    }
  };
})();
