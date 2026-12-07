// Административная панель: вход, здания, этажи, планы, редактор QR-точек.
import { api, setCsrf, ApiError } from '/shared/api.js';
import { mountEditor } from '/admin/editor.js';
import { mountSimulation } from '/admin/simulation.js';
import { h, toast, formDialog, fmtDate, confirmDialog } from '/admin/ui.js';

const root = document.getElementById('root');
const state = { user: null, buildings: [], buildingId: null, editor: null, hash: '' };

// ---------- загрузка и маршрутизация ----------

async function boot() {
  try {
    const me = await api('GET', '/api/auth/me');
    state.user = me.user;
    setCsrf(me.csrf_token);
  } catch (e) {
    if (!(e instanceof ApiError && e.status === 401)) toast(e.message, true);
  }
  window.addEventListener('hashchange', onHashChange);
  window.addEventListener('beforeunload', (e) => {
    if (state.editor && state.editor.dirtyCount() > 0) { e.preventDefault(); e.returnValue = ''; }
  });
  route();
}

let suppress = false;
function onHashChange() {
  if (suppress) { suppress = false; return; }
  if (state.editor && state.editor.dirtyCount() > 0 && !confirm('Есть несохранённые изменения в редакторе. Уйти без сохранения?')) {
    suppress = true;
    location.hash = state.hash;
    return;
  }
  route();
}

/** Выполняет действие; 401 возвращает на экран входа, остальные ошибки показывает. */
export async function run(fn) {
  try { return await fn(); } catch (e) {
    if (e instanceof ApiError && e.status === 401) {
      state.user = null; state.editor = null; renderLogin('Сессия истекла. Войдите снова.');
    } else {
      toast(e.message || 'Ошибка', true);
    }
  }
}

async function loadBuildings() {
  state.buildings = await api('GET', '/api/buildings');
  if (!state.buildings.some((b) => b.id === state.buildingId)) state.buildingId = state.buildings[0]?.id ?? null;
}

const PAGES = {
  '': { title: 'Главная', render: renderDashboard },
  buildings: { title: 'Здания', render: renderBuildings },
  floors: { title: 'Этажи', render: renderFloors },
  plans: { title: 'Планы', render: renderPlans },
  editor: { title: 'Редактор', render: renderEditorPage },
  simulation: { title: 'Симуляция', render: renderSimulationPage },
};

function route() {
  state.hash = location.hash;
  if (state.editor && state.editor.dispose) state.editor.dispose(); // останавливает опрос симуляции
  state.editor = null;
  if (!state.user) { renderLogin(); return; }
  const [page, ...args] = location.hash.replace(/^#\/?/, '').split('/');
  const def = PAGES[page] || PAGES[''];
  const content = h('main', { class: 'content' });
  root.replaceChildren(shell(page in PAGES ? page : '', content));
  document.title = `${def.title} — администрирование`;
  run(() => def.render(content, ...args));
}

function shell(active, content) {
  const link = (key, label) => h('a', { href: `#/${key}`, 'aria-current': key === active ? 'page' : null }, label);
  return h('div', { class: 'shell' },
    h('nav', { class: 'side', 'aria-label': 'Разделы' },
      h('div', { class: 'brand' }, 'Планы эвакуации'),
      link('', 'Главная'), link('buildings', 'Здания'), link('floors', 'Этажи'), link('plans', 'Планы'), link('editor', 'Редактор'), link('simulation', 'Симуляция'),
      h('div', { class: 'who' }, h('div', {}, state.user.username),
        h('button', { class: 'btn btn-sm', type: 'button', onclick: logout }, 'Выйти'))),
    content);
}

async function logout() {
  await run(() => api('POST', '/api/auth/logout'));
  state.user = null; setCsrf(null); renderLogin();
}

// ---------- вход ----------

function renderLogin(message = '') {
  document.title = 'Вход — администрирование';
  const err = h('p', { class: 'form-error', role: 'alert' }, message);
  const user = h('input', { id: 'u', name: 'username', autocomplete: 'username', required: true });
  const pass = h('input', { id: 'p', name: 'password', type: 'password', autocomplete: 'current-password', required: true });
  const btn = h('button', { class: 'btn btn-primary', type: 'submit' }, 'Войти');
  const form = h('form', {},
    h('h1', {}, 'Вход для администратора'),
    h('p', { class: 'lead' }, 'Панель управления планами эвакуации'),
    h('div', { class: 'field' }, h('label', { for: 'u' }, 'Логин'), user),
    h('div', { class: 'field' }, h('label', { for: 'p' }, 'Пароль'), pass),
    err, btn);
  form.addEventListener('submit', async (ev) => {
    ev.preventDefault();
    btn.disabled = true; err.textContent = '';
    try {
      const r = await api('POST', '/api/auth/login', { username: user.value, password: pass.value });
      state.user = r.user; setCsrf(r.csrf_token);
      route();
    } catch (e) {
      err.textContent = e.message; pass.value = ''; btn.disabled = false; pass.focus();
    }
  });
  root.replaceChildren(h('div', { class: 'login' }, form));
  user.focus();
}

// ---------- общие компоненты страниц ----------

function pageHead(title, lead) {
  return [h('h1', {}, title), lead ? h('p', { class: 'lead' }, lead) : null];
}

function buildingSelect(onChange) {
  const sel = h('select', { class: 'select', 'aria-label': 'Здание' },
    ...state.buildings.map((b) => h('option', { value: b.id, selected: b.id === state.buildingId }, b.name)));
  sel.addEventListener('change', () => { state.buildingId = Number(sel.value); onChange(); });
  return sel;
}

function noBuildings(content) {
  content.append(h('div', { class: 'empty' },
    h('p', {}, 'Пока нет ни одного здания.'),
    h('a', { class: 'btn btn-primary', href: '#/buildings' }, 'Создать здание')));
}

// ---------- главная ----------

async function renderDashboard(content) {
  const s = await api('GET', '/api/admin/stats');
  let next;
  if (s.buildings === 0) next = ['Начните с создания здания.', 'buildings', 'Здания'];
  else if (s.floors === 0) next = ['Добавьте этажи здания.', 'floors', 'Этажи'];
  else if (s.plans < s.floors) next = [`Загрузите планы этажей: не хватает ${s.floors - s.plans}.`, 'plans', 'Планы'];
  else if (s.qr_points === 0) next = ['Разместите QR-точки на планах.', 'editor', 'Редактор'];
  else if (s.nodes === 0) next = ['Постройте граф здания: расставьте узлы и соедините их проходами. Там же добавьте датчики и камеры.', 'editor', 'Редактор'];
  else next = ['Распечатайте QR-коды в редакторе и разместите рядом с планами эвакуации.', 'editor', 'Редактор'];
  const stat = (label, v) => h('div', {}, h('dt', {}, label), h('dd', {}, String(v)));
  content.append(...pageHead('Главная', 'Состояние системы'),
    h('dl', { class: 'stats' }, stat('Здания', s.buildings), stat('Этажи', s.floors), stat('Планы', s.plans), stat('QR-точки', s.qr_points),
      stat('Датчики', s.sensors), stat('Камеры', s.cameras), stat('Узлы графа', s.nodes), stat('Проходы', s.edges)),
    h('p', { class: 'next' }, next[0], ' ', h('a', { href: `#/${next[1]}` }, next[2])));
}

// ---------- здания ----------

const buildingFields = [
  { name: 'name', label: 'Название', required: true, maxlength: 200 },
  { name: 'address', label: 'Адрес', maxlength: 500 },
  { name: 'description', label: 'Описание', type: 'textarea', maxlength: 2000 },
];

async function renderBuildings(content) {
  await loadBuildings();
  const reload = () => route();
  const add = h('button', { class: 'btn btn-primary', type: 'button', onclick: () => formDialog({
    title: 'Новое здание', fields: buildingFields, submitLabel: 'Создать',
    onSubmit: (v) => api('POST', '/api/buildings', v),
  }).then((ok) => ok && reload()) }, 'Добавить здание');
  content.append(...pageHead('Здания'), h('div', { class: 'bar' }, add));
  if (!state.buildings.length) { content.append(h('div', { class: 'empty' }, h('p', {}, 'Зданий пока нет. Создайте первое.'))); return; }

  const rows = state.buildings.map((b) => h('tr', {},
    h('td', {}, h('strong', {}, b.name), b.description ? h('div', { class: 'note' }, b.description) : null),
    h('td', {}, b.address || '—'),
    h('td', {}, fmtDate(b.created_at)),
    h('td', { class: 'actions' },
      h('button', { class: 'btn btn-sm', type: 'button', onclick: () => formDialog({
        title: 'Изменить здание', fields: buildingFields, initial: b,
        onSubmit: (v) => api('PUT', `/api/buildings/${b.id}`, v),
      }).then((ok) => ok && reload()) }, 'Изменить'),
      h('a', { class: 'btn btn-sm', href: '#/floors', onclick: () => { state.buildingId = b.id; } }, 'Этажи'),
      h('button', { class: 'btn btn-sm btn-danger', type: 'button', onclick: async () => {
        if (!(await confirmDialog(`Удалить здание «${b.name}»?`, 'Здание можно удалить только если в нём нет этажей.'))) return;
        await run(async () => { await api('DELETE', `/api/buildings/${b.id}`); toast('Здание удалено'); reload(); });
      } }, 'Удалить'))));
  content.append(h('div', { class: 'table-wrap' }, h('table', {},
    h('thead', {}, h('tr', {}, ...['Название', 'Адрес', 'Создано', ''].map((t) => h('th', {}, t)))),
    h('tbody', {}, ...rows))));
}

// ---------- этажи ----------

const floorFields = [
  { name: 'number', label: 'Номер этажа', type: 'number', required: true, step: 1, hint: 'Подвал — отрицательное число, например -1' },
  { name: 'name', label: 'Название (необязательно)', maxlength: 100, hint: 'Например: «Фудкорт»' },
  { name: 'plan_width', label: 'Ширина плана', type: 'number', required: true, min: 1, step: 'any', hint: 'Для SVG — в единицах viewBox, для PNG/JPEG и др. — в пикселях. При загрузке плана заполнится автоматически' },
  { name: 'plan_height', label: 'Высота плана', type: 'number', required: true, min: 1, step: 'any' },
];

async function renderFloors(content) {
  await loadBuildings();
  content.append(...pageHead('Этажи'));
  if (!state.buildings.length) { noBuildings(content); return; }
  const body = h('div');
  const draw = async () => {
    const floors = await api('GET', `/api/buildings/${state.buildingId}/floors`);
    const add = h('button', { class: 'btn btn-primary', type: 'button', onclick: () => formDialog({
      title: 'Новый этаж', fields: floorFields,
      initial: { number: floors.length ? Math.max(...floors.map((f) => f.number)) + 1 : 1, plan_width: 1000, plan_height: 1000 },
      submitLabel: 'Создать', onSubmit: (v) => api('POST', `/api/buildings/${state.buildingId}/floors`, v),
    }).then((ok) => ok && draw()) }, 'Добавить этаж');
    const bar = h('div', { class: 'bar' }, buildingSelect(() => run(draw)), add);
    if (!floors.length) { body.replaceChildren(bar, h('div', { class: 'empty' }, h('p', {}, 'В этом здании пока нет этажей.'))); return; }
    const rows = floors.map((f) => h('tr', {},
      h('td', {}, String(f.number)), h('td', {}, f.name || '—'),
      h('td', {}, `${f.plan_width} × ${f.plan_height}`),
      h('td', {}, h('span', { class: `badge${f.has_plan ? '' : ' off'}` }, f.has_plan ? `План v${f.plan_version}` : 'Нет плана')),
      h('td', { class: 'actions' },
        h('button', { class: 'btn btn-sm', type: 'button', onclick: () => formDialog({
          title: `Этаж ${f.number}`, fields: floorFields, initial: f,
          onSubmit: (v) => api('PUT', `/api/floors/${f.id}`, v),
        }).then((ok) => ok && draw()) }, 'Изменить'),
        h('a', { class: 'btn btn-sm', href: `#/editor/${f.id}` }, 'Редактор'),
        h('button', { class: 'btn btn-sm btn-danger', type: 'button', onclick: async () => {
          if (!(await confirmDialog(`Удалить этаж ${f.number}?`, 'Будут удалены план и его версии. Этаж с QR-точками удалить нельзя.'))) return;
          await run(async () => { await api('DELETE', `/api/floors/${f.id}`); toast('Этаж удалён'); await draw(); });
        } }, 'Удалить'))));
    body.replaceChildren(bar, h('div', { class: 'table-wrap' }, h('table', {},
      h('thead', {}, h('tr', {}, ...['Номер', 'Название', 'Размер плана', 'План', ''].map((t) => h('th', {}, t)))),
      h('tbody', {}, ...rows))));
  };
  content.append(body);
  await draw();
}

// ---------- планы ----------

async function renderPlans(content) {
  await loadBuildings();
  content.append(...pageHead('Планы', 'Загрузка и замена планов этажей: SVG, PNG, JPEG, GIF, WebP или BMP. В SVG скрипты и внешние ссылки запрещены.'));
  if (!state.buildings.length) { noBuildings(content); return; }
  const body = h('div');
  const draw = async () => {
    const floors = await api('GET', `/api/buildings/${state.buildingId}/floors`);
    const bar = h('div', { class: 'bar' }, buildingSelect(() => run(draw)));
    if (!floors.length) {
      body.replaceChildren(bar, h('div', { class: 'empty' }, h('p', {}, 'Сначала добавьте этажи.'), h('a', { class: 'btn btn-primary', href: '#/floors' }, 'К этажам')));
      return;
    }
    const rows = floors.map((f) => {
      const input = h('input', { type: 'file', accept: '.svg,.png,.jpg,.jpeg,.gif,.webp,.bmp,image/svg+xml,image/png,image/jpeg,image/gif,image/webp,image/bmp', hidden: true });
      input.addEventListener('change', async () => {
        const file = input.files[0]; input.value = '';
        if (!file) return;
        await run(async () => {
          const fd = new FormData(); fd.append('file', file);
          const r = await api(f.has_plan ? 'PUT' : 'POST', `/api/floors/${f.id}/plan`, fd);
          toast(`План загружен (версия ${r.floor.plan_version}), размер ${r.floor.plan_width} × ${r.floor.plan_height}`);
          if (r.warning) toast(r.warning, true);
          await draw();
        });
      });
      return h('tr', {},
        h('td', {}, `${f.number}${f.name ? ' · ' + f.name : ''}`),
        h('td', {}, f.has_plan ? h('span', { class: 'badge' }, `Версия ${f.plan_version}`) : h('span', { class: 'badge off' }, 'Не загружен')),
        h('td', {}, f.has_plan ? fmtDate(f.plan_updated_at) : '—'),
        h('td', {}, `${f.plan_width} × ${f.plan_height}`),
        h('td', { class: 'actions' }, input,
          h('button', { class: 'btn btn-sm btn-primary', type: 'button', onclick: () => input.click() }, f.has_plan ? 'Заменить' : 'Загрузить план'),
          f.has_plan ? h('button', { class: 'btn btn-sm', type: 'button', onclick: () => previewPlan(f) }, 'Просмотр') : null,
          f.has_plan ? h('a', { class: 'btn btn-sm', href: `#/editor/${f.id}` }, 'Редактор') : null,
          f.has_plan ? h('button', { class: 'btn btn-sm btn-danger', type: 'button', onclick: async () => {
            if (!(await confirmDialog(`Удалить план этажа ${f.number}?`, 'QR-точки этажа сохранятся.'))) return;
            await run(async () => { await api('DELETE', `/api/floors/${f.id}/plan`); toast('План удалён'); await draw(); });
          } }, 'Удалить') : null));
    });
    body.replaceChildren(bar, h('div', { class: 'table-wrap' }, h('table', {},
      h('thead', {}, h('tr', {}, ...['Этаж', 'План', 'Загружен', 'Размер', ''].map((t) => h('th', {}, t)))),
      h('tbody', {}, ...rows))));
  };
  content.append(body);
  await draw();
}

function previewPlan(f) {
  const dlg = h('dialog', { class: 'dlg wide' },
    h('h2', {}, `Этаж ${f.number}: план, версия ${f.plan_version}`),
    h('img', { class: 'preview-img', src: `/api/floors/${f.id}/plan?v=${f.plan_version}`, alt: `План этажа ${f.number}` }),
    h('div', { class: 'dlg-actions' }, h('button', { class: 'btn', type: 'button', onclick: () => dlg.close() }, 'Закрыть')));
  dlg.addEventListener('close', () => dlg.remove());
  document.body.append(dlg);
  dlg.showModal();
}

// ---------- редактор ----------

async function renderEditorPage(content, floorIdStr) {
  await loadBuildings();
  content.className = 'content editor-host';
  content.replaceChildren();
  if (!state.buildings.length) { noBuildings(content); return; }
  let floor = null;
  if (floorIdStr) {
    floor = await api('GET', `/api/floors/${Number(floorIdStr)}`).catch(() => null);
    if (floor) state.buildingId = floor.building_id;
  }
  const floors = await api('GET', `/api/buildings/${state.buildingId}/floors`);
  if (!floor) floor = floors[0] || null;
  state.editor = await mountEditor(content, {
    buildings: state.buildings, buildingId: state.buildingId, floors, floor,
    onBuilding: (id) => { state.buildingId = id; location.hash = '#/editor'; },
    onFloor: (id) => { location.hash = `#/editor/${id}`; },
    run,
  });
}

async function renderSimulationPage(content, floorIdStr) {
  await loadBuildings();
  content.className = 'content editor-host';
  content.replaceChildren();
  if (!state.buildings.length) { noBuildings(content); return; }
  let floor = null;
  if (floorIdStr) {
    floor = await api('GET', `/api/floors/${Number(floorIdStr)}`).catch(() => null);
    if (floor) state.buildingId = floor.building_id;
  }
  const floors = await api('GET', `/api/buildings/${state.buildingId}/floors`);
  if (!floor) floor = floors.find((f) => f.has_plan) || floors[0] || null;
  state.editor = await mountSimulation(content, {
    buildings: state.buildings, buildingId: state.buildingId, floors, floor,
    onBuilding: (id) => { state.buildingId = id; location.hash = '#/simulation'; },
    onFloor: (id) => { location.hash = `#/simulation/${id}`; },
    run,
  });
}

boot();
