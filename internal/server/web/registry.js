'use strict';
(function () {
  const { el, api } = FW;
  const LANGS = ['en-US', 'uk-UA', 'pl-PL', 'es-ES', 'de-DE', 'pt-BR'];
  const PLATFORMS = ['youtube', 'tiktok', 'instagram', 'facebook', 'threads', 'x'];
  const CTA = ['bio_link', 'search_phrase', 'dm_keyword', 'pinned_comment', 'link_sticker', 'none'];
  const DEFAULT_PACKAGES = {
    tiktok: 'com.zhiliaoapp.musically',
    youtube: 'com.google.android.youtube',
    instagram: 'com.instagram.android',
  };
  let brands = [];
  let devices = [];

  const field = (label, input, full) => el('label', { class: full ? 'full' : '' }, label, input);
  const select = (name, values, value) =>
    el('select', { name }, values.map((v) => el('option', { value: v, selected: v === value, text: v })));

  function buildBrandForm() {
    const f = document.getElementById('brand-form');
    f.replaceChildren(
      field('Slug (латиниця)', el('input', { name: 'slug', required: true, pattern: '[a-z0-9_\\-]{1,64}', placeholder: 'brand_one' })),
      field('Назва', el('input', { name: 'name', required: true, placeholder: 'Brand One' })),
      field('Ніша', el('input', { name: 'niche', required: true, placeholder: 'tech' })),
      field('Мова (= мова донорів!)', select('language', LANGS, 'en-US')),
      field('Країна ринку', el('input', { name: 'market_country', value: 'US', required: true })),
      field('Таймзона IANA', el('input', { name: 'target_timezone', value: 'America/New_York', required: true })),
      field('Персона', el('textarea', { name: 'persona_prompt', rows: 2, placeholder: 'Concise tech educator' }), true),
      field('CTA текст', el('input', { name: 'cta_text', placeholder: 'Link in bio' })),
      field('Offer URL', el('input', { name: 'offer_url', type: 'url', placeholder: 'https://…' })),
      ...FW.policyFields({ target_duration_preset: 'short_40s', cta_rotation_mode: 'ratio_80_20', auto_approve_policy: 'manual' }),
      el('div', { class: 'full' }, el('button', { class: 'btn primary', type: 'submit', text: 'Створити бренд' })),
    );
  }

  function settings(x = {}) {
    const mode = select('publish_mode', ['manual_outbox', 'camoufox', 'adb_android'], x.publish_mode || 'manual_outbox');
    const key = el('input', { name: 'proxy_env_key', value: x.proxy_env_key || '', placeholder: 'PROXY_YT_1',
      pattern: 'PROXY_[A-Z0-9_]{1,80}', autocomplete: 'off' });
    const devOpts = [el('option', { value: '', text: devices.length ? '— оберіть пристрій —' : 'Немає пристроїв (вкладка Devices)' }),
      ...devices.map((d) => el('option', { value: d.id, selected: d.id === x.device_id, text: (d.label || d.serial) + ' (' + d.status + ')' }))];
    const deviceSel = el('select', { name: 'device_id' }, devOpts);
    const pkgInput = el('input', { name: 'app_package', value: x.app_package || '', placeholder: 'com.zhiliaoapp.musically' });
    const visibility = select('default_visibility', ['private', 'unlisted', 'draft', 'public'], x.default_visibility || 'private');
    function sync() {
      const val = mode.value;
      const platform = x.platform || mode.form?.elements.platform.value;
      key.disabled = val !== 'camoufox';
      deviceSel.disabled = pkgInput.disabled = val !== 'adb_android';
      visibility.disabled = val === 'manual_outbox';
      for (const opt of visibility.options) {
        opt.disabled = (opt.value === 'draft' && !['tiktok', 'instagram'].includes(platform)) || (opt.value === 'unlisted' && platform !== 'youtube');
      }
      if (val === 'manual_outbox' || visibility.selectedOptions[0]?.disabled) visibility.value = 'private';
      if (val !== 'camoufox') key.value = '';
      if (val === 'adb_android' && !pkgInput.value && DEFAULT_PACKAGES[platform]) pkgInput.value = DEFAULT_PACKAGES[platform];
      if (val !== 'adb_android') {
        deviceSel.value = '';
        pkgInput.value = '';
      }
    }
    mode.onchange = sync;
    queueMicrotask(() => {
      if (mode.form?.elements.platform) mode.form.elements.platform.onchange = sync;
      sync();
    });
    return [
      field('Режим', mode),
      field('Ключ проксі з .env', key),
      field('Android пристрій', deviceSel),
      field('Android пакет', pkgInput),
      field('Видимість', visibility),
    ];
  }

  function accountSettings(x) {
    if (!['youtube', 'tiktok', 'instagram'].includes(x.platform)) return x.publish_mode;
    const url = '/api/accounts/' + x.id;
    const f = el('form', {}, ...settings(x), el('button', { type: 'submit', class: 'btn small', text: 'Зберегти' }));
    f.onsubmit = (e) => {
      e.preventDefault();
      FW.busy(f.querySelector('button'), async () => {
        await api('POST', url + '/publisher', formData(f));
        show();
      });
    };
    const box = el('div', {}, el('details', {}, el('summary', { text: x.publish_mode }), f));
    if (x.publish_mode === 'camoufox' || x.publish_mode === 'adb_android') {
      box.append(FW.badge(x.session_status));
      if (x.publish_mode === 'adb_android' && x.device_id) {
        const dev = devices.find((d) => d.id === x.device_id);
        box.append(el('div', { class: 'small muted', text: (dev ? dev.label : x.device_id) + ' · ' + x.app_package }));
      }
      if (x.publish_mode === 'camoufox' && x.account_status === 'ACTIVE') box.append(actionBtn('Увійти (Camoufox)', async () => {
        await api('POST', url + '/login', {});
        FW.toast('Увійдіть вручну у вікні Studio на ПК', 'ok');
      }));
      if (x.last_error_screenshot) box.append(el('a', { href: '/media/publisher/' + x.id, target: '_blank', rel: 'noopener', text: 'Скріншот' }));
    }
    return box;
  }

  function buildAccountForm() {
    const f = document.getElementById('account-form');
    const brandSel = el('select', { name: 'brand_id', required: true },
      brands.length ? brands.map((b) => el('option', { value: b.id, text: b.name + ' (' + b.language + ')' }))
        : el('option', { value: '', text: 'Спершу створіть бренд' }));
    f.replaceChildren(
      field('Бренд', brandSel, true),
      field('Платформа', select('platform', PLATFORMS, 'youtube')),
      ...settings(),
      field('Handle', el('input', { name: 'handle', required: true, placeholder: '@brandone' })),
      field('Макс. постів/день', el('input', { name: 'max_posts_per_day', type: 'number', min: 1, max: 20, value: 2 })),
      field('CTA режим', select('cta_mode', CTA, 'bio_link')),
      field('Вікно постингу з', el('input', { name: 'posting_window_start', value: '09:00', pattern: '[0-2][0-9]:[0-5][0-9]' })),
      field('до', el('input', { name: 'posting_window_end', value: '21:00', pattern: '[0-2][0-9]:[0-5][0-9]' })),
      el('div', { class: 'full' }, el('button', { class: 'btn primary', type: 'submit', text: 'Створити акаунт' })),
    );
  }

  function formData(form) {
    const data = {};
    for (const elx of form.elements) {
      if (!elx.name) continue;
      if (elx.type === 'checkbox') data[elx.name] = elx.checked;
      else if (elx.type === 'number') data[elx.name] = Number(elx.value) || 0;
      else data[elx.name] = elx.value.trim();
    }
    return data;
  }

  const actionBtn = (label, fn, cls) => el('button', {
    class: 'btn small ' + (cls || ''), text: label,
    onclick: (e) => FW.busy(e.target, async () => { await fn(); FW.emit('refresh'); }),
  });

  let loadSeq = 0;
  async function show() {
    const seq = ++loadSeq;
    // Do not leave stale account controls actionable during refresh.
    FW.mount('accounts-table', el('p', { class: 'muted', text: 'Оновлення акаунтів…' }));
    try {
      const [b, a, d] = await Promise.all([api('GET', '/api/brands'), api('GET', '/api/accounts'), api('GET', '/api/devices')]);
      if (seq !== loadSeq) return;
      brands = b;
      devices = d.devices || [];
      const brandName = Object.fromEntries(b.map((x) => [x.id, x.name]));
      FW.mount('brands-table', FW.table([
        { label: 'Slug', render: (x) => el('span', { class: 'mono', text: x.slug }) },
        { label: 'Назва', render: (x) => x.name },
        { label: 'Мова', render: (x) => x.language },
        { label: 'Таймзона', render: (x) => x.target_timezone },
        { label: 'Ніша', render: (x) => x.niche },
        { label: 'Монетизація та схвалення', render: (x) => el('div', {}, FW.policyEditor('/api/brands/' + x.id + '/policy', x),
          x.cta_rotation_mode === 'ratio_80_20' && (x.cta_text || x.offer_url)
            && el('span', { class: 'muted small', text: 'Наступний ролик ' + (x.cta_slot % 5 + 1) + ' з 5, CTA у п’ятому' })) },
        { label: 'Статус', render: (x) => FW.badge(x.status) },
        { label: '', render: (x) => x.status === 'ACTIVE'
          ? actionBtn('Pause', () => api('POST', '/api/brands/' + x.id + '/status', { status: 'PAUSED' }))
          : actionBtn('Resume', () => api('POST', '/api/brands/' + x.id + '/status', { status: 'ACTIVE' })) },
      ], b, 'Брендів ще немає. Для воріт MVP потрібно 2 бренди.'));
      FW.mount('accounts-table', FW.table([
        { label: 'Бренд', render: (x) => brandName[x.brand_id] || x.brand_id },
        { label: 'Платформа', render: (x) => x.platform },
        { label: 'Handle', render: (x) => x.handle },
        { label: 'Режим', render: accountSettings },
        { label: 'Пости/день', render: (x) => String(x.max_posts_per_day) },
        { label: 'Вікно', render: (x) => x.posting_window_start + '–' + x.posting_window_end },
        { label: 'CTA', render: (x) => x.cta_mode },
        { label: 'Статус', render: (x) => FW.badge(x.account_status) },
        { label: '', render: (x) => el('div', { class: 'row' },
          x.account_status === 'ACTIVE'
            ? actionBtn('Pause', () => api('POST', '/api/accounts/' + x.id + '/action', { action: 'pause' }))
            : actionBtn('Resume', () => api('POST', '/api/accounts/' + x.id + '/action', { action: 'resume' })),
          x.account_status !== 'BANNED' && actionBtn('Ban', () => {
            if (!confirm('Позначити акаунт ' + x.handle + ' як BANNED?')) return null;
            return api('POST', '/api/accounts/' + x.id + '/action', { action: 'ban' });
          }, 'danger')) },
      ], a, 'Акаунтів ще немає.'));
      buildAccountForm();
    } catch (e) { FW.toast(e.message, 'error'); }
  }

  document.addEventListener('DOMContentLoaded', () => {
    buildBrandForm();
    buildAccountForm();
    const bf = document.getElementById('brand-form');
    bf.addEventListener('submit', (e) => {
      e.preventDefault();
      FW.busy(bf.querySelector('button[type=submit]'), async () => {
        const b = await api('POST', '/api/brands', formData(bf));
        FW.toast('Бренд ' + b.name + ' створено', 'ok');
        buildBrandForm();
        show();
      });
    });
    const af = document.getElementById('account-form');
    af.addEventListener('submit', (e) => {
      e.preventDefault();
      FW.busy(af.querySelector('button[type=submit]'), async () => {
        const a = await api('POST', '/api/accounts', formData(af));
        FW.toast('Акаунт ' + a.handle + ' створено', 'ok');
        show();
      });
    });
  });
  FW.registerTab('registry', show);
})();
