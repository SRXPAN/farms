'use strict';
// Lightbox modal & OCR region overlay helpers for Node Studio «Пошук + Vision».
(() => {
  const { el, box, btn } = FW;

  function renderModalRegions(stage, video, poster, boxes) {
    if (!Array.isArray(boxes) || !boxes.length) return;
    const draw = (w, ht) => {
      if (!w || !ht || !stage.isConnected) return;
      stage.querySelector('.u2-modal-regions')?.remove();
      const rects = boxes.map(([x, y, x2, y2]) => FW.svg('rect', {
        x: x * w / 1000, y: y * ht / 1000,
        width: Math.max(1, (x2 - x) * w / 1000), height: Math.max(1, (y2 - y) * ht / 1000),
        rx: 2, 'vector-effect': 'non-scaling-stroke'
      }));
      stage.append(FW.svg('svg', {
        class: 'u2-modal-regions', 'aria-hidden': 'true',
        viewBox: '0 0 ' + w + ' ' + ht, preserveAspectRatio: 'xMidYMid meet'
      }, ...rects));
    };
    video.addEventListener('loadedmetadata', () => draw(video.videoWidth, video.videoHeight), { once: true });
    if (poster) {
      if (poster.complete && poster.naturalWidth) draw(poster.naturalWidth, poster.naturalHeight);
      else poster.addEventListener('load', () => {
        if (!video.videoWidth) draw(poster.naturalWidth, poster.naturalHeight);
      }, { once: true });
    }
  }

  function openShotModal({ ctx, shot, topic, verdict, ocrState, isDuplicate, hintLabel, sec }) {
    const d = FW.drawer('Кадр · ' + sec(shot.duration_ms), 'u2-shot-modal');
    const stage = box('u2-shot-stage');
    const video = el('video', {
      class: 'u2-shot-video', controls: true, autoplay: true, muted: true, playsinline: true, loop: true,
      poster: shot.thumb || '', src: '/media/shot/' + encodeURIComponent(shot.id) + '/video'
    });
    video.muted = true;
    const poster = shot.thumb ? el('img', { class: 'u2-shot-poster', src: shot.thumb, alt: 'Кадр', hidden: true }) : null;
    video.addEventListener('error', () => {
      video.hidden = true;
      if (poster) poster.hidden = false;
    });
    stage.append(video, poster || '');

    const h = shot.text_hint || {};
    const labels = { clear: 'Чистий', text: 'Текст', hud: 'HUD', captions: 'Субтитри', duplicate: 'Дубль' };
    if (isDuplicate || h.label === 'duplicate') {
      stage.append(el('span', { class: 'st-text-tag unverified' }, labels.duplicate));
    } else if (ocrState === 'unscanned') {
      stage.append(el('span', { class: 'st-text-tag unverified' }, 'Не перевірено'));
    } else if (ocrState === 'clean') {
      stage.append(el('span', { class: 'st-text-tag clean' }, labels.clear,
        el('small', {}, '0/' + (h.frames ?? 3))));
    } else {
      stage.append(el('span', { class: 'st-text-tag flagged' }, labels[h.label] || labels.text,
        el('small', {}, (h.hits ?? 0) + '/' + (h.frames ?? 3))));
    }
    if (ocrState === 'text_detected') {
      renderModalRegions(stage, video, poster, h.boxes);
    }

    d.cleanup(() => {
      video.pause();
      video.removeAttribute('src');
      video.load();
    });

    const statusTone = shot.is_clean === true ? 'ok' : shot.is_clean === false ? 'bad' : 'warn';
    const sourceText = shot.source === 'pexels' ? 'Pexels' : shot.source === 'pixabay' ? 'Pixabay' : shot.source || 'Локальний';
    const meta = [
      FW.pill(verdict || 'Без оцінки', statusTone),
      el('span', {}, hintLabel),
      el('span', {}, 'Джерело: ' + sourceText),
      Number.isInteger(shot.hash_distance) && shot.hash_distance >= 0 && el('span', {}, 'dhash ' + shot.hash_distance),
      shot.usage_count > 0 && el('span', {}, 'Використано ×' + shot.usage_count)
    ].filter(Boolean);
    const tags = Array.isArray(shot.visual_tags) && shot.visual_tags.length > 0
      && box('u2-shot-tags-list', shot.visual_tags.map(t => el('span', { class: 'u2-shot-tag' }, t)));
    d.body.append(stage, box('u2-shot-info', box('u2-shot-info-row', meta), tags || null), FW.ids(shot.id));

    const markShot = async clean => {
      await FW.send('shots/' + encodeURIComponent(shot.id) + '/mark', { clean },
        clean ? 'Кадр позначено придатним' : 'Кадр відправлено у брак');
      d.close();
      await ctx.reload();
    };
    const pinShot = async () => {
      const next = !shot.pin_hook;
      await FW.send('shots/' + encodeURIComponent(shot.id) + '/pin', { pinned: next },
        next ? 'Кадр закріплено на старт' : 'Закріплення знято');
      d.close();
      await ctx.reload();
    };
    d.foot.append(
      btn('Придатне', () => markShot(true), 'check', shot.is_clean === true ? 'small primary' : 'small', { disabled: shot.is_clean === true }),
      btn('У брак', () => markShot(false), 'close', shot.is_clean === false ? 'small danger solid' : 'small danger', { disabled: shot.is_clean === false }),
      btn(shot.pin_hook ? 'Зняти хук' : 'Закріпити хук', pinShot, 'pin', shot.pin_hook ? 'small primary' : 'small', {
        'aria-pressed': String(Boolean(shot.pin_hook)),
        disabled: !shot.pin_hook && (shot.is_clean !== true || shot.usage_count >= 3)
      }),
      topic && btn('Відкрити галерею', () => { d.close(); FW.openGallery(topic, shot.id); }, 'external', 'small ghost')
    );
  }

  FW.scoutModal = { openShotModal };
})();
