'use strict';
// Everything that stopped or waits for the operator, attached to the node where it happened.
(() => {
  const { data: D } = FW;
  // Defaults of ANDROID_MIN_BATTERY_PCT and ANDROID_MAX_TEMP_C. The core enforces the real limits.
  const PHONE = { battery: 15, heat: 43 };
  const STUCK = ['QUARANTINE', 'NEEDS_HUMAN'];
  const recent = stamp => Date.now() - Date.parse(stamp) < 72 * 3600000;
  const broken = item => STUCK.includes(item.status) || item.status === 'FAILED' && recent(item.updated_at);
  const reason = item => item.error_code ? FW.label(item.error_code, FW.errorText(item.error_reason)) : item.error_reason ? FW.errorText(item.error_reason) : '';

  FW.activeAccount = a => ['ACTIVE', 'WARMING_UP'].includes(a.account_status) &&
    (D.brands || []).some(b => b.id === a.brand_id && b.status === 'ACTIVE');

  function stageOfVariant(v) {
    if (v.qc_status === 'FAILED') return 'qc';
    if (v.error_code === 'CONTENT_REJECTED' || /сценар|llm/i.test(v.error_reason)) return 'script';
    return /tts|озвуч|голос/i.test(v.error_reason) ? 'voice' : 'render';
  }

  // { node, tone, short: what the card says, title, subject, detail, action, run }
  // shown: the panels that already say the same in their body, so their header does not repeat it.
  FW.issues = () => {
    const list = [];
    const add = (node, tone, short, subject, detail = '', action = 'Відкрити', run = null, shown = '') =>
      list.push({ node, tone, short, subject, title: subject ? short + ' · ' + subject : short, detail, action, run, shown });
    const m = D.maintenance || {};
    if (m.blocked) add('', 'bad', 'Мало місця на диску', '', `Вільно ${FW.num(m.free_gb)} ГБ`, 'Очистити', () => FW.clean());
    if (FW.settingsBroken()) add('', 'bad', 'Помилка в налаштуваннях', '', FW.brokenChecks().join(', '), 'Перевірити', () => FW.openSystemTab());
    if (D.autopilot && !D.autopilot.online) add('', 'warn', 'Програму відкрито двічі', '', '', 'Служби', () => FW.openSystemTab('storage'));
    if (FW.backupDue()) add('', 'warn', 'Давно не було копії даних', '', m.last_backup ? FW.date(m.last_backup) : '', 'Створити', () => FW.backup());

    for (const t of (D.topics?.topics || []).filter(t => FW.inBrand(t.brand_id))) {
      if (t.error_reason && t.status !== 'SCOUTING') add('topic:' + t.id, 'bad', 'Зупинено', t.query, FW.errorText(t.error_reason));
    }
    for (const f of (D.feeds?.feeds || []).filter(f => FW.inBrand(f.brand_id))) {
      if (f.last_error && f.status === 'ACTIVE') add('feed:' + f.id, 'bad', 'Недоступна', FW.label(f.provider), FW.errorText(f.last_error));
    }
    for (const c of (D.channels || []).filter(c => FW.inBrand(c.brand_id))) {
      if (c.poll_failures > 0 && !c.paused) add('donor:' + c.id, 'bad', 'Недоступний', FW.donorName(c), c.retry_at ? 'Повтор ' + FW.when(c.retry_at) : '', 'Відкрити', null, 'donor');
    }
    for (const s of (D.sources || []).filter(s => s.state === 'failed')) {
      add('import', 'bad', 'Збій імпорту', FW.sourceTitle(s), [FW.sourceReason(s), FW.sourceRetry(s)].filter(Boolean).join(' · '), 'Відкрити', null, 'import');
    }
    for (const c of FW.donorClips().filter(broken)) {
      add('import', 'bad', 'Збій нарізки', '', reason(c));
      list.at(-1).more = () => [FW.retryButton('clip', c)];
    }

    for (const v of (D.variants || []).filter(v => FW.inBrand(v.brand_id))) {
      const open = () => FW.studio(v.id);
      if (v.status === 'REVIEW_BUFFER' && v.qc_status === 'FAILED') add('qc', 'bad', 'Брак', FW.videoName(v), FW.qcReasons(v).join(' · '), 'Відкрити', open, 'qc');
      else if (broken(v)) {
        add(stageOfVariant(v), 'bad', 'Збій', FW.videoName(v), reason(v), 'Відкрити', open);
        list.at(-1).more = () => [FW.connections.fixButton(v.error_reason || '', ''), FW.retryButton('variant', v)];
      }
    }

    for (const p of FW.ofBrand(D.publications)) {
      const node = FW.accountNode(p.account_id);
      if (FW.unresolved(p)) add(node, 'bad', 'Перевірте пост', p.handle, FW.label(p.error_code, ''), 'Вирішити', () => FW.resolveDrawer(p), 'channel outbox');
      else if (p.status === 'FAILED' && recent(p.scheduled_at)) {
        add(node, 'bad', 'Пост не вийшов', p.handle, reason(p), 'Відкрити', () => FW.studio(p.variant_id, p.id));
        list.at(-1).more = () => [FW.retryButton('publication', p)];
      }
    }
    for (const a of (D.accounts || []).filter(a => FW.inBrand(a.brand_id))) {
      const node = FW.accountNode(a.id), open = () => FW.openNode('acc:' + a.id);
      if (a.account_status === 'NEEDS_HUMAN') add(node, 'bad', 'Канал зупинено', a.handle, '', 'Відкрити', open, 'channel');
      if (!FW.activeAccount(a)) continue;
      if (FW.needsLogin(a)) add(node, 'bad', 'Потрібен вхід', a.handle, '', a.publish_mode === 'camoufox' ? 'Увійти' : 'Відкрити', a.publish_mode === 'camoufox' ? () => FW.login(a) : open, 'channel');
      if (FW.shielded(a)) add(node, 'bad', 'Пауза захисту', a.handle, 'Низьке охоплення', 'Зняти', () => FW.resetShield(a));
    }
    for (const d of D.devices?.devices || []) {
      const node = 'dev:' + d.id, name = d.label || d.model || 'Телефон';
      if (FW.brand && !d.accounts?.some(a => FW.inBrand(FW.accountBrand(a.account_id)))) continue;
      if (d.temperature_c >= PHONE.heat) add(node, 'bad', 'Перегрів', name, Number(d.temperature_c).toFixed(1) + ' °C', 'Відкрити', null, 'phone');
      else if (d.battery_pct != null && d.battery_pct < PHONE.battery) add(node, 'bad', 'Розряджено', name, d.battery_pct + '%', 'Відкрити', null, 'phone');
      else if (d.last_error) add(node, 'bad', 'Телефон не відповідає', name, FW.errorText(d.last_error));
      else if (d.status === 'OFFLINE' && d.accounts?.length) add(node, 'warn', 'Не на зв’язку', name, '', 'Відкрити', null, 'phone');
    }
    const blind = (D.analytics?.videos || []).filter(v => v.collection_failures >= 3 && FW.inBrand(v.brand_id)).length;
    if (blind) add('analytics', 'warn', 'Немає метрик', FW.count(blind, 'відео', 'відео', 'відео'));
    return list;
  };

  // ---------- the counter above the schema and its list ----------
  FW.issueChip = chip => {
    const items = FW.issues(), tone = items.some(i => i.tone === 'bad') ? 'bad' : 'warn';
    chip.hidden = !items.length;
    const key = items.length + tone;
    if (chip.dataset.key === key) return;
    chip.dataset.key = key;
    chip.replaceChildren(FW.el('i', { class: 'dot ' + tone }), FW.count(items.length, 'питання', 'питання', 'питань'));
  };
  // done: closes the list before another place opens.
  FW.issueRows = (items, done = () => {}) => FW.lines(...items.map(item => FW.line(FW.el('i', { class: 'dot ' + item.tone }), item.title, item.detail, ...(item.more?.() || []),
    FW.btn(item.action, () => { done(); return item.run ? item.run() : FW.openNode(item.node); }, null, 'small'))));
  FW.issueList = () => {
    const d = FW.drawer('Потребує уваги');
    d.body.append(FW.issueRows(FW.issues(), d.close));
  };
})();
