// Local design audit (not part of the suite): crawls every signed-in screen at
// 375, 768 and 1280 px, records layout problems and takes screenshots.
// Run: cd e2e && npx playwright test --config _audit/config.mjs
import fs from 'node:fs';
import path from 'node:path';
import { test } from '@playwright/test';
import { audit } from './audit-fn.mjs';
import { OPERATOR } from '../env.mjs';
import { person, ownerWithStore, signUp, signIn, email, storeExample } from '../lib.mjs';

const OUT = process.env.AUDIT_OUT || '/tmp/audit';
const WIDTHS = [375, 768, 1280];
const SKIP = /\/(export|growth\.csv|data-stage|preview|payments\/connect|cover\.jpg|files\/)|\/logout|\.(csv|zip|json|txt)$/;
const DASH = /^\/(\?|$)|^\/(apps|account|billing|operator|academy|templates|support|errors|connect|pick|invite|transfer)(\/|$|\?)/;

test.setTimeout(30 * 60_000);

// pattern collapses ids so each kind of screen is visited once per role.
const pattern = (p) => p.replace(/\/t\/([^/]+)\/\d+/, '/t/$1/{id}').replace(/\/academy\/[^/?]+/, '/academy/{lesson}')
  .replace(/\/templates\/[^/?]+/, '/templates/{x}').replace(/\/account\/whatsapp\/\d+/, '/account/whatsapp/{id}').replace(/\?.*$/, '');

async function crawl(role, page, starts) {
  const seen = new Map();
  const queue = [...starts];
  const results = [];
  while (queue.length) {
    const url = queue.shift();
    const key = pattern(url);
    if (seen.has(key) || SKIP.test(url) || !DASH.test(url)) continue;
    seen.set(key, url);
    const row = { role, route: key, url, widths: {} };
    for (const w of WIDTHS) {
      await page.setViewportSize({ width: w, height: 900 });
      let status = 0;
      try { status = (await page.goto(url, { waitUntil: 'load' }))?.status() || 0; } catch (e) { row.error = String(e).slice(0, 200); break; }
      await page.waitForTimeout(150);
      const a = await audit(page);
      a.status = status;
      a.final = new URL(page.url()).pathname;
      if (w === 1280) for (const l of a.links) if (!seen.has(pattern(l))) queue.push(l);
      delete a.links;
      row.widths[w] = a;
      const file = path.join(OUT, 'shots', `${role}${key.replace(/[/{}?=]+/g, '_')}_${w}.jpg`);
      // On a laptop the main column scrolls by itself: make the window as tall as it for the picture.
      const tall = await page.evaluate(() => Math.max(document.documentElement.scrollHeight, ...[...document.querySelectorAll('.appmain,.sidenav')].map((e) => e.scrollHeight + e.getBoundingClientRect().top + 24)));
      if (w >= 1000 && tall > 900) await page.setViewportSize({ width: w, height: Math.min(tall, 6000) });
      await page.screenshot({ path: file, fullPage: true, type: 'jpeg', quality: 60 });
    }
    results.push(row);
  }
  return results;
}

test('audit every signed-in screen', async ({ browser }) => {
  fs.mkdirSync(path.join(OUT, 'shots'), { recursive: true });
  const long = 'Al Noor Perfumes and Oud Trading Company of the Northern Emirates LLC';
  const shop = await ownerWithStore(browser, { app: 'alnoor-perfumes-and-oud-trading-co', shopName: long });
  // A second version waits for the owner's confirmation: the publish screen.
  const def = storeExample();
  def.seed.store[0].name = long;
  def.seed.products.push(...Array.from({ length: 40 }, (_, i) => ({ ...def.seed.products[0], name: `Extra long product name number ${i + 1} with Arabic oud, rose and saffron notes for testing`, price: 100 + i })));
  await shop.agent.call('apply_change', { app: shop.app, definition: def });
  const pub = await shop.agent.call('publish', { app: shop.app });
  const starts = ['/', new URL(pub.confirm_url).pathname + new URL(pub.confirm_url).search, `/apps/${shop.app}`, '/account', '/billing', '/account/whatsapp', '/account/whatsapp/agent',
    '/account/whatsapp/connect', '/academy', '/templates', '/support', '/errors', '/connect', `/apps/${shop.app}/transfer`, `/apps/${shop.app}/rename`, `/apps/${shop.app}/delete`,
    `/apps/${shop.app}/api/docs`, `/apps/${shop.app}/staff`, '/account/name'];
  const results = await crawl('owner', shop.page, starts);
  // The confirmation dialog, where the page has one.
  for (const w of [375, 1280]) {
    await shop.page.setViewportSize({ width: w, height: 800 });
    await shop.page.goto(`/apps/${shop.app}/t/products/1`);
    const del = shop.page.locator('.pagehead').getByRole('button', { name: 'Delete', exact: true });
    if (await del.count()) {
      await del.click();
      await shop.page.waitForTimeout(300);
      await shop.page.screenshot({ path: path.join(OUT, 'shots', `dialog_row_delete_${w}.jpg`), type: 'jpeg', quality: 70 });
      await shop.page.keyboard.press('Escape');
    }
  }

  const empty = await person(browser);
  await signUp(empty.page, email('empty'));
  results.push(...await crawl('empty', empty.page, ['/', '/account', '/billing', '/account/whatsapp']));

  const op = await person(browser);
  await signIn(op.page, OPERATOR);
  results.push(...await crawl('operator', op.page, ['/operator', '/operator/accounts', '/operator/apps', '/operator/growth', '/operator/growth/weeks', '/operator/growth/economics',
    '/operator/growth/templates', '/operator/resources', '/operator/usage', '/operator/prices', '/operator/whatsapp', '/operator/whatsapp/account', '/account']));
  fs.writeFileSync(path.join(OUT, 'audit.json'), JSON.stringify(results, null, 1));
});
