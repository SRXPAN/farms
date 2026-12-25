'use strict';
// Shared interactive .env integrations editor used by System diagnostics and Node Studio.
(() => {
  const { el, box, btn, icon } = FW;
  let seq = 0;

  const statusTone = status => {
    if (status === 'OK') return 'ok';
    if (status === 'FAIL') return 'bad';
    if (status === 'WARN' || status === 'SKIP') return 'warn';
    return '';
  };

  const humanDetail = (detail, isOK) => {
    if (!detail) return '';
    if (!isOK) return FW.errorText(detail);
    const raw = String(detail).replace(/https?:\/\/\S+/gi, 'сервер').replace(/quiet=true/g, 'режим тиші');
    return FW.human(raw);
  };

  const formatToast = (title, check) => {
    if (!check) return { text: title ? title + ' · Збережено' : 'Збережено', tone: 'ok' };
    const statusText = FW.label(check.status, check.status || 'Готово');
    const detail = humanDetail(check.detail, check.status === 'OK');
    return {
      text: [title || check.name, statusText, detail].filter(Boolean).join(' · '),
      tone: statusTone(check.status) || 'warn'
    };
  };

  const secretPlaceholder = f => f.set
    ? 'Задано: ' + f.masked + ' (залиште порожнім без змін)'
    : (f.placeholder || '');

  function buildField(f) {
    const id = 'int-field-' + (++seq);
    const input = el('input', {
      id,
      name: f.key,
      type: f.secret ? 'password' : 'text',
      value: f.secret ? '' : (f.masked || ''),
      placeholder: f.secret ? secretPlaceholder(f) : (f.placeholder || ''),
      autocomplete: 'off',
      spellcheck: 'false'
    });
    let control = input;
    if (f.secret) {
      let shown = false;
      const eyeBtn = el('button', {
        type: 'button',
        class: 'btn icon-only ghost int-eye',
        title: 'Показати значення',
        'aria-label': 'Показати значення',
        'aria-pressed': 'false',
        onclick: () => {
          shown = !shown;
          input.type = shown ? 'text' : 'password';
          eyeBtn.replaceChildren(icon(shown ? 'eyeOff' : 'eye', 16));
          const tip = shown ? 'Сховати значення' : 'Показати значення';
          eyeBtn.title = tip;
          eyeBtn.setAttribute('aria-label', tip);
          eyeBtn.setAttribute('aria-pressed', String(shown));
        }
      }, icon('eye', 16));
      control = box('int-secret-wrap', input, eyeBtn);
    }
    const keyBtn = el('button', {
      type: 'button',
      class: 'btn small ghost int-key',
      title: 'Скопіювати назву',
      onclick: () => FW.copy(f.key)
    }, f.key);
    const node = box('field int-field',
      box('int-field-head', el('label', { for: id }, f.label || f.key), keyBtn),
      control);
    const updateMeta = updated => {
      Object.assign(f, updated);
      if (f.secret) {
        input.value = '';
        input.placeholder = secretPlaceholder(f);
      } else {
        input.value = f.masked || '';
      }
    };
    return { field: f, input, node, updateMeta };
  }

  async function mount(opts) {
    const {
      checkName, title, subtitle, bodyHost, footHost,
      cancelLabel = 'Скасувати', onCancel, onSaved, closeOnSave = false, showStatus = true, panel = null
    } = opts;
    const isAlive = () => (!panel || panel.dialog.open) && bodyHost.isConnected;
    const cancelBtn = () => btn(cancelLabel, () => onCancel ? onCancel() : panel?.close());

    const load = async () => {
      bodyHost.replaceChildren(FW.skeleton(2));
      if (footHost) footHost.replaceChildren(cancelBtn());
      let data;
      try {
        data = await FW.get('integrations?check=' + encodeURIComponent(checkName));
      } catch (error) {
        if (isAlive()) bodyHost.replaceChildren(FW.failure(error, load));
        return;
      }
      if (!isAlive()) return;
      const fields = data?.fields || [];
      if (!fields.length) {
        bodyHost.replaceChildren(el('p', { class: 'int-sub' }, 'Параметри .env не знайдено'));
        return;
      }
      const entries = fields.map(buildField);
      const statusBox = box('int-status');
      statusBox.hidden = true;
      const form = el('form', { class: 'stack int-form', id: 'int-form-' + (++seq) },
        subtitle && el('p', { class: 'int-sub' }, subtitle),
        statusBox,
        entries.map(e => e.node),
        el('small', { class: 'int-hint' }, 'Зміни записуються в .env з резервною копією .env.bak.'));
      const saveBtn = el('button', { type: 'submit', class: 'btn primary', form: form.id },
        icon('check', 16), 'Зберегти і перевірити');

      form.addEventListener('submit', e => {
        e.preventDefault();
        FW.busy(saveBtn, async () => {
          const values = {};
          for (const { field: f, input } of entries) {
            const val = input.value.trim();
            if (f.secret) {
              if (val) values[f.key] = val;
            } else if (val !== '' || f.set) {
              values[f.key] = val;
            }
          }
          let res;
          if (Object.keys(values).length > 0) {
            res = await FW.send('integrations', { check: checkName, values, recheck: true });
          } else if (entries.some(({ field: f }) => f.set)) {
            const probe = await FW.get('doctor?check=' + encodeURIComponent(checkName));
            res = { ok: true, check: checkName, result: probe?.check, fields: entries.map(x => x.field) };
          } else {
            FW.toast('Введіть значення параметра', 'warn');
            entries[0]?.input?.focus();
            return;
          }
          if (res?.fields) {
            const byKey = new Map(res.fields.map(f => [f.key, f]));
            for (const item of entries) {
              const upd = byKey.get(item.field.key);
              if (upd) item.updateMeta(upd);
            }
          }
          if (res?.recheck_error) {
            FW.toast(FW.errorText(res.recheck_error), 'bad');
          } else {
            const msg = formatToast(title, res?.result);
            FW.toast(msg.text, msg.tone);
          }
          if (showStatus && res?.result && isAlive()) {
            const tone = statusTone(res.result.status);
            const detailText = humanDetail(res.result.detail, res.result.status === 'OK');
            const statusText = FW.label(res.result.status, res.result.status);
            statusBox.replaceChildren(FW.callout(
              [statusText, detailText].filter(Boolean).join(' · '),
              tone === 'bad' ? 'bad' : tone === 'ok' ? 'ok' : ''
            ));
            statusBox.hidden = false;
          }
          await onSaved?.(res);
          if (closeOnSave && panel?.dialog.open && res?.result?.status !== 'FAIL' && !res?.recheck_error) {
            panel.close();
          }
        });
      });

      bodyHost.replaceChildren(form);
      if (footHost) footHost.replaceChildren(cancelBtn(), saveBtn);
    };

    await load();
  }

  function open({ checkName, title, subtitle, onSaved } = {}) {
    if (!checkName) return null;
    const label = title || checkName;
    const panel = FW.drawer(label, 'module-detail');
    mount({
      checkName,
      title: label,
      subtitle,
      bodyHost: panel.body,
      footHost: panel.foot,
      cancelLabel: 'Скасувати',
      closeOnSave: true,
      panel,
      onSaved
    });
    return panel;
  }

  FW.integrationsForm = { open, mount };
})();
