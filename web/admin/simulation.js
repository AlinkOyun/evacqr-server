// Интерфейс управления симуляцией: выбор очага, параметры, запуск/пауза/остановка/сброс,
// наблюдение за распространением, состоянием датчиков и демонстрационным маршрутом.
import { api } from '/shared/api.js';
import { PlanViewer, svgEl } from '/shared/viewer.js';
import { formatCoord } from '/shared/geometry.js';
import { h, toast } from '/admin/ui.js';

const STATUS = { idle: 'Не запущена', running: 'Идёт', paused: 'На паузе', stopped: 'Остановлена' };
const STATE_RU = { normal: 'норма', warning: 'предупреждение', alarm: 'тревога', fault: 'неисправность' };
const round1 = (v) => Math.round(v * 10) / 10;
const mmss = (sec) => `${String(Math.floor(sec / 60)).padStart(2, '0')}:${String(Math.floor(sec % 60)).padStart(2, '0')}`;

export async function mountSimulation(host, { buildings, buildingId, floors, floor, onBuilding, onFloor, run }) {
  let timer = null;
  let last = null;            // последнее состояние, пришедшее с сервера
  let ignition = null;        // выбранная точка очага {x, y}
  let routeData = null;       // последний рассчитанный демонстрационный маршрут
  let qrPoints = [];
  let graph = { nodes: [], edges: [], hazards: [] };
  const dynMarkers = [];

  // ----- элементы управления -----
  const buildingSel = h('select', { class: 'select', 'aria-label': 'Здание' },
    ...buildings.map((b) => h('option', { value: b.id, selected: b.id === buildingId }, b.name)));
  const floorSel = h('select', { class: 'select', 'aria-label': 'Этаж' },
    ...floors.map((f) => h('option', { value: f.id, selected: floor && f.id === floor.id }, `${f.number}${f.name ? ' · ' + f.name : ''}`)));
  buildingSel.addEventListener('change', () => onBuilding(Number(buildingSel.value)));
  floorSel.addEventListener('change', () => onFloor(Number(floorSel.value)));

  const slider = (id, label, min, max, step, value, fmt) => {
    const out = h('output', { for: id }, fmt(value));
    const input = h('input', { id, type: 'range', min, max, step, value });
    input.addEventListener('input', () => { out.textContent = fmt(Number(input.value)); });
    return { input, row: h('div', { class: 'field' }, h('label', { for: id }, label, ' ', out), input) };
  };
  const intensity = slider('sim-int', 'Интенсивность очага', 0.2, 3, 0.1, 1, (v) => `×${v.toFixed(1)}`);
  const vent = slider('sim-vent', 'Вентиляция', 0, 1, 0.05, 0, (v) => `${Math.round(v * 100)}%`);
  const speed = slider('sim-speed', 'Скорость времени', 1, 30, 1, 5, (v) => `×${v}`);

  const status = h('strong', { id: 'sim-status' }, STATUS.idle);
  const clock = h('span', { id: 'sim-clock' }, '00:00');
  const counts = h('span', {}, '—');
  const ignitionInfo = h('p', { class: 'note', id: 'sim-ign' }, 'Щёлкните по плану, чтобы выбрать место возгорания.');

  const startBtn = h('button', { class: 'btn btn-primary', type: 'button', id: 'sim-start', onclick: () => start() }, 'Запустить');
  const pauseBtn = h('button', { class: 'btn', type: 'button', id: 'sim-pause', onclick: () => control(last && last.status === 'paused' ? 'resume' : 'pause') }, 'Пауза');
  const stopBtn = h('button', { class: 'btn', type: 'button', id: 'sim-stop', onclick: () => control('stop') }, 'Остановить');
  const resetBtn = h('button', { class: 'btn btn-danger', type: 'button', id: 'sim-reset', onclick: () => control('reset') }, 'Сбросить');

  const qrSel = h('select', { class: 'select', id: 'sim-qr', 'aria-label': 'QR-точка' }, h('option', { value: '' }, 'Не показывать маршрут'));
  qrSel.addEventListener('change', () => { routeData = null; refreshRoute().then(() => draw()); });
  const routeInfo = h('div', { id: 'sim-route-info' });
  const events = h('ol', { class: 'events', id: 'sim-events' });
  const stage = h('div', { class: 'editor-stage' });
  const viewerBox = h('div', { class: 'viewer', tabindex: '-1' });
  stage.append(viewerBox);
  const panel = h('aside', { class: 'panel', 'aria-label': 'Управление симуляцией' },
    h('h2', {}, 'Симуляция пожара'),
    h('p', { class: 'note' }, 'Модель условная: огонь, дым и температура распространяются по графу здания. Датчики получают показания через тот же приём, что и реальные устройства.'),
    intensity.row, vent.row, speed.row, ignitionInfo,
    h('div', { class: 'dlg-actions sim-actions' }, startBtn, pauseBtn, stopBtn, resetBtn),
    h('p', {}, 'Состояние: ', status, ' · время ', clock, ' · ', counts),
    h('h3', {}, 'Демонстрационный маршрут от QR-точки'),
    h('div', { class: 'field' }, qrSel), routeInfo,
    h('h3', {}, 'События'), events);

  host.replaceChildren(h('div', { class: 'editor-page' },
    h('h1', {}, 'Симуляция'),
    h('div', { class: 'editor-bar' }, buildingSel, floorSel),
    h('div', { class: 'editor' }, stage, panel)));

  updateButtons(); // начальное состояние кнопок до первого ответа сервера

  if (!floor) {
    stage.replaceChildren(h('div', { class: 'empty' }, h('p', {}, 'В этом здании нет этажей.')));
    panel.hidden = true;
    return { dirtyCount: () => 0, dispose() {} };
  }
  if (!floor.has_plan) {
    stage.replaceChildren(h('div', { class: 'empty' }, h('p', {}, 'У этого этажа ещё нет плана.'), h('a', { class: 'btn btn-primary', href: '#/plans' }, 'Загрузить план')));
    panel.hidden = true;
    return { dirtyCount: () => 0, dispose() {} };
  }

  const viewer = new PlanViewer(viewerBox);
  viewer.load(`/api/floors/${floor.id}/plan?v=${floor.plan_version}`, floor.plan_width, floor.plan_height);

  // слои геометрии под маркерами
  const gHazard = svgEl('g'), gSim = svgEl('g'), gSensorZone = svgEl('g'), gEdge = svgEl('g'), gRoute = svgEl('g');
  for (const g of [gRoute, gEdge, gSensorZone, gSim, gHazard]) viewer.overlay.prepend(g);

  const isActive = () => last && (last.status === 'running' || last.status === 'paused');

  viewer.onTap((pt) => {
    if (isActive()) return;
    ignition = { x: round1(pt.x), y: round1(pt.y) };
    ignitionInfo.textContent = `Очаг: X ${formatCoord(ignition.x)}, Y ${formatCoord(ignition.y)} (будет привязан к ближайшему узлу графа).`;
    draw();
    updateButtons();
  });

  // ----- действия -----
  async function start() {
    if (!ignition) return;
    const res = await run(() => api('POST', '/api/simulation/start', {
      building_id: buildingId, floor_id: floor.id, x: ignition.x, y: ignition.y,
      intensity: Number(intensity.input.value), ventilation: Number(vent.input.value), speed: Number(speed.input.value),
    }));
    if (res) { toast('Симуляция запущена'); await poll(); }
  }

  async function control(op) {
    const res = await run(() => api('POST', `/api/simulation/${op}`));
    if (res) await poll();
  }

  function updateButtons() {
    const st = last ? last.status : 'idle';
    const active = st === 'running' || st === 'paused';
    const foreign = active && last.building_id !== buildingId;
    startBtn.disabled = active || !ignition;
    pauseBtn.disabled = !active || foreign;
    pauseBtn.textContent = st === 'paused' ? 'Продолжить' : 'Пауза';
    stopBtn.disabled = !active || foreign;
    resetBtn.disabled = st === 'idle';
    for (const s of [intensity.input, vent.input, speed.input]) s.disabled = active;
  }

  // ----- рисование -----
  function clearDynamic() {
    for (const m of dynMarkers) viewer.removeMarker(m);
    dynMarkers.length = 0;
  }

  const marker = (node, x, y) => dynMarkers.push(viewer.addMarker(node, x, y));

  function sensorNode(s) {
    const g = svgEl('g', { class: `sp sp-sensor st-${s.state}` });
    const title = svgEl('title');
    const vals = [s.last_temperature != null && `${s.last_temperature.toFixed(1)} °C`, s.last_smoke != null && `дым ${s.last_smoke.toFixed(1)}`,
      s.last_flame != null && `пламя ${s.last_flame.toFixed(2)}`].filter(Boolean).join(', ');
    title.textContent = `${s.name || 'Датчик #' + s.id}: ${STATE_RU[s.state]}${vals ? ' (' + vals + ')' : ''}`;
    g.append(title, svgEl('circle', { class: 'sp-pulse', r: 16 }), svgEl('circle', { class: 'sp-dot', r: 9 }), svgEl('circle', { class: 'sp-core', r: 3 }));
    return g;
  }

  function staticGraph() {
    const nodes = new Map(graph.nodes.map((n) => [n.id, n]));
    gEdge.replaceChildren(...graph.edges.filter((e) => !e.is_transition).map((e) => {
      const a = nodes.get(e.from_node_id), b = nodes.get(e.to_node_id);
      return a && b ? svgEl('line', { x1: a.x, y1: a.y, x2: b.x, y2: b.y, class: `edge edge-${e.state}` }) : null;
    }).filter(Boolean));
    gHazard.replaceChildren(...graph.hazards.map((z) => svgEl('polygon', {
      class: `hz hz-l${z.level}`, points: z.geometry.points.map((p) => p.join(',')).join(' '),
    })));
  }

  function draw() {
    clearDynamic();
    const st = last || { zones: [], sensors: [] };
    gSim.replaceChildren(...st.zones.map((z) => svgEl('circle', { class: `sim-zone sim-${z.kind} lv${z.level}`, cx: z.x, cy: z.y, r: z.radius })));
    gSensorZone.replaceChildren(...st.sensors.filter((s) => s.radius > 0).map((s) => svgEl('circle', { class: `zone zone-${s.state}`, cx: s.x, cy: s.y, r: s.radius })));
    for (const n of graph.nodes) {
      const g = svgEl('g', { class: `sp sp-node nt-${n.type}` });
      const t = svgEl('text', { class: 'sp-nt' });
      t.textContent = { exit: 'В', stairs: 'Л' }[n.type] || '';
      g.append(svgEl('circle', { class: 'sp-n', r: n.type === 'junction' ? 5 : 10 }), t);
      marker(g, n.x, n.y);
    }
    for (const s of st.sensors) marker(sensorNode(s), s.x, s.y);

    const origin = last && last.params && last.params.floor_id === floor.id ? { x: last.params.x, y: last.params.y } : ignition;
    if (origin) {
      const g = svgEl('g', { class: 'ign' });
      g.append(svgEl('circle', { class: 'ign-ring', r: 14 }), svgEl('circle', { class: 'ign-dot', r: 6 }));
      marker(g, origin.x, origin.y);
    }

    gRoute.replaceChildren();
    if (routeData && routeData.found) {
      const seg = routeData.segments.find((s) => s.floor_id === floor.id);
      if (seg && seg.points.length > 1) {
        const pts = seg.points.map((p) => p.join(',')).join(' ');
        gRoute.append(svgEl('polyline', { class: 'route-casing', points: pts }), svgEl('polyline', { class: 'route-line', points: pts }));
      }
      if (routeData.exit && routeData.exit.floor_id === floor.id) {
        const lastSeg = routeData.segments[routeData.segments.length - 1];
        const p = lastSeg.points[lastSeg.points.length - 1];
        const g = svgEl('g');
        g.append(svgEl('circle', { class: 'exit-dot', r: 9 }));
        marker(g, p[0], p[1]);
      }
    }
  }

  function renderEvents() {
    const names = new Map((last ? last.sensors : []).map((s) => [s.id, s.name || `Датчик #${s.id}`]));
    const text = (e) => {
      const d = e.detail || {};
      switch (e.kind) {
        case 'ignition': return 'Возгорание';
        case 'node_ignited': return `Загорелся узел #${d.node_id}`;
        case 'sensor_state': return `${names.get(d.sensor_id) || 'Датчик #' + d.sensor_id}: ${STATE_RU[d.from] || d.from} → ${STATE_RU[d.to] || d.to}`;
        case 'paused': return 'Пауза';
        case 'resumed': return 'Продолжение';
        case 'stopped': return 'Остановлена';
        default: return e.kind;
      }
    };
    const list = (last ? last.events : []).slice().reverse();
    events.replaceChildren(...(list.length ? list.map((e) => h('li', {}, h('span', { class: 'ev-time' }, mmss(e.sim_time)), text(e))) : [h('li', { class: 'note' }, 'Событий пока нет.')]));
  }

  function renderRouteInfo() {
    const d = routeData;
    if (!qrSel.value) { routeInfo.replaceChildren(h('p', { class: 'note' }, 'Выберите QR-точку, чтобы увидеть маршрут, который получит посетитель.')); return; }
    if (!d) { routeInfo.replaceChildren(h('p', { class: 'note' }, 'Расчёт…')); return; }
    routeInfo.replaceChildren(
      h('p', { class: d.found ? '' : 'route-none-admin' }, h('span', { class: 'demo-badge' }, 'ДЕМО'), ' ',
        d.found ? `Длина ≈ ${Math.round(d.length)}, стоимость ${d.cost}; исключено проходов: ${d.excluded_passages}, с надбавкой: ${d.penalized_passages}.` : d.message),
      h('p', { class: 'note' }, d.label));
  }

  // ----- опрос сервера -----
  async function refreshRoute() {
    if (!qrSel.value) { routeData = null; renderRouteInfo(); return; }
    try {
      routeData = await api('POST', '/api/routes/calculate', { qr_token: qrSel.value });
    } catch { routeData = null; }
    renderRouteInfo();
  }

  async function poll() {
    try {
      last = await api('GET', `/api/simulation/state?floor_id=${floor.id}`);
    } catch { return; }
    status.textContent = STATUS[last.status] || last.status;
    clock.textContent = mmss(last.time || 0);
    counts.textContent = last.status === 'idle' ? '—' : `загорелось узлов: ${last.ignited}`;
    if (isActive() && last.building_id !== buildingId) ignitionInfo.textContent = 'Симуляция идёт в другом здании. Остановите её, чтобы запустить новую.';
    await refreshRoute();
    renderEvents(); updateButtons(); draw();
  }

  // ----- начальная загрузка -----
  const objs = await run(() => api('GET', `/api/floors/${floor.id}/objects`));
  if (objs) graph = { nodes: objs.nodes, edges: objs.edges, hazards: objs.hazards };
  qrPoints = (await run(() => api('GET', `/api/floors/${floor.id}/qr-points`))) || [];
  qrSel.append(...qrPoints.map((q) => h('option', { value: q.token }, `${q.name || q.token} (${q.token})`)));
  staticGraph();
  renderRouteInfo();
  await poll();
  timer = setInterval(poll, 1000);

  return { dirtyCount: () => 0, dispose() { clearInterval(timer); } };
}
