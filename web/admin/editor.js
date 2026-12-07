// Визуальный редактор QR-точек.
//
// Координаты точек хранятся в системе координат SVG-плана (единицы плана, начало —
// левый верхний угол). Экранные пиксели переводятся в них через PlanViewer.clientToPlan,
// поэтому положение не зависит от масштаба, размера окна и разрешения экрана.
import { api } from '/shared/api.js';
import { PlanViewer, svgEl } from '/shared/viewer.js';
import { clampToPlan, formatCoord } from '/shared/geometry.js';
import { h, toast, confirmDialog } from '/admin/ui.js';
import { mountSpatial } from '/admin/spatial.js';

const DRAG_SLOP = 3; // px

export async function mountEditor(host, { buildings, buildingId, floors, floor, onBuilding, onFloor, run }) {
  const ed = { floor, points: [], selected: null, tool: 'select', seq: 0, qrVisible: true };
  let coordInputs = null; // поля X/Y выбранной QR-точки (объявлено до первого return, иначе TDZ)
  let spatial = null; // слои этапа 2: датчики, камеры, граф, опасные зоны

  // ----- панель инструментов -----
  const buildingSel = h('select', { class: 'select', 'aria-label': 'Здание' },
    ...buildings.map((b) => h('option', { value: b.id, selected: b.id === buildingId }, b.name)));
  const floorSel = h('select', { class: 'select', 'aria-label': 'Этаж' },
    ...floors.map((f) => h('option', { value: f.id, selected: floor && f.id === floor.id }, `${f.number}${f.name ? ' · ' + f.name : ''}${f.has_plan ? '' : ' (нет плана)'}`)));
  const guard = (fn) => () => {
    if (dirtyCount() > 0 && !confirm('Есть несохранённые изменения. Продолжить без сохранения?')) return false;
    fn(); return true;
  };
  buildingSel.addEventListener('change', () => { if (!guard(() => onBuilding(Number(buildingSel.value)))()) buildingSel.value = buildingId; });
  floorSel.addEventListener('change', () => { if (!guard(() => onFloor(Number(floorSel.value)))()) floorSel.value = floor.id; });

  const selectBtn = h('button', { class: 'btn', type: 'button', 'aria-pressed': 'true', onclick: () => setTool('select') }, 'Выбор и перенос');
  const addBtn = h('button', { class: 'btn', type: 'button', 'aria-pressed': 'false', onclick: () => setTool('add') }, 'Добавить QR-точку');
  const toolDefs = [['sensor', 'Датчик'], ['camera', 'Камера'], ['node', 'Узел'], ['edge', 'Связь']];
  const toolBtns = { select: selectBtn, add: addBtn };
  for (const [key, label] of toolDefs) {
    toolBtns[key] = h('button', { class: 'btn', type: 'button', 'aria-pressed': 'false', onclick: () => setTool(key) }, label);
  }
  const layerDefs = [['qr', 'QR-точки'], ['sensor', 'Датчики'], ['camera', 'Камеры'], ['graph', 'Граф'], ['hazard', 'Опасные зоны']];
  const layerChecks = layerDefs.map(([key, label]) => {
    const cb = h('input', { type: 'checkbox', checked: true });
    cb.addEventListener('change', () => setLayer(key, cb.checked));
    return h('label', { class: 'layer-check' }, cb, label);
  });
  const saveBtn = h('button', { class: 'btn btn-primary', type: 'button', onclick: () => run(save) }, 'Сохранить изменения');

  const stage = h('div', { class: 'editor-stage' });
  const viewerBox = h('div', { class: 'viewer', tabindex: '-1' });
  const coords = h('div', { class: 'coords', hidden: true });
  stage.append(viewerBox, coords);
  const qrPanel = h('div');
  const objPanel = h('div', { class: 'obj-panel' });
  const panel = h('aside', { class: 'panel', 'aria-label': 'Свойства объектов' }, qrPanel, objPanel);

  const zoomIn = h('button', { class: 'btn', type: 'button', 'aria-label': 'Приблизить', onclick: () => viewer.zoomBy(1.5) }, '+');
  const zoomOut = h('button', { class: 'btn', type: 'button', 'aria-label': 'Отдалить', onclick: () => viewer.zoomBy(1 / 1.5) }, '−');
  const zoomFit = h('button', { class: 'btn', type: 'button', onclick: () => viewer.reset() }, 'Весь план');

  host.replaceChildren(h('div', { class: 'editor-page' },
    h('h1', {}, 'Редактор плана'),
    h('div', { class: 'editor-bar' }, buildingSel, floorSel, h('span', { class: 'sep' }),
      zoomOut, zoomIn, zoomFit, h('span', { class: 'sep' }), saveBtn),
    h('div', { class: 'editor-bar' }, selectBtn, addBtn, h('span', { class: 'sep' }),
      toolBtns.sensor, toolBtns.camera, toolBtns.node, toolBtns.edge, h('span', { class: 'sep' }), ...layerChecks),
    h('div', { class: 'editor' }, stage, panel)));
  host.addEventListener('keydown', (e) => { if (e.key === 'Escape' && ed.tool !== 'select') setTool('select'); });

  const viewer = new PlanViewer(viewerBox);

  if (!floor) { stage.replaceChildren(h('div', { class: 'empty' }, h('p', {}, 'В этом здании нет этажей.'), h('a', { class: 'btn btn-primary', href: '#/floors' }, 'Добавить этаж'))); panel.hidden = true; disableTools(); return api0(); }
  if (!floor.has_plan) {
    stage.replaceChildren(h('div', { class: 'empty' }, h('p', {}, 'У этого этажа ещё нет плана.'), h('a', { class: 'btn btn-primary', href: '#/plans' }, 'Загрузить план')));
    panel.hidden = true; disableTools(); return api0();
  }

  viewer.load(`/api/floors/${floor.id}/plan?v=${floor.plan_version}`, floor.plan_width, floor.plan_height);
  viewer.onTap((pt, e, target) => {
    if (ed.tool === 'add') {
      const { x, y } = clampToPlan(pt.x, pt.y, floor.plan_width, floor.plan_height);
      const p = makePoint({ x, y, name: '', description: '', is_active: true }, true);
      ed.points.push(p);
      attachMarker(p);
      setTool('select');
      select(p);
      renderList();
    } else if (!spatial || !spatial.handleTap(pt, e, target)) {
      select(null);
    }
  });
  viewerBox.addEventListener('pointermove', (e) => {
    const p = viewer.clientToPlan(e.clientX, e.clientY);
    const inside = p.x >= 0 && p.y >= 0 && p.x <= floor.plan_width && p.y <= floor.plan_height;
    coords.hidden = !inside;
    if (inside) coords.textContent = `X ${formatCoord(p.x)}   Y ${formatCoord(p.y)}`;
  });
  viewerBox.addEventListener('pointerleave', () => { coords.hidden = true; });

  const loaded = await run(() => api('GET', `/api/floors/${floor.id}/qr-points`));
  for (const s of loaded || []) {
    const p = makePoint(s, false);
    ed.points.push(p);
    attachMarker(p);
  }
  spatial = await mountSpatial({
    viewer, floor, floors, panel: objPanel, run,
    getTool: () => ed.tool, onSelect: () => select(null),
  });
  renderList();
  updateSave();

  return api0();

  // ----- модель -----

  function api0() { return { dirtyCount }; }

  function disableTools() {
    for (const b of [...Object.values(toolBtns), saveBtn, zoomIn, zoomOut, zoomFit]) b.disabled = true;
    for (const l of layerChecks) l.querySelector('input').disabled = true;
  }

  function makePoint(src, isNew) {
    return { key: ++ed.seq, id: src.id ?? null, token: src.token ?? '', url: src.url ?? '', name: src.name, description: src.description,
      x: src.x, y: src.y, is_active: src.is_active, isNew, dirty: false, marker: null };
  }

  function dirtyCount() { return ed.points.filter((p) => p.isNew || p.dirty).length; }

  function markDirty(p) {
    if (!p.isNew) p.dirty = true;
    refreshMarker(p); renderList(); updateSave();
  }

  function updateSave() {
    const n = dirtyCount();
    saveBtn.disabled = n === 0;
    saveBtn.textContent = n ? `Сохранить изменения (${n})` : 'Сохранить изменения';
  }

  function setTool(t) {
    ed.tool = t;
    for (const [key, btn] of Object.entries(toolBtns)) btn.setAttribute('aria-pressed', String(key === t));
    stage.classList.toggle('adding', t !== 'select');
    if (spatial) spatial.onToolChange(t);
  }

  function setLayer(name, visible) {
    if (name === 'qr') {
      ed.qrVisible = visible;
      for (const p of ed.points) if (p.marker) p.marker.node.classList.toggle('layer-off', !visible);
    } else if (spatial) {
      spatial.setLayer(name, visible);
    }
  }

  // ----- маркеры -----

  function number(p) { return ed.points.indexOf(p) + 1; }

  function attachMarker(p) {
    const g = svgEl('g', { class: 'pt', 'data-draggable': '' });
    const num = svgEl('text', { class: 'pt-num' });
    g.append(svgEl('circle', { class: 'pt-halo', r: 17 }), svgEl('circle', { class: 'pt-dot', r: 12 }), num);
    p.marker = viewer.addMarker(g, p.x, p.y);
    if (!ed.qrVisible) g.classList.add('layer-off');
    p.num = num;
    refreshMarker(p);
    bindDrag(p, g);
  }

  function refreshMarker(p) {
    const g = p.marker.node;
    g.classList.toggle('is-selected', ed.selected === p);
    g.classList.toggle('is-inactive', !p.is_active);
    g.classList.toggle('is-new', p.isNew);
    g.classList.toggle('is-dirty', p.dirty && !p.isNew);
    p.num.textContent = String(number(p));
    viewer.moveMarker(p.marker, p.x, p.y);
  }

  function bindDrag(p, g) {
    let drag = null;
    g.addEventListener('pointerdown', (e) => {
      if (e.button > 0) return;
      e.preventDefault();
      g.setPointerCapture(e.pointerId);
      select(p);
      drag = { sx: e.clientX, sy: e.clientY, moved: false, ox: p.x, oy: p.y };
    });
    g.addEventListener('pointermove', (e) => {
      if (!drag) return;
      if (!drag.moved && Math.hypot(e.clientX - drag.sx, e.clientY - drag.sy) < DRAG_SLOP) return;
      drag.moved = true;
      const pt = viewer.clientToPlan(e.clientX, e.clientY);
      const c = clampToPlan(pt.x, pt.y, floor.plan_width, floor.plan_height);
      p.x = Math.round(c.x * 10) / 10; p.y = Math.round(c.y * 10) / 10;
      viewer.moveMarker(p.marker, p.x, p.y);
      syncCoordInputs(p);
    });
    const end = () => { if (drag && drag.moved) markDirty(p); drag = null; };
    g.addEventListener('pointerup', end);
    g.addEventListener('pointercancel', end);
  }

  // ----- выбор и панель свойств -----

  function syncCoordInputs(p) {
    if (coordInputs && ed.selected === p) { coordInputs.x.value = formatCoord(p.x); coordInputs.y.value = formatCoord(p.y); }
  }

  function select(p) {
    if (p && spatial) spatial.deselect();
    const prev = ed.selected;
    ed.selected = p;
    if (prev && prev.marker) refreshMarker(prev);
    if (p) refreshMarker(p);
    renderList();
  }

  function renderList() {
    coordInputs = null;
    const p = ed.selected;
    const list = h('ul', { class: 'points' }, ...ed.points.map((q) => h('li', {},
      h('button', { type: 'button', class: q.is_active ? '' : 'off', 'aria-current': q === p ? 'true' : null, onclick: () => select(q) },
        h('span', { class: 'num' }, String(number(q))),
        h('span', {}, q.name || q.token || 'Новая точка'),
        q.isNew ? h('span', { class: 'flag' }, 'новая') : q.dirty ? h('span', { class: 'flag' }, 'изменена') : null))));
    const head = h('h2', {}, `QR-точки этажа (${ed.points.length})`);
    const body = [head];
    if (!ed.points.length) body.push(h('p', { class: 'note' }, 'Нажмите «Добавить QR-точку», затем щёлкните или коснитесь плана в нужном месте.'));
    else body.push(list);
    body.push(p ? detail(p) : (ed.points.length ? h('p', { class: 'note' }, 'Выберите точку в списке или на плане, чтобы изменить её.') : null));
    qrPanel.replaceChildren(...body);
    updateSave();
  }

  function detail(p) {
    const name = h('input', { id: 'pt-name', maxlength: 200, value: p.name });
    const desc = h('textarea', { id: 'pt-desc', maxlength: 1000 }); desc.value = p.description;
    const active = h('input', { id: 'pt-active', type: 'checkbox', checked: p.is_active });
    const mk = (id, v) => h('input', { id, type: 'number', step: '0.1', min: 0, value: formatCoord(v) });
    const xi = mk('pt-x', p.x), yi = mk('pt-y', p.y);
    coordInputs = { x: xi, y: yi };

    name.addEventListener('input', () => { p.name = name.value; markDirtyKeepFocus(p); });
    desc.addEventListener('input', () => { p.description = desc.value; markDirtyKeepFocus(p); });
    active.addEventListener('change', () => { p.is_active = active.checked; markDirtyKeepFocus(p); });
    const coordChange = () => {
      const x = Number(xi.value), y = Number(yi.value);
      if (!Number.isFinite(x) || !Number.isFinite(y)) return;
      const c = clampToPlan(x, y, floor.plan_width, floor.plan_height);
      p.x = c.x; p.y = c.y;
      xi.value = formatCoord(c.x); yi.value = formatCoord(c.y);
      markDirtyKeepFocus(p);
    };
    xi.addEventListener('change', coordChange); yi.addEventListener('change', coordChange);

    const del = h('button', { class: 'btn btn-danger', type: 'button', onclick: () => removePoint(p) }, 'Удалить точку');
    const nodes = [
      h('h2', {}, `Точка ${number(p)}`),
      h('div', { class: 'field' }, h('label', { for: 'pt-name' }, 'Название'), name),
      h('div', { class: 'field' }, h('label', { for: 'pt-desc' }, 'Описание'), desc),
      h('div', { class: 'field-row' },
        h('div', { class: 'field' }, h('label', { for: 'pt-x' }, 'X'), xi),
        h('div', { class: 'field' }, h('label', { for: 'pt-y' }, 'Y'), yi)),
      h('p', { class: 'note' }, `Координаты в единицах плана: 0…${floor.plan_width} по X, 0…${floor.plan_height} по Y.`),
      h('label', { class: 'check' }, active, 'Точка активна'),
    ];
    if (p.isNew) {
      nodes.push(h('p', { class: 'note' }, 'Ссылка и QR-код появятся после сохранения.'));
    } else {
      const url = h('input', { type: 'text', readonly: true, value: p.url, 'aria-label': 'Ссылка из QR-кода' });
      const copy = h('button', { class: 'btn btn-sm', type: 'button', onclick: async () => {
        try { await navigator.clipboard.writeText(p.url); toast('Ссылка скопирована'); } catch { url.select(); toast('Скопируйте выделенную ссылку (Ctrl+C)'); }
      } }, 'Копировать');
      nodes.push(h('div', { class: 'qr-box' },
        h('strong', {}, `Код ${p.token}`),
        h('div', { class: 'url-row' }, url, copy),
        h('img', { src: `/api/qr-points/${p.id}/image?size=360&t=${p.token}`, alt: `QR-код ${p.token}` }),
        h('a', { class: 'btn btn-sm', href: `/api/qr-points/${p.id}/image?size=1024&download=1`, download: `${p.token}.png` }, 'Скачать PNG для печати')));
    }
    nodes.push(h('div', { class: 'dlg-actions' }, del));
    return h('div', {}, ...nodes);
  }

  // Обновляет список и счётчик, не пересоздавая форму (чтобы не терялся фокус при вводе).
  function markDirtyKeepFocus(p) {
    if (!p.isNew) p.dirty = true;
    refreshMarker(p);
    const list = qrPanel.querySelector('.points');
    if (list) {
      const items = list.querySelectorAll('button');
      const i = ed.points.indexOf(p);
      if (items[i]) {
        items[i].classList.toggle('off', !p.is_active);
        const label = items[i].children[1];
        label.textContent = p.name || p.token || 'Новая точка';
        let flag = items[i].querySelector('.flag');
        if (!flag) { flag = h('span', { class: 'flag' }); items[i].append(flag); }
        flag.textContent = p.isNew ? 'новая' : 'изменена';
      }
    }
    updateSave();
  }

  async function removePoint(p) {
    if (p.isNew) { drop(p); return; }
    const ok = await confirmDialog('Удалить QR-точку?', `Напечатанный QR-код ${p.token} перестанет работать. Это действие нельзя отменить.`);
    if (!ok) return;
    await run(async () => {
      await api('DELETE', `/api/qr-points/${p.id}`);
      drop(p);
      toast('Точка удалена');
    });
  }

  function drop(p) {
    viewer.removeMarker(p.marker);
    ed.points = ed.points.filter((q) => q !== p);
    ed.selected = null;
    ed.points.forEach(refreshMarker);
    renderList();
  }

  // ----- сохранение -----

  async function save() {
    const errors = [];
    for (const p of ed.points.filter((q) => q.isNew || q.dirty)) {
      const body = { name: p.name, description: p.description, x: p.x, y: p.y, is_active: p.is_active };
      try {
        const r = p.isNew
          ? await api('POST', `/api/floors/${floor.id}/qr-points`, body)
          : await api('PUT', `/api/qr-points/${p.id}`, body);
        Object.assign(p, { id: r.id, token: r.token, url: r.url, x: r.x, y: r.y, name: r.name, description: r.description, is_active: r.is_active, isNew: false, dirty: false });
      } catch (e) {
        if (e.status === 401) throw e;
        errors.push(`«${p.name || p.token || 'новая точка'}»: ${e.message}`);
      }
    }
    ed.points.forEach(refreshMarker);
    renderList();
    if (errors.length) toast(`Не всё сохранено. ${errors.join('; ')}`, true);
    else toast('Изменения сохранены');
  }
}
