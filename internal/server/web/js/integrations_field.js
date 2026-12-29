'use strict';
// One field of a connection: a secret that is never shown back, a choice, or a value the program finds itself.
(() => {
  const { el, box, btn, icon, small } = FW;
  const FIXED = 'Значення задає змінна середовища Windows. Змініть її там або видаліть, щоб керувати звідси';
  let seq = 0;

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
    const wrap = box('int-secret-wrap', input, eye);
    // A value typed for one service is never shown or sent under the name of another.
    wrap.forget = () => {
      const had = input.value !== '';
      input.value = '';
      if (shown) eye.click();
      return had;
    };
    return wrap;
  }

  // The list opens in the field itself. find(entry) asks the core and may refuse with a reason.
  function found(f, changed, find) {
    const combo = FW.combobox({ name: f.key, label: f.label, value: f.value, placeholder: hint(f), why: f.fixed && FIXED,
      create: text => 'Залишити «' + text + '»', empty: '', onChange: changed });
    const look = btn(f.find, async () => {
      const reply = await find(entry);
      if (!reply) return;
      const { options } = reply;
      combo.set(options.map(o => ({ ...o, label: o.value, note: [o.label !== o.value && o.label, o.note].filter(Boolean).join(' · ') })),
        options.length === 1 && !combo.input.value.trim() ? options[0].value : combo.input.value);
      changed();
      combo.input.focus({ preventScroll: true });
      if (options.length > 1) combo.input.click();
    }, 'search', 'small');
    FW.off(look, f.fixed && FIXED);
    const entry = { combo, input: combo.input, control: box('int-find', combo.node, look) };
    return entry;
  }

  // The window of Windows opens above the program. What was chosen there only fills the field.
  function picker(f, input, changed) {
    const open = btn(f.pick === 'folder' ? 'Вибрати папку' : 'Вибрати файл', async () => {
      const { path } = await FW.send('integrations/pick', { field: f.key, value: input.value.trim() });
      if (!path) return;
      input.value = path;
      changed();
    }, 'folder', 'small');
    FW.off(open, f.fixed && FIXED);
    return open;
  }

  function build(f, changed, find) {
    const now = () => f.value || (f.choices ? f.choices[0].value : '');
    let input, control, combo = null;
    if (f.find && !f.secret) ({ input, control, combo } = found(f, changed, () => find(f)));
    else if (f.choices) {
      input = control = FW.select(f.key, [...f.choices.map(c => [c.value, c.label]), ...(f.value && !f.choices.some(c => c.value === f.value) ? [[f.value, 'Інше: ' + f.value]] : [])], now(), { id: 'int-field-' + (++seq), why: f.fixed && FIXED });
      input.addEventListener('change', changed);
    } else {
      input = el('input', { id: 'int-field-' + (++seq), name: f.key, type: f.secret ? 'password' : 'text', value: f.secret ? '' : f.value, placeholder: hint(f),
        autocomplete: f.secret ? 'new-password' : 'off', spellcheck: 'false', why: f.fixed && FIXED });
      input.addEventListener('input', changed);
      control = f.secret && !f.fixed ? secretInput(input) : input;
    }
    if (f.pick) {
      if (!control.matches('.int-find')) control = box('int-find', control);
      control.classList.add('is-path');
      control.append(picker(f, input, changed));
    }
    const node = box('field int-field', el('label', { for: input.id }, f.label), control, f.fixed && small(FIXED));
    return { f, input, node, combo, forget: () => Boolean(control.forget?.()), value: () => input.value.trim(),
      changed: () => !f.fixed && (f.secret ? input.value.trim() !== '' : input.value.trim() !== now()) };
  }

  FW.connectionField = { build, hint, secretInput };
})();
