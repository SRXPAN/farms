'use strict';
// The sound of the finished video under its phrases. The peaks are measured from the file itself; without them
// there is only the time line and the reason, never a drawn imitation.
(() => {
  const { box, small, svg } = FW;
  FW.reviewWave = (id, onSeek) => {
    const seek = FW.el('input', { type: 'range', min: 0, max: 1, step: 0.01, value: 0, 'aria-label': 'Позиція відтворення' });
    const clip = svg('rect', { width: 0, height: 96 });
    const picture = svg('svg', { viewBox: '0 0 960 96', preserveAspectRatio: 'none', 'aria-hidden': 'true' });
    const ticks = box('vr-ticks'), times = box('vr-times'), note = small('Читаємо звук…');
    const strip = box('vr-wave', picture, ticks, seek);
    strip.dataset.wave = 'loading';
    seek.oninput = () => onSeek(Number(seek.value));
    FW.get('variants/' + encodeURIComponent(id) + '/wave').then(({ peaks }) => {
      if (!peaks.length) throw Error('no sound');
      const d = FW.studioMedia.bars(peaks);
      picture.append(svg('defs', {}, svg('clipPath', { id: 'vr-past-' + id }, clip)),
        svg('path', { class: 'vr-bars', d }), svg('path', { class: 'vr-bars past', 'clip-path': `url(#vr-past-${id})`, d }));
      strip.dataset.wave = 'ready';
      note.textContent = Math.max(...peaks) > 0 ? '' : 'У цьому відео тиша';
    }).catch(() => {
      strip.dataset.wave = 'none';
      note.textContent = 'Звук прочитати не вдалося, показуємо лише час';
    });
    return {
      strip, times, note, seek,
      setDuration(sec) {
        seek.max = String(sec);
        times.replaceChildren(...[0, 0.25, 0.5, 0.75, 1].map(f => FW.el('span', {}, FW.duration(Math.floor(sec * f)))));
      },
      at(sec, total) {
        seek.value = String(sec);
        clip.setAttribute('width', String(Math.min(960, 960 * (sec / (total || 1)))));
      },
      marks(list, total) {
        ticks.replaceChildren(...list.map(sec => {
          const dot = FW.el('i');
          dot.style.left = Math.min(99, sec / (total || 1) * 100) + '%';
          return dot;
        }));
      }
    };
  };
})();
