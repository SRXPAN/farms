'use strict';
// Gallery interactions: skimming a video under the pointer, quick actions on the cover,
// arrow keys between cards and a selection that approves or retries several videos at once.
(() => {
  const { el, box, icon, btn } = FW;
  const STUCK = new Set(['FAILED', 'QUARANTINE', 'NEEDS_HUMAN']);
  const approvable = v => v?.status === 'REVIEW_BUFFER' && v.qc_status !== 'FAILED';
  const retryable = v => STUCK.has(v?.status);
  const selectable = v => approvable(v) || retryable(v);

  // ---------- skimming ----------
  // The file is read into memory as in the studio, so Windows never sees it held open.
  // The pointer position picks the frame, the line under the cover shows where it is.
  const blobs = new Map();
  async function blobOf(v, signal) {
    const key = v.id + '|' + (v.updated_at || '');
    if (blobs.has(key)) return blobs.get(key);
    const res = await fetch('/media/variant/' + encodeURIComponent(v.id) + '/video', { signal });
    if (!res.ok) throw Error('video');
    const url = URL.createObjectURL(await res.blob());
    blobs.set(key, url);
    if (blobs.size > 3) {
      const [old, gone] = blobs.entries().next().value;
      blobs.delete(old);
      URL.revokeObjectURL(gone);
    }
    return url;
  }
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
  // On the cover: approve, retry, and the studio of the step that waits for the operator.
  const quickBtn = (title, glyph, fn, tone = '') => btn(null, fn, glyph, ('icon-only quick ' + tone).trim(), { title, 'aria-label': title });
  function quick(v, posts) {
    const steps = FW.videoStages(v, posts);
    const step = steps.find(s => s.state === 'bad') || steps.find(s => s.state === 'active');
    const items = [
      v.status === 'REVIEW_BUFFER' && quickBtn('Схвалити', 'check', () => FW.approve(v), 'ok'),
      retryable(v) && quickBtn('Повторити', 'refresh', async () => {
        await FW.send('retry', { entity: 'variant', id: v.id, force: false }, 'Повернуто в чергу');
        await FW.refresh();
      }),
      step && quickBtn('Студія: ' + step.label, step.glyph, () => FW.openStage(v, posts, step.key))
    ].filter(Boolean);
    return items.length ? box('video-quick', items) : null;
  }
  FW.videoTile = (card, v, posts = []) => {
    const thumb = card.querySelector('.thumb');
    const tile = box('video-tile', card, quick(v, posts), selectable(v) && el('span', { class: 'tile-check', 'aria-hidden': 'true' }, icon('check', 14)));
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

  // Arrow keys move between cards row by row, A approves the selection, Escape leaves it.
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
    // The view hands over the cards on screen in their order. The selection outlives a refresh.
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
    // A press on a card: in the selection mode it marks the card instead of opening the studio.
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
