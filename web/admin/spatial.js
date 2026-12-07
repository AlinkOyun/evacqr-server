// Пространственные объекты этажа: датчики, камеры, узлы и рёбра графа, опасные зоны.
// Каждый вид рисуется отдельным слоем поверх SVG-плана; координаты — в единицах плана.
// В отличие от QR-точек (сохраняются пакетом), эти объекты сохраняются сразу при действии.
import { api } from '/shared/api.js';
import { svgEl } from '/shared/viewer.js';
import { clampToPlan, formatCoord, bearing, conePath } from '/shared/geometry.js';
import { h, toast, confirmDialog, fmtDate } from '/admin/ui.js';

export const LABELS = {
  sensorType: { smoke: 'Дымовой', heat: 'Тепловой', flame: 'Пламени', co: 'Угарный газ (CO)', combined: 'Комбинированный', other: 'Другой' },
  sensorState: { normal: 'Норма', warning: 'Предупреждение', alarm: 'Тревога', fault: 'Неисправность / нет связи' },
  cameraStatus: { active: 'Активна', inactive: 'Отключена', fault: 'Неисправность' },
  nodeType: { junction: 'Коридор / перекрёсток', door: 'Проход / дверь', exit: 'Выход', stairs: 'Лестница (переход между этажами)' },
  edgeState: { open: 'Свободен', congested: 'Затруднён', blocked: 'Заблокирован' },
  hazardType: { fire: 'Огонь', smoke: 'Задымление', blocked: 'Завал / блокировка', chemical: 'Химическая', other: 'Другая' },
  hazardSource: { admin: 'Администратор', sensor: 'Датчик', camera: 'Камера', firefighter: 'Пожарный', visitor: 'Посетитель', simulation: 'Симуляция' },
};
const KIND_TITLE = { sensor: 'Датчик', camera: 'Камера', node: 'Узел графа', edge: 'Проход', hazard: 'Опасная зона' };
const PLACE_TOOLS = ['sensor', 'camera', 'node'];
const round1 = (v) => Math.round(v * 10) / 10;

export async function mountSpatial({ viewer, floor, floors, panel, run, getTool, onSelect }) {
  const W = floor.plan_width, H = floor.plan_height, span = Math.max(W, H);
  const data = { sensor: [], camera: [], node: [], edge: [], hazard: [] };
  const hiddenLayers = new Set();
  const markers = new Map(); // "kind:id" -> маркер PlanViewer
  let selected = null;       // { kind, id }
  let edgeStart = null;      // id узла — начало создаваемой связи
  let aiming = false;        // ждём клика, куда направлена камера
  let coordInputs = null;

  // Слои геометрии в координатах плана (под маркерами): граф, обзор камер, радиусы датчиков, опасные зоны.
  const gHazard = svgEl('g'), gZone = svgEl('g'), gCone = svgEl('g'), gEdge = svgEl('g');
  for (const g of [gEdge, gCone, gZone, gHazard]) viewer.overlay.prepend(g);

  const find = (kind, id) => data[kind].find((o) => o.id === id);
  const isSel = (kind, id) => !!selected && selected.kind === kind && selected.id === id;
  const title = (kind, o) => o.name ? o.name : `${KIND_TITLE[kind]} #${o.id}`;
  const nodeLabel = (name, id) => name || `Узел #${id}`;

  async function load() {
    const o = await api('GET', `/api/floors/${floor.id}/objects`);
    data.sensor = o.sensors; data.camera = o.cameras; data.node = o.nodes; data.edge = o.edges; data.hazard = o.hazards;
  }

  // ---------- рисование ----------

  function drawShapes() {
    gHazard.replaceChildren(...data.hazard.map((z) => svgEl('polygon', {
      class: `hz hz-l${z.level}${isSel('hazard', z.id) ? ' is-selected' : ''}`,
      points: z.geometry.points.map((p) => p.join(',')).join(' '), 'data-hazard': z.id,
    })));
    gZone.replaceChildren(...data.sensor.filter((s) => s.radius > 0).map((s) =>
      svgEl('circle', { class: `zone zone-${s.state}`, cx: s.x, cy: s.y, r: s.radius })));
    gCone.replaceChildren(...data.camera.map((c) => svgEl('path', {
      class: `cone cone-${c.status}${isSel('camera', c.id) ? ' is-selected' : ''}`,
      d: conePath(c.x, c.y, c.direction, c.fov, span * 0.08),
    })));
    const nodes = new Map(data.node.map((n) => [n.id, n]));
    gEdge.replaceChildren(...data.edge.filter((e) => !e.is_transition).map((e) => {
      const a = nodes.get(e.from_node_id), b = nodes.get(e.to_node_id);
      if (!a || !b) return null;
      const pos = { x1: a.x, y1: a.y, x2: b.x, y2: b.y };
      const g = svgEl('g', { class: `edge-g${isSel('edge', e.id) ? ' is-selected' : ''}`, 'data-edge': e.id });
      g.append(svgEl('line', { ...pos, class: 'edge-hit' }), svgEl('line', { ...pos, class: `edge edge-${e.state}` }));
      return g;
    }).filter(Boolean));
    applyLayers();
  }

  function markerClass(kind, o) {
    return ['sp', `sp-${kind}`,
      kind === 'sensor' && `st-${o.state}`, kind === 'camera' && `cs-${o.status}`, kind === 'node' && `nt-${o.type}`,
      isSel(kind, o.id) && 'is-selected', kind === 'node' && edgeStart === o.id && 'is-start',
    ].filter(Boolean).join(' ');
  }

  function markerNode(kind, o) {
    const g = svgEl('g', { 'data-draggable': '' });
    if (kind === 'sensor') {
      g.append(svgEl('circle', { class: 'sp-pulse', r: 16 }), svgEl('circle', { class: 'sp-dot', r: 9 }), svgEl('circle', { class: 'sp-core', r: 3 }));
    } else if (kind === 'camera') {
      g.append(svgEl('rect', { class: 'sp-cam', x: -11, y: -7, width: 14, height: 14, rx: 2 }), svgEl('path', { class: 'sp-cam', d: 'M4 -3 L12 -8 L12 8 L4 3 Z' }));
    } else {
      const t = svgEl('text', { class: 'sp-nt' });
      t.textContent = { exit: 'В', stairs: 'Л' }[o.type] || '';
      g.append(svgEl('circle', { class: 'sp-n', r: o.type === 'junction' ? 6 : 11 }), t);
    }
    g.setAttribute('class', markerClass(kind, o));
    return g;
  }

  function addMarker(kind, o) {
    const g = markerNode(kind, o);
    const m = viewer.addMarker(g, o.x, o.y);
    markers.set(`${kind}:${o.id}`, m);
    bindMarker(kind, o, g, m);
  }

  function drawMarkers() {
    for (const m of markers.values()) viewer.removeMarker(m);
    markers.clear();
    for (const kind of ['node', 'camera', 'sensor']) for (const o of data[kind]) addMarker(kind, o);
    applyLayers();
  }

  function refreshStyles() {
    drawShapes();
    for (const [k, m] of markers) {
      const [kind, id] = k.split(':');
      const o = find(kind, Number(id));
      if (o) m.node.setAttribute('class', markerClass(kind, o) + (m.node.classList.contains('layer-off') ? ' layer-off' : ''));
    }
  }

  function applyLayers() {
    const off = (name) => hiddenLayers.has(name);
    gZone.classList.toggle('layer-off', off('sensor'));
    gCone.classList.toggle('layer-off', off('camera'));
    gEdge.classList.toggle('layer-off', off('graph'));
    gHazard.classList.toggle('layer-off', off('hazard'));
    const layerOf = { sensor: 'sensor', camera: 'camera', node: 'graph' };
    for (const [k, m] of markers) m.node.classList.toggle('layer-off', off(layerOf[k.split(':')[0]]));
  }

  function redrawAll() { drawShapes(); drawMarkers(); renderPanel(); }
  async function reload() { await run(load); redrawAll(); }

  // ---------- маркеры: выбор, перенос, соединение ----------

  function bindMarker(kind, o, g, m) {
    let drag = null;
    g.addEventListener('pointerdown', (e) => {
      if (e.button > 0) return;
      e.preventDefault();
      if (getTool() === 'edge' && kind === 'node') { connect(o); return; }
      g.setPointerCapture(e.pointerId);
      select(kind, o.id);
      drag = { sx: e.clientX, sy: e.clientY, moved: false };
    });
    g.addEventListener('pointermove', (e) => {
      if (!drag) return;
      if (!drag.moved && Math.hypot(e.clientX - drag.sx, e.clientY - drag.sy) < 3) return;
      drag.moved = true;
      const pt = viewer.clientToPlan(e.clientX, e.clientY);
      const c = clampToPlan(pt.x, pt.y, W, H);
      o.x = round1(c.x); o.y = round1(c.y);
      viewer.moveMarker(m, o.x, o.y);
      drawShapes();
      if (coordInputs && isSel(kind, o.id)) { coordInputs.x.value = formatCoord(o.x); coordInputs.y.value = formatCoord(o.y); }
    });
    const end = async () => {
      const moved = drag && drag.moved;
      drag = null;
      if (!moved) return;
      await run(() => api('PUT', `/api/objects/${kind}/${o.id}`, bodyOf(kind, o)));
      await reload(); // подтягиваем серверные значения (например, пересчитанные длины рёбер)
    };
    g.addEventListener('pointerup', end);
    g.addEventListener('pointercancel', end);
  }

  async function connect(n) {
    if (edgeStart == null || edgeStart === n.id) {
      edgeStart = edgeStart === n.id ? null : n.id;
      refreshStyles();
      return;
    }
    const from = edgeStart;
    const created = await run(() => api('POST', `/api/floors/${floor.id}/objects`, { kind: 'edge', from_node_id: from, to_node_id: n.id }));
    edgeStart = n.id; // цепочка: следующий щелчок продолжит от этого узла
    if (created) { data.edge.push(created); select('edge', created.id); } else refreshStyles();
  }

  function select(kind, id) {
    if (issued && !(kind === 'sensor' && id === issued.sensorId)) issued = null;
    selected = kind ? { kind, id } : null;
    refreshStyles();
    renderPanel();
    if (kind) onSelect();
  }

  function deselect() {
    if (!selected) return;
    selected = null; aiming = false;
    refreshStyles(); renderPanel();
  }

  // ---------- создание и сохранение ----------

  async function place(kind, pt) {
    const c = clampToPlan(pt.x, pt.y, W, H);
    const n = data[kind].length + 1;
    const name = kind === 'sensor' ? `Датчик ${n}` : kind === 'camera' ? `Камера ${n}` : '';
    const created = await run(() => api('POST', `/api/floors/${floor.id}/objects`, { kind, name, x: round1(c.x), y: round1(c.y) }));
    if (!created) return;
    data[kind].push(created);
    addMarker(kind, created);
    select(kind, created.id);
  }

  function bodyOf(kind, o) {
    switch (kind) {
      case 'sensor': return { kind, name: o.name, type: o.type, x: o.x, y: o.y, radius: o.radius, state: o.state, device_id: o.device_id };
      case 'camera': return { kind, name: o.name, x: o.x, y: o.y, direction: o.direction, fov: o.fov, status: o.status, device_id: o.device_id };
      case 'node': return { kind, name: o.name, type: o.type, x: o.x, y: o.y };
      case 'edge': return { kind, length: o.length, width: o.width, base_weight: o.base_weight, state: o.state };
      default: return { kind, points: o.geometry.points, hazard_type: o.hazard_type, level: o.level, source: o.source };
    }
  }

  async function removeObject(kind, o) {
    const extra = kind === 'node' ? ' Все проходы этого узла тоже будут удалены.' : '';
    if (!(await confirmDialog(`Удалить: ${title(kind, o)}?`, `Это действие нельзя отменить.${extra}`))) return;
    const ok = await run(async () => { await api('DELETE', `/api/objects/${kind}/${o.id}`); return true; });
    if (!ok) return;
    selected = null;
    await reload();
    toast('Удалено');
  }

  // ---------- панель свойств ----------

  const field = (id, label, input, hint) => h('div', { class: 'field' }, h('label', { for: id }, label), input, hint ? h('span', { class: 'hint' }, hint) : null);
  const text = (id, v, max) => h('input', { id, maxlength: max, value: v ?? '' });
  const num = (id, v, attrs = {}) => h('input', { id, type: 'number', step: 'any', value: v, ...attrs });
  const select$ = (id, map, v) => h('select', { id }, ...Object.entries(map).map(([k, l]) => h('option', { value: k, selected: k === v }, l)));

  /** Кнопки «Удалить» и «Сохранить»; collect() возвращает изменённые поля объекта. */
  function actions(kind, o, collect) {
    const save = h('button', { class: 'btn btn-primary', type: 'button', onclick: async () => {
      const r = await run(() => api('PUT', `/api/objects/${kind}/${o.id}`, { ...bodyOf(kind, o), ...collect() }));
      if (r) { toast('Сохранено'); await reload(); }
    } }, 'Сохранить');
    const del = h('button', { class: 'btn btn-danger', type: 'button', onclick: () => removeObject(kind, o) }, 'Удалить');
    return h('div', { class: 'dlg-actions' }, del, save);
  }

  function xyFields(o) {
    const x = num('o-x', formatCoord(o.x), { min: 0, max: W }), y = num('o-y', formatCoord(o.y), { min: 0, max: H });
    coordInputs = { x, y };
    return [h('div', { class: 'field-row' }, field('o-x', 'X', x), field('o-y', 'Y', y)),
      h('p', { class: 'note' }, `Координаты в единицах плана: 0…${W} по X, 0…${H} по Y. Объект можно перетащить мышью.`)];
  }

  const deviceField = (o) => field('o-dev', 'Идентификатор устройства', text('o-dev', o.device_id, 64), 'Связывает объект с физическим устройством. Необязательно.');

  function readingsNote(o) {
    if (!o.last_reading_at) return h('p', { class: 'note' }, 'Показаний пока нет.');
    const parts = [o.last_temperature != null && `температура ${o.last_temperature.toFixed(1)} °C`,
      o.last_smoke != null && `задымление ${o.last_smoke.toFixed(1)}`, o.last_flame != null && `пламя ${o.last_flame.toFixed(2)}`].filter(Boolean);
    const src = o.last_source === 'simulation' ? 'симуляция' : 'устройство';
    return h('p', { class: 'note', id: 'o-readings' }, `Последнее показание (${fmtDate(o.last_reading_at)}, источник: ${src}): ${parts.join(', ') || '—'}.`);
  }

  let issued = null; // { sensorId, token } — токен показывается один раз, пока выбран тот же датчик

  function deviceBox(o) {
    const body = h('div');
    const box = h('div', { class: 'link-box', id: 'device-box' }, h('h3', {}, 'Устройство датчика'), body);
    const issue = h('button', { class: 'btn btn-sm', type: 'button', id: 'issue-token', onclick: async () => {
      const r = await run(() => api('POST', '/api/devices', { sensor_id: o.id }));
      if (!r) return;
      issued = { sensorId: o.id, token: r.token };
      toast('Токен выдан. Скопируйте его: повторно он не показывается.');
      await reload();
    } }, 'Выдать токен');
    const revoke = (dev) => h('button', { class: 'btn btn-sm btn-danger', type: 'button', onclick: async () => {
      if (!(await confirmDialog('Отозвать токен устройства?', 'Устройство перестанет принимать показания, пока не будет выдан новый токен.'))) return;
      const ok = await run(async () => { await api('POST', `/api/devices/${dev.id}/revoke`); return true; });
      if (ok) { issued = null; toast('Токен отозван'); await reload(); }
    } }, 'Отозвать');
    (async () => {
      const list = await run(() => api('GET', '/api/devices'));
      const dev = (list || []).find((d) => d.sensor_id === o.id);
      const info = dev
        ? `Идентификатор: ${dev.device_id}. ${dev.is_active && dev.has_active_token ? 'Токен выдан' : 'Токена нет (отозван)'}${dev.last_used_at ? `, последнее обращение ${fmtDate(dev.last_used_at)}` : ''}.`
        : 'Токен устройства не выдавался. Устройство аутентифицируется собственным токеном, а не учётной записью.';
      const nodes = [h('p', { class: 'note' }, info)];
      if (issued && issued.sensorId === o.id) {
        const inp = h('input', { type: 'text', readonly: true, value: issued.token, id: 'issued-token', 'aria-label': 'Токен устройства' });
        nodes.push(h('div', { class: 'url-row' }, inp, h('button', { class: 'btn btn-sm', type: 'button', onclick: async () => {
          try { await navigator.clipboard.writeText(issued.token); toast('Токен скопирован'); } catch { inp.select(); }
        } }, 'Копировать')));
      }
      nodes.push(h('div', { class: 'dlg-actions' }, dev && dev.has_active_token ? revoke(dev) : null, issue));
      body.replaceChildren(...nodes);
    })();
    return box;
  }

  function sensorForm(o) {
    const name = text('o-name', o.name, 100), type = select$('o-type', LABELS.sensorType, o.type), state = select$('o-state', LABELS.sensorState, o.state);
    const radius = num('o-r', o.radius, { min: 0 }), dev = deviceField(o);
    return h('div', {}, h('h2', {}, `Датчик: ${title('sensor', o)}`),
      field('o-name', 'Название', name), field('o-type', 'Тип', type), ...xyFields(o),
      field('o-r', 'Радиус визуализации', radius, 'Условная графика. Не означает реальную дальность обнаружения датчика.'),
      field('o-state', 'Состояние', state, 'Задаётся вручную для проверки отображения; позже его будут менять показания датчика.'), dev,
      readingsNote(o), deviceBox(o),
      actions('sensor', o, () => ({ name: name.value, type: type.value, x: Number(coordInputs.x.value), y: Number(coordInputs.y.value),
        radius: Number(radius.value), state: state.value, device_id: dev.querySelector('input').value })));
  }

  function cameraForm(o) {
    const name = text('o-name', o.name, 100), status = select$('o-status', LABELS.cameraStatus, o.status);
    const dir = num('o-dir', o.direction, { min: 0, max: 359.9 }), fov = num('o-fov', o.fov, { min: 1, max: 360 }), dev = deviceField(o);
    const aim = h('button', { class: 'btn btn-sm', type: 'button', 'aria-pressed': String(aiming), onclick: () => {
      aiming = !aiming; aim.setAttribute('aria-pressed', String(aiming));
      if (aiming) toast('Щёлкните на плане точку, куда смотрит камера');
    } }, 'Указать направление на плане');
    return h('div', {}, h('h2', {}, `Камера: ${title('camera', o)}`),
      field('o-name', 'Название', name), ...xyFields(o),
      h('div', { class: 'field-row' }, field('o-dir', 'Направление, °', dir, '0 — вверх, по часовой'), field('o-fov', 'Угол обзора, °', fov)),
      aim, h('div', { class: 'spacer' }),
      field('o-status', 'Статус', status), dev,
      actions('camera', o, () => ({ name: name.value, x: Number(coordInputs.x.value), y: Number(coordInputs.y.value),
        direction: Number(dir.value), fov: Number(fov.value), status: status.value, device_id: dev.querySelector('input').value })));
  }

  function connectionsList(o) {
    const mine = data.edge.filter((e) => e.from_node_id === o.id || e.to_node_id === o.id);
    if (!mine.length) return h('p', { class: 'note' }, 'Связей нет. Выберите инструмент «Связь» и щёлкните два узла подряд.');
    return h('ul', { class: 'links' }, ...mine.map((e) => {
      const from = e.from_node_id === o.id;
      const other = nodeLabel(from ? e.to_name : e.from_name, from ? e.to_node_id : e.from_node_id);
      const floorNo = from ? e.to_floor_number : e.from_floor_number;
      return h('li', {}, h('span', {}, `${other}${e.is_transition ? ` (этаж ${floorNo})` : ''} · ${formatCoord(e.length)}`),
        e.is_transition ? null : h('button', { class: 'btn btn-sm', type: 'button', onclick: () => select('edge', e.id) }, 'Открыть'),
        h('button', { class: 'btn btn-sm btn-danger', type: 'button', onclick: () => removeObject('edge', e) }, 'Удалить'));
    }));
  }

  function transitionBox(o) {
    if (o.type !== 'stairs') return h('p', { class: 'note' }, 'Чтобы соединить этажи, задайте тип «Лестница» и сохраните узел.');
    const others = floors.filter((f) => f.id !== floor.id);
    if (!others.length) return h('p', { class: 'note' }, 'В здании нет других этажей.');
    const fl = h('select', { id: 'lk-floor' }, ...others.map((f) => h('option', { value: f.id }, `${f.number}${f.name ? ' · ' + f.name : ''}`)));
    const nd = h('select', { id: 'lk-node' });
    const len = num('lk-len', 10, { min: 0.1 });
    const fill = async () => {
      const r = await run(() => api('GET', `/api/floors/${fl.value}/objects`));
      const stairs = ((r && r.nodes) || []).filter((n) => n.type === 'stairs');
      nd.replaceChildren(...(stairs.length ? stairs.map((n) => h('option', { value: n.id }, nodeLabel(n.name, n.id))) : [h('option', { value: '' }, 'На этом этаже нет лестниц')]));
    };
    fl.addEventListener('change', fill);
    fill();
    return h('div', { class: 'link-box' }, h('h3', {}, 'Переход на другой этаж'),
      field('lk-floor', 'Этаж', fl), field('lk-node', 'Лестница на этаже', nd, 'Лестницу на другом этаже создайте в редакторе этого этажа.'),
      field('lk-len', 'Длина перехода', len),
      h('button', { class: 'btn btn-sm', type: 'button', onclick: async () => {
        if (!nd.value) { toast('На выбранном этаже нет лестницы', true); return; }
        const r = await run(() => api('POST', `/api/floors/${floor.id}/objects`, { kind: 'edge', from_node_id: o.id, to_node_id: Number(nd.value), length: Number(len.value) }));
        if (r) { toast('Переход создан'); await reload(); }
      } }, 'Создать переход'));
  }

  function nodeForm(o) {
    const name = text('o-name', o.name, 100), type = select$('o-type', LABELS.nodeType, o.type);
    return h('div', {}, h('h2', {}, `Узел: ${title('node', o)}`),
      field('o-name', 'Название', name), field('o-type', 'Тип', type), ...xyFields(o),
      actions('node', o, () => ({ name: name.value, type: type.value, x: Number(coordInputs.x.value), y: Number(coordInputs.y.value) })),
      h('h3', {}, 'Связи узла'), connectionsList(o), transitionBox(o));
  }

  function edgeForm(o) {
    const length = num('o-len', formatCoord(o.length), { min: 0.1, disabled: !o.is_transition });
    const width = num('o-w', o.width, { min: 0.1 }), base = num('o-base', o.base_weight, { min: 0 }), state = select$('o-state', LABELS.edgeState, o.state);
    return h('div', {}, h('h2', {}, 'Проход'),
      h('p', {}, `${nodeLabel(o.from_name, o.from_node_id)} ↔ ${nodeLabel(o.to_name, o.to_node_id)}`),
      field('o-len', 'Длина', length, o.is_transition ? 'Для перехода между этажами задаётся вручную.' : 'Считается по расстоянию между узлами (единицы плана).'),
      field('o-w', 'Ширина, м', width), field('o-base', 'Базовый вес', base, 'Вес по умолчанию равен длине; используется при поиске маршрута.'),
      field('o-state', 'Состояние', state),
      actions('edge', o, () => ({ length: Number(length.value), width: Number(width.value), base_weight: Number(base.value), state: state.value })));
  }

  function hazardForm(o) {
    return h('div', {}, h('h2', {}, `Опасная зона #${o.id}`),
      h('p', {}, `${LABELS.hazardType[o.hazard_type]}, уровень ${o.level} из 4`),
      h('p', { class: 'note' }, `Источник: ${LABELS.hazardSource[o.source]}. Вершин: ${o.geometry.points.length}.`),
      h('div', { class: 'dlg-actions' }, h('button', { class: 'btn btn-danger', type: 'button', onclick: () => removeObject('hazard', o) }, 'Удалить')));
  }

  function summary() {
    const n = (k) => data[k].length;
    return h('div', {}, h('h2', {}, 'Объекты этажа'),
      h('p', { class: 'note' }, `Датчиков: ${n('sensor')}, камер: ${n('camera')}, узлов: ${n('node')}, проходов: ${data.edge.filter((e) => !e.is_transition).length}, переходов: ${data.edge.filter((e) => e.is_transition).length}, опасных зон: ${n('hazard')}.`),
      h('p', { class: 'note' }, 'Выберите инструмент на панели и щёлкните по плану. Датчики, камеры и узлы сохраняются сразу. Для связи узлов выберите «Связь» и щёлкните два узла подряд; Esc — вернуться к выбору.'));
  }

  function renderPanel() {
    coordInputs = null;
    const o = selected && find(selected.kind, selected.id);
    if (!o) { selected = null; panel.replaceChildren(summary()); return; }
    panel.replaceChildren({ sensor: sensorForm, camera: cameraForm, node: nodeForm, edge: edgeForm, hazard: hazardForm }[selected.kind](o));
  }

  // ---------- интерфейс для редактора ----------

  function handleTap(pt, e, target) {
    const tool = getTool();
    if (aiming && selected && selected.kind === 'camera') {
      const c = find('camera', selected.id);
      aiming = false;
      c.direction = round1(bearing(c.x, c.y, pt.x, pt.y)) % 360;
      run(() => api('PUT', `/api/objects/camera/${c.id}`, bodyOf('camera', c))).then(reload);
      return true;
    }
    if (PLACE_TOOLS.includes(tool)) { place(tool, pt); return true; }
    if (tool === 'edge') { if (edgeStart != null) { edgeStart = null; refreshStyles(); } return true; }
    const edge = target && target.closest && target.closest('[data-edge]');
    if (edge) { select('edge', Number(edge.getAttribute('data-edge'))); return true; }
    const hz = target && target.closest && target.closest('[data-hazard]');
    if (hz) { select('hazard', Number(hz.getAttribute('data-hazard'))); return true; }
    if (selected) deselect();
    return false;
  }

  function setLayer(name, visible) {
    if (visible) hiddenLayers.delete(name); else hiddenLayers.add(name);
    applyLayers();
  }

  function onToolChange() {
    if (edgeStart != null || aiming) { edgeStart = null; aiming = false; refreshStyles(); }
  }

  await run(load);
  redrawAll();
  return { handleTap, deselect, setLayer, onToolChange };
}
