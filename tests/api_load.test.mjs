// The page asks for its data, the person saves something, and the old answer arrives last. It used to put the old words
// back on the screen: the first video then said «Додайте тексту» about a text that was already saved.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import vm from 'node:vm';

const SOURCE = readFileSync(new URL('../internal/server/web/js/api.js', import.meta.url), 'utf8');

function page() {
  const window = {}, asked = [];
  let saved = 'old';
  const fetch = (path, { method }) => {
    if (method !== 'GET') saved = 'new';
    const words = saved; // the core answers with what it has at this moment, the answer travels later
    return new Promise((done, fail) => asked.push({ method, fail, answer: () => done({ ok: true, text: async () => JSON.stringify({ words }) }) }));
  };
  vm.runInNewContext(SOURCE, { window, fetch, document: {}, localStorage: {} });
  return { FW: window.FW, asked };
}
const turn = () => new Promise(done => setTimeout(done));

test('an answer older than the saving does not replace it', async () => {
  const { FW, asked } = page();
  const loading = FW.load('first-run');
  const saving = FW.send('first-run', {}, null, 'PUT');
  asked[1].answer();
  await saving;
  asked[0].answer();
  await turn();
  assert.equal(FW.data['first-run'], undefined, 'the old words are on the screen');
  assert.equal(asked.length, 3, 'the page asks again');
  asked[2].answer();
  await loading;
  assert.equal(FW.data['first-run'].words, 'new');
});

test('a page without a saving asks once, and two parts of it share the answer', async () => {
  const { FW, asked } = page();
  const both = [FW.load('brands'), FW.load('brands')];
  assert.equal(asked.length, 1);
  asked[0].answer();
  await Promise.all(both);
  assert.equal(FW.data.brands.words, 'old');
});

test('a refused reading is told and does not repeat by itself', async () => {
  const { FW, asked } = page();
  const loading = FW.load('brands');
  asked[0].fail(Error('offline'));
  await assert.rejects(loading, /offline/);
  assert.equal(asked.length, 1);
});

const forms = readFileSync(new URL('../internal/server/web/js/forms.js', import.meta.url), 'utf8');
for (const change of ['none', 'brand', 'route']) {
  test('checking the newest video during startup, changed ' + change, async () => {
    const calls = [];
    let finish;
    const FW = {
      data: {}, brand: '', route: 'canvas',
      load: key => new Promise(resolve => {
        assert.equal(key, 'variants');
        finish = () => {
          FW.data.variants = [{ id: 'one', brand_id: 'a', has_video: true }];
          resolve();
        };
      }),
      toast: () => assert.fail('reported an empty list before it arrived'),
      inBrand: id => !FW.brand || id === FW.brand,
      videoName: v => v.id,
      act: (path, body) => calls.push([path, body.variant_id, body.brand_id])
    };
    vm.runInNewContext(forms, { FW });
    const ready = FW.checkNewest();
    assert.equal(calls.length, 0);
    if (change !== 'none') FW[change] = change === 'brand' ? 'a' : 'videos';
    finish();
    await ready;
    assert.deepEqual(calls, change === 'none' ? [['studio/qc-check', 'one', 'a']] : []);
  });
}
