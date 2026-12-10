// The element picker on a phone: an owner opens the preview from the dashboard,
// reaches a modal by tapping, picks a button inside it and copies a reference
// to its source, which points the assistant at the right template, line and
// column.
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
async function copy(page) {
  await page.getByRole('button', { name: 'Copy', exact: true }).tap();
  await expect(page.locator('.st')).toContainText('Copied');
  return page.evaluate(() => navigator.clipboard.readText());
}
// at returns the template source from a 1-based line and column.
const at = (src, line, col) => [...src.split('\n')[line - 1]].slice(col - 1).join('');

test('pick a button inside a modal on a phone and copy where its source is', async () => {
  const page = await owner.ctx.newPage();
  const saves = [];
  page.on('request', (r) => { if (r.method() === 'POST' && r.url().includes('/_rx/pick')) saves.push(r.url()); });
  await openPreview(page);
  await expect(page.getByRole('heading', { name: 'Blue Mug' })).toBeVisible();

  // Browse mode leaves the page alone: tapping Reviews opens the dialog.
  expect(await page.evaluate(() => window.__rxPicker.mode)).toBe('browse');
  await page.getByRole('button', { name: 'Reviews' }).tap();
  await expect(page.locator('#rv')).toHaveJSProperty('open', true);

  // The launcher follows the modal; Pick mode selects without pressing the button.
  await expect(page.locator('#rv #rx-picker')).toBeAttached();
  await launcher(page).tap();
  await expect.poll(() => page.evaluate(() => window.__rxPicker.mode)).toBe('pick');
  await page.locator('#send').tap();
  await expect.poll(() => selectedId(page)).toBe('send');
  await expect(page.locator('#rv')).toHaveJSProperty('open', true);

  // Bigger is the dialog; smaller is its first child, the heading; tapping the button selects it again.
  await page.getByRole('button', { name: 'Select the bigger area' }).tap();
  await expect.poll(() => selectedId(page)).toBe('rv');
  await page.getByRole('button', { name: 'Select a smaller part' }).tap();
  await expect.poll(() => selectedId(page)).toBe('H2');
  await page.locator('#send').tap();
  await expect.poll(() => selectedId(page)).toBe('send');
  await expect(page.locator('.ttl')).toHaveText('Button "Send review"');

  const clip = await copy(page);
  expect(clip).toContain('Renoxium element to change');
  expect(clip).toContain(`App: ${app} (preview)`);
  expect(clip).toContain('Page: /products/1');
  expect(clip).toContain(`Source: template "product", line ${SEND_LINE}, column 1`);
  expect(clip).toContain('Element: <button id="send">');
  expect(clip).toContain('Text: "Send review"');
  expect(clip).toContain('Inside: Dialog "Write a review"');
  expect(clip).toContain('Opened by tapping: "Reviews"');
  expect(clip).not.toContain('/pick/');

  // The place in the copied text is where the assistant finds the element.
  const parts = await agent.call('get_app_parts', { app, paths: ['templates.product'] });
  const template = parts.parts['templates.product'];
  expect(at(template, SEND_LINE, 1).startsWith('<button id="send">')).toBe(true);

  // Text from a data row: the heading inside {{range}} is on line 4, after the action.
  await page.evaluate(() => document.getElementById('rv').close());
  await page.getByRole('heading', { name: 'Blue Mug' }).tap();
  await expect.poll(() => selectedId(page)).toBe('H1');
  const clip2 = await copy(page);
  expect(clip2).toContain('Source: template "product", line 4, column 20');
  expect(clip2).toContain('Text: "Blue Mug"');
  expect(at(template, 4, 20).startsWith('<h1>')).toBe(true);

  expect(saves).toEqual([]); // nothing is saved: the text is the reference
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
