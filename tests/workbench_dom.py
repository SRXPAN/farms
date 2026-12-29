"""DOM audit of the Workbench: cards never overlap, wires end in the centre of their ports, nothing overflows."""

import re
from itertools import pairwise
from pathlib import Path

GEOMETRY = """() => {
  const box = e => { const r = e.getBoundingClientRect(); return [r.x, r.y, r.width, r.height]; };
  const centre = e => { const [x, y, w, h] = box(e); return [x + w / 2, y + h / 2]; };
  const svg = document.querySelector('.wires').getBoundingClientRect(); // one world unit wide
  const card = id => document.querySelector(`.node[data-node="${CSS.escape(id)}"]`);
  const nodes = [...document.querySelectorAll('.node')].map(n => ({ id: n.dataset.node, box: box(n),
    at: [n.offsetLeft + new DOMMatrix(getComputedStyle(n).transform).e, n.offsetTop + new DOMMatrix(getComputedStyle(n).transform).f] }));
  const wires = [...document.querySelectorAll('.wires g[data-wire]')].map(g => {
    const path = g.querySelector('.wire-base'), length = path.getTotalLength();
    const [from, to] = g.dataset.wire.split('>');
    const loop = g.dataset.wire === 'analytics>script';
    const screen = p => [svg.x + p.x * svg.width, svg.y + p.y * svg.width];
    return { id: g.dataset.wire, d: path.getAttribute('d'), length,
      ends: [screen(path.getPointAtLength(0)), screen(path.getPointAtLength(length))],
      ports: [centre(card(from).querySelector(loop ? '.port.down' : '.port.out')), centre(card(to).querySelector(loop ? '.port.down' : '.port.in'))] };
  });
  return { nodes, wires };
}"""

# Elements that really spill out of their box. Ports and the open menu do it on purpose.
OVERFLOW = """() => [...document.querySelectorAll('body *')].filter(e => {
  if (e.scrollWidth <= e.clientWidth + 1 || !e.clientWidth || e.closest('svg') || e.matches('.node, .world, .menu-host, .sr-only')) return false;
  const style = getComputedStyle(e);
  if (style.display === 'inline' || style.visibility === 'hidden' || style.textOverflow === 'ellipsis' || style.overflowX === 'clip' || e.querySelector('.menu:not([hidden])')) return false;
  return style.overflowX === 'visible' || e.matches('html, body, main, .view, .drawer, .drawer-body, .inspector-body, button');
}).map(e => [e.tagName, e.id || e.className, e.scrollWidth, e.clientWidth])"""

# The round buttons of a card grow as the canvas shrinks, so on the screen they stay 28 or 32 px high.
CONTROLS = """() => [...document.querySelectorAll('.btn:not(.switch, .link), select, input:not([type=checkbox], [type=file], [type=radio])')]
  .filter(e => e.offsetParent).map(e => {
    const scale = e.matches('.world .node-actions > .btn') ? Math.min(1, e.getBoundingClientRect().height / e.offsetHeight) : 1;
    return [Math.round(e.offsetHeight * scale), e.className, e.textContent.slice(0, 40)];
  }).filter(([h]) => ![24, 28, 32, 36, 40, 48].includes(h))"""

LABELS = """() => [...document.querySelectorAll('.btn, #nav a, h3, .badge, .node-text strong + .node-line, th, label > span')]
  .filter(e => e.offsetParent).map(e => e.innerText.trim())
  .filter(text => text.replace(/«.*»/, '').split(/[\\s·/]+/).filter(Boolean).length > 4)"""

# Identifiers are allowed only in the small monospace row at the end of a panel.
TEXT = """() => {
  const ids = [...document.querySelectorAll('.ids')];
  ids.forEach(e => { e.hidden = true; });
  const text = document.body.innerText;
  ids.forEach(e => { e.hidden = false; });
  return text;
}"""

FORBIDDEN = re.compile(
    r"\b(ACTION_REQUIRED|REVIEW_BUFFER|MUTATED|TRIAGED|SHADOWBAN_SUSPECTED|NEEDS_LOGIN|EXPORTED|"
    r"COOLDOWN|PUBLISHED|PENDING|READY|SCHEDULED|ratio_80_20|short_40s|rewards_70s)\b|"
    r"\b(?:var|pub|src|job|dev|clip|acc|br|brand|topic|shot)_[a-z0-9_-]+|[A-Za-z]:[\\/]SRX[\\/]"
)
EMOJI = re.compile(r"[\U0001F300-\U0001FAFF☀-➿]")


def assert_canvas(page, label: str, tidy: bool = False) -> dict:
    """tidy also checks the automatic layout: the 8px grid and equal gaps inside a column."""
    found = page.evaluate(GEOMETRY)
    nodes, wires = found["nodes"], found["wires"]
    assert nodes and wires, label
    for i, a in enumerate(nodes):
        ax, ay, aw, ah = a["box"]
        assert aw > 0 and ah > 0, (label, a)
        for b in nodes[i + 1 :]:
            bx, by, bw, bh = b["box"]
            apart = ax + aw <= bx or bx + bw <= ax or ay + ah <= by or by + bh <= ay
            assert apart, (label, "cards overlap", a, b)
    for wire in wires:
        numbers = [float(n) for n in re.findall(r"-?\d+(?:\.\d+)?", wire["d"])]
        assert "NaN" not in wire["d"] and len(numbers) >= 8 and min(numbers) > 0, (label, "wire geometry", wire)
        assert wire["length"] > 8, (label, "empty wire", wire)
        for end, port in zip(wire["ends"], wire["ports"], strict=True):
            off = max(abs(end[0] - port[0]), abs(end[1] - port[1]))
            assert off < 0.75, (label, f"wire misses its port by {off:.2f}px", wire)
    if tidy:
        columns: dict = {}
        for node in nodes:
            x, y = node["at"]
            assert x % 8 == 0 and y % 8 == 0, (label, "off the grid", node)
            columns.setdefault(x, []).append(y)
        for x, tops in columns.items():
            gaps = {b - a for a, b in pairwise(sorted(tops))}
            assert len(gaps) <= 1, (label, "unequal gaps", x, gaps)
    return found


def assert_layout(page, label: str) -> None:
    spill = page.evaluate(OVERFLOW)
    assert not spill, (label, page.viewport_size, "horizontal overflow", spill)
    assert not page.locator(".view:visible .skeleton").count(), (label, "still loading")
    bar = page.locator("#toolbar").bounding_box()
    assert bar and bar["height"] == 56, (label, bar)
    odd = page.evaluate(CONTROLS)
    assert not odd, (label, "control heights", odd)


def assert_hygiene(page, root: Path, label: str) -> None:
    text = page.evaluate(TEXT)
    match = FORBIDDEN.search(text)
    assert not match, (label, match.group())
    assert str(root) not in text, f"{label}: raw OS path leaked into UI"
    controls = page.locator("#nav, h1, h2, h3, button").all_inner_texts()
    assert not EMOJI.search(" ".join(controls)), f"{label}: unexpected emoji"
    assert "Не вдалося завантажити" not in text, label
    assert not re.search(r"\b(?:null|undefined|NaN|false|true)\b", text), label
    long = page.evaluate(LABELS)
    assert not long, (label, "long labels", long)
