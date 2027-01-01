// Local screenshots for the text-direction and help-spacing check (390 px phone).
import { test } from '@playwright/test';
import { person } from '../lib.mjs';
import { appURL } from '../env.mjs';
const OUT = process.env.AUDIT_OUT || '/tmp/dirshots';
test('shots', async ({ browser }) => {
  const p = await person(browser, { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true, deviceScaleFactor: 2 });
  const first = async (app, table) => { await p.page.goto(`/apps/${app}`); await p.page.goto(`/apps/${app}/t/${table}`); const h = await p.page.$$eval('a[href]', (a) => a.map((x) => x.getAttribute('href'))); return h.find((x) => new RegExp(`/t/${table}/\\d+$`).test(x)) || `/apps/${app}/t/${table}/1`; };
  const shot = async (url, name, fill) => {
    await p.page.goto(url); await p.page.waitForTimeout(500);
    if (fill) await fill(p.page);
    await p.page.screenshot({ path: `${OUT}/${name}.png`, fullPage: true });
    console.log(name, p.page.url());
  };
  await p.page.waitForTimeout(8000);
  await shot('/login', 'login-phone-help');
  await shot(await first('demo-booking-uae', 'staff'), 'staff-form');
  await shot(await first('demo-home-service-uae', 'business'), 'business-form-ar');
  await shot(await first('demo-store-uae', 'products'), 'product-form-ar');
  await shot(appURL('demo-pet-uae') + '/', 'pet-site');
});
