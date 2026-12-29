'use strict';
// Shared namespace, DOM helpers and the only place that talks to the local JSON API.
const FW = (window.FW = { data: Object.create(null), live: [], views: {}, inspectors: {}, route: '', mode: '', brand: '' });

(() => {
  const { data: D } = FW;
  FW.by = id => document.getElementById(id);
  const el = FW.el = (tag, attrs, ...children) => {
    const node = document.createElement(tag);
    for (const [k, v] of Object.entries(attrs || {})) {
      if (v === null || v === undefined || v === false || k === 'why') continue;
      if (k.startsWith('on')) node.addEventListener(k.slice(2), v);
      else node.setAttribute(k, v === true ? '' : String(v));
    }
    for (const child of children.flat(Infinity)) {
      if (child != null && typeof child !== 'boolean') node.append(child);
    }
    if (attrs?.why) FW.off(node, attrs.why);
    return node;
  };
  FW.box = (cls, ...kids) => el('div', { class: cls }, kids);
  FW.row = (...kids) => FW.box('row', kids);
  FW.stack = (...kids) => FW.box('stack', kids);
  FW.small = text => el('small', {}, text);
  FW.link = (href, title, glyph = 'external') => {
    let url;
    try { url = new URL(href); } catch { return null; }
    if (!['https:', 'http:'].includes(url.protocol) || url.username || url.password) return null;
    return el('a', { class: 'text-link', href: url.href, target: '_blank', rel: 'noopener noreferrer' }, title, FW.icon(glyph, 15));
  };

  // A tiny bus keeps the canvas, the inspector and the toolbar independent of each other.
  const topics = new Map();
  FW.on = (name, fn) => {
    if (!topics.has(name)) topics.set(name, new Set());
    topics.get(name).add(fn);
    return () => topics.get(name).delete(fn);
  };
  FW.emit = (name, payload) => { for (const fn of [...(topics.get(name) || [])]) fn(payload); };

  // Storage can be disabled by policy. The UI then works for the current session only.
  FW.store = {
    read(key, fallback = null) {
      try { return JSON.parse(localStorage.getItem(key)) ?? fallback; } catch { return fallback; }
    },
    write(key, value) {
      try {
        if (value === null) localStorage.removeItem(key);
        else localStorage.setItem(key, JSON.stringify(value));
      } catch { /* session only */ }
    }
  };

  const reads = new Map();
  async function request(method, path, body) {
    const opts = { method, headers: { 'X-Factory-UI': '1' }, mode: 'same-origin' };
    if (body !== undefined) {
      opts.headers['Content-Type'] = 'application/json';
      opts.body = JSON.stringify(body);
    }
    const response = await fetch('/api/' + path, opts);
    const text = await response.text();
    let result;
    try { result = text ? JSON.parse(text) : null; } catch { throw Error('Сервер повернув неочікувану відповідь.'); }
    if (!response.ok || (result?.ok === false && path !== 'studio/test-node')) throw Object.assign(Error(result?.error || 'Сервер не зміг виконати дію.'), { reply: result, status: response.status });
    return result;
  }
  FW.get = path => {
    if (!reads.has(path)) {
      const current = request('GET', path).finally(() => {
        if (reads.get(path) === current) reads.delete(path);
      });
      reads.set(path, current);
    }
    return reads.get(path);
  };
  const tickets = new Map();
  let writes = 0;
  // Something has been written: every answer that was asked for before it is old.
  FW.changed = () => { writes++; reads.clear(); };
  async function read(key) {
    for (let asked = -1; asked !== writes;) { // an old answer does not come back over what has just been saved
      asked = writes;
      const reading = FW.get(key);
      tickets.set(key, reading);
      const value = await reading;
      if (tickets.get(key) !== reading) return;
      if (asked === writes) D[key] = value ?? [];
    }
  }
  FW.load = async keys => { await Promise.all(keys.split(' ').map(read)); };
  FW.send = async (path, body = {}, message, method = 'POST') => {
    const reply = await request(method, path, method === 'DELETE' ? undefined : body);
    FW.changed();
    if (message) FW.toast(typeof message === 'function' ? message(reply) : message);
    const snapshot = reply?.run || reply;
    if (snapshot?.started_at && snapshot.running !== undefined) FW.track(snapshot, !message);
    return reply;
  };
  FW.act = async (...args) => {
    const reply = await FW.send(...args);
    await FW.refresh();
    return reply;
  };
})();
