'use strict';
// 3-pane interactive review player modeled on Frank-Review prototype (UX3). Strict CSP, zero inline styles/scripts.
(() => {
  const { el, box, btn, small, icon } = FW;
  const enc = encodeURIComponent;
  const fmt = t => !Number.isFinite(t) || t < 0 ? '0:00' : Math.floor(t / 60) + ':' + String(Math.floor(t % 60)).padStart(2, '0');
  const srtTime = t => new Date(Math.round(Math.max(0, t) * 1000)).toISOString().slice(11, 23).replace('.', ',');

  function parseASS(text) {
    const toSec = t => {
      const [h, m, s] = String(t || '0:0:0').split(':');
      return (+h || 0) * 3600 + (+m || 0) * 60 + (parseFloat(s) || 0);
    };
    return String(text || '').split(/\r?\n/).filter(l => l.startsWith('Dialogue:')).map(line => {
      const p = line.slice(9).split(',');
      const body = p.slice(9).join(',').replace(/\{[^}]*\}/g, '').replace(/\\[Nn]/g, ' ').trim();
      return { start: toSec(p[1]?.trim()), end: toSec(p[2]?.trim()), style: (p[3] || '').trim(), text: body };
    }).filter(c => c.text && c.style !== 'Hook').sort((a, b) => a.start - b.start);
  }

  function downloadBlob(blob, name) {
    const a = el('a', { download: name, href: URL.createObjectURL(blob) });
    document.body.append(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(a.href), 60000);
  }

  function fallbackCues(v) {
    const sc = FW.json(v?.script_json, {});
    const scenes = Array.isArray(sc.scenes) ? sc.scenes : [];
    const dur = Math.max(1, Number(v?.duration_sec) || scenes.length * 4 || 10);
    if (!scenes.length) {
      const txt = sc.narration || sc.hook_text || FW.videoName(v);
      return [{ start: 0, end: dur, text: txt }];
    }
    const step = dur / scenes.length;
    return scenes.map((s, i) => ({ start: i * step, end: (i + 1) * step, text: String(s.narration || s.text || '').trim() })).filter(c => c.text);
  }

  FW.videoReview = async (v, { exportInfo = null, posts = [], onAfterSave = null, onAnother = null, hostCleanup = null } = {}) => {
    const id = v.id;
    let cues = [], original = [], marked = new Set(), checks = [false, false, false];
    let current = -1, onlyMarked = false, manualScroll = false, searchText = '', videoUrl = '';

    const [subsText, savedNotes] = await Promise.all([
      v.has_subs ? fetch('/media/variant/' + enc(id) + '/subs').then(r => r.ok ? r.text() : '').catch(() => '') : Promise.resolve(''),
      FW.get('variants/' + enc(id) + '/notes?revision=' + enc(v.updated_at || 'v1')).catch(() => null),
    ]);
    cues = parseASS(subsText);
    if (!cues.length) cues = fallbackCues(v);
    original = cues.map(c => c.text);
    if (savedNotes) {
      const edited = FW.json(savedNotes.cues_json, []);
      if (Array.isArray(edited) && edited.length === cues.length) {
        cues = edited.map((c, i) => ({ start: Number(c.start ?? cues[i].start), end: Number(c.end ?? cues[i].end), text: String(c.text || cues[i].text) }));
      }
      const bm = FW.json(savedNotes.bookmarks_json, []);
      if (Array.isArray(bm)) marked = new Set(bm.filter(i => Number.isInteger(i) && i >= 0 && i < cues.length));
      const ck = FW.json(savedNotes.checks_json, []);
      if (Array.isArray(ck) && ck.length === 3) checks = ck.map(Boolean);
    }

    const persistNotes = () => FW.send('variants/' + enc(id) + '/notes', {
      revision: v.updated_at || 'v1', cues, bookmarks: [...marked].sort((a, b) => a - b), checks
    }, null, 'PUT').catch(() => {});

    // ---- Player ----
    const videoEl = el('video', {
      preload: 'auto', playsinline: true,
      poster: v.has_cover ? '/media/variant/' + enc(id) + '/cover' : null,
      'aria-label': 'Перегляд відео ' + FW.videoName(v)
    });
    if (v.has_video) {
      const res = await fetch('/media/variant/' + enc(id) + '/video');
      if (res.ok) {
        videoUrl = URL.createObjectURL(await res.blob());
        videoEl.src = videoUrl;
      }
    }
    const guide = box('vr-guide', box('vr-guide-box', el('span', { class: 'vr-guide-label' }, 'Орієнтовні поля кадру')));
    guide.hidden = true;
    const progFill = el('i');
    const nowEl = el('span', {}, '0:00');
    const totalEl = el('span', { class: 'muted' }, v.duration_sec ? '/ ' + fmt(v.duration_sec) : '');
    const playBtn = el('button', { type: 'button', class: 'vr-cue-act', 'aria-label': 'Відтворити', title: 'Відтворити' }, icon('play', 18));
    const speedBtn = el('button', { type: 'button', class: 'btn small ghost', title: 'Швидкість відтворення' }, '1×');
    const marginsBtn = el('button', { type: 'button', class: 'vr-cue-act', 'aria-pressed': 'false', title: 'Орієнтовні поля кадру', 'aria-label': 'Показати поля кадру' }, icon('layers', 16));
    const muteBtn = el('button', { type: 'button', class: 'vr-cue-act', title: 'Вимкнути звук', 'aria-label': 'Вимкнути звук' }, icon('volume', 16));
    const fullBtn = el('button', { type: 'button', class: 'vr-cue-act', title: 'На весь екран', 'aria-label': 'На весь екран' }, icon('eye', 16));
    const playerWrap = box('vr-player',
      box('vr-screen', videoEl, guide),
      box('vr-progress', progFill),
      box('vr-tools', playBtn, el('div', { class: 'vr-time' }, nowEl, ' ', totalEl), speedBtn, marginsBtn, muteBtn, fullBtn));

    // ---- Reader & wave ----
    const allTab = el('button', { type: 'button', 'aria-pressed': 'true' }, 'Текст ролика');
    const markCount = el('span', {}, String(marked.size));
    const markTab = el('button', { type: 'button', 'aria-pressed': 'false' }, 'Позначки ', markCount);
    const searchToggle = el('button', { type: 'button', class: 'vr-cue-act vr-end', 'aria-expanded': 'false', title: 'Знайти фразу', 'aria-label': 'Знайти фразу' }, icon('search', 16));
    const filterInput = el('input', { type: 'search', class: 'vr-filter', placeholder: 'Знайти фразу в субтитрах', hidden: true });
    const listEl = box('vr-list');
    const seekInput = el('input', { type: 'range', min: 0, max: Math.max(1, Number(v.duration_sec) || 30), step: 0.01, value: 0, 'aria-label': 'Позиція відтворення' });
    const ticksEl = box('vr-ticks');
    const timesEl = box('vr-times');
    const waveSvg = FW.svg('svg', { viewBox: '0 0 960 100', preserveAspectRatio: 'none', 'aria-hidden': 'true' });
    const clipRect = FW.svg('rect', { width: 0, height: 100 });
    const barsD = Array.from({ length: 120 }, (_, i) => {
      const h = 10 + Math.round(Math.abs(Math.sin(i * 0.45) * Math.cos(i * 0.13)) * 34);
      return `M${i * 8 + 4} ${50 - h}v${2 * h}`;
    }).join('');
    waveSvg.append(
      FW.svg('defs', {}, FW.svg('clipPath', { id: 'vr-past-' + id }, clipRect)),
      FW.svg('path', { stroke: 'var(--wire)', 'stroke-width': 3, d: barsD }),
      FW.svg('path', { stroke: 'var(--brand)', 'stroke-width': 3, 'clip-path': `url(#vr-past-${id})`, d: barsD }));
    const followBtn = btn('До поточної фрази', () => { manualScroll = false; setTab(false); centerCurrent(true); }, 'target', 'small ghost');

    const readerWrap = box('vr-reader',
      box('vr-tabs', allTab, markTab, searchToggle), filterInput, listEl,
      box('vr-seek', box('vr-seektop', small('Звукова доріжка'), followBtn),
        box('vr-wave', waveSvg, ticksEl, seekInput), timesEl));

    const modified = () => cues.some((c, i) => c.text !== original[i]);
    const subMeta = small(cues.length + ' фраз');
    const notesBtn = el('button', { type: 'button', class: 'vr-file', hidden: !marked.size },
      box('stack', el('strong', {}, 'Мої позначки'), small('TXT · час і фрази')), icon('download', 16));

    function setTab(only) {
      onlyMarked = only;
      allTab.setAttribute('aria-pressed', String(!only));
      markTab.setAttribute('aria-pressed', String(only));
      renderList();
    }

    function renderList() {
      const q = searchText.trim().toLowerCase();
      markCount.textContent = String(marked.size);
      notesBtn.hidden = !marked.size;
      subMeta.textContent = modified() ? 'SRT · зі змінами, MP4 без змін' : `SRT · ${cues.length} фраз`;
      ticksEl.replaceChildren();
      const maxDur = Math.max(1, Number(seekInput.max) || 1);
      const rows = [];
      cues.forEach((c, i) => {
        const pinned = marked.has(i);
        if (pinned) {
          const dot = el('i');
          dot.style.left = Math.min(99, (c.start / maxDur) * 100) + '%';
          ticksEl.append(dot);
        }
        if ((onlyMarked && !pinned) || (q && !c.text.toLowerCase().includes(q))) return;
        const jump = el('button', { type: 'button', class: 'vr-jump', onclick: () => jumpTo(i, true) },
          el('time', {}, fmt(c.start)),
          el('span', {}, c.text, c.text !== original[i] && el('span', { class: 'vr-cue-note' }, 'Зміна у SRT')));
        const editBtn = el('button', { type: 'button', class: 'vr-cue-act', title: 'Редагувати фразу SRT', 'aria-label': 'Редагувати фразу ' + fmt(c.start),
          onclick: () => {
            videoEl.pause();
            FW.videoReviewEdit.editCue(c, original[i], val => {
              cues[i].text = val;
              renderList();
              persistNotes();
              FW.toast('Фразу оновлено в SRT. Відео MP4 не змінилося.');
            });
          } }, icon('edit', 15));
        const flagBtn = el('button', { type: 'button', class: 'vr-cue-act', 'aria-pressed': String(pinned),
          title: pinned ? 'Прибрати позначку' : 'Позначити фразу', 'aria-label': (pinned ? 'Прибрати позначку ' : 'Позначити ') + fmt(c.start),
          onclick: () => {
            if (pinned) marked.delete(i); else marked.add(i);
            renderList();
            persistNotes();
          } }, icon('star', 15));
        rows.push(el('div', { class: 'vr-cue' + (current === i ? ' current' : ''), 'data-cue': String(i) }, jump, editBtn, flagBtn));
      });
      if (!rows.length) {
        rows.push(box('stack', small(q ? 'Фрази не знайдено.' : 'Позначте фразу, до якої хочете повернутися.'),
          btn('Показати весь текст', () => { searchText = ''; filterInput.value = ''; setTab(false); }, null, 'small ghost')));
      }
      listEl.replaceChildren(...rows);
    }

    function centerCurrent(force = false) {
      const row = listEl.querySelector(`[data-cue="${current}"]`);
      if (!row || (manualScroll && !force)) return;
      const dy = row.getBoundingClientRect().top - listEl.getBoundingClientRect().top;
      if (force || dy < 0 || dy + row.offsetHeight > listEl.clientHeight) listEl.scrollTop += dy - listEl.clientHeight * 0.35;
    }

    function updateTime() {
      const dur = Number.isFinite(videoEl.duration) && videoEl.duration > 0 ? videoEl.duration : Number(seekInput.max) || 1;
      const t = videoEl.currentTime || 0;
      seekInput.value = String(t);
      nowEl.textContent = fmt(t);
      progFill.style.width = Math.min(100, (t / dur) * 100) + '%';
      clipRect.setAttribute('width', String(Math.min(960, 960 * (t / dur))));
      const idx = cues.findLastIndex(c => c.start <= t + 0.05);
      if (idx !== current) {
        listEl.querySelector(`[data-cue="${current}"]`)?.classList.remove('current');
        current = idx;
        listEl.querySelector(`[data-cue="${current}"]`)?.classList.add('current');
        centerCurrent(false);
      }
    }

    function jumpTo(i, playNow = false) {
      const idx = Math.max(0, Math.min(i, cues.length - 1));
      if (!cues[idx]) return;
      videoEl.currentTime = cues[idx].start;
      manualScroll = false;
      updateTime();
      if (playNow && videoUrl) videoEl.play().catch(() => {});
    }

    const togglePlay = () => {
      if (!videoUrl) return;
      if (videoEl.paused) videoEl.play().catch(() => {});
      else videoEl.pause();
    };

    videoEl.addEventListener('loadedmetadata', () => {
      const d = videoEl.duration || 1;
      seekInput.max = String(d);
      totalEl.textContent = '/ ' + fmt(d);
      timesEl.replaceChildren(...[0, 0.25, 0.5, 0.75, 1].map(f => el('span', {}, fmt(d * f))));
      renderList();
      updateTime();
    });
    videoEl.addEventListener('timeupdate', updateTime);
    videoEl.addEventListener('seeked', updateTime);
    videoEl.addEventListener('play', () => playBtn.replaceChildren(icon('pause', 18)));
    videoEl.addEventListener('pause', () => playBtn.replaceChildren(icon('play', 18)));
    videoEl.addEventListener('click', togglePlay);
    playBtn.onclick = togglePlay;
    seekInput.oninput = () => { manualScroll = false; videoEl.currentTime = Number(seekInput.value); updateTime(); };
    muteBtn.onclick = () => { videoEl.muted = !videoEl.muted; muteBtn.replaceChildren(icon(videoEl.muted ? 'close' : 'volume', 16)); };
    speedBtn.onclick = () => {
      const rates = [1, 1.25, 1.5, 0.75];
      videoEl.playbackRate = rates[(rates.indexOf(videoEl.playbackRate) + 1) % rates.length];
      speedBtn.textContent = String(videoEl.playbackRate).replace('.', ',') + '×';
    };
    marginsBtn.onclick = () => {
      guide.hidden = !guide.hidden;
      marginsBtn.setAttribute('aria-pressed', String(!guide.hidden));
    };
    fullBtn.onclick = async () => {
      try {
        if (document.fullscreenElement) await document.exitFullscreen();
        else await playerWrap.requestFullscreen();
      } catch { FW.toast('Повноекранний режим недоступний', 'warn'); }
    };
    allTab.onclick = () => setTab(false);
    markTab.onclick = () => setTab(true);
    searchToggle.onclick = () => {
      filterInput.hidden = !filterInput.hidden;
      searchToggle.setAttribute('aria-expanded', String(!filterInput.hidden));
      if (!filterInput.hidden) filterInput.focus();
      else { searchText = ''; filterInput.value = ''; renderList(); }
    };
    filterInput.oninput = () => { searchText = filterInput.value; renderList(); };
    filterInput.onkeydown = e => { if (e.key === 'Escape') searchToggle.click(); };
    listEl.addEventListener('wheel', () => { manualScroll = true; }, { passive: true });

    const onKey = e => {
      if (!root.isConnected || e.target.closest('button,input,textarea,dialog') || e.ctrlKey || e.altKey || e.metaKey) return;
      if (e.code === 'Space') { e.preventDefault(); togglePlay(); }
      if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') { e.preventDefault(); jumpTo(current + (e.key === 'ArrowLeft' ? -1 : 1), false); }
    };
    document.addEventListener('keydown', onKey);
    hostCleanup?.(() => {
      document.removeEventListener('keydown', onKey);
      if (videoUrl) FW.releaseVideo(videoEl, videoUrl);
    });

    // ---- Right side: 3 separate states + self-check + files ----
    const diskState = exportInfo?.state === 'saved' ? ['Збережено на ПК', 'ok'] : exportInfo?.state === 'moved' ? ['Файл переміщено', 'warn'] : ['Ще не збережено', ''];
    const pubState = !posts.length ? 'Не публікувалось'
      : posts.some(p => p.status === 'PUBLISHED') ? 'Опубліковано'
        : posts.some(p => ['VERIFY_IF_PUBLISHED', 'ACTION_REQUIRED'].includes(p.status)) ? 'Потрібна звірка' : 'У розкладі';
    const checkHint = small('');
    const updateHint = () => {
      const n = checks.filter(Boolean).length;
      checkHint.textContent = n === 3 ? 'Ви перевірили всі три пункти.' : n ? `Ви перевірили ${n} з 3.` : 'Перегляньте ролик перед експортом.';
    };
    updateHint();
    const checkLabels = ['Голос звучить природно', 'Текст легко прочитати', 'Кадри відповідають змісту'];
    const checkBoxes = checkLabels.map((txt, idx) => {
      const inp = el('input', { type: 'checkbox', checked: checks[idx] });
      inp.onchange = () => { checks[idx] = inp.checked; updateHint(); persistNotes(); };
      return el('label', { class: 'vr-check' }, inp, txt);
    });

    const saveMp4 = async (pickFolder = false) => {
      const out = await FW.send('variants/' + enc(id) + '/export-local', { pick_folder: pickFolder, title: FW.videoName(v) });
      if (out?.canceled) return;
      FW.toast('Файл збережено на ПК');
      onAfterSave?.(out);
    };
    const exportSubs = async format => {
      const res = await fetch('/api/variants/' + enc(id) + '/subs-export', {
        method: 'POST', headers: { 'X-Factory-UI': '1', 'Content-Type': 'application/json' }, body: JSON.stringify({ format, cues })
      });
      if (!res.ok) return FW.toast('Не вдалося сформувати субтитри', 'bad');
      downloadBlob(await res.blob(), `${FW.videoName(v)}.${format}`);
      FW.toast(`Окремі субтитри ${format.toUpperCase()} збережено. MP4 не змінився.`);
    };
    notesBtn.onclick = () => {
      const lines = ['\ufeff' + FW.videoName(v), ...[...marked].sort((a, b) => a - b).map(i => `${srtTime(cues[i].start)}   ${cues[i].text}`)];
      downloadBlob(new Blob([lines.join('\r\n')], { type: 'text/plain;charset=utf-8' }), `${FW.videoName(v)} (позначки).txt`);
    };

    const side = el('aside', { class: 'vr-side' },
      box('vr-group', el('h3', {}, 'Стан відео'),
        FW.lines(
          FW.line(diskState[1] === 'ok' ? 'good' : 'folder', diskState[0], exportInfo?.file_name || 'Натисніть «Зберегти MP4»'),
          FW.line('quality', 'Редакційна перевірка', v.status === 'READY' ? 'Схвалено для публікації' : 'Не потрібно для збереження на ПК'),
          FW.line('send', pubState, posts.length ? '' : 'Канали не підключено')),
        exportInfo?.state === 'saved' && btn('Показати в папці', () => FW.send('variants/' + enc(id) + '/show-export', {}), 'folder', 'small'),
        exportInfo?.state === 'moved' && btn('Вибрати іншу папку', () => saveMp4(true), 'folder', 'small')),
      box('vr-group', el('h3', {}, 'Моя перевірка'), checkHint, ...checkBoxes),
      box('vr-group', el('h3', {}, 'Додаткові файли'),
        el('button', { type: 'button', class: 'vr-file', onclick: () => exportSubs('srt') }, box('stack', el('strong', {}, 'Окремі субтитри SRT'), subMeta), icon('download', 16)),
        el('button', { type: 'button', class: 'vr-file', onclick: () => exportSubs('vtt') }, box('stack', el('strong', {}, 'Окремі субтитри VTT'), small('Без зміни файлу MP4')), icon('download', 16)),
        notesBtn,
        btn('Змінити ролик', () => FW.videoReviewEdit.confirmRebuild(v, cues, original), 'edit', 'small'),
        btn('Історія версій', () => FW.videoVersionsDrawer?.(v), 'layers', 'small'),
        btn('Студія обкладинки', () => FW.coverStudio?.(v), 'image', 'small')));

    const head = box('vr-head',
      box('stack', el('h2', {}, FW.videoName(v)),
        box('vr-info', el('span', {}, v.brand_name || 'Проєкт'), v.duration_sec > 0 && el('span', {}, fmt(v.duration_sec)), el('span', {}, '1080 × 1920'))),
      box('row', onAnother && btn('Ще одне відео', onAnother, 'plus', 'small'), FW.primary('Зберегти MP4', () => saveMp4(false), 'download')));

    const root = box('vr-wrap', head, box('vr-grid', playerWrap, readerWrap, side),
      box('vr-keys', el('kbd', {}, 'Пробіл'), 'Пуск і пауза ·', el('kbd', {}, '←'), el('kbd', {}, '→'), 'Сусідня фраза'));

    renderList();
    return root;
  };
})();
