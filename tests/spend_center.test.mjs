// The Spend Center tells the limits that really hold. It used to read a field the server does not send, so a buyer
// with a limit of five dollars saw «Не задано», and a paid reserve that was on looked switched off.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import vm from 'node:vm';

const SOURCE = readFileSync(new URL('../internal/server/web/js/spend_center.js', import.meta.url), 'utf8');

async function center(spending, costs = []) {
  const shown = {}, notes = [];
  const FW = {
    data: {}, el: () => ({}), box: (...parts) => parts, btn: () => ({}), num: value => String(value),
    small: text => { notes.push(text); }, callout: text => { notes.push(text); },
    drawer: () => ({ close() {} }), readDrawer: (_, draw) => draw(),
    kpis: () => ({}), kpi: (name, value) => { shown[name] = value; }, values: rows => { Object.assign(shown, rows); },
    load: async names => {
      for (const name of names.split(' ')) FW.data[name] = { 'llm/spending': spending, support: { costs } }[name];
    }
  };
  vm.runInNewContext(SOURCE, { FW, Promise, Number, Math });
  await FW.spendCenter();
  return { shown, notes: notes.join('\n') };
}

const base = { cap_micro: 5e6, month_micro: 1.25e6, unknown: 0, daily_limit: 400000, video_limit: 96000, day_tokens: 10, paid: true, priced: true, paid_fallback: true };

test('the limits and the reserve are the ones the program obeys', async () => {
  const { shown } = await center(base, [{ calls: 3, local: 1, tokens: 900, cost_micro: 9e6, unpriced: 0, failed: 1 }]);
  assert.equal(shown['Ліміт на місяць'], '$5,00');
  assert.equal(shown['Витрачено за місяць'], '$1,25');
  assert.equal(shown['Залишок бюджету'], '$3,75', 'older months do not eat the budget of this one');
  assert.equal(shown['Денний ліміт токенів'], '10 з 400000');
  assert.match(shown['Платний резерв'], /^Увімкнено/);
});

test('an unknown price is never a zero and never a safe remainder', async () => {
  const { shown, notes } = await center({ ...base, month_micro: 0, unknown: 2, paid_fallback: false });
  assert.equal(shown['Витрачено за місяць'], 'Ціна невідома');
  assert.equal(shown['Залишок бюджету'], 'Неповні дані');
  assert.match(shown['Платний резерв'], /^Вимкнено/);
  assert.match(notes, /2/);
});

test('without the numbers nothing is claimed', async () => {
  const { shown } = await center(undefined);
  assert.equal(shown['Ліміт на місяць'], 'Немає даних');
  assert.equal(shown['Витрачено за місяць'], 'Немає даних');
  assert.equal(shown['Платний резерв'], 'Немає даних');
});
