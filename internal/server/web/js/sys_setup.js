'use strict';
// «Встановлення»: from a check of the PC to a farm that can make a video. Only an installed copy has this tab.
(() => {
  const { el, box, btn, small, num, icon, data: D, sys } = FW;
  const PHASE = { wait: 'Чекає', download: 'Завантажуємо', unpack: 'Розпаковуємо', check: 'Пробний запуск', ready: 'Готово', failed: 'Не вдалося' };
  const STATE = { absent: ['', 'Не встановлено'], ready: ['ok', 'Готово'], outdated: ['warn', 'Є новіша версія'], broken: ['bad', 'Пошкоджено'] };
  const ENCODER = { h264_nvenc: 'Відеокарта NVIDIA', h264_amf: 'Відеокарта AMD', h264_qsv: 'Графіка Intel', libx264: 'Процесор' };
  const picked = new Set(['voice-uk']); // voices to install, the choice lives until the window is closed
  let agreed = false, plan = null, asked = '', timer = 0;

  const view = () => D.setup || { parts: [], pc: [], encoders: [] };
  const running = () => Boolean(view().job?.running);
  // What the main button installs: the base that is not ready and the chosen voices.
  const wanted = () => view().parts.filter(p => p.condition !== 'ready' && (p.required || picked.has(p.id))).map(p => p.id);

  async function sync() {
    clearTimeout(timer);
    const before = view().complete;
    try { await FW.load('setup'); } catch { /* the next round asks again */ }
    if (before === false && view().complete) FW.diagnose(); // the programs are here now, the old answers are wrong
    await count();
    FW.emit('health');
    const v = view(), busy = running() || v.testing || v.verifying;
    if (busy && document.querySelector('.setup-page')) timer = setTimeout(sync, 700);
  }
  async function count() {
    const ids = wanted(), key = ids.join() + view().parts.map(p => p.kept).join();
    if (running() || key === asked) return;
    asked = key;
    plan = null;
    if (ids.length) try { plan = await FW.send('setup/plan', { ids }); } catch (error) { asked = ''; FW.toast(FW.errorText(error), 'bad'); }
  }
  async function order(path, body, message) {
    await FW.send('setup/' + path, body, message);
    await sync();
  }
  const install = (ids, repair = false) => order('install', { ids, repair, accepted: true, release: view().release });

  // ---------- the head: one state and one next step ----------
  function head() {
    const glyph = box('sys-health-icon'), title = el('h2', { role: 'status' }), note = small(''), bar = el('progress', { 'aria-label': 'Хід встановлення', hidden: true });
    const actions = box('row'), more = box('stack setup-choice');
    const node = el('section', { class: 'sys-card sys-health', 'data-key': 'setup', tabindex: -1 }, box('sys-health-head', glyph, box('grow', title, note), actions), bar, more);
    const say = () => {
      const v = view(), job = v.job || {};
      if (v.error) return ['alert', 'bad', 'Перелік компонентів не підтверджено', sys.plain(v.error)];
      if (job.running) {
        const id = job.order.find(x => !['ready', 'wait'].includes(job.phases[x])) || job.order[0];
        const part = v.parts.find(p => p.id === id);
        return ['download', '', `${PHASE[job.phases[id]] || PHASE.wait}: ${part?.title || ''}`, `${job.order.indexOf(id) + 1} з ${job.order.length} · ${sys.bytes(job.done)} з ${sys.bytes(job.total)}`];
      }
      const broken = v.parts.filter(p => p.condition === 'broken');
      if (job.error) return ['alert', 'bad', 'Встановлення не завершено', sys.plain(job.error)];
      if (broken.length) return ['alert', 'bad', 'Потрібен ремонт', broken.map(p => p.title).join(', ')];
      if (v.complete) return ['good', 'ok', 'Програма готова робити відео', v.verified_at ? 'Файли звірено ' + FW.when(v.verified_at) : 'Після встановлення монтаж працює без інтернету'];
      if (job.canceled) return ['pause', 'warn', 'Встановлення зупинено', 'Завантажене збережено, продовжимо з того самого місця'];
      return ['download', '', 'Встановіть компоненти', 'Програма завантажить їх з офіційних джерел і перевірить кожен файл'];
    };
    node.paint = () => {
      const v = view(), [name, tone, text, hint] = say(), ids = wanted(), kept = v.parts.some(p => p.kept > 0);
      node.dataset.state = running() ? 'busy' : tone;
      sys.keep(glyph, name + tone, () => el('span', { class: tone }, icon(name, 28)));
      if (title.textContent !== text) title.textContent = text;
      if (note.textContent !== hint) note.textContent = hint;
      bar.hidden = !running();
      if (running()) { bar.max = v.job.total; bar.value = v.job.done; }
      sys.keep(actions, [running(), v.error, v.verifying, ids.length, v.parts.length], () => v.error ? [] : running()
        ? [btn('Зупинити', () => order('cancel', {}), 'pause')]
        : [btn(v.verifying ? 'Звіряємо файли' : 'Звірити файли', () => order('verify', { id: '' }), 'refresh', '', { why: v.verifying ? 'Звіряння вже триває' : v.parts.every(p => p.condition === 'absent') && 'Ще нічого не встановлено' })]);
      more.hidden = running() || Boolean(v.error) || !ids.length;
      sys.keep(more, [more.hidden, ids, plan, kept], () => more.hidden ? [] : choice(ids, kept));
    };
    return node;
  }

  function choice(ids, kept) {
    const v = view(), chosen = v.parts.filter(p => ids.includes(p.id));
    const terms = [...new Set(chosen.map(p => p.license))].length;
    const all = state => chosen.every(p => p.condition === state);
    const go = FW.primary((all('broken') ? 'Полагодити' : all('outdated') ? 'Оновити' : kept ? 'Продовжити' : 'Встановити') + (plan ? ' · ' + sys.bytes(plan.download) : ''), () => install(ids), 'download');
    const box_ = FW.check('agree', `Погоджуюся з умовами компонентів (ліцензій: ${num(terms)}), їх показано нижче`, agreed);
    const input = box_.querySelector('input');
    const allow = () => { agreed = input.checked; FW.off(go, !plan ? 'Рахуємо розмір' : !plan.fits ? 'На диску мало місця' : agreed ? '' : 'Спершу погодьтеся з умовами компонентів'); };
    input.onchange = allow;
    allow();
    const lacks = !v.parts.some(p => p.language && (p.condition === 'ready' || picked.has(p.id)));
    return [plan && !plan.fits && FW.callout(`Мало місця: потрібно ${sys.bytes(plan.need + 2 ** 30)}, вільно ${sys.bytes(plan.free)}`, 'bad'),
      lacks && FW.callout('Виберіть хоча б один голос, без нього ролик не озвучити', 'warn'),
      box_, box('row', go, plan && small(`На диску ще ${sys.bytes(plan.need)} · вільно ${sys.bytes(plan.free)}`))].filter(Boolean);
  }

  // ---------- this PC ----------
  function computer() {
    const lines = box('lines'), test = btn('Перевірити кодування', () => order('encoders', {}), 'play', 'small');
    const panel = FW.panel({ title: 'Цей комп’ютер', actions: [test] }, lines);
    panel.dataset.key = 'pc';
    const mark = level => el('i', { class: 'dot ' + ({ ok: 'ok', warn: 'warn', bad: 'bad' }[level] || '') });
    panel.paint = () => {
      const v = view();
      test.hidden = !v.managed; // a checkout keeps the programs of its developer
      FW.off(test, v.testing ? 'Кодування вже перевіряється' : running() ? 'Зачекайте, доки встановляться компоненти' : '');
      const text = v.testing ? 'Кодуємо пробне відео' : 'Перевірити кодування';
      if (test.lastChild.textContent !== text) test.lastChild.textContent = text;
      sys.keep(lines, [v.pc, v.encoders, v.recommended], () => [
        ...v.pc.map(r => FW.line(mark(r.level), r.title, r.note, el('span', { class: 'setup-fact' }, r.value))),
        ...v.encoders.map(t => FW.line(mark(t.ok ? 'ok' : ''), 'Кодування · ' + (ENCODER[t.encoder] || t.encoder),
          t.ok ? t.encoder === v.recommended ? 'Рекомендований режим, програма вибере його сама' : 'Працює, буде запасним' : sys.plain(t.reason),
          el('span', { class: 'setup-fact' }, t.ok ? num(t.ms / 1000) + ' с на секунду відео' : 'Недоступно')))]);
    };
    return panel;
  }

  // ---------- components with their terms ----------
  function part(p) {
    const job = view().job, phase = running() && job.phases[p.id];
    const [tone, text] = phase ? [phase === 'ready' ? 'ok' : '', PHASE[phase]] : STATE[p.condition];
    const size = sys.bytes(p.download_bytes) + ' завантажити · ' + sys.bytes(p.unpacked_bytes) + ' на диску';
    const ask = async () => {
      if (await FW.confirm(`${p.condition === 'ready' ? 'Перевстановити' : 'Полагодити'} «${p.title}»?`, `Програма знову завантажить ${sys.bytes(p.download_bytes)}, перевірить і замінить лише цей компонент. Ваші проєкти не зміняться.`, 'Замінити')) await install([p.id], true);
    };
    const action = running() || p.condition === 'absent' ? null : p.condition === 'ready' ? btn('Перевстановити', ask, null, 'small ghost', { 'aria-label': 'Перевстановити: ' + p.title })
      : btn(p.condition === 'broken' ? 'Полагодити' : 'Оновити', ask, null, 'small', { 'aria-label': 'Полагодити: ' + p.title });
    const pick = p.language && p.condition === 'absent' && !running() ? FW.check('voice', p.title, picked.has(p.id)) : el('strong', {}, p.title);
    pick.querySelector?.('input')?.addEventListener('change', e => {
      picked[e.target.checked ? 'add' : 'delete'](p.id);
      agreed = false; // reset consent whenever component selection changes (UX2.3)
      count().then(() => FW.emit('health'));
    });
    return el('article', { class: 'line setup-part', 'data-key': p.id, 'data-condition': p.condition },
      box('grow', pick, small([p.purpose, size, p.kept > 0 && 'уже завантажено ' + sys.bytes(p.kept)].filter(Boolean).join(' · ')),
        p.condition !== 'ready' && p.condition !== 'absent' && p.detail && el('small', { class: 'bad-text' }, FW.human(p.detail)),
        p.notice && small(p.notice), box('row setup-terms', FW.link(p.license_url, p.license), FW.link(p.source_url, 'Джерело'))),
      box('row', FW.pill(text, tone), action));
  }
  function parts(title, note, test) {
    const lines = box('lines'), panel = FW.panel({ title, note }, lines);
    panel.paint = () => {
      const list = view().parts.filter(test);
      panel.hidden = !list.length;
      sys.keep(lines, [list, running() && view().job.phases, list.map(p => picked.has(p.id))], () => list.map(part));
    };
    return panel;
  }

  // The wizard of the first video shows the same cards on its own page.
  const installation = () => [head(), parts('Основа', 'Потрібна для кожного відео', p => p.required), parts('Голоси', 'Виберіть мови своїх каналів', p => p.language)];
  FW.setupKit = { computer, install: installation, follow: () => setTimeout(sync) };

  sys.tabs.setup = { render() {
    const [top, ...rest] = installation(), cards = [top, computer(), ...rest];
    const body = box('system-page setup-page', cards);
    body.paint = () => cards.forEach(card => card.paint());
    setTimeout(sync);
    return { body };
  } };

  // A copy that cannot make a video yet opens here; returning simple-mode buyers land in «Мої відео» instead of an empty Schema (F01/F08).
  document.addEventListener('DOMContentLoaded', async () => {
    try { await FW.load('setup first-run brands'); } catch { return; }
    if (!view().managed || !['', '#canvas'].includes(location.hash)) return;
    if (FW.firstRunOpens(D['first-run'])) FW.go('videos/start');
    else if (!view().complete) FW.go('system/setup');
    else if (D['first-run']?.done && FW.uxMode?.isSimple()) FW.go('videos');
  });
})();
