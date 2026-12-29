'use strict';
// Node Studio «Кадри»: what PP-OCR said about a shot, drawn on its picture, and the lightbox.
(() => {
  const { el, box, btn } = FW;
  const F = FW.scoutFilter;

  const score = (s, hits = s.text_hint?.hits ?? 0) => hits + '/' + (s.text_hint?.frames ?? 3);
  const title = (s, thr) => {
    const state = F.text(s);
    const dup = F.isDup(s, thr) && 'Дубль' + (Number.isInteger(s.hash_distance) && s.hash_distance >= 0 ? ' · відмінність ' + s.hash_distance : '');
    return ['PP-OCR: ' + (state === 'unscanned' ? 'не перевірено' : F.TEXT[F.kind(s)] + ' ' + score(s, state === 'clean' ? 0 : undefined)), dup].filter(Boolean).join(' · ');
  };
  const tag = s => {
    const state = F.text(s);
    return el('span', { class: 'st-plate st-text-tag' }, state !== 'unscanned' && el('i', { class: 'dot ' + (state === 'clean' ? 'ok' : 'warn') }),
      F.TEXT[F.kind(s)], state !== 'unscanned' && el('small', {}, score(s, state === 'clean' ? 0 : undefined)));
  };
  // The coordinates refer to the un-cropped middle still. Match object-fit: cover.
  const draw = (fig, s) => {
    fig.append(tag(s));
    const img = fig.querySelector('img'), boxes = s.text_hint?.boxes;
    if (F.text(s) !== 'text' || !img || !boxes?.length) return;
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
  FW.scoutHints = { isDup: F.isDup, title, draw };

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

  // pin and mark belong to the studio, so the gallery follows what was decided here.
  function openShotModal({ shot, topic, draft, sec, tone, mark, pin, reload }) {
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

    stage.append(tag(shot));
    if (F.text(shot) === 'text') renderModalRegions(stage, video, poster, shot.text_hint?.boxes);

    d.cleanup(() => {
      video.pause();
      video.removeAttribute('src');
      video.load();
    });

    const doubts = F.doubts(shot, draft).filter(reason => reason !== 'дубль');
    const origin = F.PLATFORMS[shot.source] || shot.source || F.PLATFORMS.local;
    const meta = [
      FW.pill(F.STATUS[F.status(shot)] + (shot.manual && shot.is_clean != null ? ' · вручну' : ''), tone),
      doubts.length > 0 && el('span', {}, 'За поточними межами: ' + doubts.join(', ')),
      el('span', {}, title(shot, draft.hash_distance)),
      el('span', {}, 'Джерело: ' + (shot.source_title ? shot.source_title + (shot.source === 'local' ? '' : ' · ' + origin) : origin)),
      shot.usage_count > 0 && el('span', {}, 'Використано ×' + shot.usage_count)
    ].filter(Boolean);
    const tags = Array.isArray(shot.visual_tags) && shot.visual_tags.length > 0
      && box('u2-shot-tags-list', shot.visual_tags.map(t => el('span', { class: 'sd-tag' }, t)));
    d.body.append(stage, box('u2-shot-info', box('u2-shot-info-row', meta), tags || null), box('u2-shot-info-row', el('span', {}, 'Права'), FW.footageRights.line(shot.id, reload)), FW.ids(shot.id));

    const markShot = async clean => {
      await mark(clean);
      d.close();
    };
    d.foot.append(...[
      shot.is_clean !== true && btn('Прийняти', () => markShot(true), 'check', 'primary'),
      shot.is_clean !== false && btn('У брак', () => markShot(false), 'close', 'danger'),
      btn(shot.pin_hook ? 'Зняти зі старту' : 'На старт', () => pin(d.close), 'pin', '', {
        'aria-pressed': String(Boolean(shot.pin_hook)),
        why: shot.pin_hook ? '' : shot.is_clean !== true ? 'Спершу прийміть кадр' : shot.usage_count >= 3 && 'Кадр уже використано тричі'
      }),
      topic && btn('Відкрити галерею', () => { d.close(); FW.openGallery(topic, shot.id); }, 'external', 'ghost')
    ].filter(Boolean));
  }

  FW.scoutModal = { openShotModal };
})();
