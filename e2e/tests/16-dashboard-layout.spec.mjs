// Dashboard layout: the main signed-in screens never scroll sideways at
// phone, tablet and laptop widths, even with a long app name, and message
// boxes keep their text away from the edges. A wide table may scroll inside
// its own box; the page itself may not.
import { test, expect } from '@playwright/test';
import { OPERATOR } from '../env.mjs';
import { person, ownerWithStore, signIn } from '../lib.mjs';

const WIDTHS = [375, 768, 1280];

// overflow lists what sticks out of the window: the page's own extra width,
// and elements past either edge that no scrolling or clipping box holds.
const overflow = (page) => page.evaluate(() => {
  const W = document.documentElement.clientWidth;
  const out = [];
  if (document.documentElement.scrollWidth > W + 1) out.push(`page is ${document.documentElement.scrollWidth - W}px wider than the window`);
  const held = (el) => {
    for (let p = el.parentElement; p && p !== document.body; p = p.parentElement) {
      if (['auto', 'scroll', 'hidden', 'clip'].includes(getComputedStyle(p).overflowX)) return true;
    }
    return false;
  };
  for (const el of document.body.querySelectorAll('*')) {
    const r = el.getBoundingClientRect(), cs = getComputedStyle(el);
    if (!r.width || cs.position === 'fixed' || cs.visibility === 'hidden' || el.closest('dialog:not([open]),script,style,svg')) continue;
    if ((r.right > W + 1 || r.left < -1) && !held(el)) out.push(`${el.tagName.toLowerCase()}.${el.className} "${(el.innerText || '').trim().slice(0, 40)}"`);
  }
  for (const f of document.querySelectorAll('.flash')) {
    const cs = getComputedStyle(f);
    if (f.getBoundingClientRect().width && Math.min(parseFloat(cs.paddingLeft), parseFloat(cs.paddingRight)) < 12) out.push(`message box without padding: "${f.innerText.trim().slice(0, 40)}"`);
  }
  return out.slice(0, 10);
});

async function check(page, paths) {
  for (const w of WIDTHS) {
    await page.setViewportSize({ width: w, height: 860 });
    for (const p of paths) {
      await page.goto(p);
      expect(await overflow(page), `${p} at ${w}px`).toEqual([]);
    }
  }
}

test('owner and operator screens do not scroll sideways at 375, 768 and 1280 px', async ({ browser }) => {
  const shop = await ownerWithStore(browser, { app: 'long-name-perfumes-and-oud-trading', shopName: 'Al Noor Perfumes and Oud Trading Company of the Northern Emirates LLC' });
  // A second version waits for the owner: the publish confirmation with its warnings.
  const def = JSON.parse(JSON.stringify(shop.def));
  def.seed.store[0].name += ' (new)';
  await shop.agent.call('apply_change', { app: shop.app, definition: def });
  const pub = await shop.agent.call('publish', { app: shop.app });
  const a = `/apps/${shop.app}`;
  await check(shop.page, ['/', '/account', '/billing', '/templates', '/connect', new URL(pub.confirm_url).pathname + new URL(pub.confirm_url).search,
    a, `${a}/sales`, `${a}/status`, `${a}/t/products`, `${a}/t/products/1`, `${a}/t/products/new`, `${a}/t/texts`, `${a}/payments`, `${a}/plan`,
    `${a}/members`, `${a}/activity`, `${a}/domain`, `${a}/api`, `${a}/delete`, `${a}/visitors`]);

  const op = await person(browser);
  await signIn(op.page, OPERATOR);
  await check(op.page, ['/operator', '/operator/accounts', '/operator/apps', '/operator/growth', '/operator/resources', '/operator/usage', '/operator/whatsapp']);
});

test('scrollbars show only under the pointer, and showing one moves nothing', async ({ browser }) => {
  const shop = await ownerWithStore(browser, { app: 'hover-scrollbars' });
  const page = shop.page;
  await page.setViewportSize({ width: 1280, height: 620 });
  await page.goto(`/apps/${shop.app}/status`);
  const look = () => page.evaluate(() => ['.sidenav', '.appmain'].map((q) => {
    const e = document.querySelector(q);
    return { thumb: getComputedStyle(e).scrollbarColor.startsWith('rgba(0, 0, 0, 0)') ? 'hidden' : getComputedStyle(e).scrollbarColor, width: e.clientWidth };
  }));
  await page.mouse.move(640, 10); // the top bar: over neither area
  const rest = await look();
  expect(rest.map((x) => x.thumb)).toEqual(['hidden', 'hidden']);
  await page.locator('.sidenav').hover();
  const menu = await look();
  expect(menu[0].thumb).not.toBe('hidden');
  expect(menu[1].thumb).toBe('hidden');
  await page.locator('.appmain').hover();
  const main = await look();
  expect(main[0].thumb).toBe('hidden');
  expect(main[1].thumb).toContain('rgb(27, 47, 91)'); // the theme's navy
  for (const s of [menu, main]) expect(s.map((x) => x.width)).toEqual(rest.map((x) => x.width));
});

test('the list toolbar fits on one row on a phone, with Add last', async ({ browser }) => {
  const shop = await ownerWithStore(browser, { app: 'toolbar-one-row' });
  const page = shop.page;
  await page.setViewportSize({ width: 375, height: 800 });
  await page.goto(`/apps/${shop.app}/t/products`);
  const tops = await page.evaluate(() => [...document.querySelector('.lv-tools').children]
    .filter((el) => { const r = el.getBoundingClientRect(); return r.width > 1 && r.height > 1 && getComputedStyle(el).display !== 'none'; })
    .map((el) => Math.round(el.getBoundingClientRect().top)));
  expect(tops.length).toBeGreaterThan(0);
  expect(Math.max(...tops) - Math.min(...tops), `toolbar rows: ${tops}`).toBeLessThanOrEqual(8);
});

test('a signed-in person on /pricing sees Go to dashboard, not Sign in', async ({ browser }) => {
  const shop = await ownerWithStore(browser, { app: 'signed-header' });
  const page = shop.page;
  await page.setViewportSize({ width: 375, height: 800 });
  await page.goto('/pricing');
  const nav = page.locator('nav.top');
  await expect(nav.getByRole('link', { name: 'Go to dashboard' })).toBeVisible();
  await expect(nav.getByRole('link', { name: 'Sign in' })).toBeHidden();
  await expect(nav.getByRole('link', { name: 'Start free' })).toBeHidden();
  await expect(nav.getByRole('link', { name: 'Pricing' })).toBeVisible();
});

test('a list with few rows still fills the height of the screen', async ({ browser }) => {
  const shop = await ownerWithStore(browser, { app: 'list-fills-height' });
  const page = shop.page;
  for (const height of [700, 900]) {
    await page.setViewportSize({ width: 1280, height });
    await page.goto(`/apps/${shop.app}/t/products`);
    const gap = await page.evaluate(() => {
      const list = document.querySelector('.appmain>.lv').getBoundingClientRect(), card = document.querySelector('.lv-card').getBoundingClientRect();
      const foot = document.querySelector('.lv-foot').getBoundingClientRect(), main = document.querySelector('.appmain');
      return { card: Math.round(list.bottom - card.bottom), foot: Math.round(card.bottom - foot.bottom), window: Math.round(innerHeight - card.bottom), scrolls: main.scrollHeight > main.clientHeight + 1 };
    });
    expect(gap.card).toBeLessThanOrEqual(1);
    expect(gap.foot).toBeLessThanOrEqual(1);
    expect(gap.window).toBeLessThanOrEqual(40);
    expect(gap.scrolls).toBe(false);
  }
});
