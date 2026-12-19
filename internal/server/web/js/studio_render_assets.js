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
    ['overlays', 'Накладки', '.png,.jpg,.jpeg,.webp']
  ];
  const U3_DEFAULTS = {
    sub_font: 'Montserrat-Bold', sub_size: 64, sub_color: '#2EC4C4', sub_outline: 4, sub_pos_pct: 28,
    camera_motion: 'mix', yunet_crop: true, duck_db: -12, sfx_freq_pct: 40, render_encoder: 'auto',
    qc_black_start_sec: 0.45, qc_freeze_sec: 1.0, qc_lufs_min: -24.0, qc_lufs_max: -9.0,
    qc_av_sync_ms: 120, qc_dur_min_sec: 15, qc_dur_max_sec: 90, shield_min_views: 50
  };
  const FONTS = ['Montserrat-Bold', 'Inter-ExtraBold', 'Arial-Bold', 'Impact'];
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
    if (kind === 'overlays') {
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
    const root = box('stack', tabs, drop, list);

    function syncTabs() {
      for (const b of tabs.querySelectorAll('button')) b.setAttribute('aria-pressed', String(b.dataset.kind === active));
      fileInput.setAttribute('accept', tabMeta(active)[2]);
    }

    function switchTab(kind) {
      if (kind === active) return;
      stopMedia(list);
      active = kind;
      syncTabs();
      load();
    }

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
        await load(kind);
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
      await FW.send('assets/' + encodeURIComponent(kind) + '/' + encodeURIComponent(item.name),
        undefined, 'Файл видалено', 'DELETE');
      await load(kind);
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
      const isOverlay = kind === 'overlays';
      const head = box('row',
        isOverlay && preview,
        el('span', { class: 'ellipsis', title: item.name }, item.name),
        el('small', { class: 'muted' }, formatSize(item.size)),
        sw, del);
      const row = box('u3-asset-row' + (item.enabled ? '' : ' off'),
        isOverlay ? box('stack ellipsis', head) : box('stack ellipsis', head, preview));
      sw.addEventListener('click', () => toggleAsset(kind, item, sw, row));
      return row;
    }

    async function load(expectedKind = active) {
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
        opts.onChange?.(expectedKind, files);
      } catch (err) {
        if (ticket !== loadTicket || expectedKind !== active) return;
        list.replaceChildren(K.note(FW.errorText(err), 'bad'));
      }
    }

    opts.cleanup?.(() => stopMedia(list));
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
    input.dispatchEvent(new Event('input'));
  }

  // Extended subtitle, camera, audio ducking & encoder controls stored via /api/studio/u3.
  FW.renderU3Controls = function (ctx) {
    const brandId = ctx.node?.brand_id || '';
    const state = { ...U3_DEFAULTS };
    const fontField = selectField('Шрифт', FONTS, state.sub_font, v => { state.sub_font = v; });
    const motionField = selectField('Рух камери', MOTIONS, state.camera_motion, v => { state.camera_motion = v; });
    const encoderField = selectField('Кодер', ENCODERS, state.render_encoder, v => { state.render_encoder = v; });

    const colorInput = el('input', {
      type: 'color', value: state.sub_color, 'aria-label': 'Колір субтитрів',
      oninput: e => {
        const val = String(e.target.value || '').toUpperCase();
        if (/^#[0-9A-F]{6}$/.test(val)) {
          state.sub_color = val;
          colorHex.textContent = val;
        }
      }
    });
    const colorHex = el('small', { class: 'ns-value' }, state.sub_color);
    const colorRow = box('u3-color-row', el('span', { class: 'ns-label' }, 'Колір'), box('row', colorHex, colorInput));

    const sizeSlider = K.slider({
      label: 'Розмір', value: state.sub_size, min: 36, max: 96, format: v => v + ' px',
      onInput: v => { state.sub_size = v; }
    });
    const outlineSlider = K.slider({
      label: 'Обводка', value: state.sub_outline, min: 0, max: 8, format: v => v + ' px',
      onInput: v => { state.sub_outline = v; }
    });
    const posSlider = K.slider({
      label: 'Позиція знизу', value: state.sub_pos_pct, min: 15, max: 50, format: v => v + '%',
      onInput: v => { state.sub_pos_pct = v; }
    });
    const duckSlider = K.slider({
      label: 'Дакінг', value: state.duck_db, min: -24, max: -4, format: v => v + ' дБ',
      onInput: v => { state.duck_db = v; }
    });
    const sfxSlider = K.slider({
      label: 'Частота SFX', value: state.sfx_freq_pct, min: 0, max: 100, format: v => v + '%',
      onInput: v => { state.sfx_freq_pct = v; }
    });
    const yunetToggle = K.toggle('YuNet кроп облич', state.yunet_crop, on => { state.yunet_crop = on; });

    const saveBtn = FW.btn('Зберегти параметри рендеру', async () => {
      if (!brandId) {
        FW.toast('Оберіть бренд для збереження параметрів', 'bad');
        return;
      }
      const saved = await FW.send('studio/u3', { brand_id: brandId, settings: state },
        'Параметри рендеру збережено', 'PUT');
      if (saved && typeof saved === 'object') Object.assign(state, saved);
    }, 'check', 'primary small', { disabled: true });

    const status = brandId ? null : K.note('Оберіть бренд', 'warn');

    function syncUI() {
      const setSel = (field, val) => {
        const s = field.querySelector('select');
        if (!s) return;
        if (val && ![...s.options].some(o => o.value === val)) s.append(el('option', { value: val }, val));
        s.value = val;
      };
      setSel(fontField, state.sub_font);
      setSel(motionField, state.camera_motion);
      setSel(encoderField, state.render_encoder);
      const col = /^#[0-9a-f]{6}$/i.test(state.sub_color) ? state.sub_color.toUpperCase() : U3_DEFAULTS.sub_color;
      state.sub_color = col;
      colorInput.value = col;
      colorHex.textContent = col;
      setSliderValue(sizeSlider, state.sub_size);
      setSliderValue(outlineSlider, state.sub_outline);
      setSliderValue(posSlider, state.sub_pos_pct);
      setSliderValue(duckSlider, state.duck_db);
      setSliderValue(sfxSlider, state.sfx_freq_pct);
      yunetToggle.querySelector('.switch')?.setAttribute('aria-checked', String(Boolean(state.yunet_crop)));
    }

    let alive = true;
    ctx.cleanup?.(() => { alive = false; });
    if (brandId) {
      FW.get('studio/u3?brand=' + encodeURIComponent(brandId)).then(data => {
        if (!alive) return;
        if (data && typeof data === 'object') Object.assign(state, U3_DEFAULTS, data);
        syncUI();
        saveBtn.disabled = false;
      }).catch(err => {
        if (alive) FW.toast(FW.errorText(err), 'bad');
      });
    }

    return [
      K.group('Субтитри', box('u3-sub-grid', fontField, colorRow), sizeSlider, outlineSlider, posSlider),
      K.group('Камера і звук', box('u3-sub-grid', motionField, encoderField), yunetToggle, duckSlider, sfxSlider, saveBtn, status)
    ];
  };
})();
