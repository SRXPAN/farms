'use strict';
// Wave U3 Render Studio helpers: drag-and-drop asset manager and extended subtitle/camera controls.
(() => {
  const { el, box, icon } = FW;
  const K = FW.studioKit;
  const MAX_BYTES = 50 * 1024 * 1024;
  const TABS = [
    ['music', 'Музика', '.mp3,.wav,.m4a,.ogg,.flac'],
    ['sfx', 'SFX', '.mp3,.wav,.ogg'],
    ['memes', 'Меми', '.mp4,.mov,.webm'],
    ['overlays', 'Накладки', '.png,.jpg,.jpeg,.webp'],
    ['mascots', 'Маскоти', '.png,.webp']
  ];
  const IMAGES = ['overlays', 'mascots'];
  const U3_DEFAULTS = {
    sub_font: 'Montserrat-Bold', sub_size: 64, sub_color: '#2EC4C4', sub_outline: 4, sub_pos_pct: 28,
    camera_motion: 'mix', yunet_crop: true, duck_db: -12, sfx_freq_pct: 40, render_encoder: 'auto',
    qc_black_start_sec: 0.45, qc_freeze_sec: 1.0, qc_lufs_min: -24.0, qc_lufs_max: -9.0,
    qc_av_sync_ms: 120, qc_dur_min_sec: 15, qc_dur_max_sec: 90, shield_min_views: 50
  };
  const RENDER_KEYS = ['sub_font', 'sub_size', 'sub_color', 'sub_outline', 'sub_pos_pct',
    'camera_motion', 'yunet_crop', 'duck_db', 'sfx_freq_pct', 'render_encoder'];
  // Only fonts bundled in data/assets/fonts: the renderer's libass cannot draw anything else.
  const FONTS = ['Montserrat-Bold', 'Montserrat-ExtraBold', 'Oswald-Bold'];
  const MOTIONS = [['mix', 'Мікс'], ['zoom_in', 'Наїзд'], ['zoom_out', 'Від’їзд'], ['pan', 'Панорама']];
  const ENCODERS = [['auto', 'Авто'], ['h264_amf', 'AMD AMF'], ['libx264', 'x264']];

  const formatSize = bytes => {
    const n = Number(bytes) || 0;
    if (n >= 1024 * 1024) return (n / (1024 * 1024)).toFixed(1) + ' МБ';
    return Math.max(1, Math.round(n / 1024)) + ' КБ';
  };
  const tabMeta = kind => TABS.find(t => t[0] === kind) || TABS[0];
  const stopMedia = host => host?.querySelectorAll('audio, video').forEach(m => { try { m.pause(); } catch { /* noop */ } });

  function previewNode(kind, item) {
    const url = item.url || ('/media/asset/' + encodeURIComponent(kind) + '/' + encodeURIComponent(item.name));
    if (IMAGES.includes(kind)) {
      return el('img', { src: url, alt: item.name, width: 32, height: 32, loading: 'lazy', decoding: 'async' });
    }
    if (kind === 'memes') {
      const video = el('video', { src: url, controls: true, muted: true, playsinline: true, preload: 'metadata', width: 160, height: 90, 'aria-label': item.name });
      video.muted = true;
      return video;
    }
    return el('audio', { src: url, controls: true, preload: 'none', 'aria-label': item.name });
  }

  // Exported drag-and-drop asset manager for music, SFX, memes, and overlays.
  FW.renderAssetsManager = function (opts = {}) {
    let active = TABS.some(t => t[0] === opts.kind) ? opts.kind : 'music';
    let loadTicket = 0;
    let uploading = false;
    let flashTimer = 0;

    const tabs = box('u3-tabs', TABS.map(([id, label]) => el('button', {
      type: 'button', class: 'btn ghost small', 'data-kind': id,
      'aria-pressed': String(id === active),
      onclick: () => switchTab(id)
    }, label)));

    const fileInput = el('input', { type: 'file', hidden: true, accept: tabMeta(active)[2], onchange: () => {
      const file = fileInput.files?.[0];
      fileInput.value = '';
      if (file) upload(file);
    } });

    const dropLabel = el('span', {}, 'Перетягніть файл або оберіть (до 50 МБ)');
    const drop = el('div', {
      class: 'u3-asset-drop', role: 'button', tabindex: 0, 'aria-label': 'Завантажити файл',
      onclick: () => !uploading && fileInput.click(),
      onkeydown: e => {
        if ((e.key === 'Enter' || e.key === ' ') && !uploading) {
          e.preventDefault();
          fileInput.click();
        }
      },
      ondragover: e => { e.preventDefault(); drop.classList.add('over'); },
      ondragleave: () => drop.classList.remove('over'),
      ondrop: e => {
        e.preventDefault();
        drop.classList.remove('over');
        const file = e.dataTransfer?.files?.[0];
        if (file && !uploading) upload(file);
      }
    }, icon('download', 14), dropLabel, fileInput);

    const list = box('u3-asset-list');
    const free = box('row');
    const root = box('stack', tabs, drop, free, list);

    function syncTabs() {
      for (const b of tabs.querySelectorAll('button')) b.setAttribute('aria-pressed', String(b.dataset.kind === active));
      fileInput.setAttribute('accept', tabMeta(active)[2]);
      const kind = active;
      free.replaceChildren(FW.freeAudioButton(kind, () => load(kind, true)) || '');
    }

    function switchTab(kind) {
      if (kind === active) return;
      stopMedia(list);
      active = kind;
      syncTabs();
      load();
    }

    function focusTab(kind) {
      opts.ctx?.showInputs?.();
      if (TABS.some(t => t[0] === kind) && kind !== active) switchTab(kind);
      drop.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
      drop.focus({ preventScroll: true });
      drop.classList.add('u3-drop-flash');
      clearTimeout(flashTimer);
      flashTimer = setTimeout(() => drop.classList.remove('u3-drop-flash'), 1400);
    }
    if (opts.ctx) opts.ctx.smFocusAssetTab = focusTab;

    async function upload(file) {
      if (file.size > MAX_BYTES) {
        FW.toast('Файл завеликий (макс. 50 МБ)', 'bad');
        return;
      }
      uploading = true;
      dropLabel.textContent = 'Завантаження...';
      const fd = new FormData();
      fd.append('file', file);
      const kind = active;
      try {
        const res = await fetch('/api/assets/' + encodeURIComponent(kind), {
          method: 'POST', headers: { 'X-Factory-UI': '1' }, mode: 'same-origin', body: fd
        });
        const text = await res.text();
        let data = null;
        try { data = text ? JSON.parse(text) : null; } catch { /* noop */ }
        if (!res.ok) throw Error(data?.error || 'Не вдалося завантажити файл');
        FW.toast('Завантажено: ' + (data?.name || file.name));
        await load(kind, true);
      } catch (err) {
        FW.toast(FW.errorText(err), 'bad');
      } finally {
        uploading = false;
        dropLabel.textContent = 'Перетягніть файл або оберіть (до 50 МБ)';
      }
    }

    async function toggleAsset(kind, item, sw, row) {
      const next = sw.getAttribute('aria-checked') !== 'true';
      sw.disabled = true;
      try {
        await FW.send('assets/' + encodeURIComponent(kind) + '/' + encodeURIComponent(item.name) + '/toggle',
          { enabled: next }, next ? 'Актив увімкнено' : 'Актив вимкнено', 'POST');
        item.enabled = next;
        sw.setAttribute('aria-checked', String(next));
        row.classList.toggle('off', !next);
      } catch (err) {
        FW.toast(FW.errorText(err), 'bad');
      } finally {
        sw.disabled = false;
      }
    }

    async function removeAsset(kind, item) {
      stopMedia(list);
      if (!await FW.confirm('Видалити файл?', item.name, 'Видалити', true)) return;
      await FW.send('assets/' + encodeURIComponent(kind) + '/' + encodeURIComponent(item.name),
        undefined, 'Файл видалено', 'DELETE');
      await load(kind, true);
    }

    function renderRow(kind, item) {
      const sw = el('button', {
        type: 'button', class: 'btn switch', role: 'switch',
        'aria-checked': String(Boolean(item.enabled)),
        'aria-label': 'Увімкнути ' + item.name,
        title: item.enabled ? 'Вимкнути' : 'Увімкнути'
      });
      const del = FW.ib('Видалити', 'trash', () => removeAsset(kind, item), 'ghost small');
      const preview = previewNode(kind, item);
      const isOverlay = IMAGES.includes(kind);
      const head = box('row',
        isOverlay && preview,
        el('span', { class: 'ellipsis', title: item.name }, item.name),
        el('small', { class: 'muted' }, formatSize(item.size)),
        sw, del);
      const row = box('u3-asset-row' + (item.enabled ? '' : ' off'),
        isOverlay ? box('stack ellipsis', head) : box('stack ellipsis', head, preview, FW.audioRightsButton(kind, item, () => load(kind, true))));
      sw.addEventListener('click', () => toggleAsset(kind, item, sw, row));
      return row;
    }

    async function load(expectedKind = active, mutated = false) {
      const ticket = ++loadTicket;
      list.replaceChildren(K.note('Завантаження...'));
      try {
        const res = await FW.get('assets/' + encodeURIComponent(expectedKind));
        if (ticket !== loadTicket || expectedKind !== active) return;
        const files = Array.isArray(res?.files) ? res.files : [];
        if (!files.length) {
          list.replaceChildren(K.note('Немає файлів у цій категорії'));
        } else {
          list.replaceChildren(...files.map(item => renderRow(expectedKind, item)));
        }
        opts.onChange?.(expectedKind, files, mutated);
      } catch (err) {
        if (ticket !== loadTicket || expectedKind !== active) return;
        list.replaceChildren(K.note(FW.errorText(err), 'bad'));
      }
    }

    opts.cleanup?.(() => { clearTimeout(flashTimer); stopMedia(list); });
    syncTabs();
    load();
    if (opts.container) opts.container.replaceChildren(root);
    return root;
  };

  function selectField(label, options, value, onChange) {
    const id = 'u3-' + Math.random().toString(36).slice(2, 8);
    const items = options.map(o => Array.isArray(o) ? o : [o, o]);
    if (value && !items.some(([v]) => v === value)) items.push([value, value]);
    const sel = el('select', { id, 'aria-label': label, onchange: e => onChange(e.target.value) },
      items.map(([v, text]) => el('option', { value: v, selected: v === value }, text)));
    sel.value = value;
    return box('field', el('label', { for: id }, label), sel);
  }

  function setSliderValue(node, value) {
    const input = node?.querySelector('input[type=range]');
    if (!input) return;
    input.value = String(value);
    const min = Number(input.min || 0), max = Number(input.max || 100);
    input.style.setProperty('--fill', ((Number(value) - min) / (max - min) * 100) + '%');
    const out = node.querySelector('output');
    if (out) {
      const unit = input.getAttribute('aria-label') === 'Позиція знизу' ? '%' : ' px';
      out.textContent = input.getAttribute('aria-label') === 'Приглушення музики' ? value + ' дБ'
        : input.getAttribute('aria-label') === 'Звукові ефекти' ? value + '%'
          : value + unit;
    }
  }

  // Extended subtitle, camera, audio ducking & encoder controls saved via the unified studio footer.
  FW.renderU3Controls = function (ctx) {
    const brandId = ctx.node?.brand_id || '';
    const currentNode = ctx.node;
    if (!ctx.u3 || ctx.u3.node !== currentNode) {
      ctx.u3 = { node: currentNode, brandId, loaded: false, fetching: false, base: { ...U3_DEFAULTS }, state: { ...U3_DEFAULTS } };
    }
    const u3 = ctx.u3;
    const isDirty = () => u3.loaded && RENDER_KEYS.some(k => u3.state[k] !== u3.base[k]);
    const touch = (sub = false) => {
      FW.studioDirty(ctx, 'u3', isDirty());
      if (sub) ctx.smSubtitleSync?.();
    };

    if (!u3.saveFn) {
      u3.saveFn = async () => {
        if (!brandId || !u3.loaded || !isDirty()) return;
        const payload = { ...u3.base, ...u3.state };
        const saved = await FW.send('studio/u3', { brand_id: brandId, settings: payload }, null, 'PUT');
        if (saved && typeof saved === 'object') {
          Object.assign(u3.base, U3_DEFAULTS, saved);
          Object.assign(u3.state, u3.base);
        } else {
          u3.base = { ...u3.state };
        }
        ctx.smSubtitleSync?.();
      };
      u3.resetFn = () => {
        u3.state = { ...u3.base };
        ctx.smSubtitleSync?.();
      };
    }
    ctx.onExtraSave?.(u3.saveFn);
    ctx.onExtraReset?.(u3.resetFn);

    const s = u3.state;
    const fontField = selectField('Шрифт', FONTS, s.sub_font, v => { s.sub_font = v; touch(true); });
    const motionField = selectField('Рух камери', MOTIONS, s.camera_motion, v => { s.camera_motion = v; touch(); });
    const encoderField = selectField('Кодер', ENCODERS, s.render_encoder, v => { s.render_encoder = v; touch(); });

    const colorHex = el('small', { class: 'ns-value' }, s.sub_color);
    const colorInput = el('input', {
      type: 'color', value: s.sub_color, 'aria-label': 'Колір субтитрів',
      oninput: e => {
        const val = String(e.target.value || '').toUpperCase();
        if (/^#[0-9A-F]{6}$/.test(val)) {
          s.sub_color = val;
          colorHex.textContent = val;
          touch(true);
        }
      }
    });
    const colorRow = box('u3-color-row', el('span', { class: 'ns-label' }, 'Колір'), box('row', colorHex, colorInput));

    const sizeSlider = K.slider({ label: 'Розмір', value: s.sub_size, min: 36, max: 96, format: v => v + ' px',
      onInput: v => { s.sub_size = v; touch(true); } });
    const outlineSlider = K.slider({ label: 'Обводка', value: s.sub_outline, min: 0, max: 8, format: v => v + ' px',
      onInput: v => { s.sub_outline = v; touch(true); } });
    const posSlider = K.slider({ label: 'Позиція знизу', value: Math.max(25, s.sub_pos_pct), min: 25, max: 50, format: v => v + '%',
      onInput: v => { s.sub_pos_pct = v; touch(true); } });
    const duckSlider = K.slider({ label: 'Приглушення музики', value: s.duck_db, min: -24, max: -4, format: v => v + ' дБ',
      onInput: v => { s.duck_db = v; touch(); } });
    const sfxSlider = K.slider({ label: 'Звукові ефекти', value: s.sfx_freq_pct, min: 0, max: 100, format: v => v + '%',
      onInput: v => { s.sfx_freq_pct = v; touch(); } });
    const yunetToggle = K.toggle('Тримати обличчя в кадрі', s.yunet_crop, on => { s.yunet_crop = on; touch(); });
    const status = brandId ? null : K.note('Оберіть бренд', 'warn');

    function syncUI() {
      const setSel = (field, val) => {
        const sel = field.querySelector('select');
        if (!sel) return;
        if (val && ![...sel.options].some(o => o.value === val)) sel.append(el('option', { value: val }, val));
        sel.value = val;
      };
      setSel(fontField, u3.state.sub_font);
      setSel(motionField, u3.state.camera_motion);
      setSel(encoderField, u3.state.render_encoder);
      const col = /^#[0-9a-f]{6}$/i.test(u3.state.sub_color) ? u3.state.sub_color.toUpperCase() : U3_DEFAULTS.sub_color;
      u3.state.sub_color = col;
      colorInput.value = col;
      colorHex.textContent = col;
      setSliderValue(sizeSlider, u3.state.sub_size);
      setSliderValue(outlineSlider, u3.state.sub_outline);
      setSliderValue(posSlider, u3.state.sub_pos_pct);
      setSliderValue(duckSlider, u3.state.duck_db);
      setSliderValue(sfxSlider, u3.state.sfx_freq_pct);
      yunetToggle.querySelector('.switch')?.setAttribute('aria-checked', String(Boolean(u3.state.yunet_crop)));
    }

    let alive = true;
    ctx.cleanup?.(() => { alive = false; });
    if (brandId && !u3.loaded && !u3.fetching) {
      u3.fetching = true;
      FW.get('studio/u3?brand=' + encodeURIComponent(brandId)).then(data => {
        u3.fetching = false;
        if (!alive || ctx.u3 !== u3) return;
        if (data && typeof data === 'object') {
          Object.assign(u3.base, U3_DEFAULTS, data);
          if (!isDirty()) Object.assign(u3.state, u3.base);
        }
        u3.loaded = true;
        syncUI();
        ctx.smSubtitleSync?.();
        FW.studioDirty(ctx, 'u3', isDirty());
      }).catch(err => {
        u3.fetching = false;
        if (alive) FW.toast(FW.errorText(err), 'bad');
      });
    }

    return [
      K.group('Субтитри', box('u3-sub-grid', fontField, colorRow), sizeSlider, posSlider, FW.expert() && outlineSlider),
      K.more(ctx, 'Більше налаштувань', !FW.expert() && outlineSlider, K.group('Камера і звук', box('u3-sub-grid', motionField, encoderField), yunetToggle, duckSlider, sfxSlider, status))
    ];
  };
})();
