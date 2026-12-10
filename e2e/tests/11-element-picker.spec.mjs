// The element picker on a phone: an owner opens the preview from the dashboard,
// reaches a modal by tapping, picks a button inside it, steps to a bigger and
// smaller part, and "Select element" copies its short code and closes the
// picker. The assistant reads the code with get_pick.
import { test, expect } from '@playwright/test';
import { RENOXIUM } from '../env.mjs';
import { person, signUp, email, unique, connectAgent, builder } from '../lib.mjs';

// The template's lines matter: a pick names the line of its start tag.
const PRODUCT = [
  '<!doctype html>',
  '<html><head><meta name="viewport" content="width=device-width,initial-scale=1"><title>Product</title></head>',
  '<body>',
  '{{range .products}}<h1>{{.name}}</h1>{{end}}',
  '<button id="reviews" onclick="rv.showModal()">Reviews</button>',
  '<dialog id="rv">',
  '<h2>Write a review</h2>',
  '<button id="send">Send review</button>',
  '</dialog>',
  '<div style="height:2400px"></div>',
  '</body></html>',
].join('\n');
const SEND_LINE = PRODUCT.split('\n').findIndex((l) => l.includes('id="send"')) + 1;

const PHONE = { viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true, permissions: ['clipboard-read', 'clipboard-write'] };

let owner, agent, app, version;

test.describe.configure({ mode: 'serial' });

test.beforeAll(async ({ browser }) => {
  owner = await person(browser, PHONE);
  await signUp(owner.page, email('picker'));
  agent = await builder((await connectAgent(owner.page)).access_token);
  app = unique('pick');
  await agent.call('create_app', { app });
  const res = await agent.call('apply_change', { app, definition: {
    tables: [{ name: 'products', columns: [{ name: 'name', type: 'text' }] }],
    seed: { products: [{ name: 'Blue Mug' }] },
    templates: { product: PRODUCT },
    scripts: { product: "function handle(req){ return {template: 'product', data: {products: db.query('SELECT name FROM products WHERE id = ?', Number(req.params.id))}}; }" },
    routes: [{ method: 'GET', path: '/products/:id', script: 'product' }],
  } });
  expect(res.ok, JSON.stringify(res.problems)).toBe(true);
  version = res.version;
});
test.afterAll(async () => { await agent?.close(); await owner?.ctx.close(); });

// openPreview opens the preview the way the owner does, from the dashboard link.
async function openPreview(page, path = '/products/1') {
  await page.goto(`${RENOXIUM}/apps/${app}/preview${path}`);
  await expect(page.locator('#rx-picker')).toBeAttached();
}
const launcher = (page) => page.getByRole('button', { name: 'Pick an element' });
const selectedId = (page) => page.evaluate(() => window.__rxPicker.selected && (window.__rxPicker.selected.id || window.__rxPicker.selected.tagName));

// pick taps el in Pick mode, then "Select element", and returns the copied code
// once the picker is back in browse mode. between runs while the card is open.
async function pick(page, el, between) {
  await launcher(page).tap();
  await expect.poll(() => page.evaluate(() => window.__rxPicker.mode)).toBe('pick');
  await el.tap();
  const card = page.getByRole('dialog', { name: 'Picked element' });
  await expect(card).toBeVisible();
  expect(await page.evaluate(() => window.__rxPicker.mode)).toBe('pick'); // a tap alone copies nothing
  if (between) await between();
  const saved = page.waitForResponse((r) => r.request().method() === 'POST' && r.url().endsWith('/_rx/pick'));
  await card.getByRole('button', { name: 'Select element' }).tap();
  expect((await saved).status()).toBe(200);
  await expect(card).toBeHidden();
  await expect(page.locator('#rx-picker .toast')).toContainText('Copied');
  await expect.poll(() => page.evaluate(() => window.__rxPicker.mode)).toBe('browse');
  const code = await page.evaluate(() => navigator.clipboard.readText());
  expect(code).toMatch(/^[A-Z2-9]{8}$/);
  expect(await page.evaluate(() => window.__rxPicker.code)).toBe(code);
  return code;
}

test('pick a button inside a modal on a phone, step bigger and smaller, then Select copies its code and closes', async () => {
  const page = await owner.ctx.newPage();
  await openPreview(page);
  await expect(page.getByRole('heading', { name: 'Blue Mug' })).toBeVisible();

  // Browse mode leaves the page alone: tapping Reviews opens the dialog.
  expect(await page.evaluate(() => window.__rxPicker.mode)).toBe('browse');
  await page.getByRole('button', { name: 'Reviews' }).tap();
  await expect(page.locator('#rv')).toHaveJSProperty('open', true);

  // The launcher follows the modal; a tap in Pick mode picks without pressing the button.
  await expect(page.locator('#rv #rx-picker')).toBeAttached();
  const code = await pick(page, page.locator('#send'), async () => {
    await expect.poll(() => selectedId(page)).toBe('send');
    await expect(page.locator('#rx-picker .ttl')).toHaveText('Button "Send review"');
    // Bigger is the dialog; smaller is its first child, the heading; tapping the button selects it again.
    await page.getByRole('button', { name: 'Select the bigger area' }).tap();
    await expect.poll(() => selectedId(page)).toBe('rv');
    await page.getByRole('button', { name: 'Select a smaller part' }).tap();
    await expect.poll(() => selectedId(page)).toBe('H2');
    await page.locator('#send').tap();
    await expect.poll(() => selectedId(page)).toBe('send');
  });
  await expect(page.locator('#rv')).toHaveJSProperty('open', true);

  // The assistant finds the element from the code alone.
  const got = await agent.call('get_pick', { code });
  expect(got.template).toBe('product');
  expect(got.line).toBe(SEND_LINE);
  expect(got.column).toBe(1);
  expect(got.start_tag).toBe('<button id="send">');
  expect(got.route).toBe('/products/:id');
  expect(JSON.stringify(got.state.overlay)).toContain('Write a review');
  expect(JSON.stringify(got.trail)).toContain('Reviews');

  // Text from a data row: the heading inside {{range}} is on line 4, after the action.
  await page.evaluate(() => document.getElementById('rv').close());
  const code2 = await pick(page, page.getByRole('heading', { name: 'Blue Mug' }));
  expect(code2).not.toBe(code);
  const got2 = await agent.call('get_pick', { code: code2 });
  expect([got2.line, got2.column]).toEqual([4, 20]);
  expect(got2.text_in_template).toBe(false);
  expect(JSON.stringify(got2.data_rows)).toContain('products');

  // The code's page shows the pick to its owner.
  await page.goto(`${RENOXIUM}/pick/${code}`);
  await expect(page.locator('body')).toContainText('product');
  await page.close();
});

test('in Pick mode a one-finger swipe scrolls the page and selects nothing', async () => {
  const page = await owner.ctx.newPage();
  await openPreview(page);
  await launcher(page).tap();
  await expect.poll(() => page.evaluate(() => window.__rxPicker.mode)).toBe('pick');
  const cdp = await owner.ctx.newCDPSession(page);
  const touch = (type, y) => cdp.send('Input.dispatchTouchEvent', { type, touchPoints: type === 'touchEnd' ? [] : [{ x: 200, y, id: 1 }] });
  await touch('touchStart', 600);
  for (let y = 600; y >= 200; y -= 20) { await touch('touchMove', y); await page.waitForTimeout(16); }
  await touch('touchEnd', 200);
  await expect.poll(() => page.evaluate(() => window.scrollY)).toBeGreaterThan(100);
  expect(await page.evaluate(() => window.__rxPicker.selected)).toBeNull();
  expect(await page.evaluate(() => window.__rxPicker.mode)).toBe('pick');
  await page.close();
});
