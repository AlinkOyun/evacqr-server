// Чистые функции геометрии плана. Без DOM, поэтому покрыты тестами (web/tests).
//
// Система координат плана — единицы SVG, начало в левом верхнем углу (0,0), размер W×H.
// Состояние камеры: view = { cx, cy, scale }, где (cx, cy) — точка плана в центре
// контейнера, scale — пикселей на единицу плана. size = { w, h } — размер контейнера в px.

export const clamp = (v, lo, hi) => Math.min(hi, Math.max(lo, v));

/** Пиксель контейнера -> координата плана. */
export function screenToPlan(px, py, size, view) {
  return { x: view.cx + (px - size.w / 2) / view.scale, y: view.cy + (py - size.h / 2) / view.scale };
}

/** Координата плана -> пиксель контейнера. */
export function planToScreen(x, y, size, view) {
  return { px: (x - view.cx) * view.scale + size.w / 2, py: (y - view.cy) * view.scale + size.h / 2 };
}

/** Вид, при котором весь план помещается в контейнер. */
export function fitView(size, W, H, margin = 0.94) {
  const scale = Math.min(size.w / W, size.h / H) * margin;
  return { cx: W / 2, cy: H / 2, scale };
}

export function scaleLimits(size, W, H) {
  const fit = Math.min(size.w / W, size.h / H);
  return { min: fit * 0.5, max: fit * 40 };
}

/** Масштабирование с неподвижной точкой под курсором/пальцами (px, py). */
export function zoomAt(view, factor, px, py, size, limits) {
  const scale = clamp(view.scale * factor, limits.min, limits.max);
  const p = screenToPlan(px, py, size, view);
  return { scale, cx: p.x - (px - size.w / 2) / scale, cy: p.y - (py - size.h / 2) / scale };
}

/** Сдвиг на (dx, dy) пикселей. */
export function panBy(view, dx, dy) {
  return { ...view, cx: view.cx - dx / view.scale, cy: view.cy - dy / view.scale };
}

/** Не даёт увести план совсем за экран: центр камеры остаётся внутри плана. */
export function clampView(view, W, H) {
  return { ...view, cx: clamp(view.cx, 0, W), cy: clamp(view.cy, 0, H) };
}

/** Ограничивает точку границами плана. */
export function clampToPlan(x, y, W, H) {
  return { x: clamp(x, 0, W), y: clamp(y, 0, H) };
}

/** viewBox для <svg>, соответствующий камере. */
export function viewBoxOf(size, view) {
  const w = size.w / view.scale;
  const h = size.h / view.scale;
  return { x: view.cx - w / 2, y: view.cy - h / 2, w, h };
}

/** Координата для показа (до 1 знака). */
export function formatCoord(v) {
  return (Math.round(v * 10) / 10).toString();
}

/** Азимут от точки (x0,y0) к (x1,y1) в градусах по часовой стрелке от «вверх» плана, [0, 360). */
export function bearing(x0, y0, x1, y1) {
  const deg = (Math.atan2(x1 - x0, -(y1 - y0)) * 180) / Math.PI;
  return ((deg % 360) + 360) % 360;
}

/** SVG-путь сектора обзора камеры: центр (x,y), направление dir°, угол fov°, радиус r. */
export function conePath(x, y, dir, fov, r) {
  const f = (v) => Math.round(v * 1000) / 1000;
  if (fov >= 360) {
    return `M ${f(x - r)} ${f(y)} A ${r} ${r} 0 1 1 ${f(x + r)} ${f(y)} A ${r} ${r} 0 1 1 ${f(x - r)} ${f(y)} Z`;
  }
  const pt = (deg) => {
    const a = (deg * Math.PI) / 180;
    return [f(x + r * Math.sin(a)), f(y - r * Math.cos(a))];
  };
  const [x1, y1] = pt(dir - fov / 2);
  const [x2, y2] = pt(dir + fov / 2);
  return `M ${f(x)} ${f(y)} L ${x1} ${y1} A ${r} ${r} 0 ${fov > 180 ? 1 : 0} 1 ${x2} ${y2} Z`;
}
