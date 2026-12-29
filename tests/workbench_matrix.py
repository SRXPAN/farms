"""Standard 01: every page of both modes, both themes, ten window sizes. Text contrast, names of controls, focus.

A window of 1440x900 at 125, 150 and 200 percent is 1152x720, 960x600 and 720x450 for the page.
Run with the publisher adapter's Python and installed Edge. "pro light" as arguments checks one quarter, so four processes
finish in about a minute. FACTORY_TEST_EXE picks another build. The list of findings
and the pictures go to temp/ui_matrix (ignored by Git). Exit code 1 means findings.
"""

import json
import sys
import tempfile
from collections import defaultdict
from pathlib import Path

from playwright.sync_api import Error, sync_playwright
from workbench_audit import settle, theme
from workbench_dom import FORBIDDEN, OVERFLOW, TEXT
from workbench_farm import BASE, running, seed_full, watch

OUT = BASE / "temp/ui_matrix"
SIZES = ((1920, 1080), (1440, 900), (1366, 768), (1280, 720), (1152, 720), (1024, 768), (960, 600), (768, 1024), (720, 450), (390, 844))
PAGES = (
    "canvas", "videos", "videos/calendar", "videos/start", "analytics", "analytics/money", "analytics/health", "analytics/reply",
    "system", "system/integrations", "system/components", "system/storage", "system/logs", "system/build",
)  # fmt: skip

# The colour of a text against the first opaque surface below it. Text over a picture cannot be measured this way.
CONTRAST = """() => {
  const parse = c => { const m = c.match(/[\\d.]+/g)?.map(Number) || [0, 0, 0, 0]; return c.startsWith('color(srgb') ? [m[0] * 255, m[1] * 255, m[2] * 255, m[3] ?? 1] : [m[0], m[1], m[2], m[3] ?? 1]; };
  const over = (a, b) => [0, 1, 2].map(i => a[i] * a[3] + b[i] * (1 - a[3])).concat(1);
  const lum = c => { const [r, g, b] = c.map(v => { v /= 255; return v <= .04045 ? v / 12.92 : ((v + .055) / 1.055) ** 2.4; }); return .2126 * r + .7152 * g + .0722 * b; };
  const surface = e => {
    const layers = [];
    for (let n = e; n; n = n.parentElement) {
      const s = getComputedStyle(n);
      if (s.backgroundImage !== 'none' || s.opacity !== '1' && n !== e) return null;
      const c = parse(s.backgroundColor);
      if (c[3]) layers.push(c);
      if (c[3] === 1) return layers.reverse().reduce((under, top) => over(top, under));
      if (s.position === 'absolute' || s.position === 'fixed') return null;
    }
    return null;
  };
  const found = [];
  for (const e of document.querySelectorAll('body *')) {
    if (![...e.childNodes].some(n => n.nodeType === 3 && n.data.trim()) || !e.checkVisibility({ opacityProperty: true, visibilityProperty: true })) continue;
    if (e.closest('svg, :disabled, [aria-disabled=true], .sr-only, option')) continue;
    const s = getComputedStyle(e), size = parseFloat(s.fontSize), under = surface(e);
    if (!under || s.opacity !== '1') continue;
    const a = lum(over(parse(s.color), under)), b = lum(under);
    const ratio = (Math.max(a, b) + .05) / (Math.min(a, b) + .05);
    const need = size >= 24 || size >= 18.66 && +s.fontWeight >= 700 ? 3 : 4.5;
    if (ratio < need - .05) found.push([(e.className?.baseVal ?? e.className) || e.tagName, e.textContent.trim().slice(0, 40), +ratio.toFixed(2)]);
  }
  return found;
}"""

NAMELESS = """() => [...document.querySelectorAll('button, a[href], input, select, textarea, [role=button], [role=tab], [role=slider]')]
  .filter(e => e.checkVisibility({ visibilityProperty: true }) && e.type !== 'hidden')
  .filter(e => !(e.innerText?.trim() || e.getAttribute('aria-label') || e.title || e.getAttribute('aria-labelledby') || e.labels?.length || e.querySelector?.('img[alt]:not([alt=""])')))
  .map(e => [e.tagName, e.className, e.outerHTML.slice(0, 120)])"""

# A target may look small when the area around it answers as well: 11 px from the centre still have to hit it.
SMALL = """() => [...document.querySelectorAll('button, a[href], [role=button]')]
  .filter(e => e.checkVisibility({ visibilityProperty: true, opacityProperty: true }) && !e.closest('.world, p, .sr-only, .skip') && getComputedStyle(e).display !== 'inline')
  .filter(e => {
    let r = e.getBoundingClientRect();
    if (!r.width || Math.min(r.width, r.height) >= 24) return false;
    e.scrollIntoView({ block: 'center', behavior: 'instant' }); // the edge of a scrolled panel cuts the area, a person scrolls it into view
    r = e.getBoundingClientRect();
    const x = r.x + r.width / 2, y = r.y + r.height / 2;
    if (x < 12 || y < 12 || x > innerWidth - 12 || y > innerHeight - 12) return false;
    return ![[0, -11], [0, 11], [-11, 0], [11, 0]].every(([dx, dy]) => e.contains(document.elementFromPoint(x + dx, y + dy)));
  }).map(e => [e.className, (e.innerText || e.getAttribute('aria-label') || '').slice(0, 30), Math.round(e.offsetWidth), Math.round(e.offsetHeight)])"""

FOCUS = """() => {
  const e = document.activeElement;
  if (!e || e === document.body) return null;
  const look = n => { const s = getComputedStyle(n); return s.outlineStyle !== 'none' && parseFloat(s.outlineWidth) > 0 || s.boxShadow !== 'none'; };
  const r = e.getBoundingClientRect();
  return { name: (e.innerText || e.getAttribute('aria-label') || e.id || e.className || '').slice(0, 40), tag: e.tagName + '.' + e.className,
    shown: look(e) || look(e.parentElement) || !!e.closest('label') && look(e.closest('label')), seen: r.width > 0 && r.bottom > 0 && r.top < innerHeight };
}"""


def visit(page, route: str) -> None:
    page.evaluate("r => { location.hash = r; }", route)
    view = route.split("/")[0]
    page.locator(f"#view-{view}:not([aria-busy])").first.wait_for()
    page.locator(".view:visible .skeleton").first.wait_for(state="hidden")
    settle(page)


def keyboard(page, note) -> None:
    page.locator("body").click(position={"x": 1, "y": 1})
    for _ in range(40):
        page.keyboard.press("Tab")
        at = page.evaluate(FOCUS)
        if at is None:
            break
        if not at["shown"]:
            note("focus", (at["tag"], at["name"]))


def main(modes=("pro", "simple"), themes=("light", "dark")) -> int:
    assert {*modes} <= {"pro", "simple"} and {*themes} <= {"light", "dark"}, "use: [simple|pro] [light|dark]"
    OUT.mkdir(parents=True, exist_ok=True)
    found: dict = defaultdict(lambda: defaultdict(set))
    with tempfile.TemporaryDirectory(dir=BASE / ".cache", ignore_cleanup_errors=True) as tmp, sync_playwright() as pw, running(Path(tmp)) as url:
        edge = pw.chromium.launch(channel="msedge", headless=True)
        page = edge.new_page(viewport={"width": 1440, "height": 900})
        errors = watch(page, url)
        seed_full(Path(tmp), page.request, url)
        for mode in modes:
            page.goto(url + "#videos")
            page.evaluate("m => FW.uxMode.set(m)", mode)
            for name in themes:
                theme(page, name)
                for w, h in SIZES:
                    page.set_viewport_size({"width": w, "height": h})
                    for route in PAGES:
                        where = f"{mode} {name} {w}x{h}"

                        def note(kind, what, route=route, where=where):
                            found[kind][(route, json.dumps(what, ensure_ascii=False))].add(where)

                        try:
                            visit(page, route)
                        except Error as err:
                            note("load", str(err).splitlines()[0])
                            continue
                        for item in page.evaluate(OVERFLOW):
                            note("overflow", item[:2])
                        for item in page.evaluate(CONTRAST):
                            note("contrast", item)
                        for item in page.evaluate(NAMELESS):
                            note("nameless", item)
                        for item in page.evaluate(SMALL):
                            note("small", item)
                        if raw := FORBIDDEN.search(page.evaluate(TEXT)):
                            note("raw", raw.group())
                        if w == 1440 and name == "light":
                            keyboard(page, note)
                        if w in (1440, 390):
                            page.screenshot(path=OUT / f"{mode}_{name}_{w}_{route.replace('/', '_')}.png")
                print(mode, name, "looked at", len(SIZES) * len(PAGES), "pages", flush=True)
        for err in errors:
            found["console"][("", str(err))].add("")
        edge.close()
    report = {kind: [{"page": k[0], "what": k[1], "where": sorted(v)} for k, v in items.items()] for kind, items in found.items()}
    (OUT / f"findings_{'_'.join((*modes, *themes))}.json").write_text(json.dumps(report, ensure_ascii=False, indent=1), encoding="utf-8")
    print({kind: len(items) for kind, items in report.items()} or "no findings")
    return 1 if report else 0


if __name__ == "__main__":
    sys.exit(main(*((part,) for part in sys.argv[1:3])))
