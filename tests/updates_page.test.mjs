// The page of updates gives the farm away only from the window that can switch it.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import vm from 'node:vm';

const SOURCE = readFileSync(new URL('../internal/server/web/js/sys_updates.js', import.meta.url), 'utf8');

function page(invoke) {
  const sent = [], toasts = [];
  const FW = {
    data: {}, sys: {}, emit() {}, on() {}, toast: (...a) => toasts.push(a), errorText: e => String(e.message || e),
    desktop: invoke && { available: () => true, invoke },
    get: async () => ({ managed: true, status: { step: '' }, pause: { on: true, armed: true } }),
    send: async path => { sent.push(path); return { managed: true, status: { step: '' }, pause: {} }; }
  };
  vm.runInNewContext(SOURCE, { FW, Boolean, Error, Date, document: { addEventListener() {} }, setTimeout: () => 0, clearTimeout() {} });
  return { FW, sent, toasts };
}
const settle = () => new Promise(done => setTimeout(done, 5));

test('a page in a browser watches the pause and does not end it', async () => {
  const { FW, sent, toasts } = page(null);
  await FW.updates.sync();
  await settle();
  assert.deepEqual([sent, toasts], [[], []]);
});

test('the window asks for the switch once', async () => {
  const asked = [];
  const { FW, sent } = page(async cmd => { asked.push(cmd); });
  await FW.updates.sync();
  await FW.updates.sync();
  await settle();
  assert.deepEqual([asked, sent], [['install_update'], []]);
});

test('a refusal of the window lets the farm work again and names the reason', async () => {
  const { FW, sent, toasts } = page(async () => { throw Error('Немає помічника'); });
  await FW.updates.sync();
  await settle();
  assert.deepEqual(sent, ['updates/resume']);
  assert.match(toasts[0][0], /Немає помічника/);
});
