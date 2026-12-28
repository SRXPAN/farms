'use strict';
// 9:16 Publish Preview (UX8): toggleable approximate safe-zone / caption / UI overlays. Never uploads; never modifies MP4.
(() => {
  const { el, box, btn, small } = FW;

  FW.publishPreview = async v => {
    const d = FW.drawer('Вигляд публікації 9:16', 'wide');
    let url = '';
    const video = el('video', { controls: true, playsinline: true, preload: 'auto', class: 'pp-video' });
    d.cleanup(() => { if (url) FW.releaseVideo(video, url); });
    if (v.has_video) {
      const res = await fetch('/media/variant/' + encodeURIComponent(v.id) + '/video');
      if (res.ok) { url = URL.createObjectURL(await res.blob()); video.src = url; }
    }
    const safeBox = el('div', { class: 'pp-safe' });
    const uiMock = el('div', { class: 'pp-ui' },
      el('div', { class: 'pp-side-btns' }, el('span', {}, 'Лайк'), el('span', {}, 'Ком.'), el('span', {}, 'Под.')),
      el('div', { class: 'pp-caption' }, el('strong', {}, v.brand_name || '@channel'), small(FW.videoName(v))));
    const stage = box('pp-stage', video, safeBox, uiMock);

    const toggleSafe = FW.check('safe', 'Орієнтовні безпечні поля', true);
    const toggleUi = FW.check('ui', 'Зона підпису й кнопок', true);
    toggleSafe.querySelector('input').onchange = e => { safeBox.hidden = !e.target.checked; };
    toggleUi.querySelector('input').onchange = e => { uiMock.hidden = !e.target.checked; };

    d.body.append(box('pp-grid', stage,
      box('stack',
        el('strong', {}, 'Орієнтовний вигляд у стрічці'),
        small('Це наближення для перевірки розташування титрів і ведучого. На різних екранах інтерфейс платформ відрізняється.'),
        small('Ніяка публікація з цього вікна не виконується. Напрямні не потрапляють в експортований MP4.'),
        toggleSafe, toggleUi,
        box('row', btn('Закрити', () => d.close(), null, 'small')))));
  };
})();
