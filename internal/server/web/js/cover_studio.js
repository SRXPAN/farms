'use strict';
// Cover Studio (UX8): frame picker, crop/position, Cyrillic-safe local font text, contrast check, 3-size preview, separate apply, JPG export & revert.
(() => {
  const { el, box, btn, small } = FW;
  const enc = encodeURIComponent;

  function luminance(hex) {
    const clean = String(hex || '#FFFFFF').replace('#', '');
    const rgb = [0, 2, 4].map(i => parseInt(clean.slice(i, i + 2), 16) / 255).map(v => v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4);
    return 0.2126 * rgb[0] + 0.7152 * rgb[1] + 0.0722 * rgb[2];
  }
  function contrastRatio(c1, c2) {
    const [a, b] = [luminance(c1), luminance(c2)].sort((x, y) => y - x);
    return (a + 0.05) / (b + 0.05);
  }

  FW.coverStudio = async v => {
    const d = FW.drawer('Студія обкладинки', 'wide');
    let videoUrl = '';
    d.cleanup(() => { if (videoUrl) URL.revokeObjectURL(videoUrl); });

    const canvas = el('canvas', { width: 540, height: 960, class: 'cs-canvas' });
    const ctx = canvas.getContext('2d');
    const thumbGrid = el('canvas', { width: 135, height: 240, class: 'cs-mini' });
    const thumbSmall = el('canvas', { width: 72, height: 128, class: 'cs-mini' });
    const video = el('video', { muted: true, playsinline: true, preload: 'auto', hidden: true });
    if (v.has_video) {
      const res = await fetch('/media/variant/' + enc(v.id) + '/video');
      if (res.ok) {
        videoUrl = URL.createObjectURL(await res.blob());
        video.src = videoUrl;
      }
    }

    const secInput = el('input', { type: 'range', min: 0, max: Math.max(1, Number(v.duration_sec) || 10), step: 0.1, value: 0.5, 'aria-label': 'Кадр на секунді' });
    const titleInput = FW.input('cover_title', FW.videoName(v).slice(0, 80), { maxlength: 80, placeholder: 'Заголовок на обкладинці' });
    const posSelect = FW.select('pos', [['top', 'Зверху'], ['center', 'По центру'], ['bottom', 'Знизу']], 'center');
    const colorInput = el('input', { type: 'color', value: '#FFFFFF', 'aria-label': 'Колір тексту' });
    const bgInput = el('input', { type: 'color', value: '#111111', 'aria-label': 'Колір підкладки' });
    const zoomInput = el('input', { type: 'range', min: 1, max: 1.6, step: 0.05, value: 1, 'aria-label': 'Кадрування' });
    const contrastNote = small('');

    function draw() {
      const w = canvas.width, h = canvas.height;
      ctx.fillStyle = '#0f0f0f';
      ctx.fillRect(0, 0, w, h);
      if (video.readyState >= 2 && video.videoWidth > 0) {
        const z = Number(zoomInput.value) || 1;
        const scale = Math.max(w / video.videoWidth, h / video.videoHeight) * z;
        const dw = video.videoWidth * scale, dh = video.videoHeight * scale;
        ctx.drawImage(video, (w - dw) / 2, (h - dh) / 2, dw, dh);
      }
      const txt = titleInput.value.trim();
      if (txt) {
        ctx.font = '700 44px Onest, "Segoe UI", sans-serif';
        ctx.textAlign = 'center';
        const words = txt.split(/\s+/), lines = [];
        let line = '';
        for (const word of words) {
          const test = line ? line + ' ' + word : word;
          if (ctx.measureText(test).width > w - 72 && line) { lines.push(line); line = word; }
          else line = test;
        }
        if (line) lines.push(line);
        const lh = 52, boxH = lines.length * lh + 32;
        const y0 = posSelect.value === 'top' ? 90 : posSelect.value === 'bottom' ? h - boxH - 120 : (h - boxH) / 2;
        ctx.fillStyle = bgInput.value + 'CC';
        ctx.fillRect(28, y0, w - 56, boxH);
        ctx.fillStyle = colorInput.value;
        lines.forEach((l, i) => ctx.fillText(l, w / 2, y0 + 50 + i * lh));
      }
      thumbGrid.getContext('2d').drawImage(canvas, 0, 0, thumbGrid.width, thumbGrid.height);
      thumbSmall.getContext('2d').drawImage(canvas, 0, 0, thumbSmall.width, thumbSmall.height);
      const ratio = contrastRatio(colorInput.value, bgInput.value);
      contrastNote.textContent = `Контраст тексту: ${ratio.toFixed(1)}:1` + (ratio < 4.5 ? ' (рекомендується від 4,5:1)' : ' (добре читається)');
    }

    video.addEventListener('loadeddata', () => { secInput.max = String(video.duration || 10); video.currentTime = 0.5; });
    video.addEventListener('seeked', draw);
    secInput.oninput = () => { if (video.readyState >= 1) video.currentTime = Number(secInput.value); };
    for (const inp of [titleInput, posSelect, colorInput, bgInput, zoomInput]) inp.addEventListener('input', draw);
    draw();

    // Two separate actions: the cover of this video, or a picture on the side that changes nothing here.
    const picture = () => ({ data_url: canvas.toDataURL('image/jpeg', 0.9), title: FW.videoName(v) });
    const note = out => out?.note && FW.toast(out.note, 'warn');
    const apply = async () => {
      const out = await FW.send('variants/' + enc(v.id) + '/cover-export', { ...picture(), apply: true }, 'Обкладинку застосовано до цього відео');
      note(out);
      await FW.refresh();
    };
    const exportJpg = async () => {
      const out = await FW.send('variants/' + enc(v.id) + '/cover-export', picture());
      FW.toast('Окремий JPG збережено: ' + out.saved.split(/[\\/]/).pop() + '. Обкладинка відео не змінилася');
    };
    const revert = async () => {
      const out = await FW.send('variants/' + enc(v.id) + '/cover-revert', {}, reply => reply.has_cover ? 'Попередню обкладинку повернуто' : 'Обкладинку прибрано: раніше її не було');
      note(out);
      await FW.refresh();
    };

    d.body.append(box('cs-grid',
      box('stack', canvas, box('row', thumbGrid, thumbSmall)),
      box('stack',
        FW.field('Момент кадру', secInput),
        FW.field('Кадрування (масштаб)', zoomInput),
        FW.field('Текст (кирилиця, шрифт Onest)', titleInput),
        FW.field('Позиція напису', posSelect),
        FW.fields(FW.field('Колір тексту', colorInput), FW.field('Колір підкладки', bgInput)),
        contrastNote,
        small('«Застосувати» змінює обкладинку лише цього відео, попередню можна повернути. Окремий JPG нічого не замінює. Шрифт Onest має вільну ліцензію OFL.'),
        box('row',
          btn('Повернути попередню', revert, 'refresh', 'small ghost'),
          btn('Зберегти окремий JPG', exportJpg, 'download', 'small'),
          FW.primary('Застосувати', apply, 'check')))),
      video);
  };
})();
