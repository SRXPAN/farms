'use strict';
(function () {
  const { el, api } = FW;
  let selectedShotId = null;

  function renderTelemetry(d) {
    const bat = d.battery_pct === null || d.battery_pct === undefined ? '—' : d.battery_pct + '%';
    const temp = d.temperature_c === null || d.temperature_c === undefined ? '—' : Number(d.temperature_c).toFixed(1) + ' °C';
    return el('div', {},
      el('strong', { text: bat + ' · ' + temp }),
      d.last_seen_at ? el('div', { class: 'small muted', text: 'онлайн: ' + FW.fmtTime(d.last_seen_at) }) : null);
  }

  function renderAccounts(d) {
    if (!d.accounts || !d.accounts.length) return el('span', { class: 'muted', text: 'Не прив’язано' });
    return el('div', {}, d.accounts.map((a) =>
      el('div', { class: 'small' },
        el('strong', { text: a.handle }),
        ' · ', a.platform, ' (', a.brand_name, ') ',
        el('span', { class: 'mono muted', text: a.app_package }))));
  }

  function editForm(d) {
    const form = el('form', { class: 'settings row wrap' },
      el('label', {}, 'Лейбл', el('input', { name: 'label', value: d.label || '', placeholder: 'Pixel-US-1' })),
      el('label', {}, 'Geo', el('input', { name: 'geo_tag', value: d.geo_tag || '', placeholder: 'US-NY' })),
      el('label', {}, 'Профіль JSON', el('input', { name: 'profile_override', value: d.profile_override || '', placeholder: 'tiktok_default.json' })),
      el('label', {}, 'Статус', el('select', { name: 'status' },
        ['ONLINE', 'OFFLINE', 'PAUSED'].map((st) => el('option', { value: st, selected: d.status === st, text: st })))),
      el('button', { type: 'submit', class: 'btn small', text: 'Зберегти' }));
    form.onsubmit = (e) => {
      e.preventDefault();
      const body = {};
      for (const inp of form.elements) if (inp.name) body[inp.name] = inp.value.trim();
      FW.busy(form.querySelector('button'), async () => {
        await api('PUT', '/api/devices/' + d.id, body);
        FW.toast('Налаштування пристрою збережено', 'ok');
        show();
      });
    };
    return el('details', {}, el('summary', { text: 'Редагувати' }), form);
  }

  function showPreview(d, cacheBust) {
    const box = document.getElementById('device-preview');
    if (!d || !d.has_screenshot) {
      box.hidden = true;
      box.replaceChildren();
      return;
    }
    selectedShotId = d.id;
    box.hidden = false;
    const src = '/media/devices/' + d.id + '?t=' + (cacheBust || Date.now());
    box.replaceChildren(
      el('div', { class: 'card-head' },
        el('h2', { text: 'Останній скріншот · ' + d.label + ' (' + d.serial + ')' }),
        el('a', { class: 'btn small', href: src, target: '_blank', rel: 'noopener', text: 'Відкрити PNG' })),
      el('img', { class: 'device-shot', src, alt: 'Скріншот ' + d.serial }));
  }

  function actionButtons(d, meta) {
    const dumpBtn = el('button', {
      class: 'btn small',
      text: 'UI Dump',
      disabled: !meta.adb_available || d.status === 'BUSY',
      title: !meta.adb_available ? 'ADB не встановлено на хості' : 'Зняти скріншот та UIAutomator XML у logs/devices/',
      onclick: (e) => FW.busy(e.target, async () => {
        const res = await api('POST', '/api/devices/' + d.id + '/dump', {});
        FW.toast('Збережено ' + res.screenshot, 'ok');
        await show(true, d.id);
      }),
    });
    const screenBtn = el('button', {
      class: 'btn small',
      text: 'Екран (scrcpy)',
      disabled: !meta.scrcpy_available || d.status === 'OFFLINE',
      title: !meta.scrcpy_available ? 'scrcpy не встановлено — додайте scrcpy або SCRCPY_PATH у .env' : 'Відкрити вікно scrcpy на ПК',
      onclick: (e) => FW.busy(e.target, async () => {
        await api('POST', '/api/devices/' + d.id + '/screen', {});
        FW.toast('scrcpy запущено для ' + d.serial, 'ok');
      }),
    });
    const row = el('div', { class: 'row wrap' }, dumpBtn, screenBtn);
    if (d.has_screenshot) {
      row.append(el('button', {
        class: 'btn small ghost',
        text: 'Скріншот',
        onclick: () => showPreview(d, Date.now()),
      }));
    }
    return row;
  }

  async function show(forcePreview, focusID) {
    try {
      const data = await api('GET', '/api/devices');
      const scanBtn = document.getElementById('devices-scan-btn');
      scanBtn.disabled = !data.adb_available;
      scanBtn.title = data.adb_available ? 'Оновити список підключених ADB-пристроїв' : 'ADB не знайдено в PATH або ADB_PATH';
      const hint = document.getElementById('devices-hint');
      hint.hidden = !data.hint;
      hint.textContent = data.hint || '';

      FW.mount('devices-table', FW.table([
        { label: 'Пристрій', render: (d) => el('div', {},
          el('strong', { text: d.label || d.serial }),
          el('div', { class: 'mono muted', text: d.serial }),
          el('div', { class: 'small muted', text: [d.model, d.android_version && 'Android ' + d.android_version, d.geo_tag].filter(Boolean).join(' · ') || '—' })) },
        { label: 'Статус', render: (d) => el('div', {},
          FW.badge(d.status),
          d.last_error ? el('div', { class: 'small err', text: d.last_error }) : null) },
        { label: 'Телеметрія', render: renderTelemetry },
        { label: 'Акаунти', render: renderAccounts },
        { label: 'Параметри', render: editForm },
        { label: 'Дії', render: (d) => actionButtons(d, data) },
      ], data.devices, 'Пристрої Android ще не підключені. Увімкніть USB Debugging і натисніть «Сканувати ADB».'));

      const target = data.devices.find((d) => d.id === (focusID || selectedShotId)) ||
        (forcePreview ? data.devices.find((d) => d.has_screenshot) : null);
      if (target && target.has_screenshot) showPreview(target, Date.now());
      else showPreview(null);
    } catch (e) { FW.toast(e.message, 'error'); }
  }

  document.addEventListener('DOMContentLoaded', () => {
    document.getElementById('devices-scan-btn').addEventListener('click', (e) => FW.busy(e.target, async () => {
      const res = await api('POST', '/api/devices/scan', {});
      FW.toast('Сканування завершено: ' + res.devices.length, 'ok');
      show();
    }));
  });
  FW.registerTab('devices', () => show());
})();
