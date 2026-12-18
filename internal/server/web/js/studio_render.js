'use strict';
// Montage studio: what the montage takes in, the music and overlay tracks, and a mini timeline of
// the last render beside a 9:16 phone frame with the no-go zones of the platforms.
(() => {
  const { el, box, icon } = FW;
  const K = FW.studioKit;
  const M = () => FW.studioMedia;
  const EYE = 'M2 12s3.6-7 10-7 10 7 10 7-3.6 7-10 7S2 12 2 12Zm10 3a3 3 0 1 0 0-6 3 3 0 0 0 0 6Z';
  const EYE_OFF = EYE + 'M4 4l16 16';
  const NOTE = 'M9 18V5l11-2v13M9 18a3 3 0 1 1-6 0 3 3 0 0 1 6 0Zm11-2a3 3 0 1 1-6 0 3 3 0 0 1 6 0Z';
  const SOCIAL = ['M12 20s-7-4.4-7-10a4 4 0 0 1 7-2.6A4 4 0 0 1 19 10c0 5.6-7 10-7 10Z', 'M4 5h16v11H9l-5 4Z',
    'M14 5l7 7-7 7v-4c-5 0-8 1.5-10 5 0-6 3-10 10-11Z'];

  const voiceMs = m => Math.round((m?.tts_seconds || 0) * 1000) || m?.expected_ms || 0;
  // CSP forbids style attributes: positions on the timeline go through the CSSOM.
  const place = (node, from, to, total) => {
    node.style.left = (from / total * 100) + '%';
    node.style.width = (Math.max(0, Math.min(to, total) - from) / total * 100) + '%';
    return node;
  };

  function input(ctx) {
    const last = ctx.data.last, m = last?.manifest || {}, cuts = m.cuts || [];
    const a = ctx.caps.assets || {};
    const encoder = m.encoder || ctx.caps.encoder || '—';
    const problem = a.problem && K.note('rights.json', 'bad');
    if (problem) problem.title = a.problem;
    return [
      K.group('Матеріал', last ? K.stats(K.stat('Голос', M().sec(voiceMs(m))), K.stat('Плани', cuts.length), K.stat('Повтори', cuts.filter(c => c.loop).length))
        : K.empty('Ще немає монтажу')),
      last?.hook && K.group('Хук', el('p', { class: 'sm-hook', title: last.hook }, last.hook)),
      K.group('Кодер', box('sm-chips', M().chip(encoder, 'Кодер', 'mono'), ctx.caps.encoder === 'auto' && M().chip('авто', 'FFMPEG_ENCODER=auto'))),
      K.group('Файли', K.stats(K.stat('Музика', a.music ?? '—'), K.stat('SFX', a.sfx ?? '—'), K.stat('Меми', a.memes ?? '—'), K.stat('Накладки', a.overlays ?? '—')), problem)
    ];
  }

  function settings(ctx) {
    const d = ctx.draft, a = ctx.caps.assets || {};
    const refs = ctx.smRefs = {};
    const row = (key, label, count, title, disabled = false) => {
      const t = K.toggle(label, d[key], on => apply(ctx, { [key]: on }), { disabled });
      if (count === 0) t.insertBefore(K.note('немає файлів', 'warn'), t.lastChild);
      if (title) t.title = title;
      return (refs[key] = t);
    };
    refs.volume = K.slider({ label: 'Гучність музики', value: d.music_volume_pct, min: 0, max: 60, format: v => v + '%', disabled: !d.music,
      onInput: v => ctx.set('music_volume_pct', v), marks: ['0', '30%', '60%'] });
    const out = [
      K.group('Музика', row('music', 'Музика', a.music), refs.volume, row('ducking', 'Дакінг', null, 'Тихіше під голосом', !d.music)),
      K.group('Поверх відео', row('memes', 'Меми', a.memes), row('overlays', 'Накладки', a.overlays, 'rembg'))
    ];
    sync(ctx);
    return out;
  }

  // One change from a switch or an eye on the timeline; the settings column is patched in place.
  function apply(ctx, values) {
    for (const [key, on] of Object.entries(values)) ctx.set(key, on);
    sync(ctx);
  }

  function sync(ctx) {
    const d = ctx.draft, r = ctx.smRefs || {};
    for (const key of ['music', 'ducking', 'memes', 'overlays']) r[key]?.querySelector('.switch')?.setAttribute('aria-checked', String(Boolean(d[key])));
    if (r.ducking) {
      r.ducking.classList.toggle('off', !d.music);
      r.ducking.querySelector('.switch').disabled = !d.music;
    }
    if (r.volume) {
      r.volume.querySelector('input').disabled = !d.music;
      r.volume.classList.toggle('sm-off', !d.music);
    }
  }

  function output(ctx) {
    ctx.smStopVideo?.();
    const last = ctx.data.last;
    if (!last) return [K.testResult(ctx), K.empty('Ще немає монтажу')];
    ctx.smTL = box('sm-tl-host', timeline(ctx, last));
    return [K.testResult(ctx), box('sm-stage', ctx.smTL, phone(ctx, last))];
  }

  // Only the timeline follows the draft: the phone keeps playing. The volume slider moves the
  // music envelope in place so the thumbnails are not rebuilt on every step.
  function update(ctx, key) {
    if (key === 'music_volume_pct' && ctx.smMusic?.isConnected) ctx.smMusic.style.setProperty('--vol', String((ctx.draft.music_volume_pct || 0) / 60));
    else if (ctx.smTL?.isConnected && ctx.data.last) ctx.smTL.replaceChildren(timeline(ctx, ctx.data.last));
    else ctx.redraw('output');
  }

  function timeline(ctx, last) {
    const d = ctx.draft, a = ctx.caps.assets || {}, m = last.manifest || {}, cuts = m.cuts || [];
    const vms = voiceMs(m);
    const total = Math.max(m.rendered_ms || 0, (last.duration_sec || 0) * 1000, vms, ...cuts.map(c => c.end_ms || 0), 1);
    const lane = (cls, ...kids) => box('sm-lane ' + cls, kids);

    const video = lane('video', cuts.map(c => place(el('span', { class: 'sm-clip', title: `Сцена ${(c.scene ?? 0) + 1} · ${K.time(c.start_ms)}–${K.time(c.end_ms)}${c.loop ? ' · повтор' : ''}` },
      el('img', { src: '/media/shot/' + encodeURIComponent(c.shot_id) + '/thumb', alt: '', loading: 'lazy', decoding: 'async' }),
      c.loop && el('b', { class: 'sm-loop', 'aria-label': 'повтор' }, '↻')), c.start_ms, c.end_ms, total)));
    const extras = d.memes || d.overlays;
    const memes = (d.memes && a.memes > 0) || (d.overlays && a.overlays > 0)
      ? lane('memes', place(el('span', { class: 'sm-meme', title: 'Після хука · ' + K.time(3000) }), 3000, 7000, total)) : lane('memes sm-blank');
    const voice = lane('voice', place(el('span', { class: 'sm-voice', title: M().sec(vms) }), 0, vms, total));
    const music = lane('music', d.ducking && vms > 0
      ? [place(el('span', { class: 'sm-music duck', title: 'Дакінг' }), 0, vms, total), vms < total && place(el('span', { class: 'sm-music' }), vms, total, total)]
      : place(el('span', { class: 'sm-music' }), 0, total, total));
    music.style.setProperty('--vol', String((d.music_volume_pct || 0) / 60));
    ctx.smMusic = music;
    if (a.music === 0) music.title = 'немає файлів';

    const rows = [
      [icon('film', 16), 'Відео', video, null, true],
      [icon('image', 16), 'Меми / rembg', memes, ['memes', 'overlays'], extras],
      [icon('mic', 16), 'Голос', voice, null, true],
      [M().glyph(NOTE, 16), 'Музика', music, ['music'], d.music]
    ];
    return box('sm-tl', box('sm-gutter'), box('sm-ruler', M().ruler(total)), rows.map(([glyph, label, body, keys, on]) => {
      body.classList.toggle('off', !on);
      const eye = el('button', { type: 'button', class: 'btn ghost icon-only small sm-eye', 'aria-pressed': String(Boolean(on)), disabled: !keys,
        title: keys ? (on ? 'Вимкнути' : 'Увімкнути') : 'Завжди', 'aria-label': label + (on ? ' · вимкнути' : ' · увімкнути'),
        onclick: () => apply(ctx, Object.fromEntries(keys.map(k => [k, !on]))) }, M().glyph(on ? EYE : EYE_OFF, 16));
      return [box('sm-gutter' + (on ? '' : ' off'), glyph, el('span', { class: 'ellipsis', title: label }, label), eye), body];
    }));
  }

  function phone(ctx, last) {
    const frame = box('sm-phone');
    const safe = box('sm-safe', ['top', 'bottom', 'right'].map(z => el('i', { class: 'sm-zone ' + z })),
      box('sm-social', SOCIAL.map(d => M().glyph(d, 22))), box('sm-caption', el('i'), el('i')));
    const paint = v => { safe.className = 'sm-safe' + (v ? ' ' + v : ''); safe.hidden = !v; };
    paint(ctx.smSafe || '');
    const play = el('button', { type: 'button', class: 'sm-play-over', title: 'Відтворити відео', 'aria-label': 'Відтворити відео' }, icon('play', 20));
    play.addEventListener('click', () => FW.busy(play, () => start(ctx, last, frame, play)));
    frame.append(last.cover ? el('img', { src: last.cover, alt: '', decoding: 'async' }) : box('thumb-placeholder', icon('film', 24)), play, safe);
    return box('sm-phone-box', frame, K.segmented('Safe zone', [['', 'Без'], ['tiktok', 'TikTok'], ['shorts', 'Shorts']], ctx.smSafe || '',
      v => { ctx.smSafe = v; paint(v); }));
  }

  // The MP4 comes as a blob: a range request held by <video> can keep the file open on Windows.
  async function start(ctx, last, frame, play) {
    const res = await fetch(last.video);
    if (!res.ok) throw Error('Відео не завантажено');
    const url = URL.createObjectURL(await res.blob());
    if (!frame.isConnected) { URL.revokeObjectURL(url); return; }
    const video = el('video', { src: url, muted: true, playsinline: true, controls: true, autoplay: true, poster: last.cover || null });
    video.muted = true;
    frame.firstElementChild.replaceWith(video);
    play.remove();
    const stop = () => { video.pause(); setTimeout(() => URL.revokeObjectURL(url), 100); };
    ctx.smStopVideo = stop;
    ctx.cleanup(stop);
  }

  FW.registerNodeStudio('render', { title: 'Монтаж', icon: 'film', input, settings, output, update });
})();
