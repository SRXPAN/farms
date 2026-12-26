// The «Кадри» gallery: a chip says how many shots one click will show, and the saved status never moves.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import vm from 'node:vm';

const FW = {};
vm.runInNewContext(readFileSync(new URL('../internal/server/web/js/scout_filter.js', import.meta.url), 'utf8'), { FW });
const F = FW.scoutFilter;
// Values made inside the VM have foreign prototypes, so they are compared as plain data.
const same = (got, want) => assert.deepEqual(JSON.parse(JSON.stringify(got)), want);
const view = (over = {}) => ({ ...F.fresh(), ...over });
const ids = list => list.map(s => s.id).join(' ');

const hint = (label, hits) => ({ label, hits, frames: 3 });
const shots = [
  { id: 'a', is_clean: true, ocr_status: 'clean', duration_ms: 3000, source: 'youtube', source_id: 'y1', source_title: 'Trailer', visual_tags: ['Night City'], hash_distance: -1, created_at: '2026-01-05' },
  { id: 'b', is_clean: true, ocr_status: 'text_detected', text_hint: hint('hud', 3), duration_ms: 2000, source: 'youtube', source_id: 'y1', source_title: 'Trailer', pin_hook: true, hash_distance: 9, created_at: '2026-01-04' },
  { id: 'c', is_clean: false, ocr_status: 'text_detected', text_hint: hint('captions', 2), duration_ms: 5000, source: 'youtube', source_id: 'y2', source_title: '', hash_distance: 3, created_at: '2026-01-03' },
  { id: 'd', is_clean: null, ocr_status: 'unscanned', duration_ms: 1000, source: 'pexels', source_id: 'p1', source_title: '', visual_tags: ['city'], hash_distance: -1, created_at: '2026-01-02' },
  { id: 'e', is_clean: false, ocr_status: 'text_detected', text_hint: hint('text', 1), duration_ms: 4000, source: 'local', source_id: 'l1', source_title: '', hash_distance: -1, created_at: '2026-01-01' }
];
const dims = { status: ['all', 'accepted', 'rejected', 'pinned', 'pending'], text: ['all', 'clean', 'text', 'hud', 'captions', 'duplicate', 'unscanned'] };

test('status and text are separate, HUD and captions are kinds of text', () => {
  assert.equal(shots.map(F.status).join(' '), 'accepted accepted rejected pending rejected');
  assert.equal(shots.map(F.text).join(' '), 'clean text text unscanned text');
  assert.equal(shots.map(F.kind).join(' '), 'clean hud captions unscanned text');
  assert.equal(F.text({ text_hint: hint('text', 2) }), 'text');
  assert.equal(F.text({ text_hint: hint('clear', 0) }), 'clean');
  assert.equal(F.text({}), 'unscanned');
});

test('without filters the chips show the full sums', () => {
  same(F.counts(shots, view()), {
    status: { all: 5, accepted: 2, rejected: 2, pinned: 1, pending: 1 },
    text: { all: 5, clean: 1, text: 3, hud: 1, captions: 1, duplicate: 1, unscanned: 1 }
  });
});

test('every chip promises exactly what its click shows', () => {
  const states = [{}, { source: 'y1' }, { query: ' CITY ' }, { source: 'y1', query: 'city' }];
  for (const base of states) for (const status of dims.status) for (const text of dims.text) {
    const now = view({ ...base, status, text }), counts = F.counts(shots, now, 6);
    for (const [dim, keys] of Object.entries(dims)) for (const key of keys) {
      assert.equal(counts[dim][key], F.apply(shots, { ...now, [dim]: key }, 6).length, JSON.stringify({ now, dim, key }));
    }
  }
});

test('the threshold of similar shots moves only the duplicates', () => {
  assert.equal(ids(F.apply(shots, view({ text: 'duplicate' }), 2)), '');
  assert.equal(ids(F.apply(shots, view({ text: 'duplicate' }), 10)), 'b c');
  assert.equal(F.counts(shots, view(), 10).text.text, 3);
  assert.equal(F.isDup({ hash_distance: -1 }, 16), false);
  assert.equal(F.isDup({ hash_distance: 0 }, 0), true);
});

test('sorting keeps the source list untouched', () => {
  assert.equal(ids(F.sort([...shots].reverse(), 'new')), 'a b c d e');
  assert.equal(ids(F.sort(shots, 'text')), 'b c e a d');
  assert.equal(ids(F.sort(shots, 'short')), 'd b a e c');
  assert.equal(ids(F.sort(shots, 'long')), 'c e a b d');
  assert.equal(ids(shots), 'a b c d e');
});

test('a Shift range follows the visible order in both directions', () => {
  const order = ['c', 'e', 'a', 'b'];
  same(F.range(order, 'e', 'b'), ['e', 'a', 'b']);
  same(F.range(order, 'b', 'e'), ['e', 'a', 'b']);
  same(F.range(order, 'hidden', 'a'), ['a']);
  same(F.range(order, null, 'a'), ['a']);
  same(F.range(order, 'a', 'hidden'), []);
});

test('every donor has its own name', () => {
  same(F.sources(shots), [['y1', 'Trailer'], ['y2', 'YouTube'], ['p1', 'Pexels'], ['l1', 'Свій файл']]);
  same(F.sources([{ source: 'pexels', source_id: 'x' }, { source: 'pexels', source_id: 'y' }]), [['x', 'Pexels · 1'], ['y', 'Pexels · 2']]);
  same(F.sources([{ source: 'example.com', source_id: 'z' }]), [['z', 'example.com']]);
});

test('unsaved limits only add a note', () => {
  const draft = { shot_min_ms: 1500, shot_max_ms: 2500, hash_distance: 6, stock_search: false };
  same(shots.map(s => F.doubts(s, draft)), [['надто довгий'], [], ['дубль'], ['надто короткий', 'стоки вимкнено'], []]);
  assert.equal(F.status(shots[0]), 'accepted');
});

test('the summary counts donors, the accepted length and the reserve', () => {
  same(F.summary(shots, 2), { sources: 4, accepted: 2, need: 2, missing: 0, acceptedMs: 5000, withText: 3 });
  assert.equal(F.summary(shots, 5).missing, 3);
  same(F.summary([], undefined), { sources: 0, accepted: 0, need: 8, missing: 8, acceptedMs: 0, withText: 0 });
});
