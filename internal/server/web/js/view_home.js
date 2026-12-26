'use strict';
// The home page: ask for a topic, press one button, watch the progress, approve the result.
// Every block reads real rows. A block with nothing to say is not drawn.
(() => {
  const { el, box, btn, icon, data: D } = FW;
  const KEYS = 'topics brands accounts variants publications';
  // The phone scan is slow, so the page never waits for these: the help list fills in when they arrive.
  const EXTRA = ['analytics', 'feeds', 'channels', 'sources', 'clips', 'devices', 'info', 'maintenance'];
  const STEPS = [['scout', 'Кадри'], ['script', 'Текст'], ['voice', 'Голос'], ['render', 'Монтаж'], ['qc', 'Перевірка']];
  const STATE = { review: 'Чекає вашого рішення', ready: 'Готове', queued: 'У розкладі', live: 'Опубліковане', problem: 'Потрібна допомога' };
  const ORDER = ['review', 'ready', 'queued', 'live', 'problem'];
  // The canvas says it in two words because the card is small. Here is the room for a sentence.
  const PLAIN = {
    'Брак': 'Відео не пройшло перевірку', 'Збій': 'Відео не вдалося зробити', 'Зупинено': 'Не вдалося знайти кадри',
    'Перевірте пост': 'Перевірте, чи вийшло відео', 'Пост не вийшов': 'Відео не опублікувалося', 'Потрібен вхід': 'Увійдіть у канал ще раз',
    'Пауза захисту': 'Канал на паузі через малі перегляди', 'Недоступна': 'Стрічка новин не відповідає', 'Недоступний': 'Канал-джерело не відповідає',
    'Перегрів': 'Телефон перегрівся', 'Розряджено': 'Телефон розрядився', 'Не на зв’язку': 'Телефон не підключено', 'Немає метрик': 'Не вдалося отримати перегляди'
  };
  const SHOWN = 5; // ready topics before «Ще»
  let draft = { query: '', brand: '' };

  const part = (title, link, ...body) => el('section', { class: 'home-part' }, el('header', {}, el('h2', {}, title), link), body);
  const same = (a, b) => a.trim().toLowerCase() === b.trim().toLowerCase();
  const ownTopics = () => (D.topics?.topics || []).filter(t => FW.inBrand(t.brand_id));
  const make = topic => FW.act('topics/' + encodeURIComponent(topic.id) + '/make', {}, 'Відео вже робиться');
  const wizard = id => FW.go('home/' + id);

  // ---------- the question ----------
  function ask(brands) {
    const topics = ownTopics();
    const chosen = brands.find(b => b.id === draft.brand) || brands[0];
    const input = el('input', { id: 'home-query', name: 'query', maxlength: 120, required: true, autocomplete: 'off', placeholder: 'Наприклад: GTA 6', value: draft.query });
    const brand = brands.length > 1 ? FW.select('brand_id', brands.map(b => [b.id, b.name]), chosen.id, { 'aria-label': 'Для якого бренду' }) : null;
    const brandId = () => brand?.value || chosen.id;
    const chips = topics.map((t, i) => {
      const still = D.topics.thumbnails?.[t.id]?.[0];
      return el('button', { type: 'button', class: 'home-topic', 'data-topic': t.id, hidden: i >= SHOWN, onclick: () => {
        input.value = t.query;
        if (brand) { brand.value = t.brand_id; brand.dispatchEvent(new Event('change', { bubbles: true })); }
        mark();
        input.focus();
      } }, still ? el('img', { src: still, alt: '', onerror: e => e.currentTarget.replaceWith(icon('film', 16)) }) : icon('film', 16), el('span', { class: 'ellipsis' }, t.query));
    });
    const rest = chips.length - SHOWN;
    const more = rest > 0 && el('button', { type: 'button', class: 'home-topic home-topics-more', onclick: () => {
      chips.forEach(chip => { chip.hidden = false; });
      chips[SHOWN].focus();
      more.remove();
    } }, 'Ще ' + rest);
    const mark = () => {
      draft = { query: input.value, brand: brandId() };
      chips.forEach((chip, i) => chip.setAttribute('aria-pressed', String(same(topics[i].query, input.value) && topics[i].brand_id === brandId())));
    };
    const go = el('button', { type: 'submit', class: 'btn primary home-go' }, 'Зробити відео');
    const auto = el('button', { type: 'submit', class: 'btn ghost home-auto' }, 'Зробити без моєї участі');
    const form = el('form', { class: 'home-make' },
      el('img', { class: 'home-host', src: '/media/mascot/bolt', alt: '', onerror: e => e.currentTarget.remove() }),
      el('label', { for: 'home-query' }, 'Про що зробити відео?'),
      box('home-ask', input, brand, go),
      box('home-under', el('p', { class: 'home-note' }), auto),
      chips.length > 0 && box('home-topics', el('span', {}, 'Або візьміть готову тему:'), chips, more));
    form.addEventListener('submit', e => {
      e.preventDefault();
      const alone = e.submitter === auto;
      FW.busy(alone ? auto : go, async () => {
        const query = input.value.trim();
        if (!query) return;
        const topic = (D.topics?.topics || []).find(t => t.brand_id === brandId() && same(t.query, query)) ||
          await FW.send('topics', { brand_id: brandId(), query, modifiers: D.topics?.default_modifiers || [] });
        input.blur();
        draft = { query: '', brand: brandId() };
        await (alone ? make : FW.startVideo)(topic);
      });
    });
    input.addEventListener('input', mark);
    brand?.addEventListener('change', mark);
    mark();
    guard(form);
    FW.enhanceSelects?.(form);
    return form;
  }

  // One job at a time: the button waits together with the server.
  function guard(form) {
    if (!form) return;
    const busy = Boolean(FW.run?.running);
    form.querySelectorAll('[type=submit]').forEach(b => { if (!b.hasAttribute('aria-busy')) b.disabled = busy; });
    form.querySelector('.home-note').textContent = busy ? 'Програма зараз працює. Наступне відео можна почати, щойно вона закінчить.'
      : 'Програма знайде кадри й напише текст. Ви перевірите його та виберете голос.';
  }

  // ---------- what is being made ----------
  const now = box('home-now');
  function drawNow() {
    const run = FW.run;
    const video = /^(Make|Generate|Scout|Draft)/.test(run?.kind || '');
    const query = /«(.+)»/.exec(run?.kind || '')?.[1] || '';
    const topic = video && ownTopics().find(t => same(t.query, query)), text = /^Draft/.test(run?.kind || '');
    const edited = /^Кадрівка (var_\S+)$/.exec(run?.kind || '')?.[1];
    const open = text ? topic?.id : edited;
    now.replaceChildren();
    if (run?.running) {
      const at = FW.activity().find(a => STEPS.some(([key]) => key === a.key));
      const step = STEPS.findIndex(([key]) => key === at?.key);
      now.append(part('Зараз робиться', open && el('a', { class: 'text-link', href: '#home/' + open }, 'Відкрити'),
        el('p', { role: 'status' }, [video ? 'Відео «' + query + '»' : FW.job(run), at?.pct != null && Math.round(at.pct) + '%'].filter(Boolean).join(' · ')),
        step >= 0 && el('ol', { class: 'home-steps' }, STEPS.map(([, label], i) => el('li', { 'data-state': i < step ? 'done' : i === step ? 'now' : 'next' }, label)))));
    } else if (run?.error && video) {
      now.append(part(text ? 'Текст не вийшов' : 'Відео не вийшло', null, box('home-list', FW.line(FW.el('span', { class: 'home-num' }, '!'), 'Тема «' + query + '»', FW.errorText(run.error),
        topic && btn('Спробувати ще раз', () => (text ? FW.startVideo : make)(topic), 'refresh')))));
    }
    now.hidden = !now.childElementCount;
    guard(FW.by('view-home').querySelector('.home-make'));
  }

  // ---------- what waits for a person ----------
  function attention() {
    const list = FW.issues();
    if (!list.length) return null;
    const row = issue => {
      const mark = icon('alert', 20);
      mark.classList.add(issue.tone);
      return FW.line(mark, PLAIN[issue.short] || issue.short, [issue.subject, issue.detail].filter(Boolean).join(' · '),
        btn(issue.action, () => (issue.run ? issue.run() : issue.node ? FW.openNode(issue.node) : FW.openSystemTab())));
    };
    return part('Потрібна ваша допомога', null, box('home-list', FW.lines(list.slice(0, 3).map(row))),
      list.length > 3 && FW.detail('Ще ' + (list.length - 3), FW.lines(list.slice(3).map(row))));
  }

  // ---------- scripts that wait for their author ----------
  function drafts() {
    const list = FW.newest((D.variants || []).filter(v => FW.inBrand(v.brand_id) && FW.isDraft(v))).slice(0, 4);
    return list.length ? part('Незавершені відео', null, box('home-list', FW.lines(list.map(v =>
      FW.line(icon('edit', 20), FW.videoName(v), 'Текст готовий, залишилося вибрати голос', btn('Продовжити', () => wizard(v.id))))))) : null;
  }

  // ---------- finished videos ----------
  function videos() {
    const posts = FW.deliveries(D.publications);
    const items = FW.newest((D.variants || []).filter(v => v.has_video && FW.inBrand(v.brand_id)))
      .map(v => ({ v, group: FW.videoGroup(v, posts.get(v.id) || []) })).filter(x => STATE[x.group])
      .sort((a, b) => ORDER.indexOf(a.group) - ORDER.indexOf(b.group)).slice(0, 5);
    if (!items.length) return null;
    const card = ({ v, group }) => {
      const title = FW.videoName(v);
      return el('article', { class: 'home-video', 'data-video': v.id },
        el('button', { type: 'button', class: 'thumb', 'aria-label': 'Дивитися: ' + title, onclick: () => FW.previewVideoModal(v) },
          FW.videoThumb(v, posts.get(v.id), title), el('span', { class: 'play-mark' }, icon('play', 44))),
        box('home-video-text', el('strong', { class: 'ellipsis', title }, title), el('small', {}, STATE[group])),
        group === 'review' ? FW.btn('Схвалити', () => FW.approve(v), 'check')
          : group === 'problem' ? FW.btn('Що сталося?', () => FW.studio(v.id, posts.get(v.id)?.[0]?.id)) : null);
    };
    return part('Ваші відео', el('a', { class: 'text-link', href: '#videos' }, 'Усі відео'), box('home-videos', items.map(card)));
  }
  function results() {
    // The days carry running totals, so a week is the difference of two of them.
    const days = D.analytics?.days || [];
    const week = FW.brand ? 0 : (Number(days.at(-1)?.views) || 0) - (Number(days.at(-8)?.views) || 0);
    const made = (D.variants || []).filter(v => v.has_video && FW.inBrand(v.brand_id)).length;
    const posts = FW.ofBrand(D.publications || []), planned = posts.filter(p => ['SCHEDULED', 'EXPORTED', 'PUBLISHING'].includes(p.status)).length;
    const tiles = [[made, 'Зроблено відео', 'videos'], [planned, 'Чекають виходу', 'videos/calendar'], [week, 'Переглядів за тиждень', 'analytics']].filter(([n]) => n > 0);
    return tiles.length > 1 ? part('Як ідуть справи', null, box('home-stats', tiles.map(([n, label, route]) =>
      el('a', { class: 'home-stat', href: '#' + route }, el('strong', {}, FW.num(n)), el('span', {}, label))))) : null;
  }

  // ---------- first steps ----------
  function start(brands) {
    const steps = [
      ['Створіть бренд', 'Ім’я, мова та голос ваших відео', brands.length > 0, 'Створити бренд', () => FW.brandForm(() => FW.refresh())],
      ['Зробіть перше відео', brands.length ? 'Напишіть тему у полі вгорі' : 'Потрібна лише тема, решту зробить програма', (D.variants || []).some(v => v.has_video)],
      ['Підключіть канал', 'Туди виходитимуть готові відео', (D.accounts || []).length > 0, 'Додати канал', () => FW.accountForm(() => FW.refresh())]
    ];
    if (steps.every(s => s[2])) return null;
    const next = steps.findIndex(s => !s[2]);
    return part('Перші кроки', null, box('home-list', FW.lines(steps.map(([title, note, done, action, run], i) =>
      FW.line(el('span', { class: 'home-num' + (done ? ' done' : '') }, done ? icon('check', 16) : String(i + 1)), title, note,
        !done && run && (i === 0 || brands.length > 0) && btn(action, run, null, i === next && i === 0 ? 'primary' : ''))))));
  }

  FW.views.home = async sub => {
    if (sub) return FW.createPage(sub);
    const extra = Promise.all(EXTRA.map(key => FW.load(key).catch(() => {})));
    await FW.load(KEYS);
    const help = box('home-late'), week = box('home-late');
    const late = () => {
      for (const [host, block] of [[help, attention()], [week, results()]]) {
        host.replaceChildren(...(block ? [block] : []));
        host.hidden = !block;
      }
    };
    late();
    extra.then(() => help.isConnected && late());
    const brands = (D.brands || []).filter(b => b.status === 'ACTIVE' && FW.inBrand(b.id));
    drawNow();
    return { body: box('home', brands.length > 0 && ask(brands), now, start(D.brands || []), drafts(), help, videos(), week) };
  };
  let timer = 0;
  const live = () => {
    if (timer || FW.mode !== 'home') return;
    timer = setTimeout(() => { timer = 0; if (FW.mode === 'home') drawNow(); }, 200);
  };
  FW.on('event', live);
  FW.on('run', live);
})();
