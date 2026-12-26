'use strict';
// Command palette (Ctrl+K or /): pages, canvas nodes, videos, open issues and actions in one search,
// plus the global shortcuts and their help sheet. Every entry calls the same function as its button.
(() => {
  const { el, box, icon, by, data: D } = FW;
  const KEYS = 'brands accounts topics feeds channels devices sources clips variants publications analytics maintenance';
  const RECENT = 'fastcore.recent';
  const PAGES = [['home', 'Головна', 'home'], ['canvas', 'Схема', 'flow'], ['videos', 'Відео', 'videos'], ['videos/calendar', 'Календар', 'calendar'],
    ['analytics', 'Аналітика', 'chart'], ['analytics/money', 'Гроші', 'chart'], ['analytics/health', 'Захист каналів', 'quality'],
    ['analytics/reply', 'Відповідь на коментар', 'edit'], ['system', 'Система', 'settings'],
    ['system/integrations', 'Інтеграції та ключі', 'chain'], ['system/components', 'Компоненти і TTS', 'settings'],
    ['system/storage', 'Сховище і служби', 'folder'], ['system/logs', 'Журнал', 'flow'], ['system/build', 'Збірка та оновлення', 'refresh']];
  const MODES = () => [FW.expert() ? 'canvas' : 'home', 'videos', 'analytics', 'system'];
  const KIND = { topic: 'Тема', feed: 'Стрічка', donor: 'Донор', stage: 'Етап', analytics: 'Етап', channel: 'Канал', phone: 'Телефон', outbox: 'Канал' };
  const ORDER = ['Нещодавні', 'Питання', 'Ноди', 'Бренди', 'Відео', 'Перейти', 'Дії'];
  const recent = () => { const keys = FW.store.read(RECENT, []); return Array.isArray(keys) ? keys.filter(k => typeof k === 'string') : []; };
  const norm = s => String(s || '').toLowerCase().replace(/[@#·]/g, ' ').replace(/\s+/g, ' ').trim();

  // ---------- entries ----------
  function nodes() {
    let graph;
    try { graph = FW.buildGraph(); } catch { return []; }
    return graph.nodes.filter(n => n.type !== 'ghost').map(n => ({
      key: 'node:' + n.id, group: 'Ноди', glyph: n.icon, title: n.title, tone: n.trouble?.tone || '',
      note: [KIND[n.type] || 'Нода', n.type === 'channel' && FW.label(n.data?.platform), n.line || n.state].filter(Boolean).join(' · '),
      run: () => FW.openNode(n.id), alt: FW.studioTarget(n) && ['Студія', () => FW.openNodeStudio(n)]
    }));
  }
  function actions() {
    const list = [
      ['act:run', 'Обробити чергу', 'play', () => FW.send('run', { dry_run: false }, 'Обробку запущено')],
      ['act:dry', 'Пробний запуск', 'play', () => FW.send('run', { dry_run: true }, 'Пробний запуск'), 'Без змін у файлах і базі'],
      ['act:export', 'Запланувати готові відео', 'calendar', () => FW.exportAll()],
      ['act:metrics', 'Зібрати метрики', 'refresh', () => FW.send('metrics/collect', {}, 'Збір метрик запущено')],
      ['act:backup', 'Створити бекап', 'download', () => FW.backup()],
      ['act:sources', 'Джерела: стрічки, донори, імпорт', 'rss', () => FW.studioNode({ type: 'sources', brand: FW.brand || '', donor: true })],
      ['act:theme', document.documentElement.dataset.theme === 'dark' ? 'Світла тема' : 'Темна тема', document.documentElement.dataset.theme === 'dark' ? 'sun' : 'moon', () => by('theme').click()],
      ['act:keys', 'Гарячі клавіші', 'keyboard', () => FW.hotkeys()],
      ...FW.addItems().map(([glyph, title, fn]) => ['add:' + title, 'Додати: ' + title, glyph, fn])
    ];
    if (D.autopilot?.online) list.unshift(FW.pilotOn() ? ['act:pilot', 'Вимкнути автопілот', 'bolt', () => FW.setPilot('off')] : ['act:pilot', 'Увімкнути автопілот', 'bolt', () => FW.setPilot('on')]);
    if (FW.pilotOn() && D.autopilot.next_tick && !D.autopilot.running) list.splice(1, 0, ['act:tick', 'Запустити цикл зараз', 'bolt', () => FW.setPilot('tick')]);
    if (FW.brand) list.unshift(['act:all', 'Показати всі бренди', 'layers', () => FW.setBrand('')]);
    return list.map(([key, title, glyph, run, note]) => ({ key, group: 'Дії', title, glyph, run, note }));
  }
  function entries() {
    const issues = FW.issues().map((issue, i) => ({ key: 'issue:' + (issue.node || i) + ':' + issue.short, group: 'Питання', glyph: 'alert', tone: issue.tone,
      title: issue.title, note: issue.detail, run: issue.run || (issue.node ? () => FW.openNode(issue.node) : () => FW.openSystemTab()) }));
    const brands = (D.brands || []).map(b => ({ key: 'brand:' + b.id, group: 'Бренди', glyph: 'layers', title: b.name,
      note: FW.brand === b.id ? 'На екрані' : 'Показати лише цей бренд', run: () => FW.setBrand(b.id), alt: ['Правила', () => FW.openNode('brand:' + b.id)] }));
    const posts = FW.deliveries(D.publications);
    const videos = (D.variants || []).filter(v => FW.inBrand(v.brand_id)).map(v => ({ key: 'video:' + v.id, group: 'Відео', glyph: 'videos', search: true,
      title: FW.videoName(v), note: [v.brand_name, FW.label(FW.videoState(v, posts.get(v.id) || []))].filter(Boolean).join(' · '), run: () => FW.studio(v.id) }));
    const pages = PAGES.map(([route, title, glyph]) => ({ key: 'page:' + route, group: 'Перейти', glyph, title, run: () => FW.go(route), note: route === FW.route ? 'Ви тут' : '' }));
    return [...issues, ...nodes(), ...brands, ...videos, ...pages, ...actions()];
  }

  // Every word must match; the start of the title and the start of a word rank higher.
  function score(item, words) {
    const hay = norm(item.title), extra = norm(item.note);
    let total = 0;
    for (const word of words) {
      let at = hay.indexOf(word);
      if (at < 0) {
        if (extra.indexOf(word) < 0) return -1;
        total += 6;
        continue;
      }
      total += at === 0 ? 0 : hay[at - 1] === ' ' ? 1 : 3;
    }
    return total;
  }
  function pick(all, query) {
    const words = norm(query).split(' ').filter(Boolean);
    if (!words.length) {
      const byKey = new Map(all.map(i => [i.key, i]));
      const last = recent().map(k => byKey.get(k)).filter(Boolean).slice(0, 5).map(i => ({ ...i, group: 'Нещодавні' }));
      const seen = new Set(last.map(i => i.key));
      return [...last, ...all.filter(i => !seen.has(i.key) && ['Питання', 'Перейти', 'Дії'].includes(i.group))];
    }
    const found = all.map(item => ({ item, s: score(item, words) })).filter(x => x.s >= 0)
      .sort((a, b) => ORDER.indexOf(a.item.group) - ORDER.indexOf(b.item.group) || a.s - b.s || a.item.title.length - b.item.title.length);
    const per = new Map();
    return found.map(x => x.item).filter(i => {
      per.set(i.group, (per.get(i.group) || 0) + 1);
      return per.get(i.group) <= 8;
    });
  }

  // The first match of the first word is marked, the rest stays plain text.
  function marked(text, query) {
    const word = norm(query).split(' ')[0];
    const at = word ? String(text).toLowerCase().indexOf(word) : -1;
    if (at < 0) return [text];
    return [text.slice(0, at), el('mark', {}, text.slice(at, at + word.length)), text.slice(at + word.length)];
  }

  // ---------- the dialog ----------
  let current = null;
  FW.palette = async (query = '') => {
    if (current?.dialog.open) { current.close(); return; }
    const panel = current = FW.drawer('Пошук і команди', 'palette');
    const input = el('input', { type: 'text', class: 'pal-input', placeholder: 'Нода, відео, сторінка або дія', value: query, autocomplete: 'off', spellcheck: 'false',
      role: 'combobox', 'aria-expanded': 'true', 'aria-controls': 'pal-list', 'aria-autocomplete': 'list', 'aria-label': 'Пошук' });
    const list = el('ul', { id: 'pal-list', class: 'pal-list', role: 'listbox', 'aria-label': 'Результати' });
    const hint = box('pal-hint', el('span', {}, el('kbd', {}, '↑'), el('kbd', {}, '↓'), ' вибір'), el('span', {}, el('kbd', {}, 'Enter'), ' відкрити'),
      el('span', {}, el('kbd', {}, 'Shift'), el('kbd', {}, 'Enter'), ' студія'), el('span', {}, el('kbd', {}, 'Esc'), ' закрити'));
    panel.body.append(box('pal-field', icon('search', 20), input), list, hint);
    let all = entries(), shown = [], active = 0;

    const choose = (item, alt = false) => {
      const fn = alt ? item?.alt?.[1] : item?.run;
      if (!fn) return;
      FW.store.write(RECENT, [item.key, ...recent().filter(k => k !== item.key)].slice(0, 8));
      panel.close();
      Promise.resolve().then(fn).catch(error => FW.toast(FW.errorText(error), 'bad'));
    };
    const mark = index => {
      active = Math.max(0, Math.min(shown.length - 1, index));
      for (const opt of list.querySelectorAll('[role=option]')) {
        const on = Number(opt.dataset.index) === active;
        opt.setAttribute('aria-selected', String(on));
        if (on) { input.setAttribute('aria-activedescendant', opt.id); opt.scrollIntoView({ block: 'nearest' }); }
      }
      if (!active) list.scrollTop = 0; // the first row brings the name of its group
      if (!shown.length) input.removeAttribute('aria-activedescendant');
    };
    const draw = () => {
      shown = pick(all, input.value);
      const rows = [];
      let group = '';
      shown.forEach((item, i) => {
        if (item.group !== group) rows.push(el('li', { class: 'pal-group', role: 'presentation' }, group = item.group));
        rows.push(el('li', { id: 'pal-opt-' + i, class: 'pal-item', role: 'option', 'aria-selected': 'false', 'data-index': i, 'data-tone': item.tone || null,
          onpointermove: () => { if (active !== i) mark(i); }, onclick: () => choose(item) },
        box('pal-glyph', icon(item.glyph || 'right', 20)),
        box('pal-text', el('strong', { class: 'ellipsis' }, marked(item.title, input.value)), item.note && el('small', { class: 'ellipsis' }, item.note)),
        item.alt && el('button', { type: 'button', class: 'pal-alt', tabindex: -1, title: item.alt[0] + ' (Shift+Enter)',
          onclick: e => { e.stopPropagation(); choose(item, true); } }, item.alt[0])));
      });
      list.replaceChildren(...rows);
      if (!shown.length) list.append(el('li', { class: 'pal-empty', role: 'presentation' }, 'Нічого не знайдено'));
      mark(0);
    };
    input.addEventListener('input', draw);
    input.addEventListener('keydown', e => {
      const step = { ArrowDown: 1, ArrowUp: -1, PageDown: 5, PageUp: -5 }[e.key];
      if (step) { e.preventDefault(); mark(shown.length ? (active + step + shown.length) % shown.length : 0); }
      else if (e.key === 'Home' && !input.value) { e.preventDefault(); mark(0); }
      else if (e.key === 'End' && !input.value) { e.preventDefault(); mark(shown.length - 1); }
      else if (e.key === 'Enter') { e.preventDefault(); choose(shown[active], e.shiftKey); }
    });
    draw();
    input.focus();
    // Off the canvas the farm may be partly loaded: read what is missing, then redraw in place.
    const missing = KEYS.split(' ').filter(k => !(k in D));
    if (missing.length) {
      await FW.load(missing.join(' ')).catch(() => {});
      if (panel.dialog.open) { all = entries(); draw(); }
    }
  };

  // ---------- shortcuts ----------
  const SHEET = [
    ['Усюди', [[['Ctrl', 'K'], 'Пошук і команди'], [['/'], 'Пошук і команди'], [['?'], 'Ця довідка'], [['Alt', '1…4'], 'Розділи за порядком'], [['Esc'], 'Закрити панель']]],
    ['Схема', [[['←', '→', '↑', '↓'], 'Рух полотна'], [['+', '−'], 'Масштаб'], [['0'], 'Уся ферма в кадрі'], [['Enter'], 'Інспектор ноди'], [['Shift', 'Enter'], 'Студія ноди']]],
    ['Галерея', [[['←', '→', '↑', '↓'], 'Між відео'], [['Enter'], 'Відкрити відео'], [['Пробіл'], 'Позначити у режимі вибору'], [['A'], 'Схвалити позначені']]]
  ];
  FW.hotkeys = () => {
    const d = FW.drawer('Гарячі клавіші', 'keys');
    d.body.append(...SHEET.map(([title, rows]) => el('section', { class: 'keys-part' }, el('h3', {}, title),
      el('dl', {}, rows.map(([keys, text]) => [el('dt', {}, keys.map(k => el('kbd', {}, k))), el('dd', {}, text)])))));
  };

  const typing = t => t instanceof Element && t.closest('input, textarea, select, [contenteditable=true], [contenteditable=""]');
  document.addEventListener('keydown', e => {
    if ((e.ctrlKey || e.metaKey) && !e.altKey && (e.code === 'KeyK' || e.key.toLowerCase() === 'k')) {
      e.preventDefault();
      if (current?.dialog.open) current.close();
      else if (!document.querySelector('dialog[open]')) FW.palette();
      return;
    }
    if (e.defaultPrevented || e.ctrlKey || e.metaKey || typing(e.target) || document.querySelector('dialog[open]')) return;
    const digit = /^Digit([1-4])$/.exec(e.code);
    if (e.altKey && digit) { e.preventDefault(); FW.go(MODES()[digit[1] - 1]); return; }
    if (e.altKey) return;
    if (e.key === '?' || (e.code === 'Slash' && e.shiftKey)) { e.preventDefault(); FW.hotkeys(); }
    else if (e.key === '/' || e.code === 'Slash') { e.preventDefault(); FW.palette(); }
  });

  document.addEventListener('DOMContentLoaded', () => {
    const find = by('find');
    find.append(el('span', {}, 'Пошук відео, тем, нод…'), el('kbd', {}, 'Ctrl K'), icon('search', 20));
    find.title = 'Пошук і команди (Ctrl+K)';
    find.setAttribute('aria-label', 'Пошук і команди');
    find.setAttribute('aria-keyshortcuts', 'Control+K /');
    find.onclick = () => FW.palette();
  });
})();
