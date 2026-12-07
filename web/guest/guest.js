// Гостевой просмотр планов (только чтение).
import { api, ApiError } from '/shared/api.js';
import { PlanViewer, svgEl } from '/shared/viewer.js';

const $ = (id) => document.getElementById(id);
const viewer = new PlanViewer($('viewer'));

const state = {
  buildings: [],
  building: null,
  floors: [],
  floorId: null,
  origin: null, // { floorId, point } — откуда гость отсканировал QR; на другие этажи не переносится
};

const route = { on: false, timer: null, data: null, sig: null, changedAt: null, error: false, layer: null, exitMarker: null };

const QR_PATH = /^\/building\/(\d+)\/floor\/(\d+)\/point\/([^/]+)\/?$/;

function el(tag, props = {}, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(props)) {
    if (k === 'class') e.className = v; else e.setAttribute(k, v);
  }
  e.append(...kids.filter((k) => k != null));
  return e;
}

function showMessage(text, actionLabel, action) {
  const box = $('message');
  box.replaceChildren(el('p', {}, text));
  if (actionLabel) {
    const b = el('button', { type: 'button' }, actionLabel);
    b.addEventListener('click', action);
    box.append(b);
  }
  box.hidden = false;
}
const hideMessage = () => { $('message').hidden = true; };

function floorLabel(f) { return f.name ? f.name : `Этаж ${f.number}`; }

function youAreHere() {
  const g = svgEl('g', { class: 'you-here' });
  const tag = svgEl('g', { transform: 'translate(0 -30)' });
  const label = svgEl('text', { class: 'you-text', y: 5 });
  label.textContent = 'Вы здесь';
  tag.append(
    svgEl('rect', { class: 'you-tag', x: -44, y: -14, width: 88, height: 28, rx: 6 }),
    svgEl('path', { class: 'you-pointer', d: 'M-7 13 L0 21 L7 13 Z' }),
    label,
  );
  g.append(svgEl('circle', { class: 'you-ring', r: 16 }), svgEl('circle', { class: 'you-dot', r: 9 }), tag);
  return g;
}

function routeFloorIds() {
  return new Set(route.on && route.data && route.data.found ? route.data.segments.map((s) => s.floor_id) : []);
}

function renderFloors() {
  const nav = $('floors');
  const onRoute = routeFloorIds();
  nav.replaceChildren(...state.floors.map((f) => {
    const b = el('button', { type: 'button', 'aria-label': `${floorLabel(f)}${state.origin?.floorId === f.id ? ', здесь вы находитесь' : ''}${onRoute.has(f.id) ? ', на этаже есть маршрут' : ''}` }, floorLabel(f));
    if (f.id === state.floorId) b.setAttribute('aria-current', 'true');
    if (state.origin?.floorId === f.id) b.classList.add('has-origin');
    if (onRoute.has(f.id)) b.classList.add('has-route');
    b.addEventListener('click', () => selectFloor(f.id));
    return b;
  }));
  const active = nav.querySelector('[aria-current="true"]');
  if (active) active.scrollIntoView({ inline: 'center', block: 'nearest' });
}

function selectFloor(id) {
  const floor = state.floors.find((f) => f.id === id);
  if (!floor) return;
  state.floorId = id;
  renderFloors();
  viewer.clear();
  if (!floor.has_plan) {
    showMessage('План этого этажа ещё не загружен.');
    return;
  }
  hideMessage();
  viewer.load(`/api/floors/${floor.id}/plan?v=${floor.plan_version}`, floor.plan_width, floor.plan_height);
  // Маркер показываем только на этаже, где гость отсканировал код.
  if (state.origin && state.origin.floorId === id) {
    viewer.addMarker(youAreHere(), state.origin.point.x, state.origin.point.y);
  }
  drawRoute();
}

// ---------- демонстрационный маршрут ----------

function exitMarkerNode() {
  const g = svgEl('g');
  const t = svgEl('text', { class: 'exit-text', y: 5 });
  t.textContent = 'Выход';
  g.append(svgEl('circle', { class: 'exit-dot', r: 9 }), svgEl('g', { transform: 'translate(0 -28)' }));
  g.lastChild.append(svgEl('rect', { class: 'exit-tag', x: -32, y: -14, width: 64, height: 28, rx: 6 }), t);
  return g;
}

function drawRoute() {
  if (route.layer) { route.layer.remove(); route.layer = null; }
  if (route.exitMarker) { viewer.removeMarker(route.exitMarker); route.exitMarker = null; }
  const d = route.data;
  if (!route.on || !d || !d.found) return;
  const seg = d.segments.find((s) => s.floor_id === state.floorId);
  if (seg && seg.points.length > 1) {
    const pts = seg.points.map((p) => p.join(',')).join(' ');
    const g = svgEl('g');
    g.append(svgEl('polyline', { class: 'route-casing', points: pts }), svgEl('polyline', { class: 'route-line', points: pts }));
    viewer.overlay.prepend(g);
    route.layer = g;
  }
  if (d.exit && d.exit.floor_id === state.floorId) {
    const last = d.segments[d.segments.length - 1];
    const p = last.points[last.points.length - 1];
    route.exitMarker = viewer.addMarker(exitMarkerNode(), p[0], p[1]);
  }
}

function renderRoutePanel() {
  const box = $('route-panel');
  $('route-btn').hidden = !state.origin || route.on;
  box.hidden = !route.on;
  if (!route.on) return;
  const d = route.data;
  const close = el('button', { class: 'route-close', type: 'button', 'aria-label': 'Скрыть маршрут' }, '×');
  close.addEventListener('click', stopRoute);
  const parts = [el('div', { class: 'route-head' }, el('strong', {}, 'Маршрут к выходу'), el('span', { class: 'demo-badge' }, 'ДЕМО'), close)];
  if (route.error) parts.push(el('p', { class: 'route-warn' }, 'Нет связи с сервером. Показанный маршрут может быть устаревшим.'));
  if (!d) {
    parts.push(el('p', {}, 'Рассчитываем маршрут…'));
  } else if (!d.found) {
    parts.push(el('p', { class: 'route-none' }, d.message));
  } else {
    const where = d.exit && d.exit.name ? `, выход «${d.exit.name}»` : '';
    parts.push(el('p', {}, `До выхода примерно ${Math.round(d.length)} условных единиц плана${where}.`));
    if (d.segments.length > 1) {
      parts.push(el('p', {}, `Маршрут проходит по этажам: ${d.segments.map((s) => s.floor_number).join(' → ')}. Переключайте этажи, чтобы видеть продолжение.`));
    }
    if (route.changedAt) parts.push(el('p', { class: 'route-changed' }, `Маршрут изменился в ${route.changedAt.toLocaleTimeString('ru-RU')}. Данные обновляются автоматически.`));
  }
  parts.push(el('p', { class: 'route-note' }, d ? d.label : 'Демонстрационный маршрут не является подтверждённым маршрутом эвакуации.'));
  box.replaceChildren(...parts);
}

async function fetchRoute() {
  if (!route.on || !state.origin || document.hidden) return;
  try {
    const d = await api('POST', '/api/routes/calculate', { qr_token: state.origin.point.token });
    const sig = JSON.stringify([d.found, d.segments]);
    if (route.sig !== null && route.sig !== sig) route.changedAt = new Date();
    route.sig = sig; route.data = d; route.error = false;
  } catch {
    route.error = true;
  }
  if (!route.on) return;
  drawRoute(); renderFloors(); renderRoutePanel();
}

function startRoute() {
  route.on = true; route.data = null; route.sig = null; route.changedAt = null; route.error = false;
  renderRoutePanel();
  fetchRoute();
  route.timer = setInterval(fetchRoute, 3000);
}

function stopRoute() {
  route.on = false;
  clearInterval(route.timer);
  drawRoute(); renderFloors(); renderRoutePanel();
}

async function openBuilding(building, preferredFloorId) {
  state.building = building;
  $('building-name').textContent = building.name;
  document.title = `${building.name} — план эвакуации`;
  $('picker').hidden = true;
  try {
    state.floors = await api('GET', `/api/buildings/${building.id}/floors`);
  } catch (e) {
    showMessage(e.message, 'Повторить', () => openBuilding(building, preferredFloorId));
    return;
  }
  if (state.floors.length === 0) {
    $('floors').replaceChildren();
    viewer.clear();
    showMessage('Для этого здания ещё нет этажей.');
    return;
  }
  const initial = state.floors.find((f) => f.id === preferredFloorId) || state.floors[0];
  selectFloor(initial.id);
}

function showPicker() {
  const list = $('picker-list');
  list.replaceChildren(...state.buildings.map((b) => {
    const btn = el('button', { type: 'button' }, el('strong', {}, b.name), el('span', {}, b.address || ''));
    btn.addEventListener('click', () => { state.origin = null; if (route.on) stopRoute(); openBuilding(b); renderRoutePanel(); });
    return el('li', {}, btn);
  }));
  $('picker').hidden = false;
}

$('zoom-in').addEventListener('click', () => viewer.zoomBy(1.5));
$('zoom-out').addEventListener('click', () => viewer.zoomBy(1 / 1.5));
$('zoom-fit').addEventListener('click', () => viewer.reset());
$('change-building').addEventListener('click', showPicker);
$('route-btn').addEventListener('click', startRoute);

async function init() {
  try {
    state.buildings = await api('GET', '/api/buildings');
  } catch (e) {
    showMessage(e.message, 'Повторить', init);
    return;
  }
  $('change-building').hidden = state.buildings.length < 2;

  const m = location.pathname.match(QR_PATH);
  if (m) {
    try {
      const r = await api('GET', `/api/qr/${encodeURIComponent(m[3])}`);
      state.origin = { floorId: r.floor.id, point: r.point };
      await openBuilding(r.building, r.floor.id);
      renderRoutePanel();
      return;
    } catch (e) {
      if (e instanceof ApiError && e.status === 404) {
        showMessage('Этот QR-код не найден или отключён. Выберите здание и этаж вручную.', 'Выбрать здание', () => { hideMessage(); startManual(); });
        return;
      }
      showMessage(e.message, 'Повторить', init);
      return;
    }
  }
  startManual();
}

function startManual() {
  if (state.buildings.length === 0) {
    showMessage('Планы эвакуации пока не опубликованы.');
  } else if (state.buildings.length === 1) {
    openBuilding(state.buildings[0]);
  } else {
    showPicker();
  }
}

init();
