'use strict';
// Updates of an installed copy: a signed ready version is checked, tried on a copy of the farm and only then switched to.
(() => {
  const { el, box, btn, small, num, data: D, sys } = FW;
  const STEP = { check: 'Перевіряємо адресу оновлень', download: 'Завантажуємо', unpack: 'Перевіряємо файли', trial: 'Пробуємо версію на копії ферми' };
  let timer = 0, agreed = false, asked = 0, leaving = false;

  const view = () => D.updates || {};
  const busy = () => Boolean(view().status?.step || view().pause?.on);
  const desk = () => FW.desktop?.available?.() ? FW.desktop : null;

  function take(next) {
    D.updates = next;
    FW.emit('desktop');
    follow();
  }
  async function sync() {
    asked = Date.now();
    try { take(await FW.get('updates')); } catch { if (busy()) follow(); }
  }
  const post = async (step, body = {}, message) => take(await FW.send('updates/' + step, body, message));

  // The work goes on when the person opens another tab, so the page follows it from anywhere.
  function follow() {
    clearTimeout(timer);
    if (!busy()) return;
    if (view().pause.armed && !leaving && desk()) leave(); // a page in a browser only watches
    timer = setTimeout(sync, 700);
  }
  // The farm is calm: the window stops the core and gives way to the switch.
  async function leave() {
    leaving = true;
    try {
      await desk().invoke('install_update');
    } catch (error) {
      FW.toast(FW.errorText(error), 'bad');
      await post('resume').catch(() => {});
      leaving = false;
    }
  }

  async function choose(file) {
    if (!file) return;
    const response = await fetch('/api/updates/file', { method: 'POST', headers: { 'X-Factory-UI': '1' }, body: file });
    const reply = await response.json().catch(() => null);
    if (!response.ok) throw Error(reply?.error || 'Файл не прочитано');
    take(reply);
    FW.toast('Файл перевірено');
  }
  async function install() {
    const p = view().prepared;
    const text = 'Ферма спершу завершить розпочате. Потім програма зробить копію бази, закриється й відкриється у новій версії. Якщо та не запрацює, попередня повернеться сама.';
    if (await FW.confirm((p.kind === 'back' ? 'Повернути версію ' : 'Встановити версію ') + p.version + '?', text, p.kind === 'back' ? 'Повернути' : 'Встановити')) await post('pause');
  }
  async function back() {
    const text = 'Бренди, канали й розклад залишаться такими, як зараз. Програма спершу перевірить попередню версію на копії ферми.';
    if (await FW.confirm('Повернути версію ' + view().previous + '?', text, 'Перевірити')) await post('back');
  }

  const list = items => el('ul', { class: 'update-changes' }, (items || []).map(text => el('li', {}, text)));

  // What the person sees: [tone, badge, title, note].
  function say(v) {
    const s = v.status || {}, p = v.prepared;
    if (v.pause?.armed || leaving) return ['blue', 'Встановлюємо', 'Програма зараз закриється', 'Вона відкриється сама, це триває кілька хвилин'];
    if (v.pause?.on) return ['blue', 'Чекаємо', 'Ферма завершує розпочате', v.pause.waits ? 'Зараз триває: ' + v.pause.waits : 'Нові роботи не починаються'];
    if (s.step) return ['blue', 'Триває', STEP[s.step], s.step === 'download' && s.total ? sys.bytes(s.done) + ' з ' + sys.bytes(s.total) : 'Ферма працює як завжди'];
    if (p) return ['ok', 'Готово', (p.kind === 'back' ? 'Можна повернути версію ' : 'Можна встановити версію ') + p.version, 'Вона вже відкрила копію вашої ферми й прочитала всі бренди'];
    if (v.offer) return ['warn', 'Є оновлення', 'Доступна версія ' + v.offer.version, 'Випущено ' + v.offer.released];
    if (!v.online) return ['', '', 'Версія ' + (v.installed || '—'), 'Оновлення встановлюються з файла, який дає продавець'];
    return ['ok', 'Актуально', 'Версія ' + (v.installed || '—'), s.checked_at ? 'Перевірено ' + FW.when(s.checked_at) : 'Нову версію програма шукає раз на добу'];
  }

  function story(last) {
    if (!last) return null;
    const back_ = last.kind === 'back';
    if (last.phase === 'done') return FW.callout((back_ ? 'Повернуто версію ' : 'Оновлено до версії ') + last.to + ' · ' + FW.when(last.finished_at), '', 'check');
    const head = last.phase === 'returned' ? 'Версія ' + last.to + ' не запрацювала, тому повернуто ' + last.from + '. Дані ферми такі, як перед оновленням.'
      : 'Встановлення версії ' + last.to + ' не почалося, нічого не змінено.';
    return FW.callout(head + ' ' + sys.plain(last.reason), last.phase === 'returned' ? 'bad' : 'warn');
  }

  function offer(o) {
    const parts = o.cost.parts || [];
    const go = FW.primary(o.cost.download ? 'Завантажити й перевірити · ' + sys.bytes(o.cost.download) : 'Перевірити на копії ферми', () => post('prepare', { version: o.version }), 'download');
    const allow = parts.length > 0 && FW.check('agree', 'Погоджуюся з умовами компонентів, які зміняться', agreed);
    const input = allow && allow.querySelector('input');
    const set = () => { if (input) agreed = input.checked; FW.off(go, !o.cost.fits ? 'На диску мало місця' : input && !agreed ? 'Спершу погодьтеся з умовами компонентів' : ''); };
    if (input) input.onchange = set;
    set();
    return [list(o.changes),
      parts.length > 0 && box('lines', parts.map(p => FW.line(null, p.title + ' · ' + p.version, p.license + ' · завантажити ' + sys.bytes(p.download)))),
      !o.cost.fits && FW.callout('Мало місця: потрібно ' + sys.bytes(o.cost.need + 2 ** 30) + ', вільно ' + sys.bytes(o.cost.free), 'bad'),
      allow, box('build-actions', go, small('На диску тимчасово потрібно ' + sys.bytes(o.cost.need)))];
  }

  FW.updatesCard = () => {
    const badge = box('build-head-badge'), title = el('h2', { 'aria-live': 'polite' }), note = small('');
    const bar = el('progress', { class: 'update-bar', 'aria-label': 'Хід оновлення', hidden: true });
    const what = box('stack'), past = box('stack'), actions = box('build-actions');
    const input = el('input', { type: 'file', accept: '.zip', hidden: true, 'aria-label': 'Файл оновлення' });
    const file = btn('Вибрати файл оновлення', () => input.click(), 'folder');
    input.onchange = async () => {
      file.disabled = true;
      try { await choose(input.files[0]); } catch (error) { FW.toast(FW.errorText(error), 'bad'); } finally { input.value = ''; file.disabled = false; }
    };
    const card = el('section', { class: 'sys-card build-card update-card', 'data-key': 'version', tabindex: -1 },
      box('build-card-head', box('stack', title, note), badge), bar, past, what, actions, input);
    card.paint = () => {
      const v = view(), s = v.status || {}, [tone, mark, text, hint] = say(v);
      if (title.textContent !== text) title.textContent = text;
      if (note.textContent !== hint) note.textContent = hint;
      sys.keep(badge, [tone, mark], () => mark ? FW.pill(mark, tone) : []);
      bar.hidden = !busy();
      if (s.step === 'download' && s.total) { bar.max = s.total; bar.value = s.done; } else bar.removeAttribute('value');
      sys.keep(past, [busy(), v.last, s.error, v.error], () => busy() ? [] : [s.error && FW.callout(sys.plain(s.error), 'bad'), v.error && FW.callout(sys.plain(v.error), 'bad'), !s.error && story(v.last)].filter(Boolean));
      past.hidden = !past.children.length;
      sys.keep(what, [busy(), v.offer, v.prepared, Boolean(desk())], () => busy() ? [] : v.prepared
        ? [list(v.prepared.changes), v.prepared.parts > 0 && small('Після запуску нова версія встановить компонентів: ' + num(v.prepared.parts)),
          box('build-actions', FW.primary(v.prepared.kind === 'back' ? 'Повернути' : 'Встановити', install, 'refresh'), btn('Відкласти', () => post('drop'))),
          !desk() && small('Встановлення доступне у вікні Frankenstein.exe')].filter(Boolean)
        : v.offer ? offer(v.offer).filter(Boolean) : []);
      const go = what.querySelector('.btn.primary');
      if (v.prepared && go) FW.off(go, desk() ? '' : 'Доступно у вікні Frankenstein.exe, а не в браузері');
      what.hidden = !what.children.length;
      sys.keep(actions, [busy(), s.step, v.pause, leaving, v.online, v.previous, Boolean(v.prepared)], () => {
        if (leaving || v.pause?.armed) return [];
        if (v.pause?.on) return btn('Скасувати', () => post('resume', {}, 'Ферма працює далі'));
        if (s.step) return s.step === 'check' ? [] : btn('Зупинити', () => post('cancel', {}, 'Завантажене збережено'), 'pause');
        return [v.online && btn('Перевірити оновлення', () => post('check'), 'refresh'), file, v.previous && !v.prepared && btn('Повернути версію ' + v.previous, back)].filter(Boolean);
      });
    };
    return card;
  };

  FW.updates = { sync, managed: () => Boolean(view().managed), pending: () => Boolean(view().managed && (view().offer || view().prepared)) };
  document.addEventListener('DOMContentLoaded', () => { sync(); });
  FW.on('tick', () => { if (!document.hidden && Date.now() - asked > 30 * 60 * 1000) sync(); });
})();
