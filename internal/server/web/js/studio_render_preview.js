'use strict';
// Render studio interactive preview: live subtitle overlay on the 9:16 phone frame
// and inline timeline shot swapper backed by /api/topics/{id}/shots + /api/studio/script/scene.
(() => {
  const { el, box, icon } = FW;
  const K = FW.studioKit;

  const FONT_STACKS = {
    'Montserrat-Bold': 'Montserrat, "Segoe UI", system-ui, sans-serif',
    'Inter-ExtraBold': 'Inter, "Segoe UI", system-ui, sans-serif',
    'Arial-Bold': 'Arial, Helvetica, sans-serif',
    'Impact': 'Impact, "Arial Black", sans-serif'
  };
  const DEFAULTS = {
    sub_font: 'Montserrat-Bold',
    sub_size: 64,
    sub_color: '#2EC4C4',
    sub_outline: 4,
    sub_pos_pct: 28
  };

  function applySubtitleStyles(ctx) {
    const preview = ctx._subPreview;
    if (!preview || !preview.sub.isConnected) return;
    const { frame, sub } = preview;
    const s = ctx.u3?.state || DEFAULTS;
    const w = frame.clientWidth || 200;
    const scale = w / 1080;
    const font = s.sub_font || DEFAULTS.sub_font;
    const color = /^#[0-9a-f]{6}$/i.test(s.sub_color) ? s.sub_color : DEFAULTS.sub_color;
    const sizePx = Math.max(8, (Number(s.sub_size) || DEFAULTS.sub_size) * scale);
    const outlinePx = Math.max(0, (Number(s.sub_outline) ?? DEFAULTS.sub_outline) * scale);
    const bottomPct = Math.max(10, Math.min(60, Number(s.sub_pos_pct) || DEFAULTS.sub_pos_pct));

    // CSSOM assignments only (CSP forbids style HTML attributes).
    sub.style.fontFamily = FONT_STACKS[font] || (font + ', sans-serif');
    sub.style.fontWeight = font === 'Montserrat-Bold' || font === 'Inter-ExtraBold' ? '800' : '700';
    sub.style.color = color;
    sub.style.fontSize = sizePx.toFixed(1) + 'px';
    sub.style.webkitTextStroke = outlinePx > 0 ? outlinePx.toFixed(2) + 'px #000' : '0px transparent';
    sub.style.textShadow = outlinePx > 0 ? '0 1px 3px rgb(0 0 0 / 85%)' : '0 1px 2px rgb(0 0 0 / 50%)';
    sub.style.bottom = bottomPct + '%';
  }

  function mountSubtitles(ctx, frame, hookText) {
    const text = String(hookText || '').trim() || 'Приклад тексту субтитрів';
    const sub = el('div', { class: 'u3-sub-preview', 'aria-hidden': 'true' }, text);
    frame.append(sub);
    ctx._subPreview = { frame, sub };
    ctx.smSubtitleSync = () => applySubtitleStyles(ctx);
    applySubtitleStyles(ctx);
    if (typeof ResizeObserver === 'function') {
      const ro = new ResizeObserver(() => applySubtitleStyles(ctx));
      ro.observe(frame);
      ctx.cleanup?.(() => ro.disconnect());
    }
    requestAnimationFrame(() => applySubtitleStyles(ctx));
    return sub;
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
    markClipSelection(ctx, cut ? (cut.scene ?? 0) : null);

    const close = () => {
      ctx._activeShotKey = '';
      ctx._shotPickTicket = (ctx._shotPickTicket || 0) + 1;
      markClipSelection(ctx, null);
      host.replaceChildren();
    };

    if (!last?.topic_id || !last?.story_revision || !cut) {
      const openScript = FW.btn('До Сценарію →', () => FW.openNodeStudio({ type: 'script', brand: ctx.node.brand_id }), null, 'link small');
      host.replaceChildren(box('u3-shot-picker u3-shot-locked',
        box('u3-shot-head', icon('info', 14), el('span', { class: 'ellipsis' }, 'Кадрівка недоступна для правки'),
          openScript, FW.ib('Закрити', 'close', close, 'small'))));
      return;
    }

    const ticket = ctx._shotPickTicket = (ctx._shotPickTicket || 0) + 1;
    const sceneIdx = cut.scene ?? 0;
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
          type: 'button',
          class: 'u3-shot-opt',
          'aria-pressed': String(current),
          disabled: current,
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
              variant_id: last.variant_id,
              scene_idx: sceneIdx,
              revision: last.story_revision,
              shot_id: s.id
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

  FW.renderPreview = {
    mountSubtitles,
    syncSubtitles: applySubtitleStyles,
    pickShot
  };
})();
