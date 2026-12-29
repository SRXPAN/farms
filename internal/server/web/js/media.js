'use strict';
(() => {
  const { el, box, icon } = FW;

  // Players read from memory. The file on disk is never held open, so it can be replaced on Windows.
  FW.releaseVideo = (video, url = '') => {
    video?.pause();
    if (url) setTimeout(() => URL.revokeObjectURL(url), 100);
  };

  // A metadata-only <video> request can hold the MP4 open on Windows and
  // Chromium cancels the HTTP range mid-stream. Both renderers use faststart.
  // Read a bounded prefix, decode one frame locally and release the decoder.
  const cache = new Map();
  async function decode(blob) {
    const url = URL.createObjectURL(blob);
    const video = el('video', { muted: true, playsinline: true, preload: 'auto' });
    video.muted = true;
    try {
      await new Promise((resolve, reject) => {
        const timer = setTimeout(reject, 3500);
        video.onloadedmetadata = () => { video.currentTime = Math.min(.15, video.duration / 2); };
        video.onseeked = () => { clearTimeout(timer); resolve(); };
        video.onerror = () => { clearTimeout(timer); reject(); };
        video.src = url;
      });
      const scale = Math.min(1, 640 / Math.max(video.videoWidth, video.videoHeight));
      const canvas = el('canvas', { width: Math.round(video.videoWidth * scale), height: Math.round(video.videoHeight * scale) });
      canvas.getContext('2d').drawImage(video, 0, 0, canvas.width, canvas.height);
      return canvas.toDataURL('image/jpeg', .88);
    } finally {
      video.onloadedmetadata = video.onseeked = video.onerror = null;
      URL.revokeObjectURL(url);
    }
  }

  async function extract(source) {
    const head = await fetch(source, { headers: { Range: 'bytes=0-1048575' } });
    if (!head.ok) return null;
    const blob = await head.blob();
    try { return await decode(blob); } catch {
      const size = Number(head.headers.get('Content-Range')?.split('/')[1]);
      // Older clips may store the index at the end of the video.
      if (!(size > blob.size)) return null;
      const full = await fetch(source);
      return full.ok ? decode(await full.blob()) : null;
    }
  }

  const queue = new Set();
  let active = 0;
  async function runNext() {
    if (active >= 2 || !queue.size) return;
    const item = queue.values().next().value;
    queue.delete(item);
    active++;
    try {
      const src = cache.get(item.key) || await extract(item.source);
      if (!src) throw Error();
      if (item.key) {
        cache.set(item.key, src);
        if (cache.size > 48) cache.delete(cache.keys().next().value);
      }
      item.replaceChildren(el('img', { src, alt: item.titleText }));
      item.classList.add('loaded');
    } catch { item.replaceWith(item.fallback()); }
    finally { active--; runNext(); }
  }

  const watcher = new IntersectionObserver(entries => {
    for (const { target, isIntersecting } of entries) {
      if (!isIntersecting || !target.isConnected) continue;
      watcher.unobserve(target);
      queue.add(target);
      runNext();
    }
  }, { rootMargin: '120px' });
  class Frame extends HTMLElement {
    connectedCallback() { if (!this.childElementCount) watcher.observe(this); }
    disconnectedCallback() { watcher.unobserve(this); queue.delete(this); }
  }
  customElements.define('video-frame', Frame);

  FW.preview = (asset, title, kind = 'variant') => {
    const shot = kind === 'shot';
    const base = '/media/' + kind + '/' + encodeURIComponent(asset.id) + '/';
    const fallback = () => box('thumb-placeholder', icon(shot ? 'image' : 'film', 24));
    const frame = () => {
      if (!asset.has_video) return fallback();
      const host = el('video-frame', { 'aria-label': title });
      host.source = base + 'video';
      host.key = asset.updated_at && host.source + '?' + asset.updated_at;
      host.titleText = title;
      host.fallback = fallback;
      return host;
    };
    if (!(shot ? asset.has_thumb : asset.has_cover)) return frame();
    const cover = el('img', { loading: 'lazy', decoding: 'async', src: base + (shot ? 'thumb' : 'cover'), alt: title });
    cover.addEventListener('error', () => cover.replaceWith(frame()), { once: true });
    return cover;
  };

  // A variant may be published on one channel while another needs help.
  // Show the most actionable channel first, never hide the rest in the studio.
  const priority = ['ACTION_REQUIRED', 'NEEDS_HUMAN', 'FAILED', 'PUBLISHING', 'EXPORTED', 'SCHEDULED', 'PUBLISHED'];
  const rank = p => priority.indexOf(p.status) < 0 ? priority.length : priority.indexOf(p.status);
  FW.deliveries = (list = []) => {
    const byVideo = new Map();
    for (const item of list) {
      if (!byVideo.has(item.variant_id)) byVideo.set(item.variant_id, []);
      byVideo.get(item.variant_id).push(item);
    }
    for (const entries of byVideo.values()) entries.sort((a,b) => rank(a) - rank(b));
    return byVideo;
  };
  // What happened to the posts of a video, every outcome once. A failed post is never called planned.
  const OUTCOMES = [['Потрібна звірка', p => FW.unresolved(p)], ['Пост не вийшов', p => p.status === 'FAILED'], ['Публікується', p => p.status === 'PUBLISHING'],
    ['Опубліковано', p => p.status === 'PUBLISHED'], ['Чернетка на платформі', p => p.status === 'DRAFT_UPLOADED'],
    ['У розкладі', p => p.status === 'SCHEDULED'], ['Файли в папці публікації', p => p.status === 'EXPORTED'], ['Пост відхилено', p => p.status === 'QUARANTINE']];
  FW.postsState = (posts = []) => OUTCOMES.filter(([, is]) => posts.some(is)).map(([name]) => name).join(' · ') || 'Не публікувалось';
  FW.videoState = (v, posts = []) => {
    if (v.storyboard_hold) return 'storyboard_hold';
    if (['REVIEW_BUFFER', 'FAILED', 'NEEDS_HUMAN', 'QUARANTINE'].includes(v.status)) return v.status;
    return posts[0]?.status || v.publication_status || v.status;
  };
})();
