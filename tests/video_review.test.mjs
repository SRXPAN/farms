// The review of a finished video: a changed phrase goes into the scene it was spoken in, «Збережено» is told only
// after the answer of the core, and without a sound no wave is drawn.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import vm from 'node:vm';

const read = name => readFileSync(new URL(`../internal/server/web/js/${name}.js`, import.meta.url), 'utf8');
const plain = value => JSON.parse(JSON.stringify(value));

function phrases() {
  const FW = {};
  vm.runInNewContext(read('video_review_text'), { FW });
  return (cues, original, scenes) => plain(FW.phrasesToScenes(cues.map(c => typeof c === 'string' ? { text: c } : c), original, scenes));
}

const SCENES = ['Почніть ранок зі склянки теплої води. Це просто!', 'Відкладіть телефон на п’ятнадцять хвилин.'];
const CUES = ['Почніть ранок', 'зі склянки теплої води', 'Це просто Відкладіть', 'телефон на п’ятнадцять хвилин'];
const change = (i, text) => CUES.map((c, k) => k === i ? text : c);

test('a changed phrase changes only its own scene and keeps the sign the voice needs', () => {
  const got = phrases()(change(1, 'зі склянки холодної кави'), CUES, SCENES);
  assert.deepEqual(got.scenes, ['Почніть ранок зі склянки холодної кави. Це просто!', SCENES[1]]);
  assert.deepEqual(got.changed, [0]);
  assert.deepEqual(got.lost, []);
});

test('nothing changed means the same scenes', () => {
  const got = phrases()(CUES, CUES, SCENES);
  assert.deepEqual(got, { scenes: SCENES, changed: [], lost: [] });
});

test('a phrase over the border of two scenes changes the right side of it', () => {
  assert.deepEqual(phrases()(change(2, 'Це просто Сховайте'), CUES, SCENES).scenes, [SCENES[0], 'Сховайте телефон на п’ятнадцять хвилин.']);
  assert.deepEqual(phrases()(change(2, 'Це легко Відкладіть'), CUES, SCENES).scenes, ['Почніть ранок зі склянки теплої води. Це легко!', SCENES[1]]);
});

test('words may be added and taken away', () => {
  assert.equal(phrases()(change(3, 'телефон на п’ятнадцять хвилин щодня'), CUES, SCENES).scenes[1], 'Відкладіть телефон на п’ятнадцять хвилин щодня.');
  assert.equal(phrases()(change(1, 'зі склянки води'), CUES, SCENES).scenes[0], 'Почніть ранок зі склянки води. Це просто!');
  assert.equal(phrases()(change(0, 'Завтра Почніть ранок'), CUES, SCENES).scenes[0], 'Завтра Почніть ранок зі склянки теплої води. Це просто!');
});

test('the same words twice: the second phrase changes the second place', () => {
  assert.deepEqual(phrases()(['так буде', 'так було'], ['так буде', 'так буде'], ['Так буде.', 'Так буде.']).scenes, ['Так буде.', 'Так було.']);
});

test('a phrase that is not in the script is named, not guessed', () => {
  const got = phrases()([{ text: 'Нова примітка', spoken: false }, 'зовсім інше'], ['Примітка', 'нема такого'], SCENES);
  assert.deepEqual(got.lost, [0, 1]);
  assert.deepEqual(got.scenes, SCENES);
});

function saver({ replies, stored = {}, saved = { revision: 'r1', updated_at: 't0' }, get = async () => ({ revision: 'r1', updated_at: 'other' }) }) {
  const states = [], sent = [], store = { ...stored };
  const FW = {
    btn: (name, fn) => ({ name, fn }), small: text => text, box: () => ({ dataset: {}, setAttribute() {}, replaceChildren(...parts) { states.push([this.dataset.state, ...parts]); } }),
    store: { read: (key, fallback) => store[key] ?? fallback, write: (key, value) => { store[key] = plain(value); } },
    errorText: e => e.message, toast() {}, get,
    send: async (path, body) => { sent.push(plain(body)); const reply = await replies.shift(); if (reply instanceof Error) throw reply; return reply; }
  };
  vm.runInNewContext(read('video_review_notes'), { FW, encodeURIComponent, Object });
  let text = 'a';
  const notes = FW.reviewNotes('v1', saved, { read: () => ({ cues: [text] }), reload: async () => {}, cut: 'one\ntwo' });
  return { notes, states, sent, store, FW, type: value => { text = value; } };
}
const failed = (message, status) => Object.assign(Error(message), { status });

test('success is told after the answer, not after the click', async () => {
  let answer;
  const s = saver({ replies: [new Promise(resolve => { answer = resolve; })] });
  const done = s.notes.save();
  await new Promise(setImmediate);
  assert.deepEqual(s.states.map(x => x[0]), ['saving']);
  answer({ revision: 'r1', updated_at: 't1' });
  assert.equal(await done, true);
  assert.equal(s.states.at(-1)[0], 'saved');
});

test('after an error the text stays on this PC and the same button repeats it', async () => {
  const s = saver({ replies: [failed('не вдалося зберегти', 500), { revision: 'r1', updated_at: 't1' }] });
  assert.equal(await s.notes.save(), false);
  assert.equal(s.states.at(-1)[0], 'failed');
  assert.deepEqual(plain(s.FW.reviewNotes.draft('v1', 'r1').cues), ['a']);
  assert.equal(s.FW.reviewNotes.draft('v1', 'r2'), null, 'another cut does not take these words');
  assert.equal(s.FW.reviewNotes.draft('v2', 'r1'), null, 'another video neither');
  await s.states.at(-1).find(x => x?.name === 'Повторити').fn();
  assert.equal(s.states.at(-1)[0], 'saved');
  assert.equal(s.FW.reviewNotes.draft('v1', 'r1'), null);
});

test('a conflict is shown and nothing is written over without a choice', async () => {
  const s = saver({ replies: [failed('вже змінили в іншому вікні', 409), { revision: 'r1', updated_at: 't2' }] });
  assert.equal(await s.notes.save(), false);
  assert.equal(s.states.at(-1)[0], 'conflict');
  assert.equal(s.sent.length, 1);
  await s.states.at(-1).find(x => x?.name === 'Залишити мої').fn();
  assert.equal(s.sent[1].base, 'other', 'the choice goes over the version that is there now');
  assert.equal(s.states.at(-1)[0], 'saved');
});

test('notes that could not be read are told about and never written over', async () => {
  const s = saver({ saved: null, replies: [] });
  assert.equal(s.states.at(-1)[0], 'failed');
  assert.equal(await s.notes.save(), false);
  assert.equal(s.states.at(-1)[0], 'conflict');
  assert.equal(s.sent.length, 0);
});

test('a draft without a known revision comes back to the same cut only', async () => {
  const s = saver({ saved: null, replies: [], get: async () => { throw failed('немає відповіді', 500); } });
  assert.equal(await s.notes.save(), false);
  const { draft } = s.FW.reviewNotes;
  assert.deepEqual(plain(draft('v1', 'r1', 'one\ntwo').cues), ['a']);
  assert.deepEqual(plain(draft('v1', undefined, 'one\ntwo').cues), ['a']);
  assert.equal(draft('v1', 'r1', 'another cut'), null);
  assert.equal(draft('v1', 'r1'), null);
});

test('quick changes go one after another and the last one wins', async () => {
  const s = saver({ replies: [{ revision: 'r1', updated_at: 't1' }, { revision: 'r1', updated_at: 't2' }] });
  s.notes.save();
  s.type('b');
  s.notes.save();
  s.type('c');
  await s.notes.save();
  assert.deepEqual(s.sent.map(x => [x.base, x.cues[0]]), [['t0', 'a'], ['t1', 'c']]);
});

async function wave(reply) {
  const drawn = [], strip = { dataset: {} }, note = {};
  const node = tag => ({ tag, dataset: {}, style: {}, setAttribute() {}, append(...x) { drawn.push(...x); }, replaceChildren() {} });
  const FW = { box: name => name === 'vr-wave' ? strip : node(name), small: () => note, el: node, duration: String,
    svg: (tag, attrs) => ({ ...node(tag), attrs }), studioMedia: { bars: peaks => 'M' + peaks.join() }, get: () => reply };
  vm.runInNewContext(read('video_review_wave'), { FW, encodeURIComponent, Math, Number, String });
  FW.reviewWave('v1', () => {});
  await new Promise(setImmediate);
  return { paths: drawn.filter(x => x.tag === 'path').map(x => x.attrs.d), state: strip.dataset.wave, note: note.textContent };
}

test('the wave is the measured sound', async () => {
  const got = await wave(Promise.resolve({ peaks: [0, 0.5, 1] }));
  assert.deepEqual(got.paths, ['M0,0.5,1', 'M0,0.5,1']);
  assert.equal(got.state, 'ready');
});

test('without the sound only the time line and the reason stay', async () => {
  for (const reply of [Promise.reject(Error('offline')), Promise.resolve({ peaks: [] })]) {
    const got = await wave(reply);
    assert.deepEqual(got.paths, []);
    assert.equal(got.state, 'none');
    assert.match(got.note, /лише час/);
  }
  assert.doesNotMatch(read('video_review') + read('video_review_wave'), /Math\.(sin|cos)/);
});
