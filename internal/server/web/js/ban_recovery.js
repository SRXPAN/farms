'use strict';
// «Відновлення після бану / Заміна паспорта»: one modal above any studio or panel. It reads the passport,
// can mark a ban, then applies a fresh proxy, a new handle, an optional region or brand and the warmup
// restart in one POST /api/channels/{id}/ban-recovery. Opened only through FW.missions.openRecovery().
(() => {
  const { el, box, icon } = FW;
  const M = FW.missions;
  const enc = encodeURIComponent;
  const AUTOMATED = ['camoufox', 'adb_android'];
  const NO_PROXY = { manual_outbox: 'Ручна доставка не використовує проксі', official_api: 'Meta API не використовує проксі' };

  const at = handle => handle ? '@' + String(handle).replace(/^@/, '') : 'канал';
  const handleOf = id => (FW.data.accounts || []).find(a => a.id === id)?.handle;
  // The custom dropdown wraps its <select>; insert the wrapper so the styled control stays attached.
  const dropdown = (name, options, value, attrs) => {
    const sel = FW.select(name, options, value, attrs);
    return { sel, node: sel.closest('.ui-select') || sel };
  };
  const section = (title, ...kids) => box('br-section', el('h3', { class: 'br-title' }, title), kids);

  // Shared with passport_card.js: «Заблоковано 12 груд., 14:30: причина. На паузі 3 публікації.»
  FW.bannedText = p => {
    const when = p.banned_at ? ' ' + FW.date(p.banned_at) : '';
    const why = p.banned_reason ? ': ' + p.banned_reason : '';
    const waiting = p.waiting > 0 ? ' На паузі ' + FW.count(p.waiting, 'публікація', 'публікації', 'публікацій') + '.' : '';
    return 'Заблоковано' + when + why + '.' + waiting;
  };

  // Who is being recovered and its one honest state. A working channel can be marked as banned here.
  function statusBlock(p, path, reload) {
    const head = box('br-head', el('span', { class: 'br-icon', title: FW.label(p.platform, 'Канал') }, icon(p.platform || 'channels', 20)),
      box('br-who', el('strong', { class: 'ellipsis', title: at(p.handle) }, at(p.handle)),
        el('small', { class: 'ellipsis' }, [FW.label(p.platform, 'Канал'), p.brand_name].filter(Boolean).join(' · '))),
      M.stateBadge(p.state));
    if (p.state === 'banned') return [head, FW.callout(FW.bannedText(p), 'bad')];
    const reason = FW.input('ban_reason', '', { maxlength: 200, placeholder: 'Причина, необов’язково', 'aria-label': 'Причина бану', autocomplete: 'off' });
    const confirm = box('br-mark', reason,
      FW.btn('Позначити', async () => {
        await FW.send(path + '/ban-recovery', { action: 'mark_banned', reason: reason.value.trim() }, 'Канал позначено як заблокований');
        M.changed(p.channel_id);
        FW.refresh?.().catch(() => {});
        reload();
      }, null, 'danger solid'),
      FW.btn('Скасувати', () => { confirm.hidden = true; trigger.hidden = false; trigger.focus(); }, null, 'ghost'));
    confirm.hidden = true;
    const trigger = FW.btn('Позначити як заблокований', () => { trigger.hidden = true; confirm.hidden = false; reason.focus(); }, 'alert');
    return [head, box('br-markwrap', trigger, confirm)];
  }

  // New proxy: burned and disabled keys stay visible with a marker, but never come preselected.
  function proxyBlock(p, proxies, state) {
    if (!AUTOMATED.includes(p.publish_mode)) return section('Новий проксі (sing-box)', FW.callout(NO_PROXY[p.publish_mode] || NO_PROXY.manual_outbox, '', 'info'));
    const current = p.proxy_key || '';
    const byKey = new Map(proxies.map(x => [x.env_key, x]));
    // A key that serves other channels or phones is marked: sharing an IP links the accounts.
    const others = x => (x?.used_by || []).filter(u => u.id !== p.channel_id && u.id !== p.device_id);
    const options = M.proxyOptions(proxies, current).map(([key, label]) => [key, others(byKey.get(key)).length ? label + ' · зайнятий' : label]);
    if (current && !byKey.has(current)) options.unshift([current, current + ' · поточний']);
    if (!current) options.unshift(['', 'Без проксі']);
    // Preselect only a free active key; a shared one is a deliberate choice of the owner.
    const fresh = proxies.find(x => x.status === 'active' && x.configured && x.env_key !== current && !others(x).length);
    const { sel, node } = dropdown('new_proxy_key', options, fresh ? fresh.env_key : current, { 'aria-label': 'Новий проксі' });
    const marker = el('span', { class: 'br-marker', hidden: true });
    const hint = el('small', { class: 'br-hint', role: 'status' });
    const BURN_HINT = 'Ключ більше ніколи не видасться новому акаунту за замовчуванням';
    const burnBox = FW.check('burn_old_proxy', 'Позначити старий проксі як спалений', Boolean(current), BURN_HINT);
    const burn = burnBox.querySelector('input');
    let wantBurn = Boolean(current);
    burn.addEventListener('change', () => { wantBurn = burn.checked; });
    const sync = () => {
      const chosen = sel.value, info = byKey.get(chosen), same = chosen === current;
      const status = info?.status || 'active';
      marker.hidden = status === 'active';
      marker.className = 'br-marker ' + (status === 'burned' ? 'ban-badge' : 'br-off');
      marker.textContent = status === 'burned' ? 'Спалений' : 'Вимкнено';
      state.proxyBlocked = !same && status !== 'active';
      const missing = info && !info.configured && chosen, shared = same ? [] : others(info).map(u => u.label).filter(Boolean);
      hint.className = 'br-hint' + (state.proxyBlocked ? ' bad' : missing || shared.length ? ' warn' : '');
      hint.textContent = state.proxyBlocked ? 'Оберіть активний проксі або поверніть цей у роботу'
        : missing ? 'Адресу цього проксі ще не введено: додайте її в «Налаштування → Підключення»'
          : shared.length ? 'Ключ уже використовує ' + shared.join(', ') + ': акаунти буде пов’язано однією IP'
            : info?.last_ip ? 'Остання IP-адреса ' + info.last_ip : '';
      hint.hidden = !hint.textContent;
      FW.off(burn, !current ? 'У каналу немає поточного проксі' : same ? 'Оберіть інший проксі, щоб спалити старий' : '');
      burn.checked = !burn.disabled && wantBurn;
      burnBox.title = !current ? 'У каналу немає поточного проксі' : same ? 'Оберіть інший проксі, щоб спалити старий' : BURN_HINT;
      state.onChange?.();
    };
    sel.addEventListener('change', sync);
    state.proxy = () => {
      const chosen = sel.value;
      return { new_proxy_key: chosen && chosen !== current ? chosen : '', burn_old_proxy: burn.checked && !burn.disabled };
    };
    sync();
    const phone = p.device_id && box('br-note', icon('phone', 16), el('span', {}, 'Проксі належить телефону «' + (p.device_label || 'Телефон') + '»' +
      (p.phone_channels?.length ? ' і зміниться також для ' + p.phone_channels.map(id => at(handleOf(id))).join(', ') : '') + '.'));
    return section('Новий проксі (sing-box)',
      proxies.length || current ? box('br-proxy', node, marker) : box('row', FW.callout('Ще немає жодного проксі', 'warn'), FW.btn('Додати проксі', FW.integrationsForm.addProxy, 'plus', 'small')),
      hint, phone,
      box('br-burn', burnBox, current && el('small', { class: 'br-key', title: current }, current)));
  }

  // Region and brand change only on request: queued videos were made for the old audience.
  function moveBlock(p, regions, state) {
    const region = dropdown('new_region', [['', 'Без змін · ' + (p.geo || '—')],
      ...regions.filter(r => r.region_code !== p.region_code).map(r => [r.region_code, r.region_code + ' · ' + r.timezone])], '', { 'aria-label': 'ГЕО' });
    const brands = (FW.data.brands || []).filter(b => b.id !== p.brand_id && (!b.status || b.status === 'ACTIVE'));
    const brand = dropdown('new_brand_id', [['', 'Без змін · ' + (p.brand_name || '—')], ...brands.map(b => [b.id, b.name])], '', { 'aria-label': 'Бренд' });
    state.move = () => ({ new_region: region.sel.value, new_brand_id: brand.sel.value });
    const queued = p.waiting > 0 ? FW.count(p.waiting, 'запланований ролик', 'заплановані ролики', 'запланованих роликів') + ' каналу піде' : 'Заплановані ролики каналу підуть';
    const spoiler = FW.detail('Змінити ГЕО або бренд',
      box('fields br-fields', FW.field('ГЕО', region.node), FW.field('Бренд', brand.node)),
      FW.callout(queued + ' на ручну перевірку: їх зроблено для попередньої аудиторії.', 'warn'));
    spoiler.classList.add('br-spoiler');
    return spoiler;
  }

  function form(d, reply, path, reload, opts) {
    const p = reply.passport, banned = p.state === 'banned', state = {};
    const handle = FW.input('new_handle', '', { maxlength: 100, autocomplete: 'off', spellcheck: 'false',
      placeholder: p.handle ? at(p.handle) : '@нік', 'aria-label': 'Нік нового акаунта' });
    const warm = FW.check('reset_warmup', 'Перевести новий акаунт у Прогрів (День 1)', banned,
      'Щадний ритм без посилань, потім повернення в базову місію');
    const apply = FW.primary('Застосувати і зберегти', async () => {
      const body = { action: 'recover', reason: '', ...state.proxy?.(), ...state.move(),
        new_handle: handle.value.trim(), reset_warmup: warm.querySelector('input').checked };
      if (body.new_handle === p.handle) body.new_handle = '';
      const moved = Boolean(body.new_region || body.new_brand_id);
      if (!banned && !body.new_proxy_key && !body.burn_old_proxy && !body.new_handle && !moved && !body.reset_warmup) {
        FW.toast('Змін немає: оберіть новий проксі, нік, ГЕО, бренд або прогрів', 'bad');
        return;
      }
      if (moved && p.waiting > 0 && !await FW.confirm('Змінити ГЕО або бренд?',
        FW.count(p.waiting, 'запланований ролик', 'заплановані ролики', 'запланованих роликів') + ' піде на ручну перевірку.', 'Застосувати')) return;
      const res = (await FW.send(path + '/ban-recovery', body))?.result || {};
      const parts = [banned ? 'Канал відновлено' : 'Паспорт збережено'];
      if (res.burned_proxy) parts.push(res.burned_proxy + ' спалено');
      if (res.needs_review) parts.push(FW.count(res.needs_review, 'ролик', 'ролики', 'роликів') + ' на перевірку');
      if (body.reset_warmup) parts.push('прогрів з дня 1');
      if (res.passport?.state === 'needs_login') parts.push('потрібен вхід');
      FW.toast(parts.join(' · '));
      M.changed(p.channel_id);
      FW.refresh?.().catch(() => {});
      d.close();
      opts.onDone?.(res);
    }, 'check');
    state.onChange = () => { FW.off(apply, state.proxyBlocked ? 'Оберіть активний проксі або поверніть цей у роботу' : ''); };
    const content = box('br-form stack',
      statusBlock(p, path, reload),
      proxyBlock(p, reply.proxies || [], state),
      section('Новий акаунт', FW.field('Нік', handle, 'Порожнє поле залишає поточний нік')),
      moveBlock(p, reply.regions || [], state),
      box('br-section br-warm', warm, p.campaign && el('small', { class: 'br-hint' },
        'Кампанія «' + p.campaign.client_name + '» залишиться відкритою: завершіть її, якщо акаунт має лише прогріватися.')));
    state.onChange();
    d.foot.replaceChildren(FW.btn('Скасувати', d.close), apply);
    return content;
  }

  function open(channelId, opts = {}) {
    if (!channelId) return null;
    const d = FW.drawer('Відновлення після бану / Заміна паспорта', 'recovery');
    const path = 'channels/' + enc(channelId);
    const reload = () => {
      d.foot.replaceChildren();
      return FW.readDrawer(d, load);
    };
    const load = async () => {
      const [reply] = await Promise.all([FW.get(path + '/passport'), FW.data.brands ? null : FW.load('brands').catch(() => {})]);
      return form(d, reply, path, reload, opts);
    };
    reload();
    return d;
  }

  M.registerRecovery(open);
})();
