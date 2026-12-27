'use strict';
// Footage of a topic: inline strip, full gallery with verdicts and the topic settings form.
(() => {
  const { el, box, row, btn, small, data: D } = FW;
  const path = t => 'topics/' + encodeURIComponent(t.id);
  const seconds = s => ((s.duration_ms || 0) / 1000).toFixed(1) + ' с';

  FW.openGallery = (topic, initial = null) => {
    const d = FW.drawer('Кадри · ' + topic.query, 'wide');
    let player = null, changed = false;
    d.cleanup(() => {
      player?.pause();
      player?.removeAttribute('src');
      if (changed) FW.refresh();
    });
    const load = () => FW.readDrawer(d, async () => {
      const shots = await FW.get(path(topic) + '/shots');
      player?.pause();
      player = el('video', { class: 'shot-player', muted: true, loop: true, controls: true, hidden: true });
      player.muted = true;
      const play = sh => {
        if (!sh.has_video) return FW.toast('Файл недоступний', 'bad');
        player.hidden = false;
        player.src = '/media/shot/' + encodeURIComponent(sh.id) + '/video';
        player.play().catch(() => {});
      };
      if (!shots.length) return FW.empty('Кадрів немає', FW.primary('Шукати кадри', async () => { d.close(); await FW.scout(topic); }));
      const change = fn => async () => { if (await fn() === false) return; changed = true; await load(); };
      const card = sh => {
        const clean = Boolean(sh.is_clean);
        return box('shot-card' + (sh.is_clean === false ? ' bad' : ''),
          el('button', { type: 'button', class: 'shot-thumb-btn', title: (sh.visual_tags || []).join(', '), onclick: () => play(sh) }, FW.preview(sh, 'Кадр', 'shot')),
          box('split', small(seconds(sh) + (sh.usage_count ? ' · ×' + sh.usage_count : '')), row(
            FW.ib(clean ? 'Відхилити' : 'Прийняти', clean ? 'close' : 'check', change(() => FW.send('shots/' + sh.id + '/mark', { clean: !clean })), 'small'),
            FW.ib('Видалити', 'trash', change(async () => {
              if (!await FW.confirm('Видалити кадр?', '', 'Видалити', true)) return false;
              await FW.send('shots/' + sh.id, undefined, 'Кадр видалено', 'DELETE');
            }), 'small'))));
      };
      const target = initial && shots.find(s => s.id === initial);
      initial = null;
      if (target?.has_video) queueMicrotask(() => play(target));
      return FW.stack(player, box('shot-gallery', shots.map(card)));
    });
    load();
  };

  FW.shotGrid = async topic => {
    const shots = (await FW.get(path(topic) + '/shots')).filter(s => s.is_clean);
    return FW.section(box('split', el('h3', {}, 'Кадри · ' + shots.length), row(shots.length > 0 && btn('Усі', () => FW.openGallery(topic), null, 'small'), btn('Шукати кадри', () => FW.scout(topic), 'search', 'small'))),
      shots.length > 0 && box('shot-strip', shots.slice(0, 6).map(s => el('button', { type: 'button', class: 'shot-tile', title: (s.visual_tags || []).join(', '),
        onclick: () => FW.openGallery(topic, s.id) }, FW.preview(s, 'Кадр', 'shot')))));
  };
  FW.angleList = async topic => {
    const angles = await FW.get(path(topic) + '/angles');
    return FW.detail('Сюжети · ' + angles.length, angles.length
      ? FW.lines(angles.map(a => FW.line(null, a.angle_title, a.hook_summary, small(FW.date(a.used_at, { day: 'numeric', month: 'short' })))))
      : FW.none('Ще немає сюжетів'));
  };

  // ---------- topic actions ----------
  FW.scout = t => FW.act(path(t) + '/scout', {}, 'Пошук запущено');
  // A draft is a text that needs no footage yet. A finished video follows the standing genre of its topic.
  FW.generate = (t, count = 1, draft = false, more = {}) => FW.act(path(t) + '/generate', { count, draft, ...(draft && { genre: t.genre || 'auto' }), ...more },
    draft ? 'Чернетка готується' : 'Створення запущено');
  const automation = (t, enabled) => ({ autopilot_enabled: enabled, posts_per_day: t.posts_per_day || 1, min_clean_shots: t.min_clean_shots || 8, share_footage: !!t.share_footage });
  FW.topicSwitch = t => FW.switcher('Автопілот теми', !!t.autopilot_enabled, next =>
    FW.act(path(t) + '/autopilot', automation(t, next), next ? 'Автопілот теми увімкнено' : 'Автопілот теми вимкнено', 'PUT'));

  FW.topicSettings = t => {
    const brand = (D.brands || []).find(b => b.id === t.brand_id) || {};
    const before = automation(t, !!t.autopilot_enabled);
    const genre = FW.genreField('Сценарії теми', t.genre || '', { first: ['', 'Під наявні кадри', 'Текст пишеться після пошуку кадрів, як раніше'] });
    FW.form(FW.drawer(t.query), 'Зберегти', async values => {
      const auto = { ...before, posts_per_day: Number(values.posts_per_day), min_clean_shots: Number(values.min_clean_shots), share_footage: !!values.share_footage };
      const policy = { target_duration_preset: values.target_duration_preset, cta_rotation_mode: values.cta_rotation_mode, auto_approve_policy: values.auto_approve_policy };
      if ((t.genre || '') !== genre.select.value) await FW.send(path(t), { genre: genre.select.value }, null, 'PUT');
      if (Object.entries(policy).some(([k, v]) => (t[k] || '') !== v)) await FW.send(path(t) + '/policy', policy, null, 'PUT');
      if (Object.entries(auto).some(([k, v]) => before[k] !== v)) await FW.send(path(t) + '/autopilot', auto, null, 'PUT');
      FW.toast('Збережено');
    },
    genre.node, ...FW.policyFields(t, brand),
    FW.fields(FW.field('Відео на день', FW.number('posts_per_day', before.posts_per_day, 1, 20)), FW.field('Запас кадрів', FW.number('min_clean_shots', before.min_clean_shots, 1, 500))),
    FW.check('share_footage', 'Кадри інших брендів', before.share_footage, 'Дозволити цій темі брати кадри, знайдені іншим брендом'));
  };
})();
