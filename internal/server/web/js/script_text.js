'use strict';
// A script written before its footage: genres, the remarks of the editor, what a line rests on.
// The studio «Сценарій», the maker and the forms draw these parts, the rules live in the core.
(() => {
  const { el, box, icon, data: D } = FW;
  const STANCES = [['fact', 'Факт'], ['question', 'Питання'], ['opinion', 'Думка'], ['metaphor', 'Порівняння'], ['hypothesis', 'Припущення'], ['fiction', 'Вигадка']];
  const genres = () => (!Array.isArray(D['script/state']) && D['script/state']?.genres) || [];
  const name = pair => (STANCES.find(([id]) => id === pair) || [])[1] || '';

  FW.genreName = id => genres().find(g => g.id === id)?.title || 'Без жанру';

  // A choice of a genre with a line about it. «first» is an option before the automatic one.
  FW.genreField = (label, value = 'auto', { first, onchange } = {}) => {
    const note = el('small', { class: 'genre-note', 'aria-live': 'polite' });
    const select = FW.select('genre', [...(first ? [first] : []), ['auto', 'Автоматично'], ...genres().map(g => [g.id, g.title])], value);
    const paint = () => {
      const g = genres().find(x => x.id === select.value);
      note.textContent = g ? g.note + (g.needs_evidence ? '. Потрібні перевірені джерела' : '')
        : select.value === 'auto' ? 'Жанр обереться за темою й доказами' : first?.[2] || '';
    };
    select.addEventListener('change', () => { paint(); onchange?.(select.value); });
    paint();
    const field = FW.field(label, select);
    field.append(note);
    return { node: field, select };
  };
  // The lengths of one order: an inherited one, by the material, or a platform one.
  FW.lengthOptions = inherit => [['', inherit], ...['by_content', 'short_40s', 'rewards_70s'].map(id => [id, FW.label(id)])];

  // How the scenes are shown. An empty choice follows the standing one of the brand, and then the genre.
  FW.SHOW_STYLES = [['auto', 'Авто за жанром'], ['shots', 'Кадри'], ['host', 'Ведучий'], ['mixed', 'Змішаний']];
  FW.showField = (value = '', onchange) => {
    const select = FW.select('show_style', [['', 'Як у бренду'], ...FW.SHOW_STYLES.slice(1)], value, { onchange: () => onchange?.(select.value) });
    return { select, node: FW.field('Показ', select, 'Чим пояснювати сцени: кадрами, намальованим ведучим чи всім разом') };
  };

  // ---------- the remarks ----------
  const problemsOf = (text, part) => (text?.review?.problems || []).filter(p => p.scene === part);
  FW.textRemarks = (text, part) => {
    const list = problemsOf(text, part);
    return list.length > 0 && el('ul', { class: 'tx-remarks' }, list.map(p => el('li', { 'data-level': p.level },
      icon(p.level === 'note' ? 'info' : 'alert', 16), el('p', {}, el('strong', {}, p.why), p.fix && el('span', {}, p.fix)))));
  };
  // Whole parts have names, a scene is known by its number.
  const place = id => ({ hook: 'Хук', caption: 'Підпис', title: 'Назва', story: 'Увесь текст' })[id] || 'Сцена ' + String(id).replace(/^s/, '');

  // One line about the state of the text: what stops it, what the author should look at.
  FW.textVerdict = text => {
    const list = text?.review?.problems || [], must = list.filter(p => p.level !== 'note').length;
    if (text.blocked) return { tone: 'bad', text: 'Текст не можна схвалити, доки є непідтверджене' };
    if (must) return { tone: 'warn', text: 'Редактор просить поглянути: ' + FW.count(must, 'зауваження', 'зауваження', 'зауважень') };
    return text.review?.critic ? { tone: 'ok', text: 'Редактор прочитав текст, серйозних зауважень немає' } : { tone: 'warn', text: text.review?.note || 'Критик цей текст не читав' };
  };
  const fixes = review => FW.detail('Що змінив редактор · ' + review.fixes.length, el('ul', { class: 'tx-fixes' }, review.fixes.map(f => el('li', {},
    el('strong', {}, place(f.scene) + '. ' + f.why), el('del', {}, f.before), el('ins', {}, f.after)))));

  // The head of a text: its promise and answer, the verdict and what was changed.
  FW.textSummary = text => {
    const v = FW.textVerdict(text), r = text.review || {};
    return box('ns-group tx-head', box('callout ' + (v.tone === 'ok' ? '' : v.tone), icon(v.tone === 'ok' ? 'check' : 'alert', 16), el('span', {}, v.text)),
      ['story', 'title'].map(part => FW.textRemarks(text, part)),
      text.promise && el('dl', { class: 'tx-promise' }, el('dt', {}, 'Глядач чекає'), el('dd', {}, text.promise), text.answer && [el('dt', {}, 'Фінал відповідає'), el('dd', {}, text.answer)]),
      r.reason && el('small', { class: 'tx-reason' }, 'Чому цей задум: ' + r.reason),
      r.others?.length > 0 && el('small', { class: 'tx-reason' }, 'Інші задуми: ' + r.others.join(' · ')),
      r.fixes?.length > 0 && fixes(r));
  };

  // ---------- what a line rests on ----------
  // A click links or unlinks a fact, the stance tells how to understand the line. Both are saved at once.
  FW.textSource = (text, idx, save) => {
    const scene = text?.scenes?.[idx];
    if (!scene) return null;
    const facts = text.facts || [], linked = new Set(scene.facts);
    const chip = f => el('button', { type: 'button', class: 'tx-fact', title: f.text, 'aria-label': f.id + '. ' + f.text, 'aria-pressed': String(linked.has(f.id)), why: !save && f.text + ' · Докази можна змінити, доки сценарій не затверджено',
      onclick: e => FW.busy(e.currentTarget, () => save({ facts: facts.map(x => x.id).filter(id => linked.has(id) !== (id === f.id)) })) }, f.id);
    const stance = save ? FW.select(null, STANCES, scene.stance || 'fact', { 'aria-label': 'Як розуміти сцену ' + (idx + 1), onchange: e => FW.busy(e.target, () => save({ stance: e.target.value })) })
      : el('small', {}, name(scene.stance));
    return box('tx-source', stance, facts.length > 0 && el('div', { class: 'tx-facts', role: 'group', 'aria-label': 'Докази сцени ' + (idx + 1) }, facts.map(chip)),
      scene.visual && el('small', { class: 'tx-visual', title: 'Що показати. ' + (scene.link ? 'Перехід: ' + scene.link : '') }, icon('image', 14), el('span', {}, scene.visual)));
  };
  FW.textRestore = (id, revision) => FW.send('studio/script/restore', { variant_id: id, revision }, 'Попередню версію повернуто');
})();
