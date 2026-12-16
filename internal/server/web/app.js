'use strict';
const FW = (window.FW = { data: Object.create(null), tabs: {}, live: [], route: '' });

(() => {
  const { data: D, tabs } = FW;
  const by = FW.by = id => document.getElementById(id);
  const el = FW.el = (tag, attrs, ...children) => {
    const node = document.createElement(tag);
    for (const [k,v] of Object.entries(attrs || {})) {
      if (v === null || v === undefined || v === false) continue;
      if (k.startsWith('on')) node.addEventListener(k.slice(2), v);
      else node.setAttribute(k, v === true ? '' : String(v));
    }
    for (const child of children.flat(Infinity)) {
      if (child != null && typeof child !== 'boolean') node.append(child);
    }
    return node;
  };
  FW.box = (cls, ...kids) => el('div', { class: cls }, kids);
  FW.row = (...kids) => FW.box('row', kids);
  FW.stack = (...kids) => FW.box('stack', kids);
  FW.small = text => el('small', {}, text);
  FW.h = (title, ...end) => FW.box('split', el('h2', {}, title), end.length && FW.row(end) || null);
  FW.link = (href, title, glyph = 'external') => {
    let url;
    try { url = new URL(href); } catch { return null; }
    if (!['https:', 'http:'].includes(url.protocol) || url.username || url.password) return null;
    return el('a', { class: 'text-link', href: url.href, target: '_blank', rel: 'noopener noreferrer' }, title, FW.icon(glyph, 15));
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
    if (!response.ok || result?.ok === false) throw Error(result?.error || 'Сервер не зміг виконати дію.');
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
  FW.load = async keys => {
    await Promise.all(keys.split(' ').map(async key => {
      const reading = FW.get(key);
      tickets.set(key, reading);
      const value = await reading;
      if (tickets.get(key) === reading) D[key] = value ?? [];
    }));
  };
  FW.send = async (path, body = {}, message, method = 'POST') => {
    const reply = await request(method, path, method === 'DELETE' ? undefined : body);
    reads.clear();
    if (message) FW.toast(typeof message === 'function' ? message(reply) : message);
    const snapshot = reply?.run || reply;
    if (snapshot?.started_at && snapshot.running !== undefined) FW.track(snapshot);
    return reply;
  };
  FW.act = async (...args) => {
    const reply = await FW.send(...args);
    FW.refresh();
    return reply;
  };

  const menu = by('toggle-menu');
  function toggle(open) {
    document.body.classList.toggle('menu-open', open);
    by('shade').hidden = !open;
    menu.setAttribute('aria-expanded', String(open));
    if (open) by('nav').querySelector('[aria-current]')?.focus();
  }
  const nav = [...by('nav').querySelectorAll('a')];
  const titles = {};
  function theme() {
    const dark = document.documentElement.dataset.theme === 'dark';
    by('theme').replaceChildren(FW.icon(dark ? 'sun' : 'moon'), el('span', {}, dark ? 'Світла тема' : 'Темна тема'));
    by('theme').title = by('theme').textContent;
  }
  FW.sidebar = () => {
    const a = D.autopilot, m = D.maintenance, doctor = D.doctor;
    const enabled = a?.online && a.enabled;
    const state = !a ? 'З’єднання…' : !a.online ? 'Недоступний' : a.running ? 'Триває цикл' : enabled ? 'Працює' : 'На паузі';
    by('automation').textContent = state;
    const pilot = document.querySelector('.autopilot-state');
    pilot.title = 'Автопілот · ' + state;
    pilot.querySelector('i').className = 'dot ' + (enabled ? 'ok' : '');
    const issue = m?.blocked || doctor?.has_failures || D.info?.config_errors?.length;
    const warning = D.doctorFailed || doctor?.checks?.some(c => ['WARN','FAIL'].includes(c.status));
    const dot = by('health');
    dot.className = 'dot ' + (issue ? 'bad' : warning ? 'warn' : doctor ? 'ok' : '');
    dot.title = issue ? 'Потрібна увага' : warning ? 'Є попередження' : doctor ? 'Усе гаразд' : 'Перевіряємо';
  };
  let revision = 0;
  FW.go = route => {
    if (route === location.hash.slice(1)) navigate();
    else location.hash = route;
  };
  FW.refresh = async (start = false) => {
    const key = ++revision;
    const host = by('tab-' + FW.current);
    const tools = by('tools');
    if (start) {
      host.replaceChildren(FW.skeleton());
      tools.replaceChildren();
    }
    host.setAttribute('aria-busy', 'true');
    try {
      const page = await tabs[FW.current](FW.sub);
      if (revision !== key) return;
      tools.replaceChildren(...(page.tools || []));
      host.replaceChildren(page.body);
      FW.sidebar();
    } catch (error) {
      if (revision === key) host.replaceChildren(FW.failure(error, () => FW.refresh(true)));
    } finally {
      if (revision === key) host.removeAttribute('aria-busy');
    }
  };
  function navigate() {
    const raw = location.hash.slice(1);
    if (raw === 'main') return by('main').focus();
    const route = ({ pipeline: 'outbox/pipeline', devices: 'system/devices', calendar: 'outbox/calendar' })[raw] || raw;
    const [page, sub] = String(route).split('/');
    FW.current = Object.hasOwn(tabs, page) ? page : 'dashboard';
    FW.sub = sub || '';
    FW.route = FW.current + (FW.sub ? '/' + FW.sub : '');
    toggle(false);
    FW.closeAll();
    for (const a of nav) {
      const active = a.dataset.tab === FW.current;
      if (active) a.setAttribute('aria-current', 'page');
      else a.removeAttribute('aria-current');
      const host = by('tab-' + a.dataset.tab);
      host.hidden = !active;
      if (!active) host.replaceChildren();
    }
    const title = titles[FW.current];
    by('page-title').textContent = title;
    document.title = title + ' · Farm Workbench';
    window.scrollTo(0, 0);
    FW.refresh(true);
  }
  document.addEventListener('DOMContentLoaded', () => {
    nav.forEach(a => {
      const title = titles[a.dataset.tab] = a.textContent;
      a.setAttribute('aria-label', title);
      a.title = title;
      a.replaceChildren(FW.icon(a.dataset.glyph, 19), el('span', {}, title));
      if (a.dataset.tab === 'system') a.append(el('i', { id: 'health', class: 'dot' }));
    });
    theme();
    by('theme').onclick = () => {
      const root = document.documentElement;
      root.dataset.theme = root.dataset.theme === 'dark' ? 'light' : 'dark';
      try { localStorage.setItem('fastcore.theme', root.dataset.theme); } catch { /* session only */ }
      theme();
    };
    menu.append(FW.icon('menu'));
    menu.onclick = () => toggle(by('shade').hidden);
    by('shade').onclick = () => toggle(false);
    by('sidebar').addEventListener('click', e => { if (e.target.closest('a')) toggle(false); });
    window.addEventListener('keydown', e => { if (e.key === 'Escape' && !by('shade').hidden) toggle(false); });
    window.addEventListener('hashchange', navigate);
    navigate();
    FW.connect();
    FW.load('info autopilot maintenance').then(FW.sidebar).catch(() => FW.offline(true));
    FW.diagnose?.();
  });
})();
