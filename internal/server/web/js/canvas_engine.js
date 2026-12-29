'use strict';
// Pan, zoom, 60 FPS node dragging and fit-to-view. Knows geometry only, nothing about the farm.
(() => {
  const MIN = 0.4, MAX = 1.8, DRAG_THRESHOLD = 4;
  const clamp = (v, lo, hi) => Math.min(hi, Math.max(lo, v));

  // onDouble(card): a second click on the same card. The first click has already been a pick.
  FW.createEngine = ({ viewport, world, onMove, onDrop, onPick, onDouble, onScale, onResize }) => {
    const view = { x: 0, y: 0, k: 1 };
    let touched = false; // the operator chose a viewpoint
    let gliding = 0, painted = 0;

    function apply() {
      world.style.transform = `translate(${view.x}px, ${view.y}px) scale(${view.k})`;
      if (view.k !== painted) {
        painted = view.k;
        world.style.setProperty('--k', view.k); // the run button keeps its size on the screen, see nodes.css
        world.classList.toggle('far', view.k < 0.8); world.classList.toggle('tiny', view.k < 0.7);
        const cell = 32 * view.k * (view.k < 0.6 ? 2 : 1); // two steps of the 16px grid
        viewport.style.backgroundSize = `${cell}px ${cell}px`;
      }
      viewport.style.backgroundPosition = `${view.x}px ${view.y}px`;
      onScale(view.k);
    }
    // Programmatic moves are animated, direct manipulation never is.
    function glide() {
      world.classList.add('gliding');
      clearTimeout(gliding);
      gliding = setTimeout(() => world.classList.remove('gliding'), 280);
    }
    function settle() {
      clearTimeout(gliding);
      world.classList.remove('gliding');
    }
    function zoomAt(k, px, py) {
      const next = clamp(k, MIN, MAX);
      view.x = px - (px - view.x) * next / view.k;
      view.y = py - (py - view.y) * next / view.k;
      view.k = next;
      apply();
    }

    // A wheel can fire several times per frame: the deltas add up and the view is painted once.
    let wheel = null;
    function flushWheel() {
      if (!wheel) return;
      const { raf, delta, x, y } = wheel;
      wheel = null;
      cancelAnimationFrame(raf);
      const r = viewport.getBoundingClientRect();
      zoomAt(view.k * Math.exp(-delta * 0.0016), x - r.left, y - r.top);
    }
    viewport.addEventListener('wheel', e => {
      e.preventDefault();
      settle();
      touched = true;
      wheel ||= { delta: 0, raf: requestAnimationFrame(flushWheel) };
      wheel.delta += clamp(e.deltaMode === 1 ? e.deltaY * 16 : e.deltaY, -120, 120);
      wheel.x = e.clientX;
      wheel.y = e.clientY;
    }, { passive: false });

    let drag = null, last = null;
    function flushDrag() {
      if (!drag || !drag.dirty) return;
      drag.dirty = false;
      if (drag.node) onMove(drag.node, drag.pendingAt);
      else {
        view.x = drag.pendingView[0];
        view.y = drag.pendingView[1];
        apply();
      }
    }
    function scheduleDrag() {
      drag.raf ||= requestAnimationFrame(() => {
        if (!drag) return;
        drag.raf = 0;
        flushDrag();
      });
    }

    viewport.addEventListener('pointerdown', e => {
      if (drag || e.button > 1 || e.target.closest('button, a, input, select, [data-ui]')) { last = null; return; }
      const node = e.button === 0 ? e.target.closest('.node') : null;
      flushWheel();
      settle();
      drag = {
        id: e.pointerId, node, x: e.clientX, y: e.clientY,
        from: node ? [...node.at] : [view.x, view.y],
        moved: false, dirty: false, raf: 0, pendingAt: null, pendingView: null
      };
      viewport.setPointerCapture(e.pointerId);
      if (!node) viewport.classList.add('panning');
    });
    viewport.addEventListener('pointermove', e => {
      if (!drag || drag.id !== e.pointerId) return;
      const dx = e.clientX - drag.x, dy = e.clientY - drag.y;
      if (!drag.moved && Math.hypot(dx, dy) < DRAG_THRESHOLD) return;
      drag.moved = true;
      if (drag.node) {
        drag.node.classList.add('dragging');
        const next = drag.from.map((v, i) => v + [dx, dy][i] / view.k);
        drag.pendingAt = FW.layout.limit(drag.node.dataset.node, next);
      } else {
        touched = true;
        drag.pendingView = [drag.from[0] + dx, drag.from[1] + dy];
      }
      drag.dirty = true;
      scheduleDrag();
    });
    function finish(e) {
      if (!drag || drag.id !== e.pointerId) return;
      const d = drag;
      if (d.raf) cancelAnimationFrame(d.raf);
      if (e.type === 'pointerup' && d.dirty) flushDrag();
      drag = null;
      const { node, moved, from } = d;
      viewport.classList.remove('panning');
      node?.classList.remove('dragging');
      if (e.type !== 'pointerup' || moved) last = null;
      if (e.type !== 'pointerup') {
        if (node && moved) onMove(node, from);
        return;
      }
      if (node && moved) onDrop(node);
      else if (!moved) click(node, e);
    }
    // The pointer is captured by the viewport, so a native dblclick would not know the card.
    // Two quick clicks in one place of the same card make a double click.
    function click(node, e) {
      const double = node && onDouble && last?.node === node && e.timeStamp - last.t < 500 &&
        Math.hypot(e.clientX - last.x, e.clientY - last.y) < 8;
      last = double ? null : { node, t: e.timeStamp, x: e.clientX, y: e.clientY };
      if (double) onDouble(node);
      else onPick(node);
    }
    viewport.addEventListener('pointerup', finish);
    viewport.addEventListener('pointercancel', finish);
    viewport.addEventListener('lostpointercapture', finish);
    // A press anywhere else (a panel, a control) ends the pair.
    document.addEventListener('pointerdown', e => { if (!viewport.contains(e.target)) last = null; }, true);
    viewport.addEventListener('keydown', e => {
      if (e.target !== viewport) return;
      const step = { ArrowLeft: [60, 0], ArrowRight: [-60, 0], ArrowUp: [0, 60], ArrowDown: [0, -60] }[e.key];
      if (step) {
        e.preventDefault();
        touched = true;
        view.x += step[0];
        view.y += step[1];
        apply();
      } else if (e.key === '+' || e.key === '=') api.zoom(1.2);
      else if (e.key === '-') api.zoom(1 / 1.2);
      else if (e.key === '0') api.fit();
    });

    // inset keeps content clear of the inspector on the right.
    const room = () => ({ w: viewport.clientWidth - api.inset, h: viewport.clientHeight });
    const api = {
      view, inset: 0,
      bounds: () => ({ x: 0, y: 0, w: 1, h: 1 }),
      zoom(factor) {
        flushWheel();
        touched = true;
        glide();
        const { w, h } = room();
        zoomAt(view.k * factor, w / 2, h / 2);
      },
      fit(animate = true) {
        const b = api.bounds(), { w, h } = room();
        if (w < 80 || h < 80) return;
        flushWheel();
        touched = false;
        if (animate) glide();
        // The current video and the issues are above the farm, the tools and the compass are below it.
        const pad = { x: w < 480 ? 4 : 8, top: 60, bottom: 60 };
        view.k = clamp(Math.min((w - pad.x * 2) / b.w, (h - pad.top - pad.bottom) / b.h, 1.32), MIN, MAX);
        // A farm wider than the minimum zoom starts at its sources, otherwise it is centred.
        view.x = b.w * view.k > w - pad.x * 2 ? pad.x - b.x * view.k : (w - b.w * view.k) / 2 - b.x * view.k;
        view.y = pad.top + Math.max(0, h - pad.top - pad.bottom - b.h * view.k) / 2 - b.y * view.k;
        apply();
      },
      // Brings one rectangle into the visible part without changing the scale.
      reveal({ x, y, w, h }) {
        flushWheel();
        const area = room(), m = 32;
        const left = x * view.k + view.x, top = y * view.k + view.y;
        const width = w * view.k, height = h * view.k;
        let dx = 0, dy = 0;
        if (left + width > area.w - m) dx = area.w - m - left - width;
        if (left + dx < m) dx = m - left;
        if (top + height > area.h - m) dy = area.h - m - top - height;
        if (top + dy < m) dy = m - top;
        if (!dx && !dy) return;
        glide();
        view.x += dx;
        view.y += dy;
        apply();
      },
      resized() { onResize?.(); if (!touched) api.fit(false); }
    };
    new ResizeObserver(() => { if (viewport.clientWidth) api.resized(); }).observe(viewport);
    return api;
  };
})();
