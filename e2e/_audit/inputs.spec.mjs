// Local input audit (not part of the suite): visits every Renoxium page (public, signed-in owner, empty
// account, operator), every demo's admin panel and every demo site with its visitor pages, at 375 px, and
// checks each text box's direction (dir="auto", Arabic shown right to left, numbers/phones/emails/links left
// to right) and that help text does not touch or cover the box above it.
// Run: cd e2e && E2E_CHROMIUM=/opt/pw-browsers/chromium npx playwright test --config _audit/inputs.config.mjs
import fs from 'node:fs';
import path from 'node:path';
import { test } from '@playwright/test';
import { OPERATOR, RENOXIUM, appURL } from '../env.mjs';
import { person, ownerWithStore, signUp, signIn, email } from '../lib.mjs';

const OUT = process.env.AUDIT_OUT || '/tmp/inputs';
const SKIP = /\/(export|growth\.csv|data-stage|preview|payments\/connect|cover\.jpg|files\/|logout|delete$|checkout|pay|cancel)|\.(csv|zip|json|txt|xml|jpg|png|webp|svg|ico)(\?|$)/;
const DEMOS = fs.readdirSync(new URL('../../examples/', import.meta.url)).filter((f) => f.endsWith('.json')).map((f) => f.replace(/\.json$/, ''))
  .filter((x) => !['catalog', 'tasks', 'agent-data'].includes(x));

test.setTimeout(60 * 60_000);

const pattern = (u) => { const x = new URL(u); return x.host + x.pathname.replace(/\/\d+(?=\/|$)/g, '/{id}').replace(/\/t\/([^/]+)\/\d+/, '/t/$1/{id}').replace(/\/(academy|templates|products|services|p|menu|item|listing|l)\/[^/]+$/, '/$1/{x}'); };

function inspect() {
  const out = [];
  const vis = (el) => { const r = el.getBoundingClientRect(); const cs = getComputedStyle(el); return r.width > 0 && r.height > 0 && cs.visibility !== 'hidden' && cs.display !== 'none'; };
  const desc = (el) => `${el.tagName.toLowerCase()}${el.name ? `[name=${el.name}]` : ''}${el.id ? '#' + el.id : ''}`;
  const AR = /[\u0600-\u06FF]/;
  for (const el of document.querySelectorAll('input:not([type=hidden]):not([type=submit]):not([type=button]):not([type=checkbox]):not([type=radio]):not([type=file]):not([type=range]):not([type=color]),textarea')) {
    const t = (el.getAttribute('type') || 'text').toLowerCase();
    const dir = (el.getAttribute('dir') || '').toLowerCase();
    const cs = getComputedStyle(el);
    const ltrish = /^(tel|email|url|number|password|date|time|datetime-local|month|week)$/.test(t) || el.closest('.rxcolor') || el.dataset.mask || el.hasAttribute('data-url') || el.hasAttribute('data-ig') || el.hasAttribute('data-scan') || el.inputMode === 'numeric' || el.inputMode === 'decimal' || el.inputMode === 'tel' || el.classList.contains('json') || el.closest('.rxotp');
    if (ltrish) {
      if (cs.direction === 'rtl' && dir !== 'ltr') out.push({ kind: 'ltr-field-shown-rtl', el: desc(el) });
    } else {
      if (dir !== 'auto' && dir !== 'rtl') out.push({ kind: 'text-box-without-dir-auto', el: desc(el), dir: dir || '(none)' });
      const txt = el.value || el.placeholder || '';
      if (AR.test(txt) && el.matches(':dir(ltr)')) out.push({ kind: 'arabic-shown-ltr', el: desc(el), text: txt.slice(0, 30) });
    }
  }
  // Help text under a box must not touch or cover it.
  const controls = [...document.querySelectorAll('input:not([type=hidden]):not([type=radio]):not([type=checkbox]):not([type=file]),select,textarea,.rxsel,.rxaff,.rxstep,.rxphoto .acts,.phone,.dtf,.rxchips,.rxstars,.rxcolor,.rxloc .two,.rxslide')].filter((e) => vis(e) && getComputedStyle(e).opacity !== '0' && e.getBoundingClientRect().height > 8);
  for (const c of controls) {
    let nx = c.nextElementSibling;
    while (nx && /^(SCRIPT|STYLE|TEMPLATE)$/.test(nx.tagName)) nx = nx.nextElementSibling;
    if (!nx || !vis(nx) || !/^(P|SMALL|SPAN|DIV)$/.test(nx.tagName) || !(nx.innerText || '').trim()) continue;
    if (getComputedStyle(nx).position === 'absolute' || nx.matches('.rxsel,.rxaff,.ccpop,.rxmask,.rxcount')) continue;
    const a = c.getBoundingClientRect(), b = nx.getBoundingClientRect();
    if (b.left >= a.right || b.right <= a.left) continue; // side by side
    const gap = b.top - a.bottom;
    if (gap < 4 && b.top >= a.top) out.push({ kind: gap < 0 ? 'help-covers-box' : 'help-touches-box', el: desc(c.matches('input,select,textarea') ? c : (c.querySelector('input,select,textarea') || c)), gap: Math.round(gap), text: nx.innerText.trim().slice(0, 40) });
  }
  return { issues: out, links: [...document.querySelectorAll('a[href]')].map((a) => a.href) };
}

async function crawl(role, page, starts, allowed, limit = 400) {
  const seen = new Set(), rows = [], queue = [...starts];
  while (queue.length && seen.size < limit) {
    const url = queue.shift();
    let u;
    try { u = new URL(url, RENOXIUM); } catch { continue; }
    u.hash = '';
    const key = pattern(u.href);
    if (seen.has(key) || SKIP.test(u.pathname) || !allowed(u)) continue;
    seen.add(key);
    let status = 0, res;
    try { res = await page.goto(u.href, { waitUntil: 'load', timeout: 20000 }); status = res?.status() || 0; } catch (e) { rows.push({ role, route: key, error: String(e).slice(0, 120) }); continue; }
    await page.waitForTimeout(120);
    const r = await page.evaluate(inspect);
    rows.push({ role, route: key, status, final: page.url(), issues: r.issues });
    if (r.issues.length) await page.screenshot({ path: path.join(OUT, `${role}_${key.replace(/[^a-z0-9]+/gi, '_').slice(0, 120)}.jpg`), fullPage: true, type: 'jpeg', quality: 55 });
    for (const l of r.links) queue.push(l);
  }
  return rows;
}

test('audit every input', async ({ browser }) => {
  fs.mkdirSync(OUT, { recursive: true });
  const results = [];
  const mobile = { viewport: { width: 375, height: 800 }, isMobile: true, hasTouch: true };
  const platform = (u) => u.origin === RENOXIUM;

  const pub = await person(browser, mobile);
  results.push(...await crawl('public', pub.page, ['/', '/pricing', '/features', '/templates', '/connect', '/login', '/signup', '/support', '/legal', '/academy', '/report'], platform, 120));

  const shop = await ownerWithStore(browser, { app: 'inputs-shop' });
  await shop.page.setViewportSize({ width: 375, height: 800 });
  results.push(...await crawl('owner', shop.page, ['/', `/apps/${shop.app}`, `/apps/${shop.app}/t/products/new`, '/account', '/billing', '/account/whatsapp', '/account/whatsapp/agent', '/account/name',
    `/apps/${shop.app}/notifications`, `/apps/${shop.app}/members`, `/apps/${shop.app}/domain`, `/apps/${shop.app}/api`, `/apps/${shop.app}/rename`, `/apps/${shop.app}/transfer`], (u) => platform(u) && !/^\/apps\/demo-/.test(u.pathname)));

  const empty = await person(browser, mobile);
  await signUp(empty.page, email('inputs-empty'));
  results.push(...await crawl('empty', empty.page, ['/', '/account', '/billing'], platform, 40));

  const op = await person(browser, mobile);
  await signIn(op.page, OPERATOR);
  results.push(...await crawl('operator', op.page, ['/operator'], (u) => platform(u) && /^\/(operator|account)/.test(u.pathname), 60));

  // Demo admin panels (read-only, no sign-in) and demo sites with their visitor pages.
  const anon = await person(browser, mobile);
  for (const d of DEMOS) {
    const app = `demo-${d}`;
    results.push(...await crawl('demo-admin', anon.page, [`/apps/${app}`], (u) => platform(u) && u.pathname.startsWith(`/apps/${app}`), 40));
    const site = appURL(app, false);
    const hosts = [new URL(site).host, new URL(site).host.replace(".localhost", "--id.localhost")];
    results.push(...await crawl('demo-site', anon.page, [site + '/'], (u) => hosts.includes(u.host), 30));
  }
  fs.writeFileSync(path.join(OUT, 'inputs.json'), JSON.stringify(results, null, 1));
  const bad = results.filter((r) => r.issues?.length);
  console.log(`pages ${results.length}, with issues ${bad.length}, errors ${results.filter((r) => r.error).length}`);
});
