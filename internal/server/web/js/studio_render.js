'use strict';
// Montage studio: what the montage takes in, the music and overlay tracks, and a mini timeline of
// the last render beside a 9:16 phone frame with the no-go zones of the platforms.
(() => {
  const { el, box, icon } = FW;
  const K = FW.studioKit;
  const M = () => FW.studioMedia;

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
    const stats = {
      music: K.stat('Музика', a.music ?? '—'),
      sfx: K.stat('SFX', a.sfx ?? '—'),
      memes: K.stat('Меми', a.memes ?? '—'),
      overlays: K.stat('Накладки', a.overlays ?? '—')
    };
    return [
      K.group('Матеріал', last ? K.stats(K.stat(mix ? 'Звук відео' : 'Голос', audio ? M().sec(audio) : null), K.stat('Плани', cuts.length || null), K.stat('Повтори', cuts.length ? cuts.filter(c => c.loop).length : null))
        : K.empty('Немає матеріалу', FW.btn('До сценарію', () => FW.openNodeStudio({ type: 'script', brand: ctx.node.brand_id }), 'script')), ctx.data.narration && narration(ctx)),
      last?.hook && K.group('Хук', el('p', { class: 'sm-hook', title: last.hook }, last.hook)),
      K.group(m.encoder ? 'Кодер' : 'Вибраний кодер', box('sm-chips', M().chip(encoderName(encoder), 'Кодер'), encoder !== 'auto' && ctx.caps.encoder === 'auto' && M().chip('Автовибір'))),
      K.group('Файли', K.stats(stats.music, stats.sfx, stats.memes, stats.overlays), problem),
      FW.renderAssetsManager && K.group('Керування файлами', FW.renderAssetsManager({
        cleanup: ctx.cleanup,
        ctx,
        onChange: (kind, files, mutated) => {
          const assets = ctx.caps.assets || (ctx.caps.assets = {});
          const prev = assets[kind];
          const next = files.length;
          if (!mutated && !(prev === 0 && next > 0)) return;
          assets[kind] = next;
          const numNode = stats[kind]?.querySelector('b');
          if (numNode) numNode.textContent = String(next);
          if ((prev === 0) !== (next === 0)) ctx.redraw('settings');
        }
      }))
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
      const empty = count === 0;
      const t = K.toggle(label, empty ? false : d[key], on => apply(ctx, { [key]: on }), { disabled: disabled || empty });
      if (title) t.title = title;
      refs[key] = t;
      if (!empty) return t;
      const addLink = FW.btn('Додати файли →', () => ctx.smFocusAssetTab?.(key), null, 'link small');
      return box('u3-toggle-row', t, addLink);
    };
    const musicOn = Boolean(d.music) && a.music !== 0;
    refs.volume = K.slider({ label: 'Гучність музики', value: d.music_volume_pct, min: 0, max: 60, format: v => v + '%', disabled: !musicOn,
      onInput: v => ctx.set('music_volume_pct', v), marks: ['0', '30%', '60%'] });
    const out = [
      K.group('Для наступного монтажу', row('music', 'Музика', a.music), refs.volume,
        row('ducking', 'Тихіше під голосом', null, 'Автоматичне приглушення музики', !musicOn)),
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
    const d = ctx.draft, r = ctx.smRefs || {}, a = ctx.caps.assets || {};
    const musicOn = Boolean(d.music) && a.music !== 0;
    for (const key of ['music', 'ducking', 'memes', 'overlays']) {
      const empty = a[key] === 0;
      const sw = r[key]?.querySelector('.switch');
      if (!sw) continue;
      const on = key === 'ducking' ? (musicOn && Boolean(d[key])) : (!empty && Boolean(d[key]));
      sw.setAttribute('aria-checked', String(on));
      if (empty) {
        sw.disabled = true;
        r[key].classList.add('off');
      }
    }
    if (r.ducking) {
      r.ducking.classList.toggle('off', !musicOn);
      r.ducking.querySelector('.switch').disabled = !musicOn;
    }
    if (r.volume) {
      r.volume.querySelector('input').disabled = !musicOn;
      r.volume.classList.toggle('sm-off', !musicOn);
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
    ctx.smPickerHost = box('u3-shot-host');
    ctx.smTL = box('sm-tl-host', timeline(ctx, last), ctx.smPickerHost);
    return [K.testResult(ctx), box('sm-stage', ctx.smTL, phone(ctx, last))];
  }

  // Only the timeline follows the draft: the phone keeps playing. The volume slider moves the
  // music envelope in place so the thumbnails are not rebuilt on every step.
  function update(ctx, key) {
    if (!ctx.smTL?.isConnected || !ctx.data.last) return;
    if (key === 'music_volume_pct') ctx.smMusic.style.setProperty('--vol', String((ctx.draft.music_volume_pct || 0) / 60));
    else if (key !== 'safe_zone') {
      const focused = ctx.smTL.querySelector('.sm-eye:focus')?.dataset.track;
      ctx.smTL.replaceChildren(timeline(ctx, ctx.data.last), ctx.smPickerHost || box('u3-shot-host'));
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
    const seekClientX = (laneEl, clientX) => {
      const r = laneEl.getBoundingClientRect();
      if (r.width && total) ctx.smMonitor?.seek((clientX - r.left) / r.width);
    };
    const lane = (cls, ...kids) => {
      const cursor = el('span', { class: 'sm-cursor', 'aria-hidden': 'true' });
      ctx.smCursors.push(cursor);
      const body = box('sm-lane ' + cls, kids, cursor);
      if (body.childElementCount === 1) body.classList.add('sm-blank');
      else body.addEventListener('click', seek);
      return body;
    };

    const editable = Boolean(last.topic_id && last.story_revision);
    const video = lane('video', cuts.filter(c => c.start_ms >= 0 && c.start_ms < total && c.end_ms > c.start_ms).map(c => {
      const tip = `Сцена ${(c.scene ?? 0) + 1} · ${K.time(c.start_ms)}–${K.time(c.end_ms)}${c.loop ? ' · повтор' : ''}${editable ? ' · натисніть для заміни кадру' : ''}`;
      const clip = place(el('span', {
        class: 'sm-clip u3-clip-btn', role: 'button', tabindex: 0, 'data-scene': String(c.scene ?? 0), title: tip,
        onclick: e => {
          e.stopPropagation();
          seekClientX(video, e.clientX);
          FW.renderPreview?.pickShot?.(ctx, last, c, ctx.smPickerHost);
        },
        onkeydown: e => {
          if (e.key !== 'Enter' && e.key !== ' ') return;
          e.preventDefault();
          if (total) ctx.smMonitor?.seek(((c.start_ms + c.end_ms) / 2) / total);
          FW.renderPreview?.pickShot?.(ctx, last, c, ctx.smPickerHost);
        }
      },
      c.thumb && el('img', { src: c.thumb, alt: '', loading: 'lazy', decoding: 'async' }),
      c.loop && el('b', { class: 'sm-loop', 'aria-label': 'повтор' }, '↻')), c.start_ms, c.end_ms, total);
      return clip;
    }));
    // Older Outbox packages have a file and duration but no edit decision list.
    if (!cuts.length && total > 0) {
      const thumbs = ctx.data.story_thumbs || [];
      const cover = last.cover || ctx.data.first_frame;
      const title = thumbs.length ? 'Кадри сценарію' : 'Готовий файл';
      video.classList.remove('sm-blank');
      video.insertBefore(place(el('span', {
        class: 'sm-clip sm-strip u3-clip-btn', title: title + ' · ' + M().sec(total),
        onclick: e => {
          e.stopPropagation();
          seekClientX(video, e.clientX);
          FW.renderPreview?.pickShot?.(ctx, last, null, ctx.smPickerHost);
        }
      }, (thumbs.length ? thumbs : [cover]).filter(Boolean).map(src => el('img', { src, alt: '' }))), 0, total, total), video.firstChild);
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
      [icon('music', 16), 'Музика', music, ['music'], d.music, 'для наступного монтажу']
    ];
    const ruler = el('div', { class: 'sm-ruler', onclick: seek }, total > 0 && M().ruler(total, true));
    return box('sm-tl', box('sm-gutter', K.note('Останній монтаж')), ruler, rows.map(([glyph, label, body, keys, on, scope]) => {
      body.classList.toggle('off', !on);
      const title = label + ' · ' + (on ? 'вимкнути ' : 'увімкнути ') + scope;
      const eye = el('button', { type: 'button', class: 'btn ghost icon-only small sm-eye', 'aria-pressed': String(Boolean(on)),
        title, 'aria-label': title, 'data-track': keys[0],
        onclick: () => apply(ctx, Object.fromEntries(keys.map(k => [k, !on]))) }, icon(on ? 'eye' : 'eyeOff', 16));
      return [box('sm-gutter' + (on ? '' : ' off'), glyph, el('span', { class: 'ellipsis', title: label }, label), eye), body];
    }));
  }

  function phone(ctx, last) {
    const frame = box('sm-phone');
    const safe = box('sm-safe', ['top', 'bottom', 'right'].map(z => el('i', { class: 'sm-zone ' + z })),
      box('sm-social', ['heart', 'comment', 'share'].map(name => icon(name, 22))), box('sm-caption', el('i'), el('i')));
    const video = el('video', { playsinline: true, poster: last.cover || ctx.data.first_frame || null, 'aria-label': 'Останній монтаж' });
    const label = K.note('Монітор');
    const canRerender = ['REVIEW_BUFFER', 'READY'].includes(last.status);
    const rerenderBtn = FW.btn('Перерендерити відео', async () => {
      if (ctx.dirty) {
        if (!await FW.confirm('Зберегти й перерендерити?', 'Змінені параметри монтажу буде збережено перед новим рендером.', 'Зберегти й запустити')) return;
        await ctx.save();
        if (ctx.dirty) return;
      } else if (!await FW.confirm('Перерендерити відео?', 'Поточний варіант перейде на переробку, і конвеєр збере нове відео.', 'Перерендерити')) {
        return;
      }
      await FW.send('variants/' + encodeURIComponent(last.variant_id) + '/reject', {}, null, 'POST');
      await FW.send('run', { dry_run: false }, 'Рендер запущено', 'POST');
      await ctx.reload();
    }, 'refresh', 'small', {
      disabled: !canRerender,
      title: canRerender ? 'Відхилити поточний варіант і запустити новий рендер' : 'Доступно лише до планування публікації'
    });

    const button = FW.ib('Відтворити', 'play', toggle, 'small');
    button.disabled = !last.video;
    const play = el('button', { type: 'button', class: 'sm-play-over', title: 'Відтворити відео', 'aria-label': 'Відтворити відео',
      onclick: () => FW.busy(button, toggle) }, icon('play', 20));
    const clock = el('small', { class: 'sm-clock' });
    const scrub = el('input', { type: 'range', value: 0, min: 0, max: 1000, 'aria-label': 'Позиція відео',
      oninput: e => seek(Number(e.target.value) / 1000) });
    play.hidden = scrub.disabled = !last.video;
    frame.append(video);
    FW.renderPreview?.mountSubtitles?.(ctx, frame, last.hook);
    frame.append(play, safe);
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
    return box('sm-phone-box', box('sm-phone-head', label, rerenderBtn), frame, box('sm-transport', button, scrub, clock),
      K.segmented('Безпечна зона', [['', 'Без сітки'], ['tiktok', 'TikTok', 'tiktok'], ['shorts', 'Shorts', 'youtube']],
        ctx.draft.safe_zone || '', v => ctx.set('safe_zone', v)));
  }

  FW.registerNodeStudio('render', { title: 'Монтаж', icon: 'film', input, settings, output, update });
})();
