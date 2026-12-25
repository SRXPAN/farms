'use strict';
// Gallery interactions: skimming a video under the pointer, preview modal, quick actions on
// every card, arrow keys between cards and batch selection.
(() => {
  const { el, box, icon, btn } = FW;
  const STUCK = new Set(['FAILED', 'QUARANTINE', 'NEEDS_HUMAN']);
  const LIVE_OR_QUEUED = new Set(['PUBLISHED', 'DRAFT_UPLOADED', 'SCHEDULED', 'EXPORTED', 'PUBLISHING']);
  const ACTIVE_PUB = p => !['CANCELLED', 'SUPERSEDED'].includes(p.status);
  const approvable = v => v?.status === 'REVIEW_BUFFER' && v.qc_status !== 'FAILED';
  const retryable = v => STUCK.has(v?.status);
  const selectable = v => approvable(v) || retryable(v);
  const rejectable = (v, posts) => ['REVIEW_BUFFER', 'READY'].includes(v?.status) && !posts.some(ACTIVE_PUB);

  // ---------- skimming & preview modal ----------
  const blobs = new Map();
  async function blobOf(v, signal) {
    const key = v.id + '|' + (v.updated_at || '');
    if (blobs.has(key)) return blobs.get(key);
    const res = await fetch('/media/variant/' + encodeURIComponent(v.id) + '/video', signal ? { signal } : undefined);
    if (!res.ok) throw Error('Не вдалося завантажити відео');
    const url = URL.createObjectURL(await res.blob());
    blobs.set(key, url);
    if (blobs.size > 3) {
      const [old, gone] = blobs.entries().next().value;
      blobs.delete(old);
      URL.revokeObjectURL(gone);
    }
    return url;
  }

  FW.previewVideoModal = v => {
    if (!v?.has_video) return FW.toast('Відео ще не змонтовано', 'warn');
    const title = FW.videoName(v);
    const d = FW.drawer(title, 'wide');
    let videoEl = null, blobUrl = '';
    d.cleanup(() => {
      if (blobUrl) FW.releaseVideo(videoEl, blobUrl);
      videoEl = null;
      blobUrl = '';
    });
    FW.readDrawer(d, async () => {
      const res = await fetch('/media/variant/' + encodeURIComponent(v.id) + '/video');
      if (!res.ok) throw Error('Не вдалося завантажити відео');
      const url = URL.createObjectURL(await res.blob());
      if (!d.dialog.open) { URL.revokeObjectURL(url); return null; }
      blobUrl = url;
      videoEl = el('video', {
        class: 'studio-video preview-modal-video', controls: true, autoplay: true, playsinline: true,
        preload: 'auto', src: url, poster: v.has_cover ? '/media/variant/' + encodeURIComponent(v.id) + '/cover' : null
      });
      videoEl.play().catch(() => {});
      return box('preview-modal-stage', videoEl);
    });
  };

  let skim = null;
  function stop() {
    if (!skim) return;
    clearTimeout(skim.timer);
    skim.ctl.abort();
    skim.video?.pause();
    skim.video?.remove();
    skim.bar?.remove();
    skim.thumb.classList.remove('skimming');
    skim = null;
  }
  function seek(state) {
    const { video, bar, ratio } = state;
    bar?.style.setProperty('--at', ratio.toFixed(3));
    if (!(video?.duration > 0)) return;
    if (video.seeking) { state.pending = true; return; }
    video.currentTime = Math.max(0, Math.min(video.duration - .05, ratio * video.duration));
  }
  function start(thumb, v) {
    if (!v.has_video || !matchMedia('(hover: hover)').matches || skim?.thumb === thumb) return;
    stop();
    const state = skim = { thumb, ctl: new AbortController(), ratio: 0 };
    state.timer = setTimeout(async () => {
      try {
        const src = await blobOf(v, state.ctl.signal);
        if (skim !== state || !thumb.isConnected) return;
        const video = el('video', { class: 'thumb-live', playsinline: true, preload: 'auto', 'aria-hidden': 'true' });
        video.muted = true;
        video.addEventListener('loadeddata', () => { thumb.classList.add('skimming'); seek(state); }, { once: true });
        video.addEventListener('seeked', () => { if (state.pending) { state.pending = false; seek(state); } });
        state.video = video;
        state.bar = el('i', { class: 'thumb-scrub', 'aria-hidden': 'true' });
        video.src = src;
        thumb.append(video, state.bar);
      } catch { /* aborted or unreadable: the cover stays */ }
    }, 220);
  }
  function move(e, thumb) {
    if (skim?.thumb !== thumb) return;
    const r = thumb.getBoundingClientRect();
    skim.ratio = Math.max(0, Math.min(1, (e.clientX - r.left) / r.width));
    seek(skim);
  }

  // ---------- quick actions ----------
  const quickBtn = (title, glyph, fn, tone = '') => btn(null, fn, glyph, ('icon-only quick ' + tone).trim(), { title, 'aria-label': title });
  function quick(v, posts) {
    const steps = FW.videoStages(v, posts);
    const step = steps.find(s => s.state === 'bad') || steps.find(s => s.state === 'active');
    const items = [
      v.has_video && quickBtn('Прев’ю', 'play', () => FW.previewVideoModal(v)),
      v.status === 'REVIEW_BUFFER' && quickBtn('Схвалити', 'check', () => FW.approve(v), 'ok'),
      retryable(v) && quickBtn('Повторити', 'refresh', async () => {
        await FW.send('retry', { entity: 'variant', id: v.id, force: false }, 'Повернуто в чергу');
        await FW.refresh();
      }),
      step && quickBtn('Студія: ' + step.label, step.glyph, () => FW.openStage(v, posts, step.key))
    ].filter(Boolean);
    return items.length ? box('video-quick', items) : null;
  }

  function cardActions(v, posts) {
    const readyToPublish = v.status === 'READY' && !posts.some(p => LIVE_OR_QUEUED.has(p.status));
    const canDelete = rejectable(v, posts);
    const openStudio = () => FW.studio(v.id, posts[0]?.id || v.publication_id);
    const del = async () => {
      if (!await FW.confirm('Відхилити відео?', FW.videoName(v) + ' буде перенесено у відхилені.', 'Видалити', true)) return;
      await FW.send('variants/' + encodeURIComponent(v.id) + '/reject', {}, 'Відео відхилено');
      await FW.refresh();
    };
    return box('video-actions',
      btn('Прев’ю', () => FW.previewVideoModal(v), 'play', 'small', { disabled: !v.has_video, title: v.has_video ? 'Переглянути відео' : 'Відео ще не змонтовано' }),
      btn('У студію', openStudio, 'sliders', 'small', { title: 'Відкрити студію' }),
      readyToPublish && btn('У публікацію', FW.exportAll, 'send', 'small', { title: 'Запланувати готові відео' }),
      canDelete && FW.ib('Видалити', 'trash', del, 'small danger'));
  }

  FW.videoTile = (card, v, posts = []) => {
    const thumb = card.querySelector('.thumb');
    const tile = box('video-tile', card, quick(v, posts), cardActions(v, posts),
      selectable(v) && el('span', { class: 'tile-check', 'aria-hidden': 'true' }, icon('check', 14)));
    tile.dataset.video = v.id;
    if (thumb) {
      tile.addEventListener('pointerenter', () => start(thumb, v));
      tile.addEventListener('pointermove', e => move(e, thumb));
      tile.addEventListener('pointerleave', stop);
    }
    return tile;
  };

  // ---------- selection ----------
  const pick = { on: false, ids: new Set(), last: '', items: [], grid: null, bar: null, tools: null };
  const byId = id => pick.items.find(v => v.id === id);
  function sync() {
    if (!pick.grid) return;
    pick.grid.classList.toggle('picking', pick.on);
    for (const tile of pick.grid.querySelectorAll('.video-tile')) {
      const v = byId(tile.dataset.video), card = tile.querySelector('.video-card');
      tile.classList.toggle('picked', pick.ids.has(v?.id));
      if (pick.on && selectable(v)) card.setAttribute('aria-pressed', String(pick.ids.has(v.id)));
      else card.removeAttribute('aria-pressed');
      if (pick.on && !selectable(v)) card.setAttribute('aria-disabled', 'true');
      else card.removeAttribute('aria-disabled');
    }
    pick.tools?.setAttribute('aria-pressed', String(pick.on));
    if (!pick.bar) return;
    const chosen = [...pick.ids].map(byId).filter(Boolean);
    const approve = chosen.filter(approvable).length, retry = chosen.filter(retryable).length;
    pick.bar.hidden = !pick.on;
    pick.bar.replaceChildren(...[el('strong', {}, chosen.length ? 'Вибрано ' + chosen.length : 'Позначте відео'),
      btn('Усі', () => { pick.items.filter(selectable).forEach(v => pick.ids.add(v.id)); sync(); }, null, 'small'),
      approve > 0 && btn('Схвалити ' + approve, () => batch('approve'), 'check', 'small primary', { 'aria-keyshortcuts': 'A' }),
      retry > 0 && btn('Повторити ' + retry, () => batch('retry'), 'refresh', 'small'),
      FW.ib('Скасувати вибір', 'close', () => FW.gallery.toggle(false), 'small')].filter(Boolean));
  }
  async function batch(kind) {
    const fits = kind === 'approve' ? approvable : retryable;
    const ids = [...pick.ids].filter(id => fits(byId(id)));
    if (!ids.length) return;
    const title = (kind === 'approve' ? 'Схвалити ' : 'Повторити ') + FW.count(ids.length, 'відео', 'відео', 'відео') + '?';
    const text = kind === 'approve' ? 'Відео стануть готовими до розкладу.' : 'Відео повернуться на останній спокійний етап.';
    if (!await FW.confirm(title, text, kind === 'approve' ? 'Схвалити' : 'Повторити')) return;
    let done = 0, failed = 0;
    for (const id of ids) {
      try {
        if (kind === 'approve') await FW.send('variants/' + encodeURIComponent(id) + '/approve', { force: false });
        else await FW.send('retry', { entity: 'variant', id, force: false });
        pick.ids.delete(id);
        done++;
      } catch { failed++; }
    }
    FW.toast((kind === 'approve' ? 'Схвалено: ' : 'Повернуто в чергу: ') + done + (failed ? ', збоїв: ' + failed : ''), failed ? 'bad' : 'ok');
    await FW.refresh();
  }

  function keys(e) {
    const cards = [...pick.grid.querySelectorAll('.video-card')];
    const at = cards.indexOf(e.target);
    if (e.key === 'Escape' && pick.on) { e.preventDefault(); FW.gallery.toggle(false); return; }
    if ((e.code === 'KeyA' || e.key === 'a') && pick.on && !e.ctrlKey && !e.metaKey) { e.preventDefault(); batch('approve'); return; }
    if (at < 0) return;
    const columns = Math.max(1, cards.filter(c => c.offsetTop === cards[0].offsetTop).length);
    const step = { ArrowRight: 1, ArrowLeft: -1, ArrowDown: columns, ArrowUp: -columns, Home: -at, End: cards.length - 1 - at }[e.key];
    if (step === undefined) return;
    e.preventDefault();
    cards[Math.max(0, Math.min(cards.length - 1, at + step))]?.focus();
  }

  FW.gallery = {
    stop, selectable,
    mount(grid, items) {
      pick.grid = grid;
      pick.items = items;
      for (const id of [...pick.ids]) if (!selectable(byId(id))) pick.ids.delete(id);
      grid.onkeydown = keys;
      sync();
    },
    bar() {
      pick.bar = el('div', { class: 'pick-bar', role: 'region', 'aria-label': 'Вибрані відео', hidden: true });
      return pick.bar;
    },
    switch(count) {
      pick.tools = count > 0 ? el('button', { type: 'button', class: 'btn', 'aria-pressed': String(pick.on), title: 'Схвалити або повторити кілька відео',
        onclick: () => FW.gallery.toggle() }, icon('check', 16), 'Вибрати') : null;
      if (!count) pick.on = false;
      return pick.tools;
    },
    toggle(on = !pick.on) {
      pick.on = on;
      if (!on) { pick.ids.clear(); pick.last = ''; }
      sync();
    },
    press(e, v) {
      stop();
      if (!pick.on) return false;
      if (!selectable(v)) return true;
      const ids = pick.items.filter(selectable).map(x => x.id);
      if (e.shiftKey && pick.last && ids.includes(pick.last)) {
        const [a, b] = [ids.indexOf(pick.last), ids.indexOf(v.id)].sort((x, y) => x - y);
        ids.slice(a, b + 1).forEach(id => pick.ids.add(id));
      } else if (pick.ids.has(v.id)) pick.ids.delete(v.id);
      else pick.ids.add(v.id);
      pick.last = v.id;
      sync();
      return true;
    }
  };
})();
