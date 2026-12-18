# Muse connector submission: Renoxium

Copy-paste text for the form at https://platform.muse.ai/ (guidelines: https://platform.muse.ai/docs,
policies: https://platform.muse.ai/policies). Facts here come from the code; anything not verifiable from
the code is marked **[VERIFY]** and listed at the end. No credentials belong in this file.

## 1. Connector overview

**Name:** Renoxium

**Developer / maintainer:** Renoxium FZC

**Short description (one line):**
Build, test and publish your business website (online store, bookings, quotes) by chatting, with a private preview before anything goes live.

**Long description:**
Renoxium builds and hosts web apps for small businesses in the United Arab Emirates: online stores, booking
and appointment sites, quote portals, listings and work apps such as a clinic queue, in English and Arabic
with AED prices. With the Renoxium connector, the business owner describes what they need and Muse creates
the app from a finished template, fills in the business's products, prices and contacts, tests it as a
visitor would (forms, checkout, scheduled jobs) and shows the owner a private preview. Changes never touch
the live site: publishing, renaming or deleting an app returns a confirmation link that the owner opens,
signed in to Renoxium, to confirm. Every version is kept, so a publish can be rolled back.

**Intended users:** owners and staff of small businesses (shops, salons, clinics, service companies) in the
UAE who have, or create, a Renoxium account.

**Supported tasks:**
- Create a new website or work app from a template with the owner's business details.
- Change an existing app (texts, prices, products, pages, colours, photos) on its private preview.
- Test the app as a visitor: open pages, send forms, try the simulated checkout, run scheduled jobs, take screenshots.
- Read the app's logs to find and fix problems.
- Ask to publish a version (or roll back), rename or delete an app; the owner confirms on renoxium.com.

**How it improves on the browser:** without the connector the owner would have to learn the app editor,
write the app definition and test every form by hand. Through the connector Muse does the building and
testing in the owner's account, checks every change in a real browser, and reports problems in plain words;
the owner only reviews the preview and confirms the publish.

**Restrictions:** a Renoxium account is required (free to create; sign-in with email and password, email
link or WhatsApp code). A free account may have 3 apps; a member (an owner who saved a card with Renoxium,
which charges nothing by itself) up to 50. Built for businesses in the UAE (AED, UAE VAT, English and
Arabic). Not directed at people under 18 **[VERIFY: age requirement in Terms]**.

**Category:** Business & productivity **[VERIFY: pick from the form's list]**

## 2. Pricing

- Using the connector: no charge, no credits, no per-request fees. Building and changing apps is not counted.
- Shop apps: AED 0 a month. Card payments go to the owner's own Stripe account. Stripe charges its own
  payment processing fees; on top of them Renoxium takes 2% of each card payment as its platform fee.
  Renoxium does not hold shoppers' money. Refunds return the platform fee proportionally.
- Work apps (no card payments): a monthly subscription per app instead (amount on https://www.renoxium.com/pricing).
- No tool charges money. The connector never takes a payment from the user; checkout on the preview is simulated.

## 3. Technical specification

| Item | Value |
|---|---|
| Endpoint | `https://www.renoxium.com/mcp` |
| Transport | Streamable HTTP (stateless, JSON responses) |
| Environment | Production |
| Authentication | OAuth 2.1 authorization code with PKCE (S256); browser sign-in to the user's Renoxium account; no API key |
| Client registration | Dynamic client registration (RFC 7591), public clients, no client secret. Metadata: `https://www.renoxium.com/.well-known/oauth-protected-resource/mcp` |
| Scopes | `apps` (only scope). No read-only scope today. |
| Token lifetimes | Access token 12 hours; refresh token 60 days, rotated on use; reuse of a rotated refresh token after a 2-minute grace revokes the connection |
| Revocation | Account → Connected assistants (`https://www.renoxium.com/account#assistants`) → Disconnect: deletes the assistant's tokens, grants and codes at once |
| Rate limits | 300 tool calls per account every 10 minutes; a call over the limit changes nothing and returns a plain-language error saying when to try again. Edge (Cloudflare) rules: **[VERIFY]**. Per feature: `screenshot_preview` 10 per app per minute; `upload_file` images up to 25 MB, 3D models up to 10 MB; element picks kept 1 hour; sign-in and login attempts are rate-limited per IP and per account |
| Errors | MCP tool errors with a plain-language message (what went wrong, what to do). No numeric error codes. |
| Tools offered to Muse | 26 (11 Read, 12 Write, 3 Sensitive write). `get_sign_in_code` is not offered to Muse. |

## 4. Tools and classification

Documentation URL: **https://www.renoxium.com/connect/tools** (generated from the server's tool definitions:
inputs, outputs, annotations and side effects of every tool).

Status handling: changes return the new version number, `preview_url` and checks; publish, rename and delete
return `confirm_url` and `needs_confirmation: true`, and the change is done only after the owner confirms
(`list_apps` / `get_app` then show the new live version). A definition with problems is not saved: the
result has `ok: false` and lists the problems in words.

| Tool | Class | Side effects |
|---|---|---|
| `get_app` | Read | None. |
| `get_app_outline` | Read | None. |
| `get_app_parts` | Read | None. |
| `get_example` | Read | None. Returns Renoxium's own example apps and reference, not user data. |
| `get_logs` | Read | None. Log entries can contain what visitors typed into the user's own app (for example an order's details), as any server log does. |
| `get_pick` | Read | None. |
| `get_recent_picks` | Read | None. |
| `list_apps` | Read | None. |
| `screenshot_preview` | Read | Opens a preview page in a browser, which loads the public fonts, libraries and map tiles the page asks for. The live site is not touched. |
| `view_live_page` | Read | None. The live page's script runs read-only: nothing is saved, no message is sent and no other service is called. |
| `view_page` | Read | Opens a preview page; the page's own script may record the visit as a preview test row. The live site is not touched. |
| `apply_change` | Write | Saves a new version and rebuilds the private preview from it. Earlier versions are kept, so it can be rolled back. The live site is not touched. |
| `change_preview_row` | Write | Adds, changes or deletes one preview row as the owner, then runs the app's on_admin_change script. The live site is not touched. |
| `clear_test_rows` | Write | Deletes the preview rows and test visitors the test tools made. Business data and the live site are not touched. |
| `create_app` | Write | Creates an app with an empty or example preview. Nothing goes live. Refused when the account's app limit (3 free, 50 member) is reached. |
| `create_test_visitor` | Write | Adds a confirmed test visitor account to the preview. The live site is not touched. |
| `edit_app` | Write | Saves a new version and rebuilds the private preview from it, like apply_change. All edits apply or none. |
| `patch_app` | Write | Saves a new version and rebuilds the private preview from it, like apply_change. |
| `submit_form` | Write | Sends a form on the preview as a visitor would; the form may add, change or delete preview rows. Preview emails and WhatsApp messages are logged, not sent; preview checkout is simulated. The live site is not touched. |
| `try_page` | Write | Uses a preview page in a browser: clicks, types and sends forms, which may add, change or delete preview rows. Checkout is simulated. The live site is not touched. |
| `try_scheduled_jobs` | Write | Runs the app's scheduled jobs once on the preview; they may add, change or delete preview rows. Messages are logged, not sent. The live site is not touched. |
| `upload_as_visitor` | Write | Stores one file on the preview as a test visitor's upload. The live site is not touched. |
| `upload_file` | Write | Stores the image or 3D model and makes it publicly reachable at the returned url. With url, Renoxium downloads the file from that public address. |
| `delete_app` | Sensitive write | Changes nothing by itself: returns confirm_url, where the signed-in owner can export the app and deletes it by typing its name and their password. |
| `publish` | Sensitive write | Changes nothing by itself: returns confirm_url. The version goes live only when the signed-in owner opens the link and chooses Publish; live data is backed up first and only additive schema changes are applied. |
| `rename_app` | Sensitive write | Changes nothing by itself: returns confirm_url. The app is renamed only when the signed-in owner confirms there with their password; old addresses redirect for a year. |
Why publish, rename_app and delete_app are Sensitive writes although they change nothing themselves: the link
they return publishes, renames or deletes once the owner confirms. Muse asks for approval on every call.

## 5. URLs and contacts

| Item | Value |
|---|---|
| Website | https://www.renoxium.com |
| Documentation | https://www.renoxium.com/connect/tools |
| Install / connect page | https://www.renoxium.com/connect |
| Privacy policy | https://www.renoxium.com/privacy |
| Terms of service | https://www.renoxium.com/terms |
| Data deletion | https://www.renoxium.com/data-deletion |
| Support contact | developer@renoxium.com |
| Security contact | developer@renoxium.com |
| Maintainer | Renoxium FZC, developer@renoxium.com |
| Business address | Renoxium (FZC), Block C-C01-220, Sharjah Research Technology and Innovation Park (SRTIP), Sharjah, United Arab Emirates |

## 6. Data-processing questionnaire

**What data the connector accesses, and why**
- The signed-in owner's apps: definitions (pages, scripts, settings), versions, uploaded images, preview
  data and live/preview addresses, to build, change and test them.
- App logs (`get_logs`, and the logs returned by test tools): requests, errors and messages the preview did
  not send. These can contain what visitors typed into the owner's app (for example an order's name, phone
  and address). Used to find and fix problems in the owner's own app.
- Live pages (`view_live_page`): the public page as any visitor sees it.
- Element picks: the element the owner picked on their preview (kept 1 hour).
- The connector reads nothing outside the owner's own apps and Renoxium's public examples, and never returns
  passwords, card numbers or payment credentials. Preview sign-in codes are not offered to Muse.

**How it is protected**
- HTTPS only (TLS via Cloudflare). OAuth tokens are stored only as hashes and checked on every call.
- Every tool checks that the signed-in user owns the app; each app has its own database and runs its scripts
  in its own sandbox.
- API keys owners enter for their apps are encrypted with a server key. Passwords are stored as one-way hashes.
- Encryption at rest of the server disk and backups: **[VERIFY]**.

**Who receives it**
- The assistant the owner connected (Muse) receives what the tools return, at the owner's request.
- Subprocessors (from the privacy policy): Stripe (payments, subscriptions), Meta (WhatsApp sign-in codes and
  notices), Resend (email), Cloudflare (network and security), hosting provider Contabo (servers in Germany).
- Renoxium does not sell personal data and does not use it for advertising.

**How long it is kept**
- Account and app data: as long as the account or app exists.
- App logs: the most recent 5,000 entries per app.
- Element picks: 1 hour. Access tokens: 12 hours; refresh tokens: 60 days.
- Server backups: archives older than 14 days are deleted **[VERIFY: off-site copy retention]**.
- Renoxium logs which tool was called, its duration and whether it failed; never arguments or results.

**How it is deleted**
- Disconnecting the assistant (Account → Connected assistants) deletes its tokens at once.
- Owners delete an app (with export) or their whole account from the dashboard; backups holding deleted data
  are overwritten within 14 days. Anyone can ask for deletion at developer@renoxium.com
  (https://www.renoxium.com/data-deletion).

## 7. Reviewer test account

- Two dedicated accounts (Muse asks for at least two), each created on the server by the operator with `renoxium reviewer` (see
  `docs/deploy-ubuntu.md`, "Reviewer account for Muse"). Email and password are entered **only in the Muse
  form**.
- Sign-in: open the sign-in page Muse shows when connecting, choose **Sign in with email and password** at the
  bottom, enter the email and password, then **Allow**. No SMS or email codes, magic links or MFA.
- The account is a member by grant, so every tool works, and it has two sample apps, each live with a newer
  version on its preview:
  - `reviewer-shop`: an online store (shop).
  - `reviewer-clinic`: a walk-in clinic queue (work app).
  - The second account has the same two apps as `reviewer2-shop` and `reviewer2-clinic`.
- No 2FA or OTP: Renoxium has no multi-factor sign-in, and these accounts sign in with email and password only.
- Testing without real charges or messages: work on the preview (`submit_form`, `try_page`). Preview checkout
  is simulated (choose "Pay (simulated)"); preview emails and WhatsApp messages are logged (see `get_logs`),
  not sent. Please do not place orders on the live sample sites.
- Sensitive writes: `publish`, `rename_app` and `delete_app` return a link; open it signed in as the reviewer
  account to confirm (rename and delete ask for the password). Please do not delete the two sample apps; if
  it happens, write to developer@renoxium.com and the operator recreates them.

## 8. Brand assets

Files in `brand/` (Renoxium's own marks):

| File | Size | Use |
|---|---|---|
| `brand/icon-512.png` | 512×512 PNG, transparent | square icon |
| `brand/social-avatar.png` | 1000×1000 PNG | square logo, solid background |
| `brand/renoxium-icon.svg` | SVG | square icon, vector |
| `brand/renoxium-logo.png` / `.svg` | 2000×442 PNG / SVG | wordmark, light backgrounds |
| `brand/renoxium-logo-white.png` / `.svg` | 2000×442 PNG / SVG | wordmark, dark backgrounds |

The public Muse docs do not list required sizes or formats: **[VERIFY in the signed-in form]**, then export
the sizes it asks for from the SVGs.

## 9. Open items for the owner ([VERIFY] and decisions)

1. Rate limit: decided, 300 tool calls per account every 10 minutes (in the code, per server process).
2. Cloudflare: is any rate-limiting rule set on `/mcp` at the edge? Check the Cloudflare dashboard.
3. Hosting provider: Contabo (servers in Germany). Closed; the privacy policy still says "our hosting provider" without the name.
4. Encryption at rest of the server disk and of off-site backups, and how long off-site copies are kept.
5. Minimum age in the Terms (Muse forbids services directed at people under 18).
6. Category from the form's list; logo sizes and formats from the form.
7. Read-only OAuth scope: Muse asks for one "where possible". Feasible later: a second scope `apps:read`
   that offers only the 11 Read tools (the server already picks the tool set per client).
8. Business verification documents (trade licence of Renoxium FZC) for the form.
9. ChatGPT and Claude directory listings reportedly say "one site" free; the code allows 3 apps. Update the
   listing text there (owner action in each directory).
10. After approval: add Muse to `/terms` ("for example ChatGPT, Claude or Muse") and `/connect`; Muse's terms
    (section 4.3) allow saying "works with Muse" only once the connector is approved.
11. Muse's "complete the task" rule: publishing ends with the owner confirming on renoxium.com. This is a
    deliberate safety step (only the signed-in owner can make changes live); explain it if review asks.
