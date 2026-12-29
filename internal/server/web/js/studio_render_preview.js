'use strict';
// Render studio interactive preview: 9:16 phone player, live subtitle style toggle,
// synced playhead & inline timeline shot swapper.
(() => {
  const { el, box, icon } = FW;
  const K = FW.studioKit;

  const FONT_STACKS = {
    'Montserrat-Bold': 'Montserrat, "Segoe UI", system-ui, sans-serif',
    'Montserrat-ExtraBold': '"Montserrat ExtraBold", Montserrat, "Segoe UI", system-ui, sans-serif',
    'Oswald-Bold': 'Oswald, "Arial Narrow", Impact, sans-serif'
  };
  const DEFAULTS = {
    sub_font: 'Montserrat-Bold', sub_size: 64, sub_color: '#2EC4C4', sub_outline: 4, sub_pos_pct: 28
  };

  function applySubtitleStyles(ctx) {
    const preview = ctx._subPreview;
    if (!preview || !preview.sub.isConnected) return;
    const { frame, sub } = preview;
    const visible = ctx._subStylePreview !== false;
    sub.hidden = !visible;
    if (!visible) return;
    sub.classList.toggle('is-overlay', Boolean(ctx._subHasBurnedSubs));
    const s = ctx.u3?.state || DEFAULTS;
    const w = frame.clientWidth || 200;
    const scale = w / 1080;
    const font = s.sub_font || DEFAULTS.sub_font;
    const color = /^#[0-9a-f]{6}$/i.test(s.sub_color) ? s.sub_color : DEFAULTS.sub_color;
    const sizePx = Math.max(8, (Number(s.sub_size) || DEFAULTS.sub_size) * scale);
    const outlinePx = Math.max(0, (Number(s.sub_outline) ?? DEFAULTS.sub_outline) * scale);
    const bottomPct = Math.max(25, Math.min(50, Number(s.sub_pos_pct) || DEFAULTS.sub_pos_pct));

    // CSSOM assignments only (CSP forbids style HTML attributes).
    sub.style.fontFamily = FONT_STACKS[font] || (font + ', sans-serif');
    sub.style.fontWeight = font === 'Montserrat-ExtraBold' ? '800' : '700';
    sub.style.color = color;
    sub.style.fontSize = sizePx.toFixed(1) + 'px';
    sub.style.webkitTextStroke = outlinePx > 0 ? outlinePx.toFixed(2) + 'px #000' : '0px transparent';
    sub.style.textShadow = outlinePx > 0 ? '0 1px 3px rgb(0 0 0 / 85%)' : '0 1px 2px rgb(0 0 0 / 50%)';
    sub.style.bottom = bottomPct + '%';
  }

  function mountSubtitles(ctx, frame, hookText, hasSubs = false) {
    const vidId = ctx.data?.last?.variant_id || '';
    if (ctx._subPreviewVariant !== vidId) {
      ctx._subPreviewVariant = vidId;
      ctx._subStylePreview = !hasSubs;
    }
    ctx._subHasBurnedSubs = Boolean(hasSubs);
    const text = String(hookText || '').trim() || 'Приклад тексту субтитрів';
    const sub = el('div', { class: 'u3-sub-preview', 'aria-hidden': 'true' }, text);
    frame.append(sub);
    ctx._subPreview = { frame, sub };
    ctx.smSubtitleSync = () => applySubtitleStyles(ctx);
    applySubtitleStyles(ctx);
    if (typeof ResizeObserver === 'function') {
      // Every redraw of the column brings a new frame: one observer per studio follows the latest.
      if (!ctx._subObserver) {
        ctx._subObserver = new ResizeObserver(() => applySubtitleStyles(ctx));
        ctx.cleanup?.(() => ctx._subObserver.disconnect());
      }
      ctx._subObserver.disconnect();
      ctx._subObserver.observe(frame);
    }
    requestAnimationFrame(() => applySubtitleStyles(ctx));
    return sub;
  }

  function phone(ctx, last, lengthMs) {
    const frame = box('sm-phone');
    const safe = box('sm-safe', ['top', 'bottom', 'right'].map(z => el('i', { class: 'sm-zone ' + z })),
      box('sm-social', ['heart', 'comment', 'share'].map(name => icon(name, 22))), box('sm-caption', el('i'), el('i')));
    const video = el('video', { playsinline: true, poster: last.cover || ctx.data.first_frame || null, 'aria-label': 'Останній монтаж' });
    const label = el('small', { role: 'status' });
    const canRerender = Boolean(last.remount);
    const rerenderBtn = FW.btn('Змонтувати знову', async () => {
      if (ctx.dirty) {
        if (!await FW.confirm('Зберегти й змонтувати знову?', 'Змінені параметри монтажу буде збережено перед новим рендером.', 'Зберегти й запустити')) return;
        await ctx.save();
        if (ctx.dirty) return;
      } else if (!await FW.confirm('Змонтувати відео знову?', 'Текст і кадри ті самі. Титри, звук і монтаж буде зроблено наново, перевірка якості почнеться спочатку. Незмінена озвучка не повторюється.', 'Змонтувати')) {
        return;
      }
      const revision = ctx.data.last?.variant_id === last.variant_id ? ctx.data.last.remount : last.remount;
      await K.remount(ctx, last.variant_id, revision);
    }, 'refresh', 'tonal', {
      why: !canRerender && 'Доступно лише до планування публікації',
      title: 'Зробити монтаж наново з тим самим текстом'
    });

    const button = FW.ib('Відтворити', 'play', toggle);
    FW.off(button, last.video ? '' : 'Файла відео немає');
    const play = el('button', { type: 'button', class: 'sm-play-over', title: 'Відтворити відео', 'aria-label': 'Відтворити відео',
      onclick: () => FW.busy(button, toggle) }, icon('play', 24));
    const clock = el('small', { class: 'sm-clock' });
    const scrub = el('input', { type: 'range', class: 'sm-scrub', value: 0, min: 0, max: 1000, 'aria-label': 'Позиція відео',
      oninput: e => seek(Number(e.target.value) / 1000) });
    play.hidden = !last.video;
    FW.off(scrub, last.video ? '' : 'Файла відео немає');
    frame.append(video);
    mountSubtitles(ctx, frame, last.hook, last.has_subs);
    frame.append(play, safe);

    const styleSwitch = K.toggle('Субтитри з налаштувань', ctx._subStylePreview !== false, on => {
      ctx._subStylePreview = on;
      applySubtitleStyles(ctx);
    }, { hint: last.has_subs ? 'У відео вже є титри' : '' });
    styleSwitch.classList.add('u3-sub-toggle');

    const controller = new AbortController();
    const { signal } = controller;
    let url = '', loading, pending = null, playback = 0, raf = 0;
    const duration = () => Number.isFinite(video.duration) && video.duration > 0 ? video.duration : lengthMs(last) / 1000;
    const paint = () => {
      const seconds = duration();
      const f = pending ?? (seconds ? Math.min(1, video.currentTime / seconds) : 0);
      scrub.value = Math.round(f * 1000);
      K.paintRange(scrub);
      clock.textContent = K.time(f * seconds * 1000) + ' / ' + K.time(seconds * 1000);
      scrub.setAttribute('aria-valuetext', clock.textContent);
      if (ctx.smPlayhead) {
        ctx.smPlayhead.style.left = (f * 100) + '%';
        ctx.smPlayhead.setAttribute('aria-valuenow', Math.round(f * seconds * 1000));
        ctx.smPlayhead.setAttribute('aria-valuetext', K.time(f * seconds * 1000));
      }
      for (const cursor of ctx.smCursors || []) cursor.style.left = (f * 100) + '%';
    };
    const tick = () => {
      paint();
      raf = !video.paused && !signal.aborted ? requestAnimationFrame(tick) : 0;
    };
    const sync = () => {
      const d = ctx.draft;
      video.hidden = d.preview_video === false;
      video.muted = d.preview_voice === false;
      safe.className = 'sm-safe' + (d.safe_zone ? ' ' + d.safe_zone : '');
      safe.hidden = !d.safe_zone;
      label.textContent = [video.hidden && 'Відео приховано', video.muted && 'Звук вимкнено'].filter(Boolean).join(' · ');
      label.hidden = !label.textContent;
      paint();
    };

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
      button.replaceChildren(icon(video.paused ? 'play' : 'pause', 20));
      button.title = video.paused ? 'Відтворити' : 'Пауза';
      button.setAttribute('aria-label', button.title);
      cancelAnimationFrame(raf);
      if (!video.paused) raf = requestAnimationFrame(tick);
      else paint();
    };
    video.addEventListener('loadedmetadata', () => {
      play.hidden = true;
      if (pending == null) paint();
      else seek(pending);
    }, { signal });
    video.addEventListener('timeupdate', paint, { signal });
    video.addEventListener('seeked', paint, { signal });
    video.addEventListener('play', transport, { signal });
    video.addEventListener('pause', transport, { signal });
    video.addEventListener('click', () => FW.busy(button, toggle), { signal });
    // Starts where the author has pointed, also when the video is not loaded yet.
    const playFrom = async f => { seek(f); if (video.paused) await toggle(); };
    ctx.smMonitor = { pause() { playback++; video.pause(); }, sync, seek, paint, playFrom };
    if (!ctx.smStopVideo) ctx.cleanup(() => ctx.smStopVideo());
    ctx.smStopVideo = () => {
      if (signal.aborted) return;
      cancelAnimationFrame(raf);
      controller.abort();
      video.pause();
      video.removeAttribute('src');
      video.load();
      if (url) URL.revokeObjectURL(url);
    };
    sync();
    return box('sm-phone-box', box('sm-monitor', frame, box('sm-transport', button, scrub, clock), label),
      box('sm-side', K.group('Перегляд', styleSwitch),
        K.group('Безпечна зона', K.segmented('Безпечна зона', [['', 'Без сітки'], ['tiktok', 'TikTok'], ['shorts', 'Shorts']],
          ctx.draft.safe_zone || '', v => ctx.set('safe_zone', v))),
        K.group('Це відео', rerenderBtn, !canRerender && K.note('Доступно лише до планування публікації'))));
  }

  function markClipSelection(ctx, sceneIdx) {
    if (!ctx.smTL) return;
    for (const clip of ctx.smTL.querySelectorAll('.u3-clip-btn')) {
      const active = sceneIdx != null && Number(clip.dataset.scene) === sceneIdx;
      clip.setAttribute('aria-current', active ? 'true' : 'false');
    }
  }

  async function pickShot(ctx, last, cut, host) {
    if (!host) return;
    const key = cut ? String(cut.scene ?? 0) + ':' + (cut.shot_id || '') : 'locked';
    if (ctx._activeShotKey === key && host.childElementCount) {
      ctx._activeShotKey = '';
      markClipSelection(ctx, null);
      host.replaceChildren();
      return;
    }
    ctx._activeShotKey = key;
    markClipSelection(ctx, cut ? (cut.scene || 1) : null);

    const close = () => {
      ctx._activeShotKey = '';
      ctx._shotPickTicket = (ctx._shotPickTicket || 0) + 1;
      markClipSelection(ctx, null);
      host.replaceChildren();
    };

    if (!last?.topic_id || !last?.story_revision || !cut) {
      const openScript = FW.btn('До сценарію', () => FW.openNodeStudio({ type: 'script', brand: ctx.node.brand_id }), null, 'link small');
      host.replaceChildren(box('u3-shot-picker u3-shot-locked',
        box('u3-shot-head', icon('info', 14), el('span', { class: 'ellipsis' }, 'Кадрівка недоступна для правки'),
          openScript, FW.ib('Закрити', 'close', close, 'small'))));
      return;
    }

    const ticket = ctx._shotPickTicket = (ctx._shotPickTicket || 0) + 1;
    const sceneIdx = Math.max(0, (cut.scene || 1) - 1); // cuts are numbered from 1, scenes of the text from 0
    const head = box('u3-shot-head',
      el('strong', { class: 'ellipsis' }, 'Заміна кадру · Сцена ' + (sceneIdx + 1)),
      FW.ib('Закрити', 'close', close, 'small'));
    host.replaceChildren(box('u3-shot-picker', head, K.note('Завантаження кадрів…')));

    try {
      const shots = await FW.get('topics/' + encodeURIComponent(last.topic_id) + '/shots');
      if (ticket !== ctx._shotPickTicket || !ctx.panel.dialog.open) return;
      const clean = (Array.isArray(shots) ? shots : []).filter(s => s.is_clean === true && s.has_video !== false);
      if (!clean.length) {
        const scoutBtn = FW.btn('Пошук кадрів', () => FW.openNodeStudio({
          type: 'scout', brand: ctx.node.brand_id, topic: last.topic_id
        }), 'search', 'small');
        host.replaceChildren(box('u3-shot-picker', head, K.note('Немає чистих кадрів у темі'), scoutBtn));
        return;
      }
      const grid = box('u3-shot-grid');
      const cards = clean.map((s, idx) => {
        const current = s.id === cut.shot_id;
        const sec = s.duration_ms > 0 ? (s.duration_ms / 1000).toFixed(1) + ' с' : 'Кадр';
        const tags = (s.visual_tags || []).slice(0, 2).join(', ');
        const caption = tags ? sec + ' · ' + tags : sec + ' · #' + (idx + 1);
        const btn = el('button', {
          type: 'button', class: 'u3-shot-opt', 'aria-pressed': String(current), why: current && 'Цей кадр уже у відео',
          title: current ? 'Поточний кадр' : 'Замінити на цей кадр'
        },
        s.has_thumb !== false
          ? el('img', { src: '/media/shot/' + encodeURIComponent(s.id) + '/thumb', alt: '', loading: 'lazy', decoding: 'async' })
          : box('u3-shot-empty', icon('film', 16)),
        el('small', { class: 'ellipsis' }, caption));
        btn.addEventListener('click', async () => {
          if (current) return;
          for (const b of cards) b.disabled = true;
          try {
            await FW.send('studio/script/scene', {
              variant_id: last.variant_id, scene_idx: sceneIdx, revision: last.story_revision, shot_id: s.id
            }, 'Кадр сцени оновлено', 'PUT');
            ctx._activeShotKey = '';
            await ctx.reload();
          } catch (err) {
            FW.toast(FW.errorText(err), 'bad');
            for (const b of cards) b.disabled = b.getAttribute('aria-pressed') === 'true';
          }
        });
        return btn;
      });
      grid.append(...cards);
      host.replaceChildren(box('u3-shot-picker', head, grid));
    } catch (err) {
      if (ticket !== ctx._shotPickTicket || !ctx.panel.dialog.open) return;
      host.replaceChildren(box('u3-shot-picker', head, K.note(FW.errorText(err), 'bad')));
    }
  }

  FW.renderPreview = { mountSubtitles, syncSubtitles: applySubtitleStyles, pickShot, phone };
})();
