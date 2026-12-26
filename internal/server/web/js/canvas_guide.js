'use strict';
// Gentleman's Guide: next-step Compass in the dock and 350ms-delayed canvas micro-tooltips.
(() => {
  const { el, box, btn, icon } = FW;
  const HINTS_KEY = 'fastcore.canvas.hints';
  const COMPASS_KEY = 'fastcore.canvas.compass.collapsed';
  const HOVER_DELAY = 350, SPOTLIGHT_MS = 2600;

  const NODE_TIPS = {
    scout: ['Кадри', 'Знаходить візуальні кліпи під тему'],
    import: ['Імпорт', 'Завантажує донорів і нарізає кліпи'],
    script: ['Сценарій', 'Генерує хук, текст та розкадровку'],
    voice: ['Озвучка', 'Синтезує голос і таймінги слів'],
    render: ['Монтаж', 'Збирає вертикальне відео з титрами'],
    qc: ['Якість', 'Перевіряє картинку, звук та тривалість'],
    analytics: ['Аналітика', 'Збирає перегляди та підказує нові кути'],
    outbox: ['Вручну', 'Готує пакети для ручної публікації'],
    'add:topic': ['Створити тему', 'Додає нову тему для автопілота'],
    'add:channel': ['Додати канал', 'Підключає канал для публікацій'],
    'add:phone': ['Підключити телефон', 'Шукає пристрій Android через ADB'],
  };
  const PREFIX_TIPS = {
    topic: ['Тема', 'Джерело кадрів і сценаріїв автопілота'],
    feed: ['Стрічка', 'Постачає свіжі ідеї для нових відео'],
    donor: ['Донор', 'Канал для нарізки вхідних фрагментів'],
    acc: ['Канал', 'Канал публікації з розкладом і лімітом'],
    dev: ['Телефон', 'Android-пристрій для публікації відео'],
  };

  function readFlag(key, fallback) {
    try {
      const raw = localStorage.getItem(key);
      return raw === null ? fallback : raw !== '0' && raw !== 'false';
    } catch { return fallback; }
  }
  function writeFlag(key, value) {
    try { localStorage.setItem(key, value ? '1' : '0'); } catch { /* session only */ }
  }

  let hintsOn = readFlag(HINTS_KEY, true);
  let collapsed = readFlag(COMPASS_KEY, false);
  let lastHost = null, lastApi = null;
  let tooltipEl = null, hoverTimer = 0, spotTimer = 0;
  let pendingTarget = null, activeTarget = null;
  const viewports = new WeakMap(), scopes = new WeakMap();

  const clipWords = (text, max) => String(text ?? '').trim().split(/\s+/).filter(Boolean).slice(0, max).join(' ');
  const safeText = text => (FW.human ? FW.human(text) : String(text ?? '').trim());
  const own = item => (FW.inBrand ? FW.inBrand(item.brand_id) : true);
  const count = (n, one, few, many) => (FW.count ? FW.count(n, one, few, many) : `${n} ${many}`);

  function syncCanvasAttrs() {
    for (const canvas of document.querySelectorAll('.canvas')) {
      canvas.dataset.hints = hintsOn ? 'on' : 'off';
      canvas.classList.toggle('hints-off', !hintsOn);
    }
  }

  function spotlightNode(nodeId) {
    clearTimeout(spotTimer);
    for (const node of document.querySelectorAll('.node.guide-focus')) node.classList.remove('guide-focus');
    if (!nodeId) return;
    const card = document.querySelector(`.node[data-node="${CSS.escape(nodeId)}"]`);
    if (!card) return;
    card.classList.add('guide-focus');
    spotTimer = setTimeout(() => card.classList.remove('guide-focus'), SPOTLIGHT_MS);
  }

  function focusTarget(api, nodeId, opts = { open: true, spotlight: true }) {
    if (!nodeId) return;
    if (typeof api?.focusNode === 'function') return api.focusNode(nodeId, opts);
    if (typeof FW.canvas?.focusNode === 'function') return FW.canvas.focusNode(nodeId, opts);
    if (opts?.open !== false) {
      if (typeof FW.canvas?.open === 'function') FW.canvas.open(nodeId);
      else FW.openNode?.(nodeId);
    }
    if (opts?.spotlight) spotlightNode(nodeId);
  }

  function detectStep(api) {
    const D = api?.data || FW.data || {};
    const issues = typeof api?.issues === 'function' ? api.issues() : (Array.isArray(api?.issues) ? api.issues : (FW.issues?.() || []));
    const activity = typeof api?.activity === 'function' ? api.activity() : (Array.isArray(api?.activity) ? api.activity : (FW.activity?.() || []));
    const hasNode = id => Boolean(api?.graph?.nodes?.some(n => n.id === id) || document.querySelector(`.node[data-node="${CSS.escape(id)}"]`));
    const step = (nodeId, tone, glyph, title, hint, cta, run) => ({ nodeId, tone, icon: glyph, title, hint, cta, run });
    const go = (id, open = true) => () => focusTarget(api, id, { open, spotlight: true });

    // 1. Critical or warning issues targeting a specific node (or global check).
    const issue = issues.find(i => i.node && i.tone === 'bad') || issues.find(i => i.node) || issues[0];
    if (issue) {
      const detail = [safeText(issue.subject), safeText(issue.detail)].filter(Boolean).join(' · ');
      const cta = clipWords(issue.action || (issue.tone === 'bad' ? 'Виправити' : 'Перевірити'), 3) || 'Перевірити';
      return step(issue.node || null, issue.tone === 'bad' ? 'bad' : 'warn', 'alert',
        clipWords(safeText(issue.short) || 'Потрібна увага', 4),
        detail || 'Відкрийте вузол для перевірки деталей.', cta,
        () => (issue.node ? focusTarget(api, issue.node, { open: true, spotlight: true }) : issue.run?.()));
    }

    const brands = D.brands || [];
    const activeBrands = brands.filter(b => b.status === 'ACTIVE' && own(b));
    const accounts = (D.accounts || []).filter(a => own(a) && a.account_status !== 'BANNED');
    const topics = (D.topics?.topics || []).filter(own);
    const feeds = (D.feeds?.feeds || []).filter(own);
    const donors = (D.channels || []).filter(own);
    const variants = (D.variants || []).filter(own);
    const pubs = FW.ofBrand ? FW.ofBrand(D.publications || []) : (D.publications || []);

    // 2. Missing foundation setup.
    if (!brands.length || (!activeBrands.length && !FW.brand)) {
      return step(null, 'accent', 'compass', brands.length ? 'Увімкніть бренд' : 'Додайте перший бренд',
        brands.length ? 'Активуйте бренд, щоб запустити пошук кадрів та публікації.' : 'Створіть бренд, щоб налаштувати теми, мову та канали.',
        brands.length ? 'Бренди' : 'Додати бренд', () => (brands.length ? FW.openNode?.('brands') : FW.brandForm?.()));
    }
    if (!topics.length && !feeds.length && !donors.length) {
      const id = hasNode('add:topic') ? 'add:topic' : 'import';
      return step(id, 'accent', 'target', 'Додайте перше джерело',
        'Створіть тему або підключіть донорський канал для запуску конвеєра.', 'Створити тему',
        () => { if (hasNode('add:topic')) focusTarget(api, 'add:topic', { open: false, spotlight: true }); FW.topicForm?.(); });
    }
    if (!accounts.length) {
      const id = hasNode('add:channel') ? 'add:channel' : null;
      return step(id, 'accent', 'target', 'Підключіть канал',
        'Додайте канал або телефон, куди публікуватимуться готові відео.', 'Додати канал',
        () => { if (id) focusTarget(api, id, { open: false, spotlight: true }); FW.accountForm?.(); });
    }

    // 3. Human review queue (QC review buffer, storyboard drafts, manual outbox).
    const review = variants.filter(v => v.status === 'REVIEW_BUFFER');
    if (review.length) {
      return step('qc', 'warn', 'quality', 'Перевірте відео',
        count(review.length, 'відео чекає', 'відео чекають', 'відео чекають') + ' на схвалення перед публікацією.', 'Переглянути', go('qc'));
    }
    const drafts = variants.filter(v => v.storyboard_hold);
    if (drafts.length) {
      return step('script', 'accent', 'script', 'Чернетки сценарію',
        count(drafts.length, 'чернетка чекає', 'чернетки чекають', 'чернеток чекають') + ' підтвердження для озвучки.', 'Переглянути', go('script'));
    }
    const exported = pubs.filter(p => p.status === 'EXPORTED');
    if (exported.length) {
      return step('outbox', 'warn', 'inbox', 'Пакети готові',
        count(exported.length, 'пакет готовий', 'пакети готові', 'пакетів готові') + ' для ручної публікації.', 'Переглянути', go('outbox'));
    }

    // 4. Active running pipeline stage.
    const live = activity.find(a => ['scout', 'script', 'voice', 'render', 'qc', 'import'].includes(a.key)) || activity[0];
    if (live) {
      const stageName = FW.STAGES?.[live.key];
      const detail = [safeText(live.subject), safeText(live.label), live.pct != null ? Math.round(live.pct) + '%' : ''].filter(Boolean).join(' · ');
      return step(live.key, 'flow', 'compass', clipWords(stageName ? stageName + ' у роботі' : 'Етап у роботі', 4),
        detail || 'Конвеєр виконує поточне завдання.', 'Спостерігати', go(live.key));
    }

    // 5. Topics/sources ready, idle autopilot.
    const pilotOn = FW.pilotOn ? FW.pilotOn() : Boolean(D.autopilot?.online && D.autopilot?.enabled);
    if (!pilotOn) {
      const shotsClean = FW.sum ? FW.sum(topics, 'shots_clean') : 0;
      const needShots = topics.length > 0 && shotsClean < 4 && !donors.length;
      const targetId = needShots ? 'scout' : 'script';
      return step(targetId, 'accent', 'compass', needShots ? 'Потрібні кадри' : 'Автопілот на паузі',
        needShots ? 'Запустіть пошук кадрів для теми, щоб генерувати сценарії.' : 'Теми та канали готові. Перевірте план або увімкніть цикл.',
        needShots ? 'Перевірити кадри' : 'Перевірити план', go(targetId));
    }

    // 6. Healthy autonomous cruise.
    const readyCount = variants.filter(v => v.status === 'READY').length;
    const schedCount = pubs.filter(p => p.status === 'SCHEDULED').length;
    const pubCount = pubs.filter(p => p.status === 'PUBLISHED').length;
    const summary = [
      readyCount && count(readyCount, 'готове', 'готові', 'готових'),
      schedCount && count(schedCount, 'у плані', 'у плані', 'у плані'),
      pubCount && count(pubCount, 'опубліковано', 'опубліковано', 'опубліковано'),
    ].filter(Boolean).join(' · ');
    return step('analytics', 'ok', 'compass', 'Усе працює штатно',
      summary || 'Автопілот і канали працюють без затримок.', 'Аналітика', go('analytics'));
  }

  function setCollapsed(next) {
    collapsed = Boolean(next);
    writeFlag(COMPASS_KEY, collapsed);
    if (lastHost) render(lastHost, lastApi);
  }

  function render(hostEl, api = null) {
    if (!hostEl) return;
    lastHost = hostEl;
    lastApi = api;
    syncCanvasAttrs();
    const step = detectStep(api);
    const key = JSON.stringify([collapsed, step.tone, step.nodeId, step.title, step.hint, step.cta]);
    if (hostEl._guideKey === key && hostEl.childElementCount > 0) return;
    hostEl._guideKey = key;

    if (collapsed) {
      const dot = (step.tone === 'bad' || step.tone === 'warn') ? el('i', { class: 'dot ' + step.tone }) : null;
      hostEl.replaceChildren(btn([dot, el('span', {}, 'Компас')], () => setCollapsed(false), 'compass', 'compass-pill', {
        title: 'Розгорнути компас наступного кроку', 'aria-label': 'Компас',
      }));
      return;
    }

    const ctaStyle = step.tone === 'ok' ? 'compass-cta small' : 'compass-cta small primary';
    hostEl.replaceChildren(el('section', { class: 'compass', 'data-tone': step.tone, 'aria-label': 'Компас наступного кроку' },
      el('span', { class: 'compass-icon', 'aria-hidden': 'true' }, icon(step.icon, 16)),
      box('compass-body',
        el('strong', { class: 'compass-title ellipsis', title: step.title }, step.title),
        el('p', { class: 'compass-hint ellipsis', title: step.hint }, step.hint)),
      box('compass-actions',
        btn(step.cta, () => step.run(), null, ctaStyle),
        FW.ib('Згорнути компас', 'down', () => setCollapsed(true), 'small compass-collapse'))));
  }

  function ensureTooltip() {
    if (tooltipEl?.isConnected) return tooltipEl;
    tooltipEl = el('div', { class: 'canvas-tooltip', role: 'tooltip', hidden: true });
    document.body.append(tooltipEl);
    return tooltipEl;
  }

  function hideTooltip() {
    clearTimeout(hoverTimer);
    hoverTimer = 0;
    pendingTarget = null;
    activeTarget = null;
    if (!tooltipEl) return;
    tooltipEl.classList.remove('visible');
    tooltipEl.hidden = true;
  }

  function resolveTip(target, getStateFn) {
    if (target.dataset.hint) {
      const name = target.getAttribute('aria-label') || target.title || '';
      return { title: name && name !== target.dataset.hint ? name : '', text: safeText(target.dataset.hint) };
    }
    const id = target.dataset.node;
    if (!id) return null;
    const state = typeof getStateFn === 'function' ? getStateFn() : null;
    const node = state?.graph?.nodes?.find(n => n.id === id) || FW.canvas?.node?.(id) || target.info;
    const base = NODE_TIPS[id] || PREFIX_TIPS[id.split(':')[0]];
    if (!base) return null;
    const title = node?.title ? safeText(node.title) : base[0];
    const status = node?.live ? safeText(node.live.label) : node?.trouble?.items?.[0] ? safeText(node.trouble.items[0].short) : node?.state;
    return { title, text: status ? `${base[1]} · ${status}` : base[1] };
  }

  function showFor(target, getStateFn) {
    if (!hintsOn || !target?.isConnected || target.classList.contains('dragging')) return;
    const info = resolveTip(target, getStateFn);
    if (!info) return;
    const tip = ensureTooltip();
    tip.replaceChildren(...[
      info.title && el('span', { class: 'canvas-tooltip-title' }, info.title),
      info.title && el('span', { class: 'canvas-tooltip-sep', 'aria-hidden': 'true' }, '·'),
      el('span', { class: 'canvas-tooltip-text' }, info.text),
    ].filter(Boolean));
    tip.hidden = false;
    const rect = target.getBoundingClientRect();
    const tipRect = tip.getBoundingClientRect();
    const x = Math.max(8, Math.min(window.innerWidth - tipRect.width - 8, rect.left + (rect.width - tipRect.width) / 2));
    const above = rect.top - tipRect.height - 10;
    const y = above >= 64 ? above : Math.min(window.innerHeight - tipRect.height - 8, rect.bottom + 10);
    tip.style.transform = `translate3d(${Math.round(x)}px, ${Math.round(y)}px, 0)`;
    tip.classList.add('visible');
    activeTarget = target;
  }

  function bindHoverScope(elScope, selector, getStateMap) {
    // A pressed card is being opened or dragged: its hint stays away until the pointer leaves it.
    let pressed = null;
    const keyOf = target => target?.dataset.node || target?.dataset.hint || null;
    const cancel = e => {
      pressed = keyOf(e.target.closest(selector));
      hideTooltip();
    };
    elScope.addEventListener('pointerover', e => {
      if (!hintsOn || e.pointerType === 'touch' || e.target.closest('.node-gear')) return;
      const target = e.target.closest(selector);
      if (!target || target.classList.contains('dragging')) return;
      if (keyOf(target) === pressed) return;
      pressed = null;
      if (target === pendingTarget || target === activeTarget) return;
      hideTooltip();
      pendingTarget = target;
      hoverTimer = setTimeout(() => {
        hoverTimer = 0;
        if (pendingTarget === target) showFor(target, getStateMap.get(elScope));
      }, HOVER_DELAY);
    });
    elScope.addEventListener('pointerout', e => {
      const current = activeTarget || pendingTarget;
      if (!current || (e.relatedTarget && current.contains(e.relatedTarget))) return;
      hideTooltip();
    });
    elScope.addEventListener('pointerdown', cancel, { passive: true });
    elScope.addEventListener('wheel', hideTooltip, { passive: true });
  }

  function attachNodeTooltips(canvasViewportEl, getStateFn) {
    if (!canvasViewportEl) return;
    syncCanvasAttrs();
    const hadViewport = viewports.has(canvasViewportEl);
    viewports.set(canvasViewportEl, getStateFn);
    if (!hadViewport) bindHoverScope(canvasViewportEl, '.node[data-node]', viewports);

    const scope = canvasViewportEl.parentElement;
    if (scope) {
      const hadScope = scopes.has(scope);
      scopes.set(scope, getStateFn);
      if (!hadScope) bindHoverScope(scope, '.canvas-controls button[data-hint]', scopes);
    }
  }

  function setHints(next) {
    hintsOn = Boolean(next);
    writeFlag(HINTS_KEY, hintsOn);
    syncCanvasAttrs();
    if (!hintsOn) hideTooltip();
    return hintsOn;
  }

  FW.guide = {
    hintsEnabled: () => (hintsOn = readFlag(HINTS_KEY, hintsOn)),
    setHints,
    toggleHints: () => setHints(!FW.guide.hintsEnabled()),
    render,
    attachNodeTooltips,
    destroy() {
      hideTooltip();
      clearTimeout(spotTimer);
      spotTimer = 0;
      for (const node of document.querySelectorAll('.node.guide-focus')) node.classList.remove('guide-focus');
      tooltipEl?.remove();
      tooltipEl = null;
      lastHost = null;
      lastApi = null;
    },
  };
})();
