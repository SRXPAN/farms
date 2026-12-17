'use strict';
(() => {
  const paths = {
    home: 'm3 10 9-7.5 9 7.5v9a2 2 0 0 1-2 2h-4v-7H9v7H5a2 2 0 0 1-2-2Z',
    videos: 'M6 3h12M4 6h16M4 9h16a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2v-8a2 2 0 0 1 2-2Zm6 3.5v5l5-2.5Z',
    bulb: 'M9 18c0-4-4-4-4-9a7 7 0 1 1 14 0c0 5-4 5-4 9Zm1 3.5h4M9 9a3 3 0 0 1 3-3',
    layers: 'm12 2 10 5-10 5L2 7ZM2 12l10 5 10-5M2 17l10 5 10-5',
    chart: 'M3 3v16a2 2 0 0 0 2 2h16M8 16v-4m5 4V8m5 8V4',
    settings: 'M10 2h4l.7 2.6 2 .9 2.5-1.1 2.1 3.5-1.9 2.1v4l1.9 2.1-2.1 3.5-2.5-1.1-2 .9L14 22h-4l-.7-2.6-2-.9-2.5 1.1-2.1-3.5L4.6 14v-4L2.7 7.9l2.1-3.5 2.5 1.1 2-.9ZM15.5 12a3.5 3.5 0 1 0-7 0 3.5 3.5 0 0 0 7 0Z',
    plus: 'M5 12h14M12 5v14', close: 'M6 6l12 12M6 18 18 6', menu: 'M3 5h18M3 12h18M3 19h18',
    sun: 'M12 2v2m0 16v2M2 12h2m16 0h2M5 5l1.5 1.5m11 11L19 19M5 19l1.5-1.5m11-11L19 5M16.5 12a4.5 4.5 0 1 0-9 0 4.5 4.5 0 0 0 9 0Z',
    moon: 'M21 13A9 9 0 1 1 11 3a8 8 0 0 0 10 10Z',
    arrow: 'M3 12h17m-6-6 6 6-6 6', left: 'm15 6-6 6 6 6', right: 'm9 6 6 6-6 6',
    down: 'm6 9 6 6 6-6', up: 'm6 15 6-6 6 6', external: 'M14 4h6v6m0-6L10 14m9 0v5a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2h5',
    play: 'M7 4v16l13-8Z', pause: 'M8 5v14m8-14v14', clock: 'M21 12a9 9 0 1 1-18 0 9 9 0 0 1 18 0ZM12 6v6l4 2',
    info: 'M21 12a9 9 0 1 1-18 0 9 9 0 0 1 18 0ZM12 11v5m0-9v.4',
    check: 'm4 12 5 5L20 6', good: 'M21 12a9 9 0 1 1-18 0 9 9 0 0 1 18 0Zm-13 0 3 3 5-6',
    alert: 'M10 4a2.3 2.3 0 0 1 4 0l8 14a2 2 0 0 1-2 3H4a2 2 0 0 1-2-3Zm2 5v5m0 3v.2',
    eye: 'M2 12s4-7 10-7 10 7 10 7-4 7-10 7-10-7-10-7Zm13 0a3 3 0 1 1-6 0 3 3 0 0 1 6 0Z',
    wallet: 'M3 7V6a3 3 0 0 1 3-3h12v4M3 6c0 2 2 2 3 2h14v12H6a3 3 0 0 1-3-3Zm18 6h-5a2 2 0 0 0 0 4h5Z',
    cursor: 'm9 9 12 5-5 2-2 5Zm-5 1H2m8-6V2M5 5 3 3m1 13 2-2m8-8 2-2',
    channels: 'M2 8a3 3 0 0 1 3-3h8a3 3 0 0 1 3 3v8a3 3 0 0 1-3 3H5a3 3 0 0 1-3-3Zm14 2 6-3v10l-6-3Z',
    signal: 'M5 5a10 10 0 0 0 0 14M19 5a10 10 0 0 1 0 14M8 8a6 6 0 0 0 0 8m8-8a6 6 0 0 1 0 8m-2-4a2 2 0 1 1-4 0 2 2 0 0 1 4 0Z',
    heart: 'M12 21 3.7 12A5.6 5.6 0 1 1 12 5a5.6 5.6 0 1 1 8.3 7Z',
    calendar: 'M6 5h12a3 3 0 0 1 3 3v10a3 3 0 0 1-3 3H6a3 3 0 0 1-3-3V8a3 3 0 0 1 3-3ZM3 10h18M8 3v4m8-4v4M8 15h1m4 0h1',
    grid: 'M3 3h7v7H3Zm11 0h7v7h-7ZM3 14h7v7H3Zm11 0h7v7h-7Z',
    film: 'M3 4h18v16H3Zm4 0v16M17 4v16M4 9h3m10 0h3M4 15h3m10 0h3M7 12h10',
    image: 'M3 5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2Zm0 13 6-6 3 3 4-5 5 5M9 8a1 1 0 1 1-2 0 1 1 0 0 1 2 0Z',
    mic: 'M9 5a3 3 0 0 1 6 0v7a3 3 0 0 1-6 0ZM5 11a7 7 0 0 0 14 0M12 18v4',
    edit: 'm4 16 13-13 4 4L8 20l-5 1Zm10-10 4 4', copy: 'M8 8h13v13H8ZM4 16H3V3h13v1',
    refresh: 'M20 5v5h-5m5 0A8 8 0 0 0 5 7m-1 12v-5h5m-5 0a8 8 0 0 0 15 3',
    search: 'M17 10a7 7 0 1 1-14 0 7 7 0 1 1 14 0Zm-2 5 6 6',
    trash: 'M3 6h18M9 6V3h6v3m4 0-1 15H6L5 6m5 4v7m4-7v7',
    rss: 'M4 4a16 16 0 0 1 16 16M4 10a10 10 0 0 1 10 10M6 19a1 1 0 1 0-2 0 1 1 0 0 0 2 0Z',
    chain: 'm8 10-4 4a4.2 4.2 0 0 0 6 6l4-4m2-2 4-4a4.2 4.2 0 0 0-6-6l-4 4m-1 7 6-6',
    folder: 'M3 5a1 1 0 0 1 1-1h5l3 3h8a1 1 0 0 1 1 1v11H3Z',
    shield: 'M12 2 3 6c0 8 2 12 9 16 7-4 9-8 9-16Zm-4 9 3 3 5-5',
    phone: 'M7 2h10a1.5 1.5 0 0 1 1.5 1.5v17A1.5 1.5 0 0 1 17 22H7a1.5 1.5 0 0 1-1.5-1.5v-17A1.5 1.5 0 0 1 7 2ZM11 18.5h2',
    server: 'M3 4h18v6H3Zm0 10h18v6H3ZM7 7h1m-1 10h1',
    disk: 'M2 14h20v6H2Zm0 0L6 4h12l4 10M7 17h1m4 0h1',
    paper: 'M5 3h10l4 4v14H5zM9 9h2m-2 4h6m-6 4h6',
    send: 'M2 10 22 2l-8 20-3-9ZM11 13 22 2',
    chat: 'M21 11a9 9 0 0 1-12 8.5L3 21l1.4-5.3A9 9 0 1 1 21 11Z',
    compass: 'M21.5 12a9.5 9.5 0 1 1-19 0 9.5 9.5 0 1 1 19 0Zm-5-4.5-3 6-6 3 3-6Z',
    sliders: 'M3 7h4m4 0h10M3 17h10m4 0h4M7 5h4v4H7Zm6 10h4v4h-4Z',
    signIn: 'M14 4h6v16h-6m-11-8h12m-5-5 5 5-5 5',
    download: 'M12 3v12m-5-5 5 5 5-5M3 16v5h18v-5',
    flow: 'M3 9h5v6H3Zm13-5h5v6h-5Zm0 10h5v6h-5ZM8 12h4m4-5h-1a3 3 0 0 0-3 3v4a3 3 0 0 0 3 3h1',
    minus: 'M5 12h14', fit: 'M4 9V4h5m6 0h5v5m0 6v5h-5m-6 0H4v-5',
    reset: 'M4 4h6v6H4Zm10 0h6v6h-6ZM4 14h6v6H4Zm10 3h6m-3-3v6',
    bolt: 'M13 2 4 14h7l-1 8 9-12h-7Z', bell: 'M6 9a6 6 0 1 1 12 0c0 6 3 7 3 8H3c0-1 3-2 3-8Zm4 11a2 2 0 0 0 4 0',
    inbox: 'M3 13 6 4h12l3 9v7H3Zm0 0h5l1.5 3h5L16 13h5', script: 'M5 3h11l3 3v15H5ZM8.5 9h7m-7 4h7m-7 4h4',
    quality: 'M12 2.5 4 6v6c0 5 3.4 8 8 9.5 4.6-1.5 8-4.5 8-9.5V6Zm-3.5 9.5 2.5 2.5 4.5-5',
    temperature: 'M10 14V5a2 2 0 1 1 4 0v9a4 4 0 1 1-4 0Zm2 1v3'
  };
  const platforms = {
    youtube: 'M23 7c-.3-1.7-1.4-2.6-3-2.8C17 3.8 7 3.8 4 4.2 2.4 4.4 1.3 5.3 1 7a29 29 0 0 0 0 10c.3 1.7 1.4 2.6 3 2.8 3 .4 13 .4 16 0 1.6-.2 2.7-1.1 3-2.8a29 29 0 0 0 0-10ZM10 8l6 4-6 4Z',
    tiktok: 'M14 1h2a5.9 5.9 0 0 0 5.6 5.7v4A10 10 0 0 1 16 9v7a7 7 0 1 1-8-7v4.1a3 3 0 1 0 4 2.9V1Z',
    instagram: 'M8 1h8a7 7 0 0 1 7 7v8a7 7 0 0 1-7 7H8a7 7 0 0 1-7-7V8a7 7 0 0 1 7-7Zm0 2a5 5 0 0 0-5 5v8a5 5 0 0 0 5 5h8a5 5 0 0 0 5-5V8a5 5 0 0 0-5-5Zm10 9a6 6 0 1 1-12 0 6 6 0 0 1 12 0Zm-2 0a4 4 0 1 0-8 0 4 4 0 0 0 8 0Zm3-6a1.35 1.35 0 1 1-2.7 0A1.35 1.35 0 0 1 19 6Z',
    facebook: 'M22 12a10 10 0 1 0-11.6 9.9v-7H8V12h2.4V9.8c0-3.2 1.6-4.8 4.3-4.8l2.6.2v3h-1.8c-1.2 0-1.8.6-1.8 1.8v2H17l-.5 2.9h-2.8v7A10 10 0 0 0 22 12Z',
    x: 'M2 2h6l5.2 7 6.1-7h2.3l-7.4 8.5L22.5 22h-6l-5.6-7.6L4.3 22H2l8-9.2Zm3.2 1.8 12.2 16.4h1.9L7.1 3.8Z',
    threads: 'M21.5 8 19.4 8.5C18.6 4.8 16 3 12 3 6 3 4.4 7 4.4 12c0 6 2.6 9 7.6 9 4.7 0 7-2.2 7-4.8 0-1.6-.9-2.8-2.5-3.4-.2 3.2-2 5.1-5.1 5.1-2.6 0-4.5-1.6-4.5-3.8 0-2.6 2.2-4.4 7.4-4C14 7.5 11 7 9.3 9L7.6 7.7C10.7 4 16 5.5 16.5 10.5c2.8.7 4.7 2.7 4.7 5.7 0 4-3.2 7-9.2 7-6.5 0-9.8-4.1-9.8-11.2C2.2 5 5.7.8 12 .8c5 0 8.5 2.4 9.5 7.2Zm-7.2 4.2c-3.4-.4-5.2.4-5.2 1.8 0 2.6 5.2 2.7 5.2-1.8Z'
  };
  FW.svg = (tag, attrs, ...children) => {
    const node = document.createElementNS('http://www.w3.org/2000/svg', tag);
    for (const [k,v] of Object.entries(attrs)) node.setAttribute(k, v);
    node.append(...children);
    return node;
  };
  FW.battery = percent => {
    const pct = Math.max(0, Math.min(100, percent));
    return FW.svg('svg', { viewBox: '0 0 24 16', width: 22, height: 16, 'aria-hidden': 'true', fill: 'none',
      class: 'battery ' + (pct < 15 ? 'bad' : pct < 30 ? 'warn' : 'ok') },
    FW.svg('rect', { x: 1, y: 2, width: 19, height: 12, rx: 2.5, stroke: 'currentColor', 'stroke-width': 1.75 }),
    FW.svg('path', { d: 'M23 6v4', stroke: 'currentColor', 'stroke-width': 1.75, 'stroke-linecap': 'round' }),
    FW.svg('rect', { x: 3.5, y: 4.5, width: 14 * pct / 100, height: 7, rx: 1, fill: 'currentColor' }));
  };
  FW.icon = (name, size = 18) => {
    const brand = Object.hasOwn(platforms, name);
    const props = brand ? { fill: 'currentColor', 'fill-rule': 'evenodd' }
      : { fill: 'none', stroke: 'currentColor', 'stroke-width': 1.75, 'stroke-linecap': 'round', 'stroke-linejoin': 'round' };
    return FW.svg('svg', { viewBox: '0 0 24 24', width: size, height: size, 'aria-hidden': 'true',
      class: 'icon' + (brand ? ' platform ' + name : ''), ...props },
    FW.svg('path', { d: brand ? platforms[name] : paths[name] || paths.info }));
  };
})();
