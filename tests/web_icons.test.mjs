// Every icon named in the interface has its own picture: an unknown name silently becomes «i» for the person.
import assert from 'node:assert/strict';
import { readdirSync, readFileSync } from 'node:fs';
import test from 'node:test';

const web = new URL('../internal/server/web/', import.meta.url);
const read = name => readFileSync(new URL(name, web), 'utf8');

test('the named icons exist', () => {
  const known = new Set([...read('js/icons.js').matchAll(/(?:^|[ ,{])([a-zA-Z]+): '[Mm]/gm)].map(m => m[1]));
  assert.ok(known.size > 60, 'the list of icons was read');
  // Scene reordering passes the glyph to btn() rather than calling icon() directly.
  for (const direction of ['up', 'down']) assert.ok(known.has(direction), direction);
  const lost = [];
  const look = (file, text, re) => { for (const m of text.matchAll(re)) if (!known.has(m[1])) lost.push(file + ': ' + m[1]); };
  look('index.html', read('index.html'), /data-glyph="([^"]+)"/g);
  for (const file of readdirSync(new URL('js/', web))) {
    const text = read('js/' + file);
    look(file, text, /\bicon\('([^']+)'/g);
    look(file, text, /\bicon\([^()']*\? '([^']+)' : '[^']+'/g);
    look(file, text, /\bicon\([^()']*\? '[^']+' : '([^']+)'/g);
  }
  assert.deepEqual(lost, []);
});
