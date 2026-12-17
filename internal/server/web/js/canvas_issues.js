'use strict';
// Everything that stopped or waits for the operator, attached to the node where it happened.
(() => {
  const { data: D } = FW;
  // Defaults of ANDROID_MIN_BATTERY_PCT and ANDROID_MAX_TEMP_C. The core enforces the real limits.
  const PHONE = { battery: 15, heat: 43 };
  const STUCK = ['QUARANTINE', 'NEEDS_HUMAN'];
  const recent = stamp => Date.now() - Date.parse(stamp) < 72 * 3600000;
  const broken = item => STUCK.includes(item.status) || item.status === 'FAILED' && recent(item.updated_at);
  const reason = item => item.error_code ? FW.label(item.error_code, FW.errorText(item.error_reason)) : FW.errorText(item.error_reason);

  FW.activeAccount = a => ['ACTIVE', 'WARMING_UP'].includes(a.account_status) &&
    (D.brands || []).some(b => b.id === a.brand_id && b.status === 'ACTIVE');

  function stageOfVariant(v) {
    if (v.qc_status === 'FAILED') return 'qc';
    if (v.error_code === 'CONTENT_REJECTED' || /сценар|llm/i.test(v.error_reason)) return 'script';
    return /tts|озвуч|голос/i.test(v.error_reason) ? 'voice' : 'render';
  }

  // { node, tone, title, detail, action, run }
  FW.issues = () => {
    const list = [];
    const add = (node, tone, title, detail, action, run) => list.push({ node, tone, title, detail, action, run });
    const m = D.maintenance || {};
    if (m.blocked) add('', 'bad', 'Закінчується місце на диску', `Вільно ${FW.num(m.free_gb)} ГБ. Нові задачі на паузі.`, 'Очистити', () => FW.clean());
    if (D.info?.config_errors?.length || D.doctor?.has_failures) {
      add('', 'bad', 'Перевірте налаштування ферми', 'Діагностика знайшла помилки.', 'Діагностика', () => FW.go('system'));
    }
    if (D.autopilot && !D.autopilot.online) {
      add('', 'warn', 'Автопілот недоступний', 'Цикл веде інший процес, або налаштування містять помилку.', 'Діагностика', () => FW.go('system'));
    }
    if (FW.backupDue()) {
      add('', 'warn', 'Потрібна резервна копія', m.last_backup ? 'Остання копія · ' + FW.date(m.last_backup) : 'Збережіть стан ферми на диску.',
        'Зробити бекап', () => FW.backup());
    }

    for (const t of (D.topics?.topics || []).filter(t => FW.inBrand(t.brand_id))) {
      if (t.error_reason && t.status !== 'SCOUTING') add('topic:' + t.id, 'bad', 'Тема зупинилася · ' + t.query, FW.errorText(t.error_reason), 'Відкрити');
    }
    for (const f of (D.feeds?.feeds || []).filter(f => FW.inBrand(f.brand_id))) {
      if (f.last_error && f.status === 'ACTIVE') add('feed:' + f.id, 'bad', 'Стрічка недоступна · ' + FW.label(f.provider), FW.errorText(f.last_error), 'Відкрити');
    }
    for (const c of (D.channels || []).filter(c => FW.inBrand(c.brand_id))) {
      if (c.poll_failures > 0 && !c.paused) {
        add('donor:' + c.id, 'bad', 'Канал-донор недоступний',
          'Невдалих перевірок поспіль — ' + c.poll_failures + (c.retry_at ? '. Повтор ' + FW.when(c.retry_at) : ''), 'Відкрити');
      }
    }
    for (const s of (D.sources || []).filter(broken)) add('import', 'bad', 'Не імпортовано · ' + (s.title || FW.label(s.origin_platform, 'відео-донор')), reason(s), 'Переглянути');
    for (const c of (D.clips || []).filter(broken)) add('import', 'bad', 'Фрагмент не нарізано', reason(c), 'Переглянути');

    for (const v of (D.variants || []).filter(v => FW.inBrand(v.brand_id))) {
      const open = () => FW.studio(v.id);
      if (v.status === 'REVIEW_BUFFER' && v.qc_status === 'FAILED') {
        add('qc', 'bad', 'Не пройдено перевірку · ' + FW.videoName(v), FW.qcReasons(v).join(' · ') || 'Перегляньте відео.', 'Переглянути', open);
      } else if (broken(v)) add(stageOfVariant(v), 'bad', 'Відео зупинилося · ' + FW.videoName(v), reason(v), 'Розібратися', open);
    }

    for (const p of FW.ofBrand(D.publications)) {
      const node = FW.accountNode(p.account_id);
      if (p.status === 'ACTION_REQUIRED' || p.status === 'NEEDS_HUMAN') {
        add(node, 'bad', 'Перевірте публікацію · ' + p.handle, FW.label(p.error_code, 'З’ясуйте, чи вийшло відео, щоб уникнути дубля.'),
          'Вирішити', () => FW.resolveDrawer(p));
      } else if (p.status === 'FAILED' && recent(p.scheduled_at)) {
        add(node, 'bad', 'Публікація не вдалася · ' + p.handle, reason(p), 'Переглянути', () => FW.studio(p.variant_id, p.id));
      }
    }
    for (const a of (D.accounts || []).filter(a => FW.inBrand(a.brand_id))) {
      const node = FW.accountNode(a.id);
      if (a.account_status === 'NEEDS_HUMAN') add(node, 'bad', 'Перевірте канал · ' + a.handle, 'Канал зупинено до вашого рішення.', 'Відкрити');
      if (!FW.activeAccount(a)) continue;
      if (FW.needsLogin(a)) {
        add(node, 'bad', 'Потрібен вхід · ' + a.handle, FW.label(a.platform) + ' очікує підтвердження.',
          a.publish_mode === 'camoufox' ? 'Увійти' : 'Відкрити', a.publish_mode === 'camoufox' ? () => FW.login(a) : null);
      }
      if (FW.shielded(a)) {
        add(node, 'bad', 'Захисна пауза · ' + a.handle, 'Низьке охоплення. Перевірте канал перед відновленням.',
          'Переглянути', () => FW.go('analytics/health'));
      }
    }
    for (const d of D.devices?.devices || []) {
      const node = 'dev:' + d.id, name = d.label || d.model || 'Телефон';
      if (FW.brand && !d.accounts?.some(a => FW.inBrand(FW.accountBrand(a.account_id)))) continue;
      if (d.temperature_c >= PHONE.heat) add(node, 'bad', 'Телефон перегрівся · ' + name, Number(d.temperature_c).toFixed(1) + ' °C. Публікації відкладено.', 'Відкрити');
      if (d.battery_pct != null && d.battery_pct < PHONE.battery) add(node, 'bad', 'Розряджено · ' + name, `Заряд ${d.battery_pct}%. Підключіть живлення.`, 'Відкрити');
      if (d.last_error) add(node, 'bad', 'Збій на телефоні · ' + name, FW.errorText(d.last_error), 'Відкрити');
      else if (d.status === 'OFFLINE' && d.accounts?.length) add(node, 'warn', 'Телефон не на зв’язку · ' + name, 'Перевірте кабель і налагодження USB.', 'Відкрити');
    }
    const blind = (D.analytics?.videos || []).filter(v => v.collection_failures >= 3 && FW.inBrand(v.brand_id)).length;
    if (blind) add('analytics', 'warn', 'Статистика не оновлюється', 'Відео без свіжих вимірів — ' + blind, 'Відкрити');
    return list;
  };
})();
