'use strict';
// The window of one connection: what the service is for, its state and the form with its key. The only place where a key
// is entered. A connected service keeps working until the new values have been accepted.
(() => {
  const { el, box, btn, icon, small } = FW, C = FW.connections;
  const when = value => FW.date(value, { day: 'numeric', month: 'long', hour: '2-digit', minute: '2-digit' });
  const FIXED = 'Значення задає змінна середовища Windows. Змініть її там або видаліть, щоб керувати звідси';
  let seq = 0;

  // ---------- one field ----------
  const hint = f => f.secret && f.set ? 'Збережено. Вставте новий, щоб замінити' : f.placeholder || '';
  function secretInput(input) {
    let shown = false;
    const eye = FW.ib('Показати значення', 'eye', () => {
      shown = !shown;
      input.type = shown ? 'text' : 'password';
      const tip = shown ? 'Сховати значення' : 'Показати значення';
      eye.replaceChildren(icon(shown ? 'eyeOff' : 'eye', 16));
      eye.title = tip;
      eye.setAttribute('aria-label', tip);
      eye.setAttribute('aria-pressed', String(shown));
    }, 'int-eye');
    return box('int-secret-wrap', input, eye);
  }
  function buildField(f, changed) {
    const id = 'int-field-' + (++seq);
    const now = () => f.value || (f.choices ? f.choices[0].value : '');
    const input = f.choices
      ? FW.select(f.key, [...f.choices.map(c => [c.value, c.label]), ...(f.value && !f.choices.some(c => c.value === f.value) ? [[f.value, 'Інше: ' + f.value]] : [])], now(), { id, disabled: f.fixed })
      : el('input', { id, name: f.key, type: f.secret ? 'password' : 'text', value: f.secret ? '' : f.value, placeholder: hint(f),
        autocomplete: f.secret ? 'new-password' : 'off', spellcheck: 'false', disabled: f.fixed });
    input.addEventListener(f.choices ? 'change' : 'input', changed);
    const control = f.secret && !f.fixed ? secretInput(input) : input;
    const node = box('field int-field', el('label', { for: id }, f.label), control, f.fixed && small(FIXED));
    const entry = { f, input, node, value: () => input.value.trim(),
      changed: () => !f.fixed && (f.secret ? input.value.trim() !== '' : input.value.trim() !== now()) };
    return entry;
  }

  // ---------- the form ----------
  // fields come from the server, reply carries the state after every change.
  function build({ name, data, panel, onChanged, service }) {
    const about = values => C.info(name, values) || {};
    let connection = data.connection || {}, force = false;
    const trouble = box('int-trouble'), host = box('stack');
    const save = el('button', { type: 'submit', class: 'btn primary' }), entries = [];
    const paint = () => {
      const typed = entries.filter(e => e.changed());
      save.textContent = !service ? 'Зберегти' : !connection.on ? 'Підключити' : typed.some(e => e.f.secret) ? 'Замінити' : 'Зберегти';
      save.disabled = !typed.length && !(service && !connection.on && about().on);
    };
    const values = () => Object.fromEntries(entries.map(e => [e.f.key, e.value()]));
    const changed = () => { force = false; trouble.replaceChildren(); service && providerChoice(); paint(); };

    // Another model service means another key, another model and another address.
    let provider = null;
    function providerChoice() {
      const by = entries.find(e => e.f.key === 'LLM_PROVIDER');
      if (!by || by.value() === provider) return;
      provider = by.value();
      const same = provider === (by.f.value || by.f.choices[0].value), local = ['lmstudio', 'ollama'].includes(provider);
      for (const e of entries) {
        if (e.f.key === 'LLM_API_KEY') {
          e.node.hidden = local;
          e.input.placeholder = same ? hint(e.f) : 'Вставте ключ цього сервісу';
        } else if (['LLM_MODEL', 'LLM_BASE_URL'].includes(e.f.key)) {
          e.input.value = same ? e.f.value : '';
          if (e.f.key === 'LLM_MODEL') e.input.placeholder = { gemini: 'gemini-2.5-flash', lmstudio: 'qwen/qwen3.5-9b' }[provider] || 'Точна назва зі списку сервісу';
        }
      }
      onChanged({ provider });
    }

    const refused = (error, form) => {
      const { kind, kept } = error.reply || {};
      const soft = ['network', 'setting'].includes(kind);
      trouble.replaceChildren(FW.callout(FW.errorText(error), kind === 'limit' || soft ? 'warn' : 'bad'),
        ...[kind && el('p', {}, [C.next(kind), kept && 'Попереднє підключення працює далі.'].filter(Boolean).join(' ')),
          soft && btn('Зберегти без перевірки', () => { force = true; form.requestSubmit(save); }, null, 'small')].filter(Boolean));
      trouble.scrollIntoView({ block: 'nearest' });
    };

    const form = el('form', { class: 'stack int-form', id: 'int-form-' + (++seq), autocomplete: 'off' });
    form.addEventListener('submit', event => {
      event.preventDefault();
      if (save.disabled) return;
      const typed = entries.filter(e => e.changed() && !e.node.hidden);
      const send = { ...Object.fromEntries(typed.map(e => [e.f.key, e.value()])), ...(service && !connection.on ? about().on : null) };
      const missing = service && !connection.on && entries.find(e => e.f.secret && !e.f.set && !e.f.advanced && !e.node.hidden && !e.value() && !e.f.fixed && need(e.f.key));
      if (missing) {
        FW.toast('Заповніть поле «' + missing.f.label + '»', 'warn');
        missing.input.focus();
        return;
      }
      FW.busy(save, async () => {
        trouble.replaceChildren();
        const was = connection.on;
        try {
          const reply = await FW.send('integrations', { check: name, values: send, force });
          connection = reply.connection || {};
          draw(reply.fields);
          FW.toast(!service ? 'Збережено' : !connection.on ? 'Збережено. Для роботи заповніть решту полів' : was ? 'Зміни діють уже зараз' : 'Підключено', service && !connection.on ? 'warn' : 'ok');
          await onChanged(reply);
        } catch (error) {
          refused(error, form);
        } finally {
          force = false;
        }
      }).then(paint);
    });
    // Services with two independent addresses need only one of them.
    const need = key => !/^HEALTHCHECKS_|^RESEARCH_/.test(key);

    function draw(fields) {
      entries.splice(0, entries.length, ...fields.map(f => buildField(f, changed)));
      const hide = about().hide || [], shown = entries.filter(e => !hide.includes(e.f.key));
      const rare = shown.filter(e => e.f.advanced);
      const names = small('Назви для файла налаштувань: ' + entries.map(e => e.f.key).join(', '));
      names.className = 'int-names';
      host.replaceChildren(...shown.filter(e => !e.f.advanced).map(e => e.node), FW.detail('Додаткові налаштування', ...rare.map(e => e.node), names));
      provider = null;
      changed();
    }
    form.append(host, trouble);
    save.setAttribute('form', form.id);
    draw(data.fields);
    return { form, save, values, accept: reply => { connection = reply.connection || {}; draw(reply.fields); } };
  }

  // ---------- the window of a service ----------
  function facts(info) {
    return FW.values({ 'Що дає': info.gives, 'Чи потрібно': info.need, 'Що отримує сервіс': info.data, 'Хто платить': info.pay });
  }
  const wayToKey = info => box('int-way', info.how && el('p', {}, info.how), info.key && el('a', { class: 'btn small', href: info.key[0], target: '_blank', rel: 'noopener noreferrer' }, info.key[1], icon('external', 16)));

  function status(name, c) {
    const s = C.stateOf(name, c), bad = c.on && c.kind && c.kind !== 'ok';
    return [FW.row(FW.badge(s.status, s.text), c.account && el('strong', {}, c.account)),
      c.on && c.detail && (bad ? FW.callout(c.detail, s.status === 'FAIL' ? 'bad' : 'warn') : el('p', {}, c.detail)),
      bad && el('p', {}, C.next(c.kind)),
      c.on && !c.kind && el('p', {}, 'Ключ збережено. Натисніть «Перевірити», щоб запитати сервіс.'),
      c.on && c.kind && small('Перевірено ' + when(c.checked_at) + (bad && c.worked_at ? ' · востаннє працювало ' + when(c.worked_at) : '')),
      !c.on && c.worked_at && small('Востаннє працювало ' + when(c.worked_at))].filter(Boolean);
  }

  const farewell = (name, c) => c.shared ? 'Ключ Meta лишиться, бо ним користується інша платформа.'
    : C.isProxy(name) ? 'Канали й телефони з цим проксі не виходитимуть в інтернет, доки ви не виберете інший.'
      : name === 'llm:local' ? 'Назва моделі лишиться, тож увімкнути її знову можна одним натисканням.'
        : 'Ключ зникне з цього комп’ютера, і програма більше не звертатиметься до сервісу. У кабінеті сервісу ключ діятиме, доки ви не відкличете його там.';

  async function open(name, title, ready = () => {}) {
    const panel = FW.drawer(title, 'module-detail connection');
    ready(panel);
    const summary = el('div', { class: 'stack', 'aria-live': 'polite' }), about = box('stack'), host = box('int-inline-host');
    panel.body.append(summary, about, host);
    let view = null, info = C.info(name), connection = {}, busy = false;

    const paintAbout = () => {
      const open = about.querySelector('details')?.open;
      const detail = connection.on && FW.detail('Про сервіс', facts(info), wayToKey(info));
      if (detail && open) detail.open = true;
      about.replaceChildren(...(detail ? [detail] : [facts(info), wayToKey(info)]));
    };
    const paint = () => {
      summary.replaceChildren(...status(name, connection));
      paintAbout();
      panel.foot.replaceChildren(...[
        connection.on && btn('Від’єднати', disconnect, null, 'ghost danger int-off'),
        connection.on && btn('Перевірити', check, 'refresh'),
        view.save].filter(Boolean));
    };
    const settle = async reply => {
      connection = reply.connection || {};
      C.accept(reply);
      if (!panel.dialog.open) return;
      paint();
      busy = true;
      try { await FW.sys.settled(name, reply); } finally { busy = false; }
    };
    const check = async () => {
      const reply = await FW.send('integrations/check', { check: name });
      await settle(reply);
      const ok = reply.connection.kind === 'ok';
      FW.toast(ok ? 'Підключення працює' : C.stateOf(name, connection).text, ok ? 'ok' : FW.tone(C.stateOf(name, connection).status));
    };
    const disconnect = async () => {
      if (!await FW.confirm('Від’єднати ' + title + '?', farewell(name, connection), 'Від’єднати', true)) return;
      const reply = await FW.send('integrations/disconnect', { check: name }, 'Від’єднано');
      if (C.isProxy(name)) { await C.load(); panel.close(); return; }
      view.accept(reply);
      await settle(reply);
    };

    const load = async () => {
      host.replaceChildren(FW.skeleton(2));
      try {
        const data = await FW.get('integrations?check=' + encodeURIComponent(name));
        if (!panel.dialog.open) return;
        connection = data.connection || {};
        view = build({ name, data, panel, service: true, onChanged: async change => {
          if (change.provider) { info = C.info(name, { LLM_PROVIDER: change.provider }); if (view) paintAbout(); return; }
          await settle(change);
        } });
        info = C.info(name, view.values());
        host.replaceChildren(view.form);
        paint();
        if (!connection.on) view.form.querySelector('input:not([disabled])')?.focus();
      } catch (error) {
        if (panel.dialog.open) host.replaceChildren(FW.failure(error, load));
      }
    };
    // Another window or the first load of the page can bring a newer answer.
    panel.cleanup(FW.on('health', () => {
      const fresh = FW.data.integrations?.connections?.[name];
      if (!view || busy || !fresh || JSON.stringify(fresh) === JSON.stringify(connection)) return;
      connection = fresh;
      paint();
    }));
    await load();
    return panel;
  }

  // A program of this computer has only a path or a choice: the same fields without a service behind them.
  async function mount({ name, host, panel, onSaved }) {
    host.replaceChildren(FW.skeleton(2));
    try {
      const data = await FW.get('integrations?check=' + encodeURIComponent(name));
      if (!panel.dialog.open) return;
      const view = build({ name, data, panel, service: false, onChanged: onSaved });
      host.replaceChildren(view.form);
      panel.foot.replaceChildren(btn('Закрити', panel.close), view.save);
    } catch (error) {
      if (panel.dialog.open) host.replaceChildren(FW.failure(error, () => mount({ name, host, panel, onSaved })));
    }
  }

  // ---------- a new proxy ----------
  function addProxy() {
    const d = FW.drawer('Новий проксі', 'module-detail connection');
    const taken = new Set(FW.data.integrations?.proxies || []), info = C.info('proxy:');
    const label = FW.input('label', '', { required: true, maxlength: 60, pattern: '[A-Za-z0-9_ \\-]+', placeholder: 'US 1', autocomplete: 'off', title: 'Латинські літери й цифри' });
    const address = FW.input('address', '', { type: 'password', required: true, autocomplete: 'new-password', spellcheck: 'false', placeholder: 'socks5://логін:пароль@адреса:порт' });
    FW.form(d, 'Підключити', async values => {
      const key = 'PROXY_' + values.label.toUpperCase().replace(/^PROXY[_ -]+/, '').replace(/[^A-Z0-9]+/g, '_').replace(/^_+|_+$/g, '');
      if (taken.has(key)) throw Error('Проксі з такою назвою вже є');
      await FW.send('integrations', { check: 'proxy:' + key, values: { [key]: values.address } }, 'Проксі підключено');
      await C.load();
      return { refresh: false };
    }, facts(info), wayToKey(info), FW.field('Назва латиницею', label), box('field', el('label', { for: 'proxy-address' }, 'Адреса проксі'), (address.id = 'proxy-address', secretInput(address))));
    label.focus();
  }

  FW.integrationsForm = { open, mount, addProxy };
})();
