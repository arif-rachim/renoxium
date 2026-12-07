// The Renoxium site: public pages, owner sign-up, email confirmation,
// sign-in with email and WhatsApp codes, sign-out, data export, abuse reports.
import fs from 'node:fs';
import { test, expect } from '@playwright/test';
import { RENOXIUM } from '../env.mjs';
import { person, signUp, signIn, signInCode, signOut, email, waitEmail, fake, fillIdent } from '../lib.mjs';

test('public pages answer', async ({ browser }) => {
  const { page } = await person(browser);
  await page.goto('/');
  // The heading is in one language; the same line in Arabic sits next to it, outside the heading.
  const hero = page.getByRole('heading', { level: 1 });
  await expect(hero).toHaveCount(1);
  await expect(hero).toHaveText('Your online business, end to end, from one chat.');
  await expect(page.locator('.sign > p[lang=ar]')).toHaveText('عملك على الإنترنت، من البداية إلى النهاية، بمحادثة واحدة.');
  await expect(page.locator('#pricing')).toContainText('AED 99');
  await page.getByRole('navigation').getByRole('link', { name: 'Connect' }).click();
  await expect(page.locator('.connect h1').first()).toBeVisible();
  await expect(page.locator('.connect')).toContainText(RENOXIUM + '/mcp');

  for (const [path, text] of [['/privacy', 'Renoxium E2E (FZC)'], ['/terms', 'Renoxium E2E (FZC)']]) {
    await page.goto(path);
    await expect(page.locator('body')).toContainText(text);
  }
  const health = await page.request.get('/healthz');
  expect(health.ok()).toBeTruthy();
  // The running commit is for the operator only: a visitor gets 404, a request made on the server gets it.
  expect((await page.request.get('/version')).status()).toBe(404);
  expect((await fetch(RENOXIUM + '/version')).ok).toBeTruthy();
  const llms = await page.request.get('/llms.txt');
  expect(await llms.text()).toContain('/mcp');
  const meta = await (await page.request.get('/.well-known/oauth-authorization-server')).json();
  expect(meta.code_challenge_methods_supported).toContain('S256');
  expect(meta.registration_endpoint).toBe(RENOXIUM + '/oauth/register');
  const prm = await (await page.request.get('/.well-known/oauth-protected-resource/mcp')).json();
  expect(prm.resource).toBe(RENOXIUM + '/mcp');
});

test('sign-up with an email code: checks its input, creates a confirmed account', async ({ browser }) => {
  const { page } = await person(browser);
  const address = email('signup');

  await page.goto('/signup'); // the old address leads to sign-in, which also creates accounts
  await expect(page).toHaveURL(/\/login/);
  await fillIdent(page, 'i', 'not an address');
  await page.getByRole('button', { name: 'Send code' }).click();
  await expect(page.locator('.error')).toContainText('not a WhatsApp number or an email address');

  const t = Date.now();
  await fillIdent(page, 'i', address);
  await page.getByRole('button', { name: 'Send code' }).click();
  await expect(page.getByRole('heading', { name: 'Enter your code' })).toBeVisible();
  const m = await waitEmail(address, /Your Renoxium code/, { after: t });
  expect(m.from).toContain('Renoxium');
  const code = m.subject.match(/(\d{6})/)[1];
  await page.fill('#code', code === '000000' ? '111111' : '000000');
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page.locator('.error')).toContainText('wrong or has expired');
  await page.fill('#code', code);
  await page.getByRole('button', { name: 'Sign in' }).click();
  // A new account gives its name once, then lands on its apps.
  await expect(page.getByRole('heading', { name: 'What is your name?' })).toBeVisible();
  await page.getByRole('button', { name: 'Continue' }).click(); // the first name is required
  await expect(page).toHaveURL(/\/account\/name/);
  await page.fill('#first_name', 'Sara');
  await page.fill('#last_name', 'Haddad');
  await page.getByRole('button', { name: 'Continue' }).click();
  await expect(page.getByRole('heading', { name: 'Your apps' })).toBeVisible();
  await expect(page.locator('.sidenav .who')).toContainText('Sara Haddad');
  await expect(page.locator('body')).not.toContainText('Confirm your email');
});

test('sign-up with WhatsApp, then add an email and sign in with it', async ({ browser }) => {
  const { page } = await person(browser);
  const phone = '+97150' + String(Date.now()).slice(-7);
  await signUp(page, phone.slice(0, 4) + ' ' + phone.slice(4)); // typed with a space
  await page.goto('/account');
  await expect(page.locator('#signin')).toContainText(phone);

  const address = email('wa');
  const t = Date.now();
  await fillIdent(page, 'l', address);
  await page.getByRole('button', { name: 'Send code' }).click();
  await page.fill('#lcode', await signInCode(address, t));
  await page.getByRole('button', { name: 'Confirm' }).click();
  await expect(page.locator('body')).toContainText(`${address} is added`);

  // The address now signs in to the same account, with a code.
  const other = await person(browser);
  await signIn(other.page, address, { next: '/account' });
  await expect(other.page).toHaveURL(RENOXIUM + '/account');
  await expect(other.page.locator('#signin')).toContainText(phone);
});

test('a new WhatsApp account adds the email of an older account: they merge', async ({ browser }) => {
  const older = await person(browser);
  const address = email('merge');
  await signUp(older.page, address);
  await older.ctx.close();

  const { page } = await person(browser);
  const phone = '+97155' + String(Date.now()).slice(-7);
  await signUp(page, phone);
  await page.goto('/account');
  const t = Date.now();
  await fillIdent(page, 'l', address);
  await page.getByRole('button', { name: 'Send code' }).click();
  await expect(page.locator('#link')).toContainText(`${address} already has a Renoxium account`);
  await page.getByRole('button', { name: 'Send code to merge' }).click();
  await page.fill('#lcode', await signInCode(address, t));
  await page.getByRole('button', { name: 'Merge accounts' }).click();
  await expect(page.locator('body')).toContainText('Your accounts are merged');
  await expect(page.locator('#signin')).toContainText(address);
  await expect(page.locator('#signin')).toContainText(phone);
});

test('sign-in: return to the page asked for, outside addresses ignored, sign-out', async ({ browser }) => {
  const { page } = await person(browser);
  const address = email('login');
  await signUp(page, address);
  await signOut(page);
  await expect(page.getByRole('navigation').getByRole('link', { name: 'Sign in' })).toBeVisible();

  // Pages that need an account send the visitor to sign in and back.
  const c = await person(browser);
  await c.page.goto('/account');
  await expect(c.page).toHaveURL(/\/login\?next=/);
  const t = Date.now();
  await fillIdent(c.page, 'i', address);
  await c.page.getByRole('button', { name: 'Send code' }).click();
  await c.page.fill('#code', await signInCode(address, t));
  await c.page.getByRole('button', { name: 'Sign in' }).click();
  await expect(c.page).toHaveURL(RENOXIUM + '/account');
  await c.ctx.close();
  // An outside address in next= is ignored.
  await signIn(page, address, { next: '//evil.example/' });
  await expect(page).toHaveURL(RENOXIUM + '/');
});

test('account page: export downloads a zip', async ({ browser }) => {
  const a = await person(browser);
  const address = email('acct');
  await signUp(a.page, address);
  await a.page.goto('/account');
  await expect(a.page.locator('body')).not.toContainText('Change password');

  const [download] = await Promise.all([a.page.waitForEvent('download'), a.page.getByRole('link', { name: 'Download export' }).click()]);
  expect(download.suggestedFilename()).toMatch(/^renoxium-export-\d{4}-\d{2}-\d{2}\.zip$/);
  const head = fs.readFileSync(await download.path()).subarray(0, 2).toString();
  expect(head).toBe('PK');
});

// A report on a real app reaching the operator is tested in 07-operator.
test('abuse report on an address that is no app here is refused', async ({ browser }) => {
  const { page } = await person(browser);
  await page.goto('/abuse');
  await page.fill('#address', '* * * SCAM SERVICE 24/7: https://scam.example/ * * *');
  await page.fill('#details', 'czn4vr');
  await page.fill('#contact', 'reporter@e2e.test');
  await page.getByRole('button', { name: 'Send report' }).click();
  await expect(page.locator('.error')).toContainText('could not find an app');
  await expect(page.locator('#details')).toHaveValue('czn4vr');
});

test('forms without the CSRF token are refused', async ({ browser }) => {
  const { page } = await person(browser);
  await signUp(page, email('csrf'));
  const r = await page.request.post('/logout', { form: {} });
  expect(r.status()).toBe(403);
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Your apps' })).toBeVisible();
  expect((await fake.emails('nobody@e2e.test')).length).toBe(0);
});
