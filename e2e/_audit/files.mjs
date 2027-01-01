// Audits saved HTML pages (from the Go shots test) at 375/768/1280: node _audit/files.mjs /tmp/shots2 /tmp/audit2
import fs from 'node:fs';
import path from 'node:path';
import { chromium } from '@playwright/test';
import { audit } from './audit-fn.mjs';
const [dir, out] = process.argv.slice(2);
fs.mkdirSync(path.join(out, 'shots'), { recursive: true });
const browser = await chromium.launch({ executablePath: '/opt/pw-browsers/chromium' });
const page = await browser.newPage({ reducedMotion: 'reduce' });
const res = [];
for (const f of fs.readdirSync(dir).filter((f) => f.endsWith('.html')).sort()) {
  const row = { route: f, widths: {} };
  for (const w of [375, 768, 1280]) {
    await page.setViewportSize({ width: w, height: 900 });
    await page.goto('file://' + path.join(dir, f));
    await page.waitForTimeout(150);
    const a = await audit(page); delete a.links; row.widths[w] = a;
    const tall = await page.evaluate(() => Math.max(document.documentElement.scrollHeight, ...[...document.querySelectorAll('.appmain,.sidenav')].map((e) => e.scrollHeight + e.getBoundingClientRect().top + 24)));
    if (w >= 1000 && tall > 900) await page.setViewportSize({ width: w, height: Math.min(tall, 6000) });
    await page.screenshot({ path: path.join(out, 'shots', f.replace('.html', '') + '_' + w + '.jpg'), fullPage: true, type: 'jpeg', quality: 60 });
  }
  res.push(row);
}
fs.writeFileSync(path.join(out, 'audit.json'), JSON.stringify(res, null, 1));
await browser.close();
