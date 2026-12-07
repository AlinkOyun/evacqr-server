// Браузерная проверка интерфейса на мок-сервере. Требуется Playwright и Chromium.
//   PLAYWRIGHT_BROWSERS_PATH=... node web/tests/e2e/run.mjs
import { createRequire } from 'node:module';
import assert from 'node:assert/strict';
import { start } from './mock-server.mjs';

const require = createRequire(process.env.PLAYWRIGHT_MODULES || '/opt/npm-tools/node_modules/');
const { chromium } = require('playwright');

const { server, port, state } = await start();
const base = `http://127.0.0.1:${port}`;
const browser = await chromium.launch();
const errors = [];
const watch = (page) => {
  page.on('pageerror', (e) => errors.push(`pageerror: ${e.message}`));
  page.on('console', (m) => {
    // 404 на заведомо неизвестный QR-код ожидаем: так браузер логирует любой ответ 4xx
    if (m.type() === 'error' && !/status of 404/.test(m.text())) errors.push(`console: ${m.text()}`);
  });
};
let step = 'старт';
const ok = (name) => console.log(`ok  ${name}`);

try {
  // ---------- гость ----------
  {
    const page = await (await browser.newContext({ viewport: { width: 390, height: 780 }, hasTouch: true })).newPage();
    watch(page);
    step = 'гость: QR-ссылка';
    await page.goto(`${base}/building/1/floor/1/point/QR-AAAAAA`);
    await page.waitForSelector('.you-here');
    assert.equal(await page.textContent('#building-name'), 'ТЦ Тест');
    assert.equal(await page.locator('#floors button').count(), 2);
    assert.equal(await page.getAttribute('#floors button:nth-child(1)', 'aria-current'), 'true');
    ok('QR-ссылка открывает нужный этаж и показывает «Вы здесь»');

    // позиция маркера на экране соответствует доле координат (200/1000, 300/600) внутри плана
    const frac = await page.evaluate(() => {
      const img = document.querySelector('#viewer image').getBoundingClientRect();
      const m = document.querySelector('.you-dot').getBoundingClientRect();
      return { fx: (m.x + m.width / 2 - img.x) / img.width, fy: (m.y + m.height / 2 - img.y) / img.height };
    });
    assert.ok(Math.abs(frac.fx - 0.2) < 0.01 && Math.abs(frac.fy - 0.5) < 0.01, JSON.stringify(frac));
    ok('маркер стоит в сохранённых координатах плана');

    await page.click('#zoom-in'); await page.click('#zoom-in');
    const frac2 = await page.evaluate(() => {
      const img = document.querySelector('#viewer image').getBoundingClientRect();
      const m = document.querySelector('.you-dot').getBoundingClientRect();
      return { fx: (m.x + m.width / 2 - img.x) / img.width, fy: (m.y + m.height / 2 - img.y) / img.height, w: m.width };
    });
    assert.ok(Math.abs(frac2.fx - 0.2) < 0.01 && Math.abs(frac2.fy - 0.5) < 0.01, JSON.stringify(frac2));
    ok('после масштабирования маркер остаётся на том же месте плана');

    await page.click('#floors button:nth-child(2)');
    await page.waitForFunction(() => !document.querySelector('.you-here'));
    ok('на другом этаже «Вы здесь» не переносится');

    step = 'гость: неизвестный QR';
    await page.goto(`${base}/building/1/floor/1/point/NOPE`);
    await page.waitForSelector('#message:not([hidden])');
    ok('неизвестный QR показывает понятное сообщение');
    assert.equal(await page.evaluate(() => window.PWNED), undefined);
    ok('скрипт внутри SVG не выполнился');
  }

  // ---------- гость: демонстрационный маршрут ----------
  {
    const page = await (await browser.newContext({ viewport: { width: 390, height: 780 }, hasTouch: true })).newPage();
    watch(page);
    step = 'гость: маршрут';
    state.routeMode = 'a';
    await page.goto(`${base}/building/1/floor/1/point/QR-AAAAAA`);
    await page.waitForSelector('.you-here');
    assert.equal(await page.isVisible('#route-btn'), true);
    await page.click('#route-btn');
    await page.waitForSelector('.route-line', { state: 'attached' });
    const panelText = await page.textContent('#route-panel');
    assert.match(panelText, /ДЕМО/);
    assert.match(panelText, /не подтверждённый маршрут эвакуации/);
    assert.doesNotMatch(panelText, /безопасн/i);
    assert.ok(await page.locator('.exit-tag').count() === 1);
    assert.ok(await page.locator('#floors button.has-route').count() >= 1);
    ok('маршрут показан с пометкой «ДЕМО» и без слова «безопасный»');

    const sig1 = await page.getAttribute('.route-line', 'points');
    state.routeMode = 'b';
    await page.waitForFunction((s) => document.querySelector('.route-line')?.getAttribute('points') !== s, sig1, { timeout: 8000 });
    await page.waitForSelector('.route-changed', { state: 'attached' });
    ok('маршрут обновляется автоматически и посетитель видит, что он изменился');

    state.routeMode = 'none';
    await page.waitForFunction(() => document.querySelector('.route-none') && !document.querySelector('.route-line'), null, { timeout: 8000 });
    assert.match(await page.textContent('.route-none'), /не нашёл проходимого маршрута/);
    assert.doesNotMatch(await page.textContent('#route-panel'), /безопасн/i);
    ok('если маршрута нет, система прямо сообщает об этом и не рисует линию');

    await page.click('.route-close');
    await page.waitForSelector('#route-panel', { state: 'hidden' });
    assert.equal(await page.isVisible('#route-btn'), true);
    state.routeMode = 'a';

    // без QR-кода кнопки маршрута нет: неизвестно, откуда строить путь
    await page.goto(`${base}/`);
    await page.waitForSelector('#floors button');
    assert.equal(await page.isVisible('#route-btn'), false);
    ok('без QR-кода кнопка маршрута не показывается');
  }

  // ---------- администратор ----------
  {
    const page = await (await browser.newContext({ viewport: { width: 1360, height: 860 } })).newPage();
    watch(page);
    step = 'админ: редактор';
    await page.goto(`${base}/admin/#/editor/1`);
    await page.waitForSelector('.pt');
    ok('редактор загрузил план и QR-точку');

    const stage = page.locator('.editor-stage .viewer');
    const box = await stage.boundingBox();
    const toScreen = async (x, y) => page.evaluate(([x, y]) => {
      const img = document.querySelector('.editor-stage image').getBoundingClientRect();
      return { x: img.x + (x / 1000) * img.width, y: img.y + (y / 600) * img.height };
    }, [x, y]);
    const tapPlan = async (x, y) => { const p = await toScreen(x, y); await page.mouse.click(p.x, p.y); };

    step = 'админ: датчик';
    await page.click('button:has-text("Датчик")');
    await tapPlan(500, 150);
    await page.waitForSelector('.sp-sensor');
    assert.equal(state.obj.sensor.length, 1);
    assert.ok(Math.abs(state.obj.sensor[0].x - 500) < 3 && Math.abs(state.obj.sensor[0].y - 150) < 3, JSON.stringify(state.obj.sensor[0]));
    ok('датчик создан в указанных координатах плана');

    await page.selectOption('#o-state', 'alarm');
    await page.click('button:has-text("Сохранить"):not(:has-text("изменения"))');
    await page.waitForSelector('.st-alarm');
    assert.ok(await page.locator('.zone-alarm').count() === 1);
    ok('состояние «тревога» рисует красный круг вокруг датчика');

    step = 'админ: камера';
    await page.click('button:has-text("Камера")');
    await tapPlan(700, 400);
    await page.waitForSelector('.sp-camera');
    await page.click('button:has-text("Указать направление")');
    await tapPlan(700, 100); // строго вверх
    await page.waitForFunction(() => document.querySelector('.cone'));
    await page.waitForTimeout(300);
    assert.ok(Math.abs(state.obj.camera[0].direction) < 1 || Math.abs(state.obj.camera[0].direction - 360) < 1, `direction=${state.obj.camera[0].direction}`);
    ok('направление камеры выбирается кликом по плану, рисуется сектор');

    step = 'админ: стабильность раскладки';
    const h0 = (await stage.boundingBox()).height;
    assert.ok(h0 > 500, `область плана слишком низкая: ${h0}`);
    ok('область плана занимает высоту окна');

    step = 'админ: граф';
    await page.click('button:has-text("Узел")');
    await tapPlan(300, 450); await tapPlan(600, 450); await tapPlan(900, 450);
    await page.waitForFunction(() => document.querySelectorAll('.sp-node').length === 3);
    await page.click('button:has-text("Связь")');
    for (const x of [300, 600, 900]) { const p = await toScreen(x, 450); await page.mouse.click(p.x, p.y); await page.waitForTimeout(150); }
    await page.waitForFunction(() => document.querySelectorAll('.edge-g').length === 2);
    assert.equal(state.obj.edge.length, 2);
    ok('два узла соединяются, связи строятся цепочкой');

    step = 'админ: перенос узла';
    await page.keyboard.press('Escape');
    await page.click('button:has-text("Выбор и перенос")');
    const before = state.obj.edge[0].length;
    const from = await toScreen(300, 450), to = await toScreen(300, 250);
    await page.mouse.move(from.x, from.y); await page.mouse.down(); await page.mouse.move(to.x, to.y, { steps: 6 }); await page.mouse.up();
    await page.waitForTimeout(400);
    const moved = state.obj.node[0];
    assert.ok(Math.abs(moved.y - 250) < 4, `y=${moved.y}`);
    assert.ok(state.obj.edge[0].length !== before);
    ok('перенос узла сохраняется, длина ребра пересчитана');

    step = 'админ: выбор ребра и удаление узла';
    const mid = await toScreen(450, 350);
    await page.mouse.click(mid.x, mid.y);
    await page.waitForSelector('text=Проход');
    ok('ребро выбирается щелчком по линии');
    assert.ok(Math.abs((await stage.boundingBox()).height - h0) < 2, 'область плана изменила размер при выборе объекта');
    ok('выбор объекта не меняет размер области плана');
    await page.click('.sp-node >> nth=0');
    await page.click('.obj-panel .dlg-actions button:has-text("Удалить")');
    await page.click('dialog button:has-text("Удалить")');
    await page.waitForTimeout(400);
    assert.equal(state.obj.node.length, 2);
    assert.equal(state.obj.edge.length, 1);
    ok('удаление узла удаляет и его рёбра');

    step = 'админ: слои';
    const layer = page.locator('.layer-check:has-text("Датчики") input');
    await layer.uncheck();
    assert.equal(await page.locator('.sp-sensor.layer-off').count(), 1);
    await layer.check();
    ok('слои скрываются и показываются');

    step = 'админ: QR-точки (пакетное сохранение)';
    await page.click('button:has-text("Добавить QR-точку")');
    await tapPlan(800, 500);
    await page.fill('#pt-name', 'Фудкорт');
    const saveAll = page.locator('.editor-bar button.btn-primary');
    assert.match(await saveAll.textContent(), /\(1\)/);
    // перенос существующей точки: (200,300) -> (260,360)
    const q0 = await toScreen(200, 300), q1 = await toScreen(260, 360);
    await page.mouse.move(q0.x, q0.y); await page.mouse.down(); await page.mouse.move(q1.x, q1.y, { steps: 6 }); await page.mouse.up();
    assert.match(await saveAll.textContent(), /\(2\)/);
    await saveAll.click();
    await page.waitForFunction(() => /^Сохранить изменения$/.test(document.querySelector('.editor-bar button.btn-primary').textContent));
    assert.equal(state.qr.length, 2);
    const created = state.qr.find((q) => q.name === 'Фудкорт');
    assert.ok(created && Math.abs(created.x - 800) < 3 && Math.abs(created.y - 500) < 3, JSON.stringify(created));
    assert.ok(Math.abs(state.qr[0].x - 260) < 3 && Math.abs(state.qr[0].y - 360) < 3, JSON.stringify(state.qr[0]));
    await page.waitForSelector('.qr-box img');
    ok('QR-точки: создание, перенос и пакетное сохранение; показан QR-код');
    page.once('dialog', (d) => d.accept());
    await page.click('.panel .dlg-actions button:has-text("Удалить точку")');
    await page.click('dialog button:has-text("Удалить")');
    await page.waitForFunction(() => document.querySelectorAll('.pt').length === 1);
    assert.equal(state.qr.length, 1);
    ok('QR-точка удаляется');

    step = 'админ: токен устройства';
    await page.click('.st-alarm .sp-dot, .sp-sensor .sp-dot >> nth=0', { force: true });
    await page.waitForSelector('#device-box');
    await page.click('#issue-token');
    await page.waitForSelector('#issued-token');
    assert.match(await page.inputValue('#issued-token'), /^qd_/);
    await page.click('#device-box button:has-text("Отозвать")');
    await page.click('dialog button:has-text("Удалить")');
    await page.waitForFunction(() => /отозван/.test(document.querySelector('#device-box').textContent));
    ok('токен устройства выдаётся один раз и отзывается');

    step = 'админ: симуляция';
    await page.goto(`${base}/admin/#/simulation/1`);
    await page.waitForSelector('#sim-start');
    assert.equal(await page.isDisabled('#sim-start'), true);
    const simStage = await page.locator('.editor-stage image').boundingBox();
    await page.mouse.click(simStage.x + simStage.width * 0.5, simStage.y + simStage.height * 0.5);
    await page.waitForSelector('.ign');
    assert.equal(await page.isDisabled('#sim-start'), false);
    await page.click('#sim-start');
    await page.waitForFunction(() => document.querySelector('#sim-status').textContent === 'Идёт');
    await page.waitForSelector('.sim-fire');
    await page.waitForSelector('.sp-sensor.st-alarm', { timeout: 10000 });
    assert.match(await page.textContent('#sim-events'), /Возгорание/);
    ok('симуляция запускается: видны очаг, зона огня и тревога датчика');

    await page.click('#sim-pause');
    await page.waitForFunction(() => document.querySelector('#sim-status').textContent === 'На паузе');
    const t1 = await page.textContent('#sim-clock');
    await page.waitForTimeout(2200);
    assert.equal(await page.textContent('#sim-clock'), t1);
    ok('на паузе модельное время не идёт');
    await page.click('#sim-pause');
    await page.waitForFunction(() => document.querySelector('#sim-status').textContent === 'Идёт');

    await page.selectOption('#sim-qr', { index: 1 });
    await page.waitForSelector('.route-line', { state: 'attached' });
    assert.match(await page.textContent('#sim-route-info'), /ДЕМО/);
    ok('на странице симуляции строится демонстрационный маршрут от QR-точки');

    await page.click('#sim-stop');
    await page.waitForFunction(() => document.querySelector('#sim-status').textContent === 'Остановлена');
    await page.click('#sim-reset');
    await page.waitForFunction(() => document.querySelector('#sim-status').textContent === 'Не запущена');
    await page.waitForFunction(() => document.querySelectorAll('.sim-fire').length === 0);
    ok('остановка и сброс возвращают систему в исходное состояние');

    step = 'админ: другие страницы';
    for (const h of ['#/', '#/buildings', '#/floors', '#/plans']) { await page.goto(`${base}/admin/${h}`); await page.waitForSelector('.content h1'); }
    ok('страницы панели открываются без ошибок');
    await page.screenshot({ path: '/tmp/admin-last.png' });
  }

  assert.deepEqual(errors, [], `ошибки в консоли браузера:\n${errors.join('\n')}`);
  ok('в консоли браузера нет ошибок');
} catch (e) {
  console.error(`FAIL на шаге «${step}»: ${e.message}`);
  if (errors.length) console.error('Ошибки браузера:\n' + errors.join('\n'));
  process.exitCode = 1;
} finally {
  await browser.close();
  server.close();
}
