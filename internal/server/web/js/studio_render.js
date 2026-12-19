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

  const voiceMs = m => Math.round((m.tts_seconds || 0) * 1000) || (m.voice && m.voice !== 'source' ? m.expected_ms : 0) || 0;
  const lengthMs = ({ manifest: m = {}, duration_sec: seconds }) => m.rendered_ms || Math.round(seconds * 1000)
    || Math.max(voiceMs(m), m.expected_ms || 0, ...(m.cuts || []).map(c => c.end_ms || 0));
  const encoderName = id => ({ auto: 'Авто', h264_amf: 'AMD AMF', h264_nvenc: 'NVIDIA NVENC', h264_qsv: 'Intel QSV', libx264: 'x264' })[id] || id || '—';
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
    const mix = ctx.data.audio_kind === 'mix', audio = ctx.data.audio_ms || voiceMs(m);
    const problem = a.problem && K.note('Перевірте права на аудіо', 'bad');
    if (problem) problem.title = a.problem;
    return [
      K.group('Матеріал', last ? K.stats(K.stat(mix ? 'Звук відео' : 'Голос', audio ? M().sec(audio) : null), K.stat('Плани', cuts.length || null), K.stat('Повтори', cuts.length ? cuts.filter(c => c.loop).length : null))
        : K.empty('Немає матеріалу', FW.btn('До сценарію', () => FW.openNodeStudio({ type: 'script', brand: ctx.node.brand_id }), 'script')), ctx.data.narration && narration(ctx)),
      last?.hook && K.group('Хук', el('p', { class: 'sm-hook', title: last.hook }, last.hook)),
      K.group(m.encoder ? 'Кодер' : 'Вибраний кодер', box('sm-chips', M().chip(encoderName(encoder), 'Кодер'), encoder !== 'auto' && ctx.caps.encoder === 'auto' && M().chip('Автовибір'))),
      K.group('Файли', K.stats(K.stat('Музика', a.music ?? '—'), K.stat('SFX', a.sfx ?? '—'), K.stat('Меми', a.memes ?? '—'), K.stat('Накладки', a.overlays ?? '—')), problem),
      FW.renderAssetsManager && K.group('Керування файлами', FW.renderAssetsManager({ cleanup: ctx.cleanup }))
    ];
  }

  // Audition the original narration separately from the mixed MP4.
  function narration(ctx) {
    ctx.smVoice?.pause();
    ctx.smStop = () => ctx.smVoice?.pause();
    const audio = ctx.smVoice = K.audio(ctx, ctx.data.narration);
    const button = FW.btn('Лише голос', () => {
      if (!audio.paused) return audio.pause();
      ctx.smMonitor?.pause();
      return audio.play();
    }, 'play', 'small');
    const sync = () => button.replaceChildren(icon(audio.paused ? 'play' : 'pause', 16), audio.paused ? 'Лише голос' : 'Пауза');
    audio.addEventListener('play', sync);
    audio.addEventListener('pause', sync);
    return button;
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
      K.group('Для наступного монтажу', row('music', 'Музика', a.music), refs.volume,
        row('ducking', 'Тихіше під голосом', null, 'Автоматичне приглушення музики', !d.music)),
      K.group('Поверх відео', row('memes', 'Меми', a.memes), row('overlays', 'Накладки', a.overlays, 'Зображення без фону')),
      ...(FW.renderU3Controls ? FW.renderU3Controls(ctx) : [])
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
    ctx.smVoice?.pause();
    ctx.smMonitor = null;
    const last = ctx.data.last;
    if (!last) return [K.testResult(ctx), K.empty('Немає відео', FW.btn('До відео', async () => {
      await ctx.close();
      if (!ctx.panel.dialog.open) FW.go('videos');
    }, 'film'))];
    ctx.smTL = box('sm-tl-host', timeline(ctx, last));
    return [K.testResult(ctx), box('sm-stage', ctx.smTL, phone(ctx, last))];
  }

  // Only the timeline follows the draft: the phone keeps playing. The volume slider moves the
  // music envelope in place so the thumbnails are not rebuilt on every step.
  function update(ctx, key) {
    if (!ctx.smTL?.isConnected || !ctx.data.last) return;
    if (key === 'music_volume_pct') ctx.smMusic.style.setProperty('--vol', String((ctx.draft.music_volume_pct || 0) / 60));
    else if (key !== 'safe_zone') {
      const focused = ctx.smTL.querySelector('.sm-eye:focus')?.dataset.track;
      ctx.smTL.replaceChildren(timeline(ctx, ctx.data.last));
      if (focused) ctx.smTL.querySelector('[data-track="' + focused + '"]')?.focus({ preventScroll: true });
    }
    ctx.smMonitor?.sync();
  }

  function timeline(ctx, last) {
    const d = ctx.draft, m = last.manifest || {}, cuts = m.cuts || [];
    const mix = ctx.data.audio_kind === 'mix';
    const vms = ctx.data.audio_ms || voiceMs(m), total = lengthMs(last) || vms;
    ctx.smCursors = [];
    const seek = e => {
      const r = e.currentTarget.getBoundingClientRect();
      if (r.width && total) ctx.smMonitor?.seek((e.clientX - r.left) / r.width);
    };
    const lane = (cls, ...kids) => {
      const cursor = el('span', { class: 'sm-cursor', 'aria-hidden': 'true' });
      ctx.smCursors.push(cursor);
      const body = box('sm-lane ' + cls, kids, cursor);
      if (body.childElementCount === 1) body.classList.add('sm-blank');
      else body.addEventListener('click', seek);
      return body;
    };

    const video = lane('video', cuts.filter(c => c.start_ms >= 0 && c.start_ms < total && c.end_ms > c.start_ms).map(c => place(el('span', { class: 'sm-clip', title: `Сцена ${(c.scene ?? 0) + 1} · ${K.time(c.start_ms)}–${K.time(c.end_ms)}${c.loop ? ' · повтор' : ''}` },
      c.thumb && el('img', { src: c.thumb, alt: '', loading: 'lazy', decoding: 'async' }),
      c.loop && el('b', { class: 'sm-loop', 'aria-label': 'повтор' }, '↻')), c.start_ms, c.end_ms, total)));
    // Older Outbox packages have a file and duration but no edit decision list.
    if (!cuts.length && total > 0) {
      const thumbs = ctx.data.story_thumbs || [];
      const cover = last.cover || ctx.data.first_frame;
      const title = thumbs.length ? 'Кадри сценарію' : 'Готовий файл';
      video.classList.remove('sm-blank');
      video.insertBefore(place(el('span', { class: 'sm-clip sm-strip', title: title + ' · ' + M().sec(total) },
        (thumbs.length ? thumbs : [cover]).filter(Boolean).map(src => el('img', { src, alt: '' }))), 0, total, total), video.firstChild);
      video.addEventListener('click', seek);
    }
    const extras = d.memes || d.overlays;
    const graphics = [['meme', 'Мем', d.memes], ['overlay', 'Накладка', d.overlays]].map(([key, name, on]) => {
      const [from, to] = m.overlays_ms?.[key] || [];
      if (!(from >= 0 && from < total && to > from)) return null;
      const title = name + ' · ' + K.time(from) + '–' + K.time(to);
      const clip = place(el('span', { class: 'sm-meme', title }), from, to, total);
      if (extras && !on) clip.style.opacity = '.35';
      return clip;
    });
    const memes = lane('memes', graphics);
    const peaks = ctx.data.peaks || [];
    const bars = peaks.length > 0 && FW.svg('svg', { viewBox: '0 0 960 96', preserveAspectRatio: 'none', 'aria-hidden': 'true' },
      FW.svg('path', { class: 'sm-bars', d: M().bars(peaks) }));
    const voice = lane('voice', vms > 0 && total > 0 && place(el('span', { class: 'sm-voice', title: M().sec(vms) }, bars), 0, vms, total));
    const hasMusic = m.music_volume_pct > 0 || m.audio_assets?.some(asset => asset.kind === 'music');
    const music = ctx.smMusic = lane('music', hasMusic && total > 0 && (d.ducking && vms > 0
      ? [place(el('span', { class: 'sm-music duck', title: 'Тихіше під голосом' }), 0, vms, total),
        vms < total && place(el('span', { class: 'sm-music' }), vms, total, total)]
      : place(el('span', { class: 'sm-music' }), 0, total, total)));
    music.style.setProperty('--vol', String((d.music_volume_pct || 0) / 60));
    music.title = !hasMusic ? 'Немає даних про музику' : 'Гучність для наступного монтажу';

    const rows = [
      [icon('film', 16), 'Відео', video, ['preview_video'], d.preview_video !== false, 'на моніторі'],
      [icon('image', 16), 'Графіка', memes, ['memes', 'overlays'], extras, 'для наступного монтажу'],
      [icon('mic', 16), mix ? 'Звук' : 'Голос', voice, ['preview_voice'], d.preview_voice !== false, 'звук монітора'],
      [M().glyph(NOTE, 16), 'Музика', music, ['music'], d.music, 'для наступного монтажу']
    ];
    const ruler = el('div', { class: 'sm-ruler', onclick: seek }, total > 0 && M().ruler(total, true));
    return box('sm-tl', box('sm-gutter', K.note('Останній монтаж')), ruler, rows.map(([glyph, label, body, keys, on, scope]) => {
      body.classList.toggle('off', !on);
      const title = label + ' · ' + (on ? 'вимкнути ' : 'увімкнути ') + scope;
      const eye = el('button', { type: 'button', class: 'btn ghost icon-only small sm-eye', 'aria-pressed': String(Boolean(on)),
        title, 'aria-label': title, 'data-track': keys[0],
        onclick: () => apply(ctx, Object.fromEntries(keys.map(k => [k, !on]))) }, M().glyph(on ? EYE : EYE_OFF, 16));
      return [box('sm-gutter' + (on ? '' : ' off'), glyph, el('span', { class: 'ellipsis', title: label }, label), eye), body];
    }));
  }

  function phone(ctx, last) {
    const frame = box('sm-phone');
    const safe = box('sm-safe', ['top', 'bottom', 'right'].map(z => el('i', { class: 'sm-zone ' + z })),
      box('sm-social', SOCIAL.map(d => M().glyph(d, 22))), box('sm-caption', el('i'), el('i')));
    const video = el('video', { playsinline: true, poster: last.cover || ctx.data.first_frame || null, 'aria-label': 'Останній монтаж' });
    const label = K.note('Монітор');
    const button = FW.ib('Відтворити', 'play', toggle, 'small');
    button.disabled = !last.video;
    const play = el('button', { type: 'button', class: 'sm-play-over', title: 'Відтворити відео', 'aria-label': 'Відтворити відео',
      onclick: () => FW.busy(button, toggle) }, icon('play', 20));
    const clock = el('small', { class: 'sm-clock' });
    const scrub = el('input', { type: 'range', value: 0, min: 0, max: 1000, 'aria-label': 'Позиція відео',
      oninput: e => seek(Number(e.target.value) / 1000) });
    play.hidden = scrub.disabled = !last.video;
    frame.append(video, play, safe);
    const controller = new AbortController();
    const { signal } = controller;
    let url = '', loading, pending = null, playback = 0;
    const duration = () => Number.isFinite(video.duration) && video.duration > 0 ? video.duration : lengthMs(last) / 1000;
    const paint = () => {
      const seconds = duration();
      const f = pending ?? (seconds ? Math.min(1, video.currentTime / seconds) : 0);
      scrub.value = Math.round(f * 1000);
      clock.textContent = K.time(f * seconds * 1000) + ' / ' + K.time(seconds * 1000);
      scrub.setAttribute('aria-valuetext', clock.textContent);
      for (const cursor of ctx.smCursors) cursor.style.left = f * 100 + '%';
    };
    const sync = () => {
      const d = ctx.draft;
      video.hidden = d.preview_video === false;
      video.muted = d.preview_voice === false;
      safe.className = 'sm-safe' + (d.safe_zone ? ' ' + d.safe_zone : '');
      safe.hidden = !d.safe_zone;
      label.textContent = 'Монітор' + (video.hidden ? ' · без відео' : '') + (video.muted ? ' · без звуку' : '');
      paint();
    };

    // A blob releases the source file on Windows even while the preview is paused.
    async function load() {
      try {
        const res = await fetch(last.video, { signal });
        if (!res.ok) throw Error();
        const data = await res.blob();
        if (signal.aborted) return;
        video.src = url = URL.createObjectURL(data);
        return true;
      } catch {
        if (signal.aborted) return;
        FW.toast('Відео не завантажено', 'bad');
        loading = null;
        pending = null;
        paint();
      }
    }

    async function toggle() {
      if (!video.paused) return video.pause();
      ctx.smVoice?.pause();
      const ticket = ++playback;
      if (!await (loading ||= load()) || signal.aborted || ticket !== playback) return;
      try { await video.play(); }
      catch (error) {
        if (!signal.aborted && error.name !== 'AbortError') FW.toast('Не вдалося відтворити відео', 'bad');
      }
    }

    function seek(f) {
      if (!last.video || signal.aborted) return;
      pending = Math.max(0, Math.min(1, f));
      if (video.readyState) {
        video.currentTime = pending * duration();
        pending = null;
      } else loading ||= load();
      paint();
    }

    const transport = () => {
      play.hidden = true;
      button.replaceChildren(icon(video.paused ? 'play' : 'pause', 16));
      button.title = video.paused ? 'Відтворити' : 'Пауза';
      button.setAttribute('aria-label', button.title);
      paint();
    };
    video.addEventListener('loadedmetadata', () => {
      play.hidden = true;
      if (pending == null) paint();
      else seek(pending);
    }, { signal });
    video.addEventListener('timeupdate', paint, { signal });
    video.addEventListener('play', transport, { signal });
    video.addEventListener('pause', transport, { signal });
    video.addEventListener('click', () => FW.busy(button, toggle), { signal });
    ctx.smMonitor = { pause() { playback++; video.pause(); }, sync, seek };
    if (!ctx.smStopVideo) ctx.cleanup(() => ctx.smStopVideo());
    ctx.smStopVideo = () => {
      if (signal.aborted) return;
      controller.abort();
      video.pause();
      video.removeAttribute('src');
      video.load();
      if (url) URL.revokeObjectURL(url);
    };
    sync();
    return box('sm-phone-box', label, frame, box('sm-transport', button, scrub, clock),
      K.segmented('Безпечна зона', [['', 'Без сітки'], ['tiktok', 'TikTok', 'tiktok'], ['shorts', 'Shorts', 'youtube']],
        ctx.draft.safe_zone || '', v => ctx.set('safe_zone', v)));
  }

  FW.registerNodeStudio('render', { title: 'Монтаж', icon: 'film', input, settings, output, update });
})();
