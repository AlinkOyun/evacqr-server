import test from 'node:test';
import assert from 'node:assert/strict';
import {
  screenToPlan, planToScreen, fitView, zoomAt, panBy, clampView, clampToPlan, scaleLimits, viewBoxOf, formatCoord, bearing, conePath,
} from '../shared/geometry.js';

const near = (a, b, eps = 1e-9) => assert.ok(Math.abs(a - b) < eps, `${a} !== ${b}`);
const W = 1200, H = 800;

test('screenToPlan и planToScreen взаимно обратны', () => {
  for (const size of [{ w: 390, h: 700 }, { w: 1440, h: 900 }, { w: 320, h: 480 }]) {
    const view = { cx: 431.5, cy: 212.25, scale: 1.7 };
    for (const [x, y] of [[0, 0], [W, H], [600, 400], [13.3, 777.7]]) {
      const s = planToScreen(x, y, size, view);
      const p = screenToPlan(s.px, s.py, size, view);
      near(p.x, x); near(p.y, y);
    }
  }
});

test('центр контейнера соответствует (cx, cy)', () => {
  const size = { w: 500, h: 300 };
  const p = screenToPlan(250, 150, size, { cx: 10, cy: 20, scale: 3 });
  near(p.x, 10); near(p.y, 20);
});

test('fitView вмещает весь план в контейнер любого размера', () => {
  for (const size of [{ w: 390, h: 700 }, { w: 1440, h: 900 }, { w: 200, h: 900 }]) {
    const v = fitView(size, W, H);
    const tl = planToScreen(0, 0, size, v), br = planToScreen(W, H, size, v);
    assert.ok(tl.px >= 0 && tl.py >= 0 && br.px <= size.w && br.py <= size.h, 'план выходит за контейнер');
  }
});

test('позиция маркера относительно плана не зависит от размера окна и масштаба', () => {
  // Клик в окне A -> координата плана -> показ в окне B и при другом zoom.
  const sizeA = { w: 1280, h: 720 }, viewA = fitView(sizeA, W, H);
  const clickA = planToScreen(300, 250, sizeA, viewA);
  const saved = screenToPlan(clickA.px, clickA.py, sizeA, viewA);
  near(saved.x, 300); near(saved.y, 250);

  const fraction = (size, view) => {
    const o = planToScreen(0, 0, size, view), e = planToScreen(W, H, size, view), m = planToScreen(saved.x, saved.y, size, view);
    return { fx: (m.px - o.px) / (e.px - o.px), fy: (m.py - o.py) / (e.py - o.py) };
  };
  const fa = fraction(sizeA, viewA);
  for (const size of [{ w: 375, h: 667 }, { w: 1920, h: 1080 }]) {
    for (const zoom of [1, 2.5, 8]) {
      const v = { ...fitView(size, W, H), scale: fitView(size, W, H).scale * zoom };
      const f = fraction(size, v);
      near(f.fx, fa.fx); near(f.fy, fa.fy);
      near(f.fx, 300 / W, 1e-9); // 0.25
    }
  }
});

test('zoomAt оставляет точку под курсором неподвижной', () => {
  const size = { w: 800, h: 600 }, view = { cx: 600, cy: 400, scale: 0.6 };
  const lim = scaleLimits(size, W, H);
  const before = screenToPlan(123, 456, size, view);
  for (const f of [1.5, 0.7, 3]) {
    const v = zoomAt(view, f, 123, 456, size, lim);
    const after = screenToPlan(123, 456, size, v);
    near(after.x, before.x, 1e-6); near(after.y, before.y, 1e-6);
  }
});

test('zoomAt уважает пределы масштаба', () => {
  const size = { w: 800, h: 600 }, lim = scaleLimits(size, W, H);
  const v = { cx: 600, cy: 400, scale: lim.max };
  assert.equal(zoomAt(v, 10, 400, 300, size, lim).scale, lim.max);
  assert.equal(zoomAt({ ...v, scale: lim.min }, 0.01, 400, 300, size, lim).scale, lim.min);
});

test('panBy сдвигает содержимое вместе с пальцем', () => {
  const size = { w: 800, h: 600 }, view = { cx: 600, cy: 400, scale: 2 };
  const p0 = screenToPlan(100, 100, size, view);
  const v = panBy(view, 50, -30);
  const s = planToScreen(p0.x, p0.y, size, v);
  near(s.px, 150); near(s.py, 70);
});

test('clampView и clampToPlan удерживают значения внутри плана', () => {
  const v = clampView({ cx: -500, cy: 9999, scale: 1 }, W, H);
  assert.equal(v.cx, 0); assert.equal(v.cy, H);
  assert.deepEqual(clampToPlan(-5, H + 10, W, H), { x: 0, y: H });
  assert.deepEqual(clampToPlan(10.5, 20.5, W, H), { x: 10.5, y: 20.5 });
});

test('viewBoxOf согласован с камерой', () => {
  const size = { w: 400, h: 200 }, view = { cx: 100, cy: 50, scale: 2 };
  assert.deepEqual(viewBoxOf(size, view), { x: 0, y: 0, w: 200, h: 100 });
});

test('formatCoord округляет до одного знака', () => {
  assert.equal(formatCoord(12.3456), '12.3');
  assert.equal(formatCoord(5), '5');
});

test('bearing: стороны света относительно плана (0° — вверх, по часовой)', () => {
  near(bearing(0, 0, 0, -10), 0);
  near(bearing(0, 0, 10, 0), 90);
  near(bearing(0, 0, 0, 10), 180);
  near(bearing(0, 0, -10, 0), 270);
  near(bearing(5, 5, 15, -5), 45);
});

test('conePath: сектор начинается в центре, края лежат на радиусе под нужными углами', () => {
  const nums = (s) => s.match(/-?\d+(\.\d+)?/g).map(Number);
  const [mx, my, x1, y1, , , , large, sweep, x2, y2] = nums(conePath(100, 100, 0, 90, 10));
  assert.deepEqual([mx, my], [100, 100]);
  near(x1, 100 - 10 * Math.SQRT1_2, 1e-2); near(y1, 100 - 10 * Math.SQRT1_2, 1e-2);
  near(x2, 100 + 10 * Math.SQRT1_2, 1e-2); near(y2, 100 - 10 * Math.SQRT1_2, 1e-2);
  assert.equal(large, 0); assert.equal(sweep, 1);
  assert.match(conePath(0, 0, 0, 270, 5), / 0 1 1 /); // угол больше 180° — большая дуга
  assert.match(conePath(0, 0, 0, 360, 5), /^M -5 0 A/); // полный круг
});
