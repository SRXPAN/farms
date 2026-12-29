'use strict';
// Gallery interactions: skimming a video under the pointer, preview modal, arrow keys between cards and batch selection.
(() => {
  const { el, box, icon, btn } = FW;
  const STUCK = new Set(['FAILED', 'QUARANTINE', 'NEEDS_HUMAN']);
  const approvable = v => v?.status === 'REVIEW_BUFFER' && v.qc_status !== 'FAILED';
  const retryable = v => STUCK.has(v?.status);
  // A post that reached a platform keeps its views, income and duplicate protection. The server checks it again.
  const SENT = new Set(['PUBLISHED', 'DRAFT_UPLOADED', 'PUBLISHING', 'ACTION_REQUIRED']);
  const BUSY = new Set(['MUTATING', 'RENDERING', 'VALIDATING']);
  const postsOf = new Map();
  // Every post has ended, and one still keeps its film: it may have come out before it failed.
  const ENDED = new Set(['FAILED', 'QUARANTINE', 'CANCELLED', 'SUPERSEDED']);
  const maybeOut = v => Boolean(v.post_held) && (postsOf.get(v.id) || []).every(p => ENDED.has(p.status));
  const deletable = v => Boolean(v) && !BUSY.has(v.status) && !maybeOut(v) && !(postsOf.get(v.id) || []).some(p => SENT.has(p.status));
  const plannable = v => Boolean(v) && FW.plannable(v, postsOf.get(v.id));
  const selectable = v => approvable(v) || retryable(v) || deletable(v) || plannable(v);
  const packed = v => (postsOf.get(v.id) || []).some(p => p.status === 'EXPORTED');
  const removal = list => 'Файли й незавершені публікації зникнуть назавжди.'
    + (list.some(packed) ? ' Пакет для ручної публікації теж буде видалено: якщо ви вже виклали відео самі, спершу підтвердьте публікацію.' : '');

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

  FW.deleteVideo = async v => {
    if (!await FW.confirm('Видалити відео?', '«' + FW.videoName(v) + '». ' + removal([v]), 'Видалити', true)) return false;
    stop();
    const res = await FW.send('variants/' + encodeURIComponent(v.id), undefined, null, 'DELETE');
    FW.toast(res?.note || 'Відео видалено', res?.note ? 'warn' : 'ok');
    return true;
  };


  FW.videoTile = (card, v, posts = []) => {
    postsOf.set(v.id, posts);
    const thumb = card.querySelector('.thumb');
    const tile = box('video-tile', card, FW.videoActions(v, posts, deletable(v)),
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
    const approve = chosen.filter(approvable).length, retry = chosen.filter(retryable).length, plan = chosen.filter(plannable).length,
      gone = chosen.filter(deletable).length;
    pick.bar.hidden = !pick.on;
    pick.bar.replaceChildren(...[el('strong', {}, chosen.length ? 'Вибрано ' + chosen.length : 'Позначте відео'),
      btn('Усі', () => { pick.items.filter(selectable).forEach(v => pick.ids.add(v.id)); sync(); }, null, 'small'),
      approve > 0 && btn('Схвалити ' + approve, () => batch('approve'), 'check', 'small primary', { 'aria-keyshortcuts': 'A' }),
      plan > 0 && btn('Запланувати ' + plan, () => FW.gallery.planPicked(), 'calendar', 'small'),
      retry > 0 && btn('Повторити ' + retry, () => batch('retry'), 'refresh', 'small'),
      gone > 0 && btn('Видалити ' + gone, () => batch('remove'), 'trash', 'small danger'),
      FW.ib('Скасувати вибір', 'close', () => FW.gallery.toggle(false), 'small')].filter(Boolean));
  }
  async function batch(kind) {
    const { fits, verb, text, done: said } = {
      approve: { fits: approvable, verb: 'Схвалити', text: () => 'Відео стануть готовими до розкладу.', done: 'Схвалено: ' },
      retry: { fits: retryable, verb: 'Повторити', text: () => 'Відео повернуться на останній спокійний етап.', done: 'Повернуто в чергу: ' },
      remove: { fits: deletable, verb: 'Видалити', text: removal, done: 'Видалено: ' }
    }[kind];
    const ids = [...pick.ids].filter(id => fits(byId(id)));
    if (!ids.length) return;
    // The approval names the check that was on the screen when the person pressed the button.
    const seen = new Map(ids.map(id => [id, byId(id).check_id]));
    const title = verb + ' ' + FW.count(ids.length, 'відео', 'відео', 'відео') + '?';
    if (!await FW.confirm(title, text(ids.map(byId)), verb, kind === 'remove')) return;
    stop();
    let done = 0, failed = 0;
    for (const id of ids) {
      try {
        if (kind === 'approve') await FW.send('variants/' + encodeURIComponent(id) + '/approve', { force: false, seen: seen.get(id) });
        else if (kind === 'remove') await FW.send('variants/' + encodeURIComponent(id), undefined, null, 'DELETE');
        else await FW.send('retry', { entity: 'variant', id, force: false });
        pick.ids.delete(id);
        done++;
      } catch { failed++; }
    }
    FW.toast(said + done + (failed ? ', збоїв: ' + failed : ''), failed ? 'bad' : 'ok');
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
    // Only the marked videos that can be planned. False when none is marked.
    planPicked() {
      const ids = [...pick.ids].filter(id => plannable(byId(id)));
      if (pick.on && ids.length) FW.planVideos(ids);
      return pick.on && ids.length > 0;
    },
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
      pick.tools = count > 0 ? el('button', { type: 'button', class: 'btn', 'aria-pressed': String(pick.on), title: 'Схвалити, запланувати, повторити або видалити кілька відео',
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
