// Интерактивная область плана: масштабирование и перемещение (мышь, колесо, касания).
// План (SVG или растровое изображение) — это <image> внутри <svg>; поверх него отдельный слой для маркеров.
// Скрипты внутри SVG, подключённого через <image>, не исполняются.
import { fitView, scaleLimits, zoomAt, panBy, clampView, screenToPlan, viewBoxOf } from './geometry.js';

const NS = 'http://www.w3.org/2000/svg';
export function svgEl(name, attrs = {}) {
  const e = document.createElementNS(NS, name);
  for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, v);
  return e;
}

const TAP_SLOP = 6; // px: меньше — это касание, больше — перетаскивание

export class PlanViewer {
  constructor(container) {
    this.container = container;
    this.W = 1; this.H = 1;
    this.view = { cx: 0.5, cy: 0.5, scale: 1 };
    this.touched = false;
    this.markers = new Set();
    this.tapHandlers = [];
    this.pointers = new Map();
    this.gesture = null;

    this.svg = svgEl('svg', { class: 'plan-svg', role: 'img', 'aria-label': 'План этажа' });
    this.planLayer = svgEl('g');
    this.overlay = svgEl('g', { class: 'plan-overlay' });
    this.svg.append(this.planLayer, this.overlay);
    container.append(this.svg);

    this.svg.addEventListener('wheel', (e) => this.onWheel(e), { passive: false });
    this.svg.addEventListener('pointerdown', (e) => this.onDown(e));
    this.svg.addEventListener('pointermove', (e) => this.onMove(e));
    this.svg.addEventListener('pointerup', (e) => this.onUp(e));
    this.svg.addEventListener('pointercancel', (e) => this.onCancel(e));
    new ResizeObserver(() => this.onResize()).observe(container);
  }

  get size() {
    const r = this.container.getBoundingClientRect();
    return { w: Math.max(1, r.width), h: Math.max(1, r.height) };
  }

  /** Загружает план: url изображения и размеры его системы координат (для растра — пиксели). */
  load(url, W, H) {
    this.W = W; this.H = H;
    this.planLayer.replaceChildren(svgEl('image', {
      href: url, x: 0, y: 0, width: W, height: H, preserveAspectRatio: 'xMidYMid meet',
    }));
    this.reset();
  }

  clear() {
    this.planLayer.replaceChildren();
    this.clearMarkers();
  }

  reset() {
    this.touched = false;
    this.view = fitView(this.size, this.W, this.H);
    this.apply();
  }

  /** Добавляет маркер. Размер маркера постоянен в пикселях при любом масштабе. */
  addMarker(node, x, y) {
    node.setAttribute('data-marker', '');
    const m = { node, x, y };
    this.markers.add(m);
    this.overlay.append(node);
    this.placeMarker(m);
    return m;
  }

  moveMarker(m, x, y) { m.x = x; m.y = y; this.placeMarker(m); }

  removeMarker(m) { m.node.remove(); this.markers.delete(m); }

  clearMarkers() { this.overlay.replaceChildren(); this.markers.clear(); }

  placeMarker(m) {
    m.node.setAttribute('transform', `translate(${m.x} ${m.y}) scale(${1 / this.view.scale})`);
  }

  onTap(handler) { this.tapHandlers.push(handler); }

  /** Координаты клика/касания в системе плана. */
  clientToPlan(clientX, clientY) {
    const r = this.container.getBoundingClientRect();
    return screenToPlan(clientX - r.left, clientY - r.top, this.size, this.view);
  }

  zoomBy(factor, px, py) {
    const size = this.size;
    const lim = scaleLimits(size, this.W, this.H);
    this.view = clampView(zoomAt(this.view, factor, px ?? size.w / 2, py ?? size.h / 2, size, lim), this.W, this.H);
    this.touched = true;
    this.apply();
  }

  apply() {
    const vb = viewBoxOf(this.size, this.view);
    this.svg.setAttribute('viewBox', `${vb.x} ${vb.y} ${vb.w} ${vb.h}`);
    for (const m of this.markers) this.placeMarker(m);
    this.container.dispatchEvent(new CustomEvent('viewchange', { detail: this.view }));
  }

  onResize() {
    if (!this.touched) this.reset(); else this.apply();
  }

  onWheel(e) {
    e.preventDefault();
    const r = this.container.getBoundingClientRect();
    this.zoomBy(Math.exp(-e.deltaY * (e.ctrlKey ? 0.01 : 0.0015)), e.clientX - r.left, e.clientY - r.top);
  }

  onDown(e) {
    if (e.button !== undefined && e.button > 0) return;
    if (e.target.closest && e.target.closest('[data-marker][data-draggable]')) return; // маркер двигает редактор
    this.svg.setPointerCapture(e.pointerId);
    this.pointers.set(e.pointerId, { x: e.clientX, y: e.clientY });
    this.gesture = this.pointers.size === 1
      ? { type: 'pan', startX: e.clientX, startY: e.clientY, moved: false, target: e.target }
      : { type: 'pinch', dist: this.pinchDist(), mid: this.pinchMid() };
  }

  onMove(e) {
    const p = this.pointers.get(e.pointerId);
    if (!p || !this.gesture) return;
    const prev = { ...p };
    p.x = e.clientX; p.y = e.clientY;
    const r = this.container.getBoundingClientRect();

    if (this.gesture.type === 'pan' && this.pointers.size === 1) {
      if (!this.gesture.moved && Math.hypot(e.clientX - this.gesture.startX, e.clientY - this.gesture.startY) > TAP_SLOP) {
        this.gesture.moved = true;
        this.container.classList.add('is-panning');
      }
      if (this.gesture.moved) {
        this.view = clampView(panBy(this.view, e.clientX - prev.x, e.clientY - prev.y), this.W, this.H);
        this.touched = true;
        this.apply();
      }
    } else if (this.pointers.size >= 2) {
      const dist = this.pinchDist();
      const mid = this.pinchMid();
      const size = this.size;
      const lim = scaleLimits(size, this.W, this.H);
      let v = panBy(this.view, mid.x - this.gesture.mid.x, mid.y - this.gesture.mid.y);
      v = zoomAt(v, dist / (this.gesture.dist || dist), mid.x - r.left, mid.y - r.top, size, lim);
      this.view = clampView(v, this.W, this.H);
      this.gesture = { type: 'pinch', dist, mid };
      this.touched = true;
      this.apply();
    }
  }

  onUp(e) {
    const g = this.gesture;
    this.pointers.delete(e.pointerId);
    if (g && g.type === 'pan' && !g.moved && this.pointers.size === 0) {
      const pt = this.clientToPlan(e.clientX, e.clientY);
      for (const h of this.tapHandlers) h(pt, e, g.target); // target — элемент под пальцем в момент нажатия
    }
    if (this.pointers.size === 0) { this.gesture = null; this.container.classList.remove('is-panning'); }
    else if (this.pointers.size === 1) {
      const [only] = this.pointers.values();
      this.gesture = { type: 'pan', startX: only.x, startY: only.y, moved: true };
    }
  }

  onCancel(e) {
    this.pointers.delete(e.pointerId);
    if (this.pointers.size === 0) { this.gesture = null; this.container.classList.remove('is-panning'); }
  }

  pinchDist() {
    const [a, b] = [...this.pointers.values()];
    return Math.hypot(a.x - b.x, a.y - b.y);
  }

  pinchMid() {
    const [a, b] = [...this.pointers.values()];
    return { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 };
  }
}
