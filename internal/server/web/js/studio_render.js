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

  const characters = ctx => ctx.target.part === 'characters';

  function input(ctx) {
    const last = ctx.data.last, m = last?.manifest || {}, cuts = m.cuts || [];
    const a = ctx.caps.assets || {};
    const encoder = m.encoder || ctx.caps.encoder || '—';
    const mix = ctx.data.audio_kind === 'mix', audio = ctx.data.audio_ms || voiceMs(m);
    const problem = a.problem && K.note('Перевірте права на аудіо', 'bad');
    if (problem) problem.title = a.problem;
    const stats = {
      music: K.stat('Музика', a.music ?? '—'),
      sfx: K.stat('Звуки', a.sfx ?? '—'),
      memes: K.stat('Меми', a.memes ?? '—'),
      overlays: K.stat('Накладки', a.overlays ?? '—')
    };
    return [
      K.group('Матеріал', last ? K.stats(K.stat(mix ? 'Звук відео' : 'Голос', audio ? M().sec(audio) : null), K.stat('Плани', cuts.length || null), K.stat('Повтори', cuts.length ? cuts.filter(c => c.loop).length : null))
        : K.empty('Немає матеріалу', FW.btn('До сценарію', () => FW.openNodeStudio({ type: 'script', brand: ctx.node.brand_id }), 'script')), ctx.data.narration && narration(ctx)),
      last?.hook && K.group('Напис на початку', el('p', { class: 'sm-hook', title: last.hook }, last.hook)),
      K.group(m.encoder ? 'Кодер' : 'Вибраний кодер', box('sd-tags', M().chip(encoderName(encoder), 'Кодер'), encoder !== 'auto' && ctx.caps.encoder === 'auto' && M().chip('Автовибір'))),
      K.group('Ваші файли', K.stats(stats.music, stats.sfx, stats.memes, stats.overlays), problem),
      FW.renderAssetsManager && K.group('Додати файли', FW.renderAssetsManager({
        cleanup: ctx.cleanup,
        ctx,
        kind: characters(ctx) ? 'mascots' : 'music',
        onChange: (kind, files, mutated) => {
          if (kind === 'mascots') { if (mutated) ctx.reloadHost?.(); return; }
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

  const noMusic = on => on ? '' : 'Спершу додайте й увімкніть музику';

  function settings(ctx) {
    const d = ctx.draft, a = ctx.caps.assets || {};
    const refs = ctx.smRefs = {};
    const row = (key, label, count, title, why = '') => {
      const empty = count === 0;
      const t = K.toggle(label, empty ? false : d[key], on => apply(ctx, { [key]: on }), { why: empty ? 'Файлів ще немає. Додайте їх кнопкою поруч' : why });
      if (title) t.title = title;
      refs[key] = t;
      if (!empty) return t;
      const addLink = FW.btn('Додати ' + label.toLowerCase().replace(/ка$/, 'ку'), () => ctx.smFocusAssetTab?.(key), null, 'link small');
      return box('u3-toggle-row', t, addLink);
    };
    const musicOn = Boolean(d.music) && a.music !== 0;
    refs.volume = K.slider({ label: 'Гучність музики', value: d.music_volume_pct, min: 0, max: 60, format: v => v + '%', why: noMusic(musicOn),
      onInput: v => ctx.set('music_volume_pct', v), marks: ['0', '30%', '60%'] });
    const host = FW.renderHostControls(ctx), first = characters(ctx);
    host.dataset.part = 'characters';
    const out = [
      first && host,
      K.group('Музика', row('music', 'Музика', a.music), refs.volume,
        row('ducking', 'Тихіше під голосом', null, 'Автоматичне приглушення музики', noMusic(musicOn))),
      !first && host,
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
        FW.off(sw, 'Файлів ще немає. Додайте їх кнопкою поруч');
        r[key].classList.add('off');
      }
    }
    if (r.ducking) {
      r.ducking.classList.toggle('off', !musicOn);
      FW.off(r.ducking.querySelector('.switch'), noMusic(musicOn));
    }
    if (r.volume) {
      FW.off(r.volume.querySelector('input'), noMusic(musicOn));
      r.volume.classList.toggle('sm-off', !musicOn);
    }
  }

  function subExportLinks(last) {
    if (!last?.variant_id || (!last.has_subs && !last.video)) return null;
    const base = '/media/variant/' + encodeURIComponent(last.variant_id) + '/';
    return box('sd-tags',
      el('a', { class: 'btn small', href: base + 'srt', download: 'subs.srt', title: 'Завантажити субтитри SRT' }, 'SRT'),
      el('a', { class: 'btn small', href: base + 'vtt', download: 'subs.vtt', title: 'Завантажити субтитри VTT' }, 'VTT'));
  }

  function output(ctx) {
    ctx.smStopVideo?.();
    ctx.smVoice?.pause();
    ctx.smMonitor = null;
    const last = ctx.data.last;
    const scenes = K.group('Сцени: як показувати', FW.stageScenes(ctx));
    if (!last) return [K.testResult(ctx), scenes, K.empty('Немає відео', FW.btn('До відео', async () => {
      await ctx.close();
      if (!ctx.panel.dialog.open) FW.go('videos');
    }, 'film'))];
    ctx.smPickerHost = box('u3-shot-host');
    ctx.smTL = box('sm-tl-host', timeline(ctx, last), ctx.smPickerHost);
    const phone = FW.renderPreview.phone(ctx, last, lengthMs);
    const links = subExportLinks(last);
    if (links) {
      const toggle = phone.querySelector('.u3-sub-toggle');
      if (toggle) toggle.after(links);
      else phone.append(links);
    }
    return [K.testResult(ctx), K.group('Останній монтаж', ctx.smTL), ...FW.montageCheck(ctx, last, lengthMs(last)), scenes, phone];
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
    const seek = e => seekClientX(e.currentTarget, e.clientX);
    const seekClientX = (laneEl, clientX) => {
      const r = laneEl.getBoundingClientRect();
      if (r.width && total) ctx.smMonitor?.seek((clientX - r.left) / r.width);
    };
    const lane = (cls, ...kids) => {
      const body = box('sm-lane ' + cls, kids);
      if (body.childElementCount === 0) body.classList.add('sm-blank');
      body.addEventListener('click', seek);
      return body;
    };

    const editable = Boolean(last.topic_id && last.story_revision);
    const video = lane('video', cuts.filter(c => c.start_ms >= 0 && c.start_ms < total && c.end_ms > c.start_ms).map(c => {
      const tip = `Сцена ${c.scene || 1} · ${K.time(c.start_ms)}–${K.time(c.end_ms)}${c.loop ? ' · повтор' : ''}${editable ? ' · натисніть для заміни кадру' : ''}`;
      const clip = place(el('span', {
        class: 'sm-clip u3-clip-btn', role: 'button', tabindex: 0, 'data-scene': String(c.scene || 1), title: tip,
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
      video.append(place(el('span', {
        class: 'sm-clip sm-strip u3-clip-btn', title: title + ' · ' + M().sec(total),
        onclick: e => {
          e.stopPropagation();
          seekClientX(video, e.clientX);
          FW.renderPreview?.pickShot?.(ctx, last, null, ctx.smPickerHost);
        }
      }, (thumbs.length ? thumbs : [cover]).filter(Boolean).map(src => el('img', { src, alt: '' }))), 0, total, total));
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
    const ruler = el('div', { class: 'sm-ruler' }, total > 0 && M().ruler(total, true));
    // The line follows the monitor and can be dragged by its head or anywhere along the ruler.
    const playhead = el('span', { class: 'u3-playhead', role: 'slider', tabindex: total > 0 ? 0 : -1, 'aria-label': 'Позиція на таймлайні',
      'aria-valuemin': 0, 'aria-valuemax': Math.round(total), 'aria-valuenow': 0,
      onkeydown: e => {
        const now = Number(playhead.getAttribute('aria-valuenow')) || 0;
        const to = { ArrowLeft: now - 1000, ArrowRight: now + 1000, Home: 0, End: total }[e.key];
        if (to === undefined || !total) return;
        e.preventDefault();
        ctx.smMonitor?.seek(to / total);
      } });
    const layer = box('u3-playhead-layer', playhead);
    if (total > 0) for (const handle of [ruler, playhead]) M().drag(handle, f => ctx.smMonitor?.seek(f), layer);
    ctx.smPlayhead = playhead;
    return box('sm-tl', box('sm-gutter'), ruler, rows.map(([glyph, label, body, keys, on, scope]) => {
      body.classList.toggle('off', !on);
      const title = label + ' · ' + (on ? 'вимкнути ' : 'увімкнути ') + scope;
      const eye = el('button', { type: 'button', class: 'btn ghost icon-only small sm-eye', 'aria-pressed': String(Boolean(on)),
        title, 'aria-label': title, 'data-track': keys[0],
        onclick: () => apply(ctx, Object.fromEntries(keys.map(k => [k, !on]))) }, icon(on ? 'eye' : 'eyeOff', 16));
      return [box('sm-gutter' + (on ? '' : ' off'), glyph, el('span', { class: 'ellipsis', title: label }, label), eye), body];
    }), layer);
  }

  // «Персонажі» of the simple mode is this studio with the host on top: the same settings live in one place.
  FW.registerNodeStudio('render', { title: 'Монтаж', icon: 'film', input, settings, output, update,
    name: ctx => characters(ctx) && 'Персонажі',
    drawn: (ctx, grid) => { if (characters(ctx) && getComputedStyle(grid).display === 'block') grid.querySelector('.ns-settings').scrollIntoView(); } });
})();
