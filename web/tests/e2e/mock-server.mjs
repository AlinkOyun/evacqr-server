// Мок backend + статика для браузерных проверок интерфейса (не часть продукта).
import http from 'node:http';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const webRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../..');
const SVG = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1000 600"><rect x="20" y="20" width="960" height="560" fill="#f4f4f4" stroke="#333" stroke-width="4"/><script>window.PWNED=1</script></svg>';
const state = {
  floors: [
    { id: 1, building_id: 1, number: 1, name: '', plan_width: 1000, plan_height: 600, has_plan: true, plan_version: 1, created_at: '2026-01-01T00:00:00Z' },
    { id: 2, building_id: 1, number: 2, name: 'Фудкорт', plan_width: 1000, plan_height: 600, has_plan: true, plan_version: 1, created_at: '2026-01-01T00:00:00Z' },
  ],
  qr: [{ id: 1, floor_id: 1, building_id: 1, token: 'QR-AAAAAA', name: 'Вход', description: '', x: 200, y: 300, is_active: true, url: 'http://localhost/building/1/floor/1/point/QR-AAAAAA' }],
  obj: { sensor: [], camera: [], node: [], edge: [], hazard: [] },
  seq: 100,
  routeMode: 'a', // a | b | none — что вернёт расчёт маршрута
  sim: { status: 'idle', time: 0, params: null, events: [] },
  devices: [],
};
const LABEL = 'Демонстрационный маршрут: рассчитан алгоритмом по условным данным датчиков. Это не подтверждённый маршрут эвакуации. Следуйте указаниям персонала, спасателей и официальному плану эвакуации.';
const bld = { id: 1, name: 'ТЦ Тест', address: 'ул. Тестовая, 1', description: '', created_at: '2026-01-01T00:00:00Z' };
const flr = (id) => state.floors.find((f) => f.id === id);
const send = (res, code, body, type = 'application/json') => { res.writeHead(code, { 'Content-Type': type }); res.end(typeof body === 'string' || Buffer.isBuffer(body) ? body : JSON.stringify(body)); };

function edgeView(e) {
  const a = state.obj.node.find((n) => n.id === e.from_node_id), b = state.obj.node.find((n) => n.id === e.to_node_id);
  return { ...e, from_floor_id: a.floor_id, to_floor_id: b.floor_id, from_floor_number: flr(a.floor_id).number, to_floor_number: flr(b.floor_id).number, from_name: a.name, to_name: b.name, is_transition: a.floor_id !== b.floor_id };
}
function recomputeEdges() {
  for (const e of state.obj.edge) {
    const a = state.obj.node.find((n) => n.id === e.from_node_id), b = state.obj.node.find((n) => n.id === e.to_node_id);
    if (a.floor_id === b.floor_id) { const old = e.length; e.length = Math.max(Math.hypot(a.x - b.x, a.y - b.y), 0.01); if (Math.abs(e.base_weight - old) < 1e-6) e.base_weight = e.length; }
  }
}

export function start(port = 0) {
  const server = http.createServer(async (req, res) => {
    const url = new URL(req.url, 'http://x');
    const p = url.pathname;
    let body = null;
    if (req.method !== 'GET') { const chunks = []; for await (const c of req) chunks.push(c); try { body = JSON.parse(Buffer.concat(chunks).toString() || 'null'); } catch { body = null; } }
    let m;
    if (p === '/api/auth/me') return send(res, 200, { user: { id: 1, username: 'admin', roles: ['admin'] }, csrf_token: 't' });
    if (p === '/api/buildings') return send(res, 200, [bld]);
    if ((m = p.match(/^\/api\/buildings\/1\/floors$/))) return send(res, 200, state.floors);
    if (p === '/api/admin/stats') return send(res, 200, { buildings: 1, floors: 2, plans: 2, qr_points: 1, sensors: 0, cameras: 0, nodes: 0, edges: 0 });
    if ((m = p.match(/^\/api\/floors\/(\d+)\/plan$/))) return send(res, 200, SVG, 'image/svg+xml');
    if ((m = p.match(/^\/api\/floors\/(\d+)$/))) return send(res, 200, flr(+m[1]));
    if ((m = p.match(/^\/api\/qr\/(.+)$/))) {
      const q = state.qr.find((x) => x.token === m[1]);
      return q ? send(res, 200, { point: q, floor: flr(q.floor_id), building: bld }) : send(res, 404, { error: 'QR-код не найден' });
    }
    if ((m = p.match(/^\/api\/floors\/(\d+)\/qr-points$/))) {
      if (req.method === 'POST') {
        const id = ++state.seq, token = `QR-T${id}`;
        const q = { id, floor_id: +m[1], building_id: 1, token, description: '', is_active: true, ...body, url: `http://localhost/building/1/floor/${m[1]}/point/${token}` };
        state.qr.push(q); return send(res, 201, q);
      }
      return send(res, 200, state.qr.filter((q) => q.floor_id === +m[1]));
    }
    if ((m = p.match(/^\/api\/qr-points\/(\d+)\/image$/))) {
      return send(res, 200, Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==', 'base64'), 'image/png');
    }
    if ((m = p.match(/^\/api\/qr-points\/(\d+)$/))) {
      const i = state.qr.findIndex((q) => q.id === +m[1]);
      if (i < 0) return send(res, 404, { error: 'Не найдено' });
      if (req.method === 'DELETE') { state.qr.splice(i, 1); res.writeHead(204); return res.end(); }
      Object.assign(state.qr[i], body); return send(res, 200, state.qr[i]);
    }
    if ((m = p.match(/^\/api\/floors\/(\d+)\/objects$/))) {
      const fid = +m[1];
      if (req.method === 'GET') {
        const nodes = state.obj.node.filter((n) => n.floor_id === fid), ids = new Set(nodes.map((n) => n.id));
        return send(res, 200, { sensors: state.obj.sensor.filter((o) => o.floor_id === fid), cameras: state.obj.camera.filter((o) => o.floor_id === fid), nodes,
          edges: state.obj.edge.filter((e) => ids.has(e.from_node_id) || ids.has(e.to_node_id)).map(edgeView), hazards: [] });
      }
      const { kind, ...rest } = body; const id = ++state.seq;
      if (kind === 'edge') {
        const a = state.obj.node.find((n) => n.id === rest.from_node_id), b = state.obj.node.find((n) => n.id === rest.to_node_id);
        if (state.obj.edge.some((e) => (e.from_node_id === a.id && e.to_node_id === b.id) || (e.from_node_id === b.id && e.to_node_id === a.id))) return send(res, 409, { error: 'Эти узлы уже соединены' });
        const same = a.floor_id === b.floor_id, length = same ? Math.max(Math.hypot(a.x - b.x, a.y - b.y), 0.01) : (rest.length || 10);
        const e = { id, from_node_id: a.id, to_node_id: b.id, length, width: 1.2, base_weight: length, state: 'open' };
        state.obj.edge.push(e); return send(res, 201, edgeView(e));
      }
      const defaults = { sensor: { type: 'smoke', state: 'normal', radius: 40, device_id: null, last_value: null, last_reading_at: null },
        camera: { direction: 0, fov: 90, status: 'active', device_id: null }, node: { type: 'junction' } }[kind];
      const o = { id, floor_id: fid, ...defaults, ...rest }; state.obj[kind].push(o); return send(res, 201, o);
    }
    if ((m = p.match(/^\/api\/objects\/(\w+)\/(\d+)$/))) {
      const list = state.obj[m[1]], i = list.findIndex((o) => o.id === +m[2]);
      if (i < 0) return send(res, 404, { error: 'Не найдено' });
      if (req.method === 'DELETE') { list.splice(i, 1); if (m[1] === 'node') state.obj.edge = state.obj.edge.filter((e) => e.from_node_id !== +m[2] && e.to_node_id !== +m[2]); res.writeHead(204); return res.end(); }
      const { kind, ...rest } = body; Object.assign(list[i], rest); if (m[1] === 'node') recomputeEdges();
      return send(res, 200, m[1] === 'edge' ? edgeView(list[i]) : list[i]);
    }
    if (p === '/api/routes/calculate') {
      if (!state.qr.some((q) => q.token === body.qr_token)) return send(res, 404, { error: 'QR-код не найден или отключён' });
      const base = { route_type: 'demonstration', label: LABEL, simulation_active: state.sim.status === 'running', calculated_at: new Date().toISOString(), excluded_passages: 0, penalized_passages: 0 };
      if (state.routeMode === 'none') return send(res, 200, { ...base, found: false, message: 'Алгоритм не нашёл проходимого маршрута по имеющимся данным. Следуйте указаниям персонала и официальному плану эвакуации.', segments: [], length: 0, cost: 0 });
      const pts = state.routeMode === 'a' ? [[200, 300], [500, 300], [800, 300]] : [[200, 300], [500, 300], [500, 120], [800, 150]];
      return send(res, 200, { ...base, found: true, message: 'Маршрут рассчитан', length: state.routeMode === 'a' ? 600 : 740, cost: 700,
        segments: [{ floor_id: 1, floor_number: 1, points: pts }], exit: { node_id: 13, name: 'Выход A', floor_id: 1, floor_number: 1 } });
    }
    if (p === '/api/simulation/state') {
      const fid = +(url.searchParams.get('floor_id') || 0), sim = state.sim;
      if (sim.status === 'running') sim.time += 5;
      const active = sim.status !== 'idle';
      const sensors = fid ? state.obj.sensor.filter((o) => o.floor_id === fid).map((o) => ({ ...o, state: active && sim.time >= 15 ? 'alarm' : o.state, last_temperature: active ? 20 + sim.time : null, last_smoke: null, last_flame: null })) : [];
      const zones = active && sim.params ? [{ floor_id: sim.params.floor_id, x: sim.params.x, y: sim.params.y, radius: 40, kind: 'fire', level: 2 }, { floor_id: sim.params.floor_id, x: sim.params.x, y: sim.params.y, radius: 90, kind: 'smoke', level: 2 }] : [];
      return send(res, 200, { status: sim.status, session_id: active ? 1 : 0, building_id: 1, params: sim.params, time: sim.time, ignited: active ? 2 : 0, zones, nodes: [], sensors, events: sim.events });
    }
    if ((m = p.match(/^\/api\/simulation\/(start|pause|resume|stop|reset)$/))) {
      const sim = state.sim, op = m[1], ev = (kind, detail = {}) => sim.events.push({ id: ++state.seq, sim_time: sim.time, kind, detail });
      if (op === 'start') { sim.status = 'running'; sim.time = 0; sim.params = { floor_id: body.floor_id, x: body.x, y: body.y, intensity: body.intensity, ventilation: body.ventilation, speed: body.speed }; sim.events = []; ev('ignition'); }
      else if (op === 'pause') { if (sim.status !== 'running') return send(res, 409, { error: 'симуляция не запущена' }); sim.status = 'paused'; ev('paused'); }
      else if (op === 'resume') { if (sim.status !== 'paused') return send(res, 409, { error: 'симуляция не на паузе' }); sim.status = 'running'; ev('resumed'); }
      else if (op === 'stop') { sim.status = 'stopped'; ev('stopped'); }
      else { sim.status = 'idle'; sim.time = 0; sim.params = null; sim.events = []; }
      return send(res, 200, { status: sim.status });
    }
    if (p === '/api/devices' && req.method === 'GET') return send(res, 200, state.devices);
    if (p === '/api/devices' && req.method === 'POST') {
      state.devices = [{ id: 1, device_id: `SENS-${body.sensor_id}`, kind: 'sensor', sensor_id: body.sensor_id, sensor_name: '', is_active: true, allowed_ops: ['readings', 'status'], has_active_token: true, last_used_at: null }];
      return send(res, 201, { device: state.devices[0], token: 'qd_MOCKTOKEN0123456789', note: 'Токен показывается один раз.' });
    }
    if ((m = p.match(/^\/api\/devices\/(\d+)\/revoke$/))) { state.devices.forEach((d) => { d.has_active_token = false; d.is_active = false; }); res.writeHead(204); return res.end(); }
    if (p.startsWith('/api/')) return send(res, 404, { error: 'нет в моке' });

    let file = p;
    if (p === '/' || /^\/building\//.test(p)) file = '/guest/index.html';
    else if (p === '/admin/' || p === '/admin') file = '/admin/index.html';
    const abs = path.join(webRoot, file);
    if (!abs.startsWith(webRoot) || !fs.existsSync(abs) || fs.statSync(abs).isDirectory()) return send(res, 404, 'not found', 'text/plain');
    const types = { '.js': 'text/javascript', '.css': 'text/css', '.html': 'text/html; charset=utf-8' };
    send(res, 200, fs.readFileSync(abs), types[path.extname(abs)] || 'application/octet-stream');
  });
  return new Promise((resolve) => server.listen(port, '127.0.0.1', () => resolve({ server, port: server.address().port, state })));
}
