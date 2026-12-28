'use strict';
// What belongs to the farm itself and not to a service: the limits of the paid model, the voice, a trial answer.
// sys.own holds such cards by name: their state, their words and what their window shows above the fields.
(() => {
  const { el, box, btn, num, small, data: D, sys } = FW;
  const own = sys.own = {};
  const usd = micro => '$' + (micro / 1e6).toLocaleString('uk-UA', { maximumFractionDigits: micro && micro < 1e4 ? 4 : 2 });
  const spending = () => D['llm/spending'];

  // ---------- one trial answer: a paid model asks for a consent that names the most it can cost ----------
  sys.testModel = target => async () => {
    const send = { target };
    if (target === 'primary') {
      await FW.load('llm/spending');
      const s = spending();
      if (s.paid) {
        const cost = s.trial.micro == null ? 'Ціну цієї моделі у програмі не вказано, перевірте її в кабінеті сервісу.' : 'Це не дорожче за ' + usd(Math.max(1, s.trial.micro)) + '.';
        if (!await FW.confirm('Надіслати пробний запит?', `Модель ${s.model} отримає одне коротке речення і витратить не більше ${num(s.trial.tokens)} токенів. ${cost} Платите ви, напряму сервісу.`, 'Надіслати')) return;
        send.confirm = true;
      }
    }
    const r = (await FW.send('llm/test', send))?.result || {};
    FW.toast(`${r.model || 'Модель'} відповіла за ${num(r.latency_ms)} мс`);
    refresh();
  };
  const refresh = () => FW.load('llm/spending info').catch(() => {}).then(() => FW.emit('health'));

  // ---------- the limits ----------
  own['llm:limits'] = {
    state() {
      const s = spending();
      if (!s) return { status: '', text: 'Перевіряємо' };
      if (s.problem) return { status: 'WARN', text: 'Потрібне виправлення' };
      if (!s.paid) return { status: 'SKIP', text: 'Платної моделі немає' };
      if (s.cap_micro != null && !s.priced) return { status: 'FAIL', text: 'Немає ціни моделі' };
      if (s.cap_micro != null && s.unknown) return { status: 'WARN', text: 'Є невідомі витрати' };
      if (s.day_tokens >= s.daily_limit || s.cap_micro != null && s.month_micro >= s.cap_micro) return { status: 'WARN', text: 'Межу вичерпано' };
      return { status: 'OK', text: 'Діють' };
    },
    note() {
      const s = spending();
      if (!s?.paid) return 'Скільки може витратити платна модель';
      return [`Сьогодні ${num(s.day_tokens)} з ${num(s.daily_limit)} токенів`, s.cap_micro != null ? `за місяць ${usd(s.month_micro)} з ${usd(s.cap_micro)}` : s.priced && 'за місяць ' + usd(s.month_micro)].filter(Boolean).join(' · ');
    },
    body() {
      const s = spending();
      if (!s) return [];
      const trouble = s.problem ? s.problem.charAt(0).toUpperCase() + s.problem.slice(1)
        : s.cap_micro != null && !s.priced ? (s.priced_as ? `Ціну вписано для моделі ${s.priced_as}, а працює ${s.model}. ` : '') + 'Поки ціни немає, платні запити зупинено. Впишіть нову ціну або приберіть межу в доларах.'
          : s.cap_micro != null && s.unknown ? 'Частина запитів цього місяця не має ціни, тому платні запити зупинено. Уточніть їх в «Аналітика → Гроші».' : '';
      return [FW.values({ 'Модель': s.model + (s.paid ? '' : ' · на цьому комп’ютері'), 'Сьогодні': `${num(s.day_tokens)} з ${num(s.daily_limit)} токенів`,
        'За цей місяць': s.paid ? usd(s.month_micro) + (s.cap_micro != null ? ' з ' + usd(s.cap_micro) : '') + (s.unknown ? ` і запитів без ціни: ${num(s.unknown)}` : '') : null }),
      trouble && FW.callout(trouble, 'warn'),
      el('p', {}, 'Коли межу досягнуто, програма зупиняє платні запити до наступної доби або місяця. Ціну візьміть зі сторінки цін вашого сервісу. Добу рахуємо за UTC. Модель на цьому комп’ютері меж не має.')].filter(Boolean);
    },
    saved: refresh
  };

  // ---------- the voice ----------
  const VOICES = { auto: 'Edge, а без інтернету голос цього ПК', edge: 'Лише Edge через інтернет', local: 'Лише голоси цього ПК' };
  own.voice = {
    state: () => ({ status: D.info ? 'OK' : '', text: D.info ? { auto: 'Автоматично', edge: 'Через інтернет', local: 'На цьому ПК' }[D.info.tts_provider] || 'Автоматично' : 'Перевіряємо' }),
    note: () => VOICES[D.info?.tts_provider] || VOICES.auto,
    body: () => [FW.values({ 'Що дає': 'Голос для ваших відео.', 'Що отримує сервіс': 'Edge отримує текст, який треба озвучити. Голоси цього ПК нічого не надсилають.',
      'Хто платить': 'Безкоштовно. Edge — сервіс Microsoft без гарантії, що він працюватиме завжди.' }),
    el('p', {}, 'Це вибір для всіх брендів. Окремий голос, мову й темп бренду задає студія «Озвучка», там його можна й прослухати.'),
    FW.data.brands?.length && box('row', btn('Прослухати голоси', async () => {
      FW.closeAll();
      FW.openNodeStudio({ type: 'voice', brand: FW.brand || FW.data.brands[0].id });
    }, 'mic', 'small'))].filter(Boolean),
    saved: () => FW.load('info').then(() => FW.emit('health'))
  };

  own['backup:plan'] = FW.copyPlan;

  // ---------- the window of such a card ----------
  sys.openOwn = (name, title, back) => {
    const panel = FW.drawer(title, 'module-detail connection');
    const summary = el('div', { class: 'stack', 'aria-live': 'polite' }), host = box('int-inline-host');
    panel.body.append(summary, host);
    const paint = () => {
      const s = own[name].state();
      sys.keep(summary, [s, own[name].note(), D['llm/spending'], D.info?.tts_provider, D.maintenance?.keep_copies, D.maintenance?.last_backup], () => [FW.row(FW.badge(s.status, s.text)), ...own[name].body()]);
    };
    paint();
    panel.cleanup(FW.on('health', paint));
    FW.integrationsForm.mount({ name, host, panel, onSaved: async reply => { await own[name].saved(reply); paint(); } });
    back(panel);
    return panel;
  };
  sys.ownCard = (name, glyph) => sys.card(name, { glyph, state: own[name].state, note: own[name].note });
})();
