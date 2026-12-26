// The bridge to the desktop shell always ends in an answer or a readable reason, never in an endless wait.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import vm from 'node:vm';

const SOURCE = readFileSync(new URL('../internal/server/web/js/sys_build_desktop.js', import.meta.url), 'utf8');

function bridge(answer) {
  const events = [];
  const FW = { emit: (name, detail) => events.push([name, detail]), offline() {}, load: async () => {}, route: 'system/build' };
  const context = {
    FW, Promise, Error, Boolean, Map, String,
    window: { __TAURI__: { core: { invoke: answer }, event: { listen: async () => () => {} } } },
    document: { hidden: false, addEventListener() {}, documentElement: { dataset: {} } },
    // Eight seconds pass at once, the poll of the page never fires.
    setTimeout: (fn, ms) => ms === 8000 ? setTimeout(fn, 5) : 0,
    clearTimeout
  };
  vm.runInNewContext(SOURCE, context);
  return { desk: FW.desktop, events };
}

test('a refusal of the shell asks for a new shell and keeps its exact words', async () => {
  const { desk, events } = bridge(async cmd => { throw 'Command ' + cmd + ' not allowed by ACL'; });
  assert.equal(await desk.refreshInfo(), null);
  assert.equal(desk.problem.old, true);
  assert.match(desk.problem.text, /^Оновіть оболонку: .*Command settings_info not allowed by ACL$/);
  assert.equal(events.at(-1)[0], 'desktop');
});

test('silence becomes a reason after eight seconds and a retry clears it', async () => {
  let silent = true;
  const { desk } = bridge(cmd => silent ? new Promise(() => {}) : Promise.resolve(cmd === 'settings_info' ? { root: 'C:/farm' } : { running: false }));
  await Promise.all([desk.refreshInfo(), desk.refreshJob()]);
  assert.equal(desk.problem.old, false);
  assert.match(desk.problem.text, /settings_info: немає відповіді за 8 с/);
  silent = false;
  await Promise.all([desk.refreshInfo(), desk.refreshJob()]);
  assert.equal(desk.problem, null);
  assert.equal(desk.info.root, 'C:/farm');
});

test('a failed action is thrown to its button with the reason', async () => {
  const { desk } = bridge(async () => { throw 'Оновлення вже триває'; });
  await assert.rejects(desk.act('update_core'), /Оновлення вже триває/);
  assert.equal(desk.problem, null);
});
