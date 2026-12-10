// The element picker on a phone: an owner opens the preview from the dashboard,
// reaches a modal by tapping, picks a button inside it, and the assistant reads
// the pick back with get_pick. Then the ways it can go wrong.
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
const useIt = (page) => page.getByRole('button', { name: /^(Use this element|Try again)$/ });

test('pick a button inside a modal on a phone, and the assistant finds its source', async () => {
  const page = await owner.ctx.newPage();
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

  // Parent is the dialog; its first child is the heading; tapping the button selects it again.
  await page.getByRole('button', { name: '↑ Parent' }).tap();
  await expect.poll(() => selectedId(page)).toBe('rv');
  await page.getByRole('button', { name: '↓ Child' }).tap();
  await expect.poll(() => selectedId(page)).toBe('H2');
  await page.locator('#send').tap();
  await expect.poll(() => selectedId(page)).toBe('send');

  await useIt(page).tap();
  await expect(page.locator('.code')).toContainText(/Code [A-Z0-9]+/);
  await page.locator('textarea.note').fill('make it green');
  await page.getByRole('button', { name: 'Copy' }).tap();
  await expect(page.getByRole('button', { name: 'Copied' })).toBeVisible();
  const clip = await page.evaluate(() => navigator.clipboard.readText());
  expect(clip).toContain('make it green');
  const code = clip.match(/\/pick\/([A-Z0-9]+)/i)[1];
  await expect(page.locator('.code')).toContainText(code);

  // The assistant reads the pick back. The note is saved by a second request.
  let pick;
  await expect.poll(async () => (pick = await agent.call('get_pick', { code })).note).toBe('make it green');
  expect(pick.template).toBe('product');
  expect(pick.line).toBe(SEND_LINE);
  expect(pick.route).toBe('/products/:id');
  expect(pick.params.id).toBe('1');
  expect(pick.state.overlay.label).toBe('Write a review');
  expect(pick.trail[0].text).toBe('Reviews');
  expect(pick.start_tag).toContain('id="send"');

  // The owner's page for the link.
  const link = await owner.ctx.newPage();
  await link.goto(`/pick/${code}`);
  await expect(link.locator('body')).toContainText('Send review');
  await expect(link.locator('body')).toContainText('make it green');
  await link.close();

  // Text that comes from a data row: pick it behind the closed dialog.
  await page.evaluate(() => document.getElementById('rv').close());
  await page.getByRole('heading', { name: 'Blue Mug' }).tap();
  await expect.poll(() => selectedId(page)).toBe('H1');
  await useIt(page).tap();
  await expect(page.locator('textarea.note')).toBeVisible(); // the saved sheet, not the code of the first pick
  const code2 = (await page.locator('.code').innerText()).replace('Code ', '').trim();
  const named = await agent.call('get_pick', { code: code2 });
  expect(named.text_in_template).toBe(false);
  expect(named.data_rows).toContainEqual({ table: 'products', column: 'name', row: 1 });

  // Two lines inserted above the button: the pick is found again, further down.
  const edit = await agent.call('edit_app', { app, base_version: version, edits: [
    { target: 'templates.product', old_text: '<dialog id="rv">', new_text: '<p>One</p>\n<p>Two</p>\n<dialog id="rv">' }] });
  expect(edit.ok, JSON.stringify(edit.problems)).toBe(true);
  const moved = await agent.call('get_pick', { code });
  expect(moved.moved_from).toBe(SEND_LINE);
  expect(moved.line).toBe(SEND_LINE + 2);

  // A code that is not in this account says so, without telling more.
  await expect(agent.call('get_pick', { code: 'ZZZZZZZZ' })).rejects.toThrow('No pick with this code in your Renoxium account');
  await page.close();
});

// intoSheet opens the preview, switches to Pick mode and picks the heading.
async function pickHeading(page) {
  await openPreview(page);
  await launcher(page).tap();
  await page.getByRole('heading', { name: 'Blue Mug' }).tap();
  await expect.poll(() => selectedId(page)).toBe('H1');
}

test('closing the share sheet is not an error', async () => {
  const page = await owner.ctx.newPage();
  await page.addInitScript(() => {
    window.__shares = 0;
    navigator.share = () => { window.__shares++; return Promise.reject(new DOMException('', 'AbortError')); };
  });
  await pickHeading(page);
  await useIt(page).tap();
  await expect(page.locator('.code')).toContainText(/Code [A-Z0-9]+/);
  await page.getByRole('button', { name: 'Share' }).tap();
  await expect.poll(() => page.evaluate(() => window.__shares)).toBe(1);
  await expect(page.locator('.msg')).toBeHidden();
  await expect(page.locator('textarea.manual')).toBeHidden();
  await page.close();
});

test('a failed save says so and Try again works', async () => {
  const page = await owner.ctx.newPage();
  await pickHeading(page);
  await page.route('**/_rx/pick', (r) => r.fulfill({ status: 500 }));
  await useIt(page).tap();
  await expect(page.locator('.msg')).toHaveText('Could not save (HTTP 500).');
  await expect(page.getByRole('button', { name: 'Try again' })).toBeVisible();
  await page.unroute('**/_rx/pick');
  await page.getByRole('button', { name: 'Try again' }).tap();
  await expect(page.locator('.code')).toContainText(/Code [A-Z0-9]+/);
  await expect(page.locator('.msg')).toBeHidden();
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
