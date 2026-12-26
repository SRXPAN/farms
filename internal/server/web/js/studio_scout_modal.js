'use strict';
// Node Studio «Пошук + Vision»: what PP-OCR said about a shot, drawn on its picture, and the lightbox.
(() => {
  const { el, box, btn } = FW;
  const LABELS = { clear: 'Чистий', text: 'Текст', hud: 'HUD', captions: 'Субтитри', duplicate: 'Дубль' };

  const ocrState = s => {
    if (['unscanned', 'clean', 'text_detected'].includes(s.ocr_status)) return s.ocr_status;
    if (!s.text_hint) return 'unscanned';
    if (s.text_hint.label === 'duplicate') return 'duplicate';
    return Number(s.text_hint.hits) > 0 ? 'text_detected' : 'clean';
  };
  const isDup = (s, thr = 6) =>
    s.text_hint?.label === 'duplicate' || (Number.isInteger(s.hash_distance) && s.hash_distance >= 0 && s.hash_distance <= thr);
  const score = (s, hits = s.text_hint?.hits ?? 0) => hits + '/' + (s.text_hint?.frames ?? 3);
  const title = (s, thr) => {
    if (isDup(s, thr)) return 'Дубль' + (Number.isInteger(s.hash_distance) && s.hash_distance >= 0 ? ' · відмінність ' + s.hash_distance : '');
    const state = ocrState(s);
    return 'PP-OCR · ' + (state === 'unscanned' ? 'не перевірено' : state === 'clean' ? 'Чистий ' + score(s, 0)
      : (LABELS[s.text_hint?.label] || 'Текст') + ' ' + score(s));
  };
  const tag = (s, thr) => {
    const state = isDup(s, thr) ? 'duplicate' : ocrState(s);
    const [tone, text, count] = {
      duplicate: ['', LABELS.duplicate], unscanned: ['', 'Не перевірено'], clean: ['ok', LABELS.clear, score(s, 0)]
    }[state] || ['warn', LABELS[s.text_hint?.label] || 'Текст', score(s)];
    return el('span', { class: 'st-plate st-text-tag' }, tone && el('i', { class: 'dot ' + tone }), text, count && el('small', {}, count));
  };
  // The coordinates refer to the un-cropped middle still. Match object-fit: cover.
  const draw = (fig, s, thr) => {
    fig.append(tag(s, thr));
    const img = fig.querySelector('img'), boxes = s.text_hint?.boxes;
    if (ocrState(s) !== 'text_detected' || !img || !boxes?.length) return;
    const paint = () => {
      const w = img.naturalWidth, h = img.naturalHeight;
      if (w && h) fig.append(regions(boxes, w, h, 'st-regions', 'xMidYMid slice'));
    };
    if (img.complete) paint();
    else img.addEventListener('load', paint, { once: true });
  };
  const regions = (boxes, w, h, cls, fit) => FW.svg('svg', { class: cls, 'aria-hidden': 'true', viewBox: '0 0 ' + w + ' ' + h, preserveAspectRatio: fit },
    ...boxes.map(([x, y, x2, y2]) => FW.svg('rect', { x: x * w / 1000, y: y * h / 1000, rx: 2, 'vector-effect': 'non-scaling-stroke',
      width: Math.max(1, (x2 - x) * w / 1000), height: Math.max(1, (y2 - y) * h / 1000) })));
  FW.scoutHints = { ocrState, isDup, title, tag, draw, update: (fig, s, thr) => fig.querySelector('.st-text-tag')?.replaceWith(tag(s, thr)) };

  function renderModalRegions(stage, video, poster, boxes) {
    if (!Array.isArray(boxes) || !boxes.length) return;
    const draw = (w, ht) => {
      if (!w || !ht || !stage.isConnected) return;
      stage.querySelector('.u2-modal-regions')?.remove();
      stage.append(regions(boxes, w, ht, 'u2-modal-regions', 'xMidYMid meet'));
    };
    video.addEventListener('loadedmetadata', () => draw(video.videoWidth, video.videoHeight), { once: true });
    if (poster) {
      if (poster.complete && poster.naturalWidth) draw(poster.naturalWidth, poster.naturalHeight);
      else poster.addEventListener('load', () => {
        if (!video.videoWidth) draw(poster.naturalWidth, poster.naturalHeight);
      }, { once: true });
    }
  }

  function openShotModal({ ctx, shot, topic, verdict, tone, thr, sec, mark }) {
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

    stage.append(tag(shot, thr));
    if (ocrState(shot) === 'text_detected') renderModalRegions(stage, video, poster, shot.text_hint?.boxes);

    d.cleanup(() => {
      video.pause();
      video.removeAttribute('src');
      video.load();
    });

    const sourceText = shot.source === 'pexels' ? 'Pexels' : shot.source === 'pixabay' ? 'Pixabay' : 'свій файл';
    const meta = [
      FW.pill(verdict || 'Без оцінки', tone === 'muted' ? '' : tone),
      el('span', {}, title(shot, thr)),
      el('span', {}, 'Джерело: ' + sourceText),
      shot.usage_count > 0 && el('span', {}, 'Використано ×' + shot.usage_count)
    ].filter(Boolean);
    const tags = Array.isArray(shot.visual_tags) && shot.visual_tags.length > 0
      && box('u2-shot-tags-list', shot.visual_tags.map(t => el('span', { class: 'sd-tag' }, t)));
    d.body.append(stage, box('u2-shot-info', box('u2-shot-info-row', meta), tags || null), FW.ids(shot.id));

    const markShot = async clean => {
      await mark(clean);
      d.close();
    };
    const pinShot = async () => {
      const next = !shot.pin_hook;
      await FW.send('shots/' + encodeURIComponent(shot.id) + '/pin', { pinned: next },
        next ? 'Кадр закріплено на старт' : 'Закріплення знято');
      d.close();
      await ctx.reload();
    };
    d.foot.append(...[
      shot.is_clean !== true && btn(shot.is_clean === false ? 'Повернути' : 'Придатний', () => markShot(true), 'check', 'primary'),
      shot.is_clean !== false && btn('У брак', () => markShot(false), 'close', 'danger'),
      btn(shot.pin_hook ? 'Зняти зі старту' : 'На старт', pinShot, 'pin', '', {
        'aria-pressed': String(Boolean(shot.pin_hook)),
        disabled: !shot.pin_hook && (shot.is_clean !== true || shot.usage_count >= 3)
      }),
      topic && btn('Відкрити галерею', () => { d.close(); FW.openGallery(topic, shot.id); }, 'external', 'ghost')
    ].filter(Boolean));
  }

  FW.scoutModal = { openShotModal };
})();
