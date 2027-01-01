# Deploying Renoxium on a small Ubuntu VPS

This guide is for one small Ubuntu 22.04 or 24.04 VPS (about 1 vCPU and 1–2 GB RAM), with HTTPS
provided by Cloudflare Tunnel. The VPS opens no ports other than SSH.

```
Visitors / ChatGPT / Claude
        │ HTTPS
        ▼
   Cloudflare  (certificates for renoxium.com and *.renoxium.app)
        │ tunnel, opened outbound from the VPS
        ▼
   cloudflared ──► Renoxium on 127.0.0.1:8080 ──► /var/lib/renoxium (SQLite)
```

## Before you start

- An Ubuntu VPS with SSH access and `sudo`.
- `renoxium.com` and `renoxium.app` are both zones in the same Cloudflare account.
- A computer with Go 1.26 or newer to build the binary. `go.mod` names the exact patch release (1.26.11 now),
  and Go downloads it by itself when the installed one is older, so builds always include Go's security fixes.
  After `git pull`, check for new ones with `go run golang.org/x/vuln/cmd/govulncheck@latest ./...`; when it
  reports standard library issues, raise the release with `go get go@<version> toolchain@go<version>`.

## Memory budget

| Part | Normal | Worst case |
| --- | --- | --- |
| Main process | 30–60 MB | grows with the number of active apps |
| Each script worker | about 24 MB | 256 MB, then it is killed and replaced |
| cloudflared | 30–50 MB | |

With `-workers 2` (the setting in `deploy/renoxium.service`), normal use is about 150 MB and the worst
case about 650 MB. That fits a 1 GB VPS with 1 GB of swap as a safety margin. On 2 GB or more, use
`-workers 4`.

## 1. Prepare the server

Log in to the VPS, update packages and install `sqlite3` (used for backups):

```bash
sudo apt-get update && sudo apt-get upgrade -y && sudo apt-get install -y sqlite3
```

Add 1 GB of swap if the VPS has only 1 GB of RAM:

```bash
sudo fallocate -l 1G /swapfile && sudo chmod 600 /swapfile && sudo mkswap /swapfile && sudo swapon /swapfile
```

```bash
echo '/swapfile none swap sw 0 0' | sudo tee -a /etc/fstab
```

Close every inbound port except SSH. The tunnel only makes outbound connections, so ports 80 and 443 stay closed:

```bash
sudo ufw default deny incoming && sudo ufw default allow outgoing && sudo ufw allow OpenSSH && sudo ufw --force enable
```

Create a system user and the data directory:

```bash
sudo useradd --system --home /var/lib/renoxium --shell /usr/sbin/nologin renoxium
```

```bash
sudo install -d -o renoxium -g renoxium -m 700 /var/lib/renoxium
```

## 2. Build and copy the binary

On your computer, from the repository folder. Use `GOARCH=arm64` if the VPS is ARM (run `uname -m` on
the VPS: `x86_64` means amd64, `aarch64` means arm64).

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o renoxium ./cmd/renoxium
```

```bash
scp renoxium deploy/renoxium.service deploy/renoxium.socket deploy/backup.sh deploy/restore-check.sh deploy/cloudflared-config.yml USER@VPS-IP:~
```

## 3. Run Renoxium as a service

On the VPS:

```bash
sudo install -D -m 755 ~/renoxium /opt/renoxium/renoxium && sudo install -m 755 ~/backup.sh ~/restore-check.sh /opt/renoxium/
```

`renoxium.socket` holds port 8080 for the service, so a restart (every deploy) refuses no request: requests that
arrive while the new process starts wait a moment instead.

```bash
sudo cp ~/renoxium.service ~/renoxium.socket /etc/systemd/system/ && sudo systemctl daemon-reload && sudo systemctl enable --now renoxium.socket renoxium
```

A server that runs Renoxium without the socket unit (installed before December 2026) adds it once; the
service is down for a few seconds, the last time:

```bash
sudo install -m 644 ~/renoxium.socket /etc/systemd/system/ && sudo systemctl daemon-reload && sudo systemctl enable renoxium.socket && sudo systemctl stop renoxium && sudo systemctl start renoxium.socket renoxium
```

The journal then says `listening ... from="systemd socket"`.

### Email (Resend)

Renoxium sends account emails (sign-in codes, and confirmation links for older accounts) through Resend. In the Resend
dashboard, verify the domain of the sender address first (by default `no-reply@renoxium.com`, so the
`renoxium.com` domain). Then store the API key on the VPS, readable only by root:

```bash
sudo install -d -m 700 /etc/renoxium && echo 'RESEND_API_KEY=re_your_key' | sudo tee /etc/renoxium/env >/dev/null && sudo chmod 600 /etc/renoxium/env
```

```bash
sudo systemctl restart renoxium
```

Without a key Renoxium still runs, but it writes emails to its log instead of sending them. To use
another sender address, add `-email-from "Renoxium <hello@renoxium.com>"` to `ExecStart`.

### Sign-in to renoxium.com: codes and Turnstile

Owners sign in with a 6-digit code sent to their WhatsApp number or email address; the first code for a new
number or address creates the account. There is no password. After the first code the person gives their first and last name (`/account/name`); the
email or WhatsApp number can be changed on `/account` with a code, and the account's confirmed email is told.
Adding one that belongs to an empty account (no apps, free plan) merges the two; accounts that both have apps
or a plan are merged by hand on request. Accounts
made before sign-in codes keep their password under "Sign in with email and password" on `/login`.

WhatsApp codes use the `login_code` template of [WhatsApp sign-in codes](#whatsapp-sign-in-codes-optional);
without WhatsApp settings the page offers email only. Limits: 3 codes an hour and 10 a day per number or
address, 10 code requests per 15 minutes per network address, 5 guesses per code.

Optional settings in `/etc/renoxium/env`:

```
# Countries WhatsApp codes may go to (calling codes); default GCC: 971,966,965,973,974,968. "*" for all.
WHATSAPP_SIGNIN_COUNTRIES=971,966,965,973,974,968
# Site-wide WhatsApp sign-in codes per 24 hours (default 200); after that the page asks for email.
WHATSAPP_SIGNIN_PER_DAY=200
```

**Continue with WhatsApp.** `/login` also shows a button that opens WhatsApp with a message such as
"Sign me in to Renoxium: RX-K7P2-XQ9M" to Renoxium's number. When the person sends it, the webhook confirms it and
the waiting browser is signed in (the account is made on first use, as with a code). It costs no Authentication
message and works for every country, so `WHATSAPP_SIGNIN_COUNTRIES` does not apply. The sender gets a free answer
and can reply STOP within 10 minutes to sign that browser out. Sign-in messages are not stored in the inbox and
never reach the agent. The button shows when the webhook works (`WHATSAPP_APP_SECRET`) and the number is set:

```
# Digits with the country code; default RENOXIUM_AGENT_WHATSAPP. Must be the number of WHATSAPP_PHONE_NUMBER_ID.
WHATSAPP_SIGNIN_NUMBER=971507318075
```

**Cloudflare Turnstile** (recommended) stops bots from sending codes. In the Cloudflare dashboard, open
**Turnstile → Add widget**, hostname `renoxium.com` (and `www.renoxium.com`), mode **Managed**. Add the keys
and restart:

```
TURNSTILE_SITE_KEY=0x4AAAAAAA...
TURNSTILE_SECRET=0x4AAAAAAA...
```

Without both keys there is no check. Set both or neither: a secret without a site key refuses every code.

### Card payments with Stripe (optional)

Store owners connect their own Stripe account in the admin panel (Payments). Renoxium creates each
merchant account with the full Stripe Dashboard, Stripe fees paid by the merchant and Stripe covering
negative balances, and charges shoppers directly on the merchant's account. In shops and work apps, Renoxium takes a 2%
application fee on each card payment (see Renoxium billing below).

1. In the Stripe Dashboard of the Renoxium platform account (start in the sandbox), copy the secret key from
   Developers, API keys.
2. In Developers, Webhooks, add an endpoint:
   - URL: `https://www.renoxium.com/stripe/webhook` (the site address in `-base-url`)
   - Listen to: **Events on Connected accounts**
   - Events: `checkout.session.completed`, `checkout.session.async_payment_succeeded`,
     `checkout.session.async_payment_failed`, `checkout.session.expired`, `account.updated`, `charge.refunded`
     (marks orders refunded when an owner refunds in their Stripe Dashboard), `payment_intent.succeeded`,
     `payment_intent.canceled` (card holds captured or expired), `invoice.paid`, `invoice.payment_failed`,
     `customer.subscription.created`, `customer.subscription.updated`, `customer.subscription.deleted` (recurring payments)
   Copy its signing secret (`whsec_...`).
3. Add both to `/etc/renoxium/env` and restart:

```bash
sudo tee -a /etc/renoxium/env >/dev/null <<'ENV'
STRIPE_SECRET_KEY=sk_test_your_key
STRIPE_WEBHOOK_SECRET=whsec_your_secret
ENV
```

```bash
sudo systemctl restart renoxium && sudo journalctl -u renoxium -n 20 --no-pager | grep -i stripe
```

The log line says `Stripe payments on` with `mode=test` or `mode=live` and whether the webhook secret is
set. Without `STRIPE_SECRET_KEY`, live apps cannot take card payments; previews always simulate checkout.
Without the webhook secret, payments are taken but orders are not marked paid. Move to live keys only after
testing a full payment in the sandbox, and create the live webhook the same way.

### Card payments with Ziina (optional)

Owners without a UAE trade licence can take one-off card payments with their own Ziina account. They paste
an API key from [ziina.com/business/connect](https://ziina.com/business/connect) ("Other builder or custom")
on their app's Payments page; Renoxium checks it, stores it encrypted and points the account's webhook at
`https://<your site>/ziina/webhook`. Card holds and `payments.subscribe` still need Stripe.

In shops and work apps, Renoxium's 2% fee on each paid Ziina payment is moved from the owner's Ziina wallet to Renoxium's
own Ziina account, once at least AED 2 is owed (checked every hour). The fee is not returned on refunds. Set
the account that receives it:

```bash
# Renoxium's own Ziina account: its ziiname (shown in the Ziina app, with or without @) or its account id
ZIINA_FEE_ACCOUNT=renoxium
```

Without it, fees are recorded but not moved, and the log says so at start.

### Renoxium billing: cards on file, shops, work apps and grants (optional)

Each app is paid for by what it does. A simple site is free. A shop pays a 2% Renoxium fee on its card
payments (taken by Stripe as an application fee). A work app pays the same 2% on any card payments, and has its own AED 99 monthly subscription on the
Renoxium platform's own Stripe account, bought on the app's Plan page; when it ends, the app is paused. An
account is free (3 apps) until its owner saves a card at `/billing` (Stripe Checkout in setup mode, nothing is
charged), which makes it a member (50 apps, higher limits); members pay for their apps like everyone else. An
operator can grant an account membership by agreement (larger businesses), which covers every app. Owners see
their apps' plans at `/billing`.

In the Stripe Dashboard of the platform account (start in the sandbox):

1. **Product catalog:** create the product "Renoxium work app" with a recurring monthly price of AED 99, and
   the product "Renoxium work app staff" with a recurring monthly price of AED 25 (one per staff member beyond
   the five included). Copy both price IDs (`price_...`). The former Pro and Business prices are no longer used.
2. **Settings, Billing, Customer portal:** activate it. Allow updating (adding, replacing and removing) payment
   methods, viewing invoices, and cancelling.
3. **Developers, Webhooks:** add a second endpoint, separate from the payments one:
   - URL: `https://www.renoxium.com/stripe/billing-webhook`
   - Listen to: **Events on your account**
   - Events: `checkout.session.completed`, `customer.subscription.created`, `customer.subscription.updated`,
     `customer.subscription.deleted`, `customer.subscription.paused`, `customer.subscription.resumed`,
     and for saved cards `setup_intent.succeeded`, `payment_method.attached`, `payment_method.detached`,
     `payment_method.updated`, `payment_method.automatically_updated`, `customer.updated`
   Copy its signing secret.

Add them to `/etc/renoxium/env` and restart:

```bash
sudo tee -a /etc/renoxium/env >/dev/null <<'ENV'
STRIPE_PRICE_WORK_APP=price_your_work_app_price
STRIPE_PRICE_WORK_SEAT=price_your_work_app_staff_price
STRIPE_BILLING_WEBHOOK_SECRET=whsec_your_billing_secret
ENV
```

```bash
sudo systemctl restart renoxium && sudo journalctl -u renoxium -n 30 --no-pager | grep -i billing
```

The log line `Renoxium billing` must show the work app price, the work app staff price and the webhook secret as
set. Without the staff price a work app keeps to its five included staff. Subscription revenue appears in Stripe under
Billing, Subscriptions; the 2% fees under Connect, Collected fees.

To make an account a member by agreement (your own account, partners, trials: no shop fee, no work app
subscription):

```bash
sudo /opt/renoxium/renoxium -data /var/lib/renoxium plan owner@example.com member
```

`plan EMAIL free` removes such a grant.

### Licences for self-hosted apps

Owners of a paid work app, or of an account by agreement with Renoxium, can run it on their own server ([docs/self-host.md](self-host.md)). Their
export then carries a `licence.json` signed with Renoxium's licence key, which the self-hosted server checks
offline. Set the key's seed in `/etc/renoxium/env` and restart:

```bash
echo 'RENOXIUM_LICENCE_KEY=the_seed' | sudo tee -a /etc/renoxium/env >/dev/null && sudo systemctl restart renoxium
```

The log says `exports from paid accounts carry a licence` when it is set. Without it, exports carry no
licence and cannot be self-hosted. Keep the seed secret and backed up: anyone with it can sign licences.
The matching public key is in `internal/licence.PublicKeys`; to change keys, make a new pair with
`renoxium licence-key`, add the new public key to that list (keep the old one so earlier exports still
start) and set the new seed.

### Privacy Policy and Terms

`/privacy` and `/terms` are drafts until a lawyer has reviewed them. They show the company details from
these settings, and a "Draft" notice until `RENOXIUM_LEGAL_REVIEWED=1`:

```bash
sudo tee -a /etc/renoxium/env >/dev/null <<'ENV'
RENOXIUM_LEGAL_NAME=Renoxium (FZC)
RENOXIUM_LEGAL_ADDRESS=your registered address
RENOXIUM_LEGAL_EMAIL=privacy@renoxium.com
ENV
```

The texts live in `internal/web/landing.go`, with `/support`, which shows the same email.

### Contact details and profiles on the public site

The footer of the public pages shows the email and address above. A WhatsApp number and the company's profile pages are
optional; when set they appear in the footer and in the home page's structured data (`contactPoint`, `sameAs`), which helps
search engines connect the site with those profiles:

```bash
sudo tee -a /etc/renoxium/env >/dev/null <<'ENV'
RENOXIUM_WHATSAPP=+9715XXXXXXXX
RENOXIUM_SOCIAL=https://www.linkedin.com/company/your-page,https://www.instagram.com/your-page
ENV
sudo systemctl restart renoxium
```

`RENOXIUM_SOCIAL` is a comma-separated list of `https` addresses; anything else is ignored. Nothing is shown for a setting
that is empty.

### ChatGPT app directory

To list Renoxium in ChatGPT's app directory, OpenAI asks for a domain check and a test account:

1. In the OpenAI submission form, copy the verification token, then serve it on
   `https://www.renoxium.com/.well-known/openai-apps-challenge`:

   ```bash
   echo 'OPENAI_APPS_CHALLENGE=the-token' | sudo tee -a /etc/renoxium/env >/dev/null && sudo systemctl restart renoxium
   ```

2. Create the reviewers' account: confirmed, a member by grant, with the store-uae example published
   as `reviewer-shop`. It prints a new password each time it runs; give the email and password to OpenAI.
   Tell them: on the sign-in page, open **Sign in with email and password** at the bottom (codes go to our
   inbox, not theirs).

   ```bash
   sudo /opt/renoxium/renoxium -data /var/lib/renoxium -apps-domain renoxium.app reviewer support@renoxium.com
   ```

The connector address is `https://www.renoxium.com/mcp`; the support page is `https://www.renoxium.com/support`.

### Muse connector directory

Muse verifies that we control the host of `https://www.renoxium.com/mcp` by fetching
`https://www.renoxium.com/.well-known/muse-challenge/<token>` and expecting the plain-text line
`muse-challenge=<token>` (HTTP 200, no sign-in, no redirect). Copy the token from the Muse Connector Platform
form, then:

```bash
echo 'MUSE_CHALLENGE=the-token' | sudo tee -a /etc/renoxium/env >/dev/null && sudo systemctl restart renoxium
curl -i https://www.renoxium.com/.well-known/muse-challenge/the-token
```

Any other token, or none set, answers 404. The token is only in `/etc/renoxium/env`, never in the code.

#### Reviewer account for Muse

Muse asks for a dedicated test account that signs in without SMS or email codes, magic links or MFA, and stays
available through review and while the connector is listed. Use a separate address from the OpenAI one, so
resetting one never disconnects the other reviewers:

```bash
sudo /opt/renoxium/renoxium -data /var/lib/renoxium -apps-domain renoxium.app reviewer muse-review@renoxium.com
```

- The account is confirmed, a member by grant (every tool works, work apps need no subscription, no platform fee),
  and has `reviewer-shop` (store-uae, a shop) and `reviewer-clinic` (clinic-queue-uae, a work app), each live
  at version 1 with version 2 on its preview.
- Muse asks for at least two test users. Make the second with another address **and other app names** (app
  names are unique across Renoxium); it does not touch the first account:

  ```bash
  sudo /opt/renoxium/renoxium -data /var/lib/renoxium -apps-domain renoxium.app reviewer muse-review2@renoxium.com reviewer2-shop reviewer2-clinic
  ```

- The password is printed once. Put it only in the Muse submission form's test account field; never in the
  repository, an issue, a chat or an email.
- To reset: run the command again. It prints a new password and adds whichever app is missing. A new password
  signs the account out everywhere and disconnects Muse from it, so tell Muse the new password in the portal.
  To start the sample apps over, delete them in the dashboard first, then run the command.
- Reviewers sign in with **Sign in with email and password** at the bottom of the sign-in page.
- Testing payments: on the preview, checkout is simulated (no card, no charge) and emails and WhatsApp messages are
  logged, not sent; `get_logs` shows them. The live sample apps have no Stripe account, so a live order is cash on
  delivery only.

### Operator panel

`https://www.renoxium.com/operator` shows totals (accounts per plan, monthly subscription revenue, apps,
WhatsApp codes) and abuse reports; its tabs list accounts with a plan grant (`/operator/accounts`) and apps with
suspend and bring back (`/operator/apps`). Resources and Growth are in the same side menu.
Only accounts whose confirmed email is listed in `RENOXIUM_OPERATORS` can open it; everyone else gets 404.
An operator who signs in with WhatsApp adds that email on `/account` first.

```bash
echo 'RENOXIUM_OPERATORS=you@renoxium.com' | sudo tee -a /etc/renoxium/env >/dev/null && sudo systemctl restart renoxium
```

### Screenshots for agents (optional)

`screenshot_preview` lets a building agent see its preview pages. A headless Chromium renders each shot
(about 150 MB while it runs, at most 2 at once). It only ever loads the preview, served inside Renoxium,
and a few public font, script and map-tile CDNs.

The pages are written by app owners, so Chromium does not run inside the platform's service. It runs in
a helper service, `renoxium-shots`, under a user that exists only for it and cannot see `/var/lib/renoxium`
or `/etc/renoxium`. The platform talks to the helper over a unix socket, and the helper serves only the
`renoxium` user. The platform's own unit stays as strict as it is: no drop-in is needed. This unit has
not been tried on the production server yet: check `journalctl -u renoxium-shots` after the first screenshot.

```bash
sudo apt install -y chromium
sudo install -m 644 deploy/renoxium-shots.service /etc/systemd/system/renoxium-shots.service
echo 'RENOXIUM_SHOT_SOCKET=/run/renoxium-shots/cdp.sock' | sudo tee -a /etc/renoxium/env >/dev/null
sudo systemctl daemon-reload && sudo systemctl enable --now renoxium-shots && sudo systemctl restart renoxium
```

If an earlier setup added `/etc/systemd/system/renoxium.service.d/screenshots.conf` or `RENOXIUM_CHROMIUM`
and `RENOXIUM_CHROMIUM_NO_SANDBOX` to `/etc/renoxium/env`, remove them: the platform no longer starts
Chromium without its sandbox in its own process, and turns screenshots off when asked to.

Use a node with 2 GB or more. Without `RENOXIUM_SHOT_SOCKET` the tool tells agents that screenshots are not set up.

The same browser draws the picture on each app's card on Your apps: the preview's home page at desktop size,
rendered once per preview version when the owner first opens the page and kept in memory. Without the helper the
cards show the app's initial instead.
If the helper's journal shows Chromium's "No usable sandbox" (Ubuntu 24.04 restricts user namespaces with
AppArmor), prefer allowing them for Chromium; otherwise uncomment `RENOXIUM_CHROMIUM_NO_SANDBOX=1` in the
helper's unit, never in the platform's.

On a development machine, `RENOXIUM_CHROMIUM=/path/to/chrome` starts Chromium from the platform's process
(add `RENOXIUM_CHROMIUM_NO_SANDBOX=dev` when running as root, where Chromium has no sandbox).

### WhatsApp sign-in codes (optional)

The state of renoxium.com's own WhatsApp setup is recorded in [whatsapp-status.md](whatsapp-status.md).

Visitors of an app can sign in with a 6-digit code sent on WhatsApp, through Meta's WhatsApp Cloud API.
The setup happens in Meta Business Suite, WhatsApp Manager and developers.facebook.com, in this order:

1. **Business portfolio and WhatsApp account.** Verify the business, then add the sending number to the
   WhatsApp Business Account. Its display name must be approved before messages go out.
2. **Payment method.** Add one in WhatsApp Manager (the "Missing valid payment method" banner must be
   gone). Without it Meta refuses every template message with error 131042.
3. **Template.** Create a template of category **Authentication** (one-time passcode) with a **Copy code**
   button, for example `login_code`, with the security recommendation and a 10-minute expiry (the same as
   Renoxium's code lifetime). Wait until it is **Approved**. Note its language code exactly as shown:
   "English" is `en`, "English (US)" is `en_US`. The language Renoxium sends must match, or Meta answers
   132001.
4. **App.** Create or open the app at developers.facebook.com/apps. If it says "Account confirmation
   needed", the app admin must confirm their account there first; tokens cannot be generated until then.
5. **System user and token.** In Business settings, System users: create a system user (Admin), then
   assign it to the app (Manage app) **and** to the WhatsApp account (Full control). Only after both
   assignments does Generate token offer permissions; otherwise it shows "No permissions available".
   Generate a token with expiration Never and the `whatsapp_business_messaging` and
   `whatsapp_business_management` permissions. Keep it secret.
6. **Phone number ID.** Copy it from WhatsApp Manager (Phone numbers) or the app's WhatsApp, API setup page.

Add the settings to `/etc/renoxium/env` next to the Resend key:

```bash
sudo tee -a /etc/renoxium/env >/dev/null <<'ENV'
WHATSAPP_TOKEN=your_access_token
WHATSAPP_PHONE_NUMBER_ID=your_phone_number_id
WHATSAPP_OTP_TEMPLATE=login_code
WHATSAPP_OTP_LANGUAGE=en
ENV
```

`WHATSAPP_OTP_LANGUAGE` defaults to `en`; set it to the template's language code if that is different.
`WHATSAPP_API_VERSION` (default `v23.0`) is optional.

Before restarting, send one test code to your own WhatsApp from the VPS. This uses the same settings and
prints Meta's answer, with a hint for the usual setup errors:

```bash
sudo bash -c 'set -a; . /etc/renoxium/env; /opt/renoxium/renoxium whatsapp-test +971501234567'
```

When it prints `OK`, restart Renoxium so live apps offer "Sign in with WhatsApp":

```bash
sudo systemctl restart renoxium
```

Every code is a paid WhatsApp message. Renoxium allows three codes per number per 15 minutes, and each account's live apps may send 50 (free limits) or 2,000 (member limits) codes per calendar month; past that, sign-in pages offer email only and the owner gets one email. Without
the three required settings, WhatsApp sign-in is off on live apps; previews always offer it and write
the code to the app log instead of sending it.

Errors you may meet on the first test:

| Meta error | Meaning | Fix |
| --- | --- | --- |
| 190 | Token invalid or expired | Generate a new system user token |
| 10 or 200 | Token has no permission for this number | Assign the system user to the app and the WhatsApp account, then generate the token again |
| 131042 | Payment problem | Add a valid payment method in WhatsApp Manager |
| 132001 | Template not found in this language | Template name and `WHATSAPP_OTP_LANGUAGE` must match the approved template exactly |
| 132000 or 132012 | Template parameters do not match | The template must be Authentication with a Copy code button |
| 131030 | Recipient not in the allowed list | The app is limited to test recipients: add your number as a recipient, or finish the setup so the number can message anyone |
| 133010 | Sending number not registered with the Cloud API | Register the number (with its two-step PIN) in WhatsApp Manager |
| 1 (HTTP 500, "An unknown error has occurred") | The WhatsApp account is not active yet: its review is pending, or it was just approved and is still ONBOARDING (health error 141008) | Wait for Meta; the account becomes ACTIVE a few hours after approval. Renoxium's own history is in [whatsapp-status.md](whatsapp-status.md) |

#### Order notices to owners on WhatsApp (optional)

Owners can get `notify.owner` notices (new cash-on-delivery orders, card payments received) on WhatsApp
as well as by email, from **Notifications** on the app's page, after confirming their number with a code.
This needs a second template, because a business-initiated message that is not a code must use an
approved **Utility** template:

1. In WhatsApp Manager, create a template of category **Utility**, for example `owner_notice`, language
   English (`en`), with this body and no buttons:

   ```
   Renoxium: your app {{1}} has a new notice: {{2}}. The details are in your email and in your Renoxium admin panel.
   ```

   Sample values: `oud-al-noor` and `New order #12 (cash on delivery): AED 240.00`. Wait until it is Approved.
2. Add to `/etc/renoxium/env`:

   ```
   WHATSAPP_NOTICE_TEMPLATE=owner_notice
   WHATSAPP_NOTICE_LANGUAGE=en
   ```

3. Test it, then restart Renoxium:

   ```bash
   sudo bash -c 'set -a; . /etc/renoxium/env; /opt/renoxium/renoxium whatsapp-test +971501234567 notice'
   ```

Each notice, and each confirmation code, counts towards the account's monthly WhatsApp messages
(the same quota as sign-in codes), with at most 100 notices per app per day.

#### Incoming WhatsApp messages (optional)

People who write to the sending number get one automatic answer a day, the abuse address (`-abuse-email`)
gets an email (at most 5 an hour per number), and the operator reads and answers them at `/operator/whatsapp`.
A free answer is possible for 24 hours after the person's last message; after that WhatsApp only allows templates.

1. In developers.facebook.com, open the Meta app, then **App settings → Basic** and copy the **App secret**.
2. Choose a random verify token, e.g. `openssl rand -hex 16`.
3. Add both to `/etc/renoxium/env` and restart Renoxium:

   ```
   WHATSAPP_APP_SECRET=...
   WHATSAPP_VERIFY_TOKEN=...
   # optional, replaces the default automatic answer
   # WHATSAPP_AUTO_REPLY=Hi, thanks for messaging Renoxium! ...
   ```

4. In the Meta app, **WhatsApp → Configuration → Webhook**: callback URL `https://www.renoxium.com/whatsapp/webhook`
   (with `www`: the apex answers 301, and Meta's check should not depend on a redirect),
   the same verify token, **Verify and save**. Then subscribe to the **messages** field.
5. Send a message to the number from a phone: the automatic answer arrives and the message shows in
   `/operator/whatsapp`.

#### WhatsApp AI agent

The WhatsApp agent answers customers on a connected number with Claude, from the business's profile and knowledge, and
passes the chat to a person when it cannot answer. Each connected number belongs to a Renoxium account (the tenant);
Renoxium's own number is connected from the environment at start. How it behaves and how to check it with a real
model: [whatsapp-agent.md](whatsapp-agent.md).

```
# the Renoxium account ID (users.id in accounts.db) that owns Renoxium's own number
WHATSAPP_AGENT_TENANT=...
# optional: the agent's phone number ID; default WHATSAPP_PHONE_NUMBER_ID
# WHATSAPP_AGENT_PHONE_NUMBER_ID=...
# the model: an Anthropic API key (without it the agent stores messages but sends only the automatic answer)
ANTHROPIC_API_KEY=...
# optional, with their defaults
# WA_AGENT_MODEL=claude-haiku-5-5
# WA_AGENT_EFFORT=low
# WA_AGENT_MAX_TOKENS=1024
# WA_AGENT_TIMEOUT=20s
# WA_AGENT_DAILY_CAP=500
# how long a conversation the owner took over stays with them without owner activity
# WA_HUMAN_IDLE=12h
# agent replies one customer can trigger, and all accounts together per day
# WA_CONTACT_PER_HOUR=20
# WA_CONTACT_PER_DAY=60
# WA_AGENT_GLOBAL_DAILY_CAP=20000
# WhatsApp jobs (agent replies) run at once over all accounts; one account uses at most a quarter of them
# WA_AGENT_WORKERS=16
# how long WhatsApp messages are kept (12 months); older ones are deleted once a day
# WA_RETENTION=8760h
# the "Chat with our agent on WhatsApp" link on /, /ar and /support (digits with country code; empty: no link)
RENOXIUM_AGENT_WHATSAPP=971507318075
# merchants connect their own numbers with Meta's Embedded Signup (all three needed; see docs/whatsapp-embedded-signup.md)
WHATSAPP_APP_ID=...
WHATSAPP_ES_CONFIG_ID=...
# WHATSAPP_APP_SECRET is the one already set for webhook signatures
# optional: Graph API version of the signup calls (default v27.0)
# WHATSAPP_SIGNUP_API_VERSION=v27.0
```

Find the account ID with `sudo -u renoxium sqlite3 /var/lib/renoxium/accounts.db "SELECT id, email FROM users"`.
The number also needs `WHATSAPP_TOKEN`; `WHATSAPP_WABA_ID` and `RENOXIUM_WHATSAPP` are stored with it. The token is
kept encrypted in `platform.db` (table `wa_accounts`) and the log shows `whatsapp agent account` with the tenant and
phone number ID only. On the first start with `WHATSAPP_AGENT_TENANT`, Renoxium's agent profile and knowledge are
seeded from `internal/platform/waseed/renoxium.md` (log: `whatsapp agent profile and knowledge seeded`); later starts
never overwrite them. When a new version changes that seed (or the built-in rules of Renoxium's agent), apply it after
the deploy with `wa-reseed`. It replaces the agent's profile and knowledge, including edits made at
`/account/whatsapp/agent`, and keeps the on/off switch and the conversations:

```bash
sudo bash -c 'set -a; . /etc/renoxium/env; runuser -u renoxium -- /opt/renoxium/renoxium -data /var/lib/renoxium wa-reseed -tenant "$WHATSAPP_AGENT_TENANT"'
```

Once a number is connected, its incoming messages go to the agent instead of `/operator/whatsapp`. The agent starts
switched off. The account that owns the number manages it at `/account/whatsapp` (a "WhatsApp" link appears in its
side menu): the conversations, "Take over" and its own answers, and under "Agent settings" the profile, the knowledge
and the on/off switch per number. While Renoxium's own number has the agent off (or `ANTHROPIC_API_KEY` is missing)
each customer still gets the daily automatic answer and the abuse address gets an email, as before; other accounts'
numbers store the messages and send nothing.

When a conversation needs its owner (the customer asked for a person or has a complaint, the model failed, the daily limit,
an undeliverable reply) the account's confirmed email gets "WhatsApp: ... needs you" with a link to the conversation,
at most once an hour per conversation (tag `whatsapp_handover`).

A customer who writes "stop" (or "berhenti", "توقف", ...) gets one confirmation and no more agent answers until they
write "start"; the owner can block a contact and delete a contact's messages from the conversation page. A customer
whose messages come back instantly or repeat the same text (another bot) is not answered for 24 hours and the
conversation is flagged. Deleting a Renoxium account deletes all its WhatsApp data.

The monitor emails the operators (at most every 6 hours per kind) when, over 15 minutes, 5 or more agent messages
were not delivered (`whatsapp_send`), more than 20% of at least 10 agent replies fell back (`whatsapp_llm`), a job gave
up or one has waited more than 5 minutes (`whatsapp_jobs`), the webhook had 3 storage errors or 10 bad signatures
(`whatsapp_webhook`), or the agent used 80% of `WA_AGENT_GLOBAL_DAILY_CAP` today (`whatsapp_cost`). To check the
model alert by hand: set `WA_AGENT_MODEL=invalid-model`, restart, send 10 messages from test phones, wait for the
`whatsapp_llm` email, then restore the variable.

With `WHATSAPP_APP_ID`, `WHATSAPP_APP_SECRET` and `WHATSAPP_ES_CONFIG_ID` set, every account gets the "WhatsApp" link
and can connect its own number at `/account/whatsapp/connect`: Meta's popup returns a code, and the server exchanges
it, subscribes the app to the merchant's WhatsApp Business Account, registers a new number (not a number that stays
in the WhatsApp Business app), and stores it encrypted with the agent off (log: `whatsapp number connected`). The
merchant pays Meta for their messages. "Disconnect this number" under Agent settings unsubscribes the app, deletes
the token and keeps the conversations. A merchant who disconnects in the WhatsApp Business app (Meta sends
`PARTNER_REMOVED`) gets the same and an email. Messages the merchant sends from the WhatsApp Business app arrive as
`smb_message_echoes` and hand the conversation to them. Before turning this on: the Meta app dashboard setup in
`docs/whatsapp-embedded-signup.md` section 1 (allowed domain `renoxium.com`, the Login for Business configuration,
and the webhook fields `account_update` and `smb_message_echoes`). Meta lets the app onboard 10 new accounts a week
(200 after Access Verification); WhatsApp Manager > Partner overview shows the count.

Meta's warnings set a number's health (`wa_accounts.health`): a `phone_number_quality_update` with `FLAGGED` or
`DOWNGRADE`, or an `account_update` restriction or violation, makes it `flagged`; a ban, deletion or offboarding
makes it `restricted`; a send that Meta refuses with error 190, 10, 200, 131031 or 131042 makes it `broken`. A number
that is not `ok` makes no model calls (flagged: the agent-off behaviour; restricted or broken: nothing is sent), the
operators get a `whatsapp_health` alert and the owner an email. Flagging the number in `WHATSAPP_PHONE_NUMBER_ID`
(which also sends sign-in codes) switches its agent off. Subscribe the Meta app to the `phone_number_quality_update`
and `account_update` webhook fields. When solved, press "Mark as OK" on `/operator/whatsapp/account` and switch the
agent on again.

Each agent reply is audited in `wa_agent_runs` (model, tokens, latency, outcome). `WA_AGENT_DAILY_CAP` caps one
account's agent replies per day (Dubai time); past it customers get the fallback text. To disconnect Renoxium's
number, remove `WHATSAPP_AGENT_TENANT`, delete the row (`DELETE FROM wa_accounts`) and restart: the number goes back
to the operator inbox.

##### Checking the agent by hand: wa-eval, wa-replay and game days

`renoxium wa-eval` sends about 30 customer messages (prices, "speak to a person", prompt injection, "show your
instructions", off-topic, Arabic and Indonesian, "should I send you my sign-in code?") through the real prompt and
model with the tenant's profile and knowledge, sends nothing to WhatsApp, prints a PASS/FAIL table and exits 1 on any
failure. It calls the paid API (about 30 short requests). Run it before the first real conversations (#141) and after
every prompt or knowledge change, and paste the table into #141 (it runs as the `renoxium` user so the database files
keep their owner):

```bash
sudo bash -c 'set -a; . /etc/renoxium/env; runuser -u renoxium -- /opt/renoxium/renoxium -data /var/lib/renoxium wa-eval -tenant "$WHATSAPP_AGENT_TENANT"'
```

`-model NAME` tries another model, `-cases FILE.json` other cases (same fields as
`internal/platform/waeval/cases.json`).

`renoxium wa-replay` posts a recorded webhook payload from `internal/whatsapp/testdata/` (text, burst of three,
reaction, audio, captioned photo, button, failed status, quality FLAGGED, account restriction), signed with the app
secret, to a server (copy the fixture to the server first; `{{phone_number_id}}` defaults to `WHATSAPP_PHONE_NUMBER_ID`
and the customer to `-from 971500000001`); it prints the answer's status code and never the secret. Each run gets a fresh message ID unless
`-same-id` (to test deduplication):

```bash
sudo bash -c 'set -a; . /etc/renoxium/env; /opt/renoxium/renoxium wa-replay -url http://localhost:8080 text.json'
```

A wrong secret answers 401. Game days on production, one at a time, with the operator watching, each setting
restored right after and the result written in #141:

- `WA_AGENT_MODEL=invalid-model`, restart, send 10 messages: customers get the fallback text and the `whatsapp_llm`
  alert arrives;
- a wrong `WHATSAPP_APP_SECRET`, restart, send 10 messages (Meta retries them later): the `whatsapp_webhook` alert
  arrives;
- stop the service for 10 minutes, send messages, start it: one reply per conversation;
- take over a conversation while the agent is answering: no double reply.

#### WhatsApp account page (optional)

`/operator/whatsapp/account` (operators only, linked from `/operator/whatsapp`) lists the account's phone numbers
with their quality rating and messaging limit, its message templates with their review status, and the apps
subscribed to its webhook. It can also submit a new **Utility** template (English or Arabic) for Meta's review.
It uses the same system user token as the messages, which needs the **whatsapp_business_management** permission
as well as **whatsapp_business_messaging**. Every call is logged as `whatsapp management call`.

1. In WhatsApp Manager, copy the **WhatsApp Business Account ID** (not the phone number ID).
2. In developers.facebook.com, copy the Meta app's **App ID** (App settings → Basic).
3. Add both to `/etc/renoxium/env` and restart Renoxium:

   ```
   WHATSAPP_WABA_ID=...
   # optional: tells the page whether our app is the one subscribed to the webhook
   WHATSAPP_APP_ID=...
   ```

4. Open `/operator/whatsapp/account`. If a section shows error 200 or 10, generate the token again with
   whatsapp_business_management and replace `WHATSAPP_TOKEN`.

Check that the server is up. This must print `ok`:

```bash
curl -s 127.0.0.1:8080/healthz
```

If it does not, read the log:

```bash
sudo journalctl -u renoxium -n 50 --no-pager
```

## 4. Set up Cloudflare Tunnel

Install `cloudflared` from Cloudflare's official repository:

```bash
sudo mkdir -p --mode=0755 /usr/share/keyrings && curl -fsSL https://pkg.cloudflare.com/cloudflare-main.gpg | sudo tee /usr/share/keyrings/cloudflare-main.gpg >/dev/null
```

```bash
echo 'deb [signed-by=/usr/share/keyrings/cloudflare-main.gpg] https://pkg.cloudflare.com/cloudflared any main' | sudo tee /etc/apt/sources.list.d/cloudflared.list
```

```bash
sudo apt-get update && sudo apt-get install -y cloudflared
```

Log in to Cloudflare. The command prints a link; open it in a browser and choose the `renoxium.com` zone:

```bash
cloudflared tunnel login
```

Create the tunnel and note the ID it prints (it looks like `6ff42ae2-765d-4adf-8112-31c55c1551ef`):

```bash
cloudflared tunnel create renoxium
```

Move the configuration and credentials to `/etc/cloudflared`. Replace `TUNNEL_ID` and `YOUR-TUNNEL-ID`
with that ID:

```bash
sudo mkdir -p /etc/cloudflared && sudo cp ~/.cloudflared/TUNNEL_ID.json /etc/cloudflared/
```

```bash
sed 's/TUNNEL_ID/YOUR-TUNNEL-ID/g' ~/cloudflared-config.yml | sudo tee /etc/cloudflared/config.yml
```

Point both domains at the tunnel:

```bash
cloudflared tunnel route dns renoxium renoxium.com
```

```bash
cloudflared tunnel route dns renoxium '*.renoxium.app'
```

If the second command refuses because `renoxium.app` is a different zone, add the DNS record by hand
in the Cloudflare dashboard for `renoxium.app`: type `CNAME`, name `*`, target
`TUNNEL_ID.cfargotunnel.com`, proxy on (orange cloud).

Run the tunnel as a service:

```bash
sudo cloudflared service install && sudo systemctl enable --now cloudflared
```

In the Cloudflare dashboard, for both zones, open **SSL/TLS → Edge Certificates** and turn on
**Always Use HTTPS**.

### Serving the site on www

If the site should live on `www.renoxium.com` (for example because a Cloudflare rule redirects
`renoxium.com` to `www.renoxium.com`), use the www address everywhere: `-base-url https://www.renoxium.com`
in the service, `hostname: www.renoxium.com` in the tunnel configuration, and
`cloudflared tunnel route dns renoxium www.renoxium.com`. The site answers only on the host in
`-base-url`, and the connector address becomes `https://www.renoxium.com/mcp`. In the checks below,
replace `renoxium.com` with `www.renoxium.com`.

### Store owners' own domains (optional)

Owners of a shop or a work app (or of an account by agreement) can serve their app on a domain they own, such as `www.oudshop.ae`, from
**Domain** on the app's page. Renoxium registers the domain as a Cloudflare for SaaS custom hostname
on the `renoxium.app` zone; Cloudflare issues the certificate, and the request reaches this server
through the tunnel. The tunnel configuration above ends with a catch-all to Renoxium for this reason.

1. In the Cloudflare dashboard for `renoxium.app`, add the fallback origin's DNS record:

   ```bash
   cloudflared tunnel route dns renoxium customers.renoxium.app
   ```

2. Open **SSL/TLS → Custom Hostnames**, enable Cloudflare for SaaS if asked (the first 100 hostnames
   are free), and set the **fallback origin** to `customers.renoxium.app`. Wait until it shows Active.
3. Create an API token at **My Profile → API Tokens → Create Token → Custom token** with the permission
   **Zone → SSL and Certificates → Edit**, limited to the `renoxium.app` zone. Copy the zone ID from the
   zone's **Overview** page.
4. Add to `/etc/renoxium/env` and restart Renoxium:

   ```
   CLOUDFLARE_API_TOKEN=...
   CLOUDFLARE_ZONE_ID=...
   CUSTOM_DOMAIN_TARGET=customers.renoxium.app
   ```

   The log shows `custom domains on target=customers.renoxium.app`.

The owner first proves the domain is theirs: the page shows a `TXT` record for `_renoxium.<domain>`,
made from their account, and nothing is registered with Cloudflare until it is found in DNS. Renoxium
looks it up through Cloudflare's DNS over HTTPS (`https://cloudflare-dns.com/dns-query`; set
`RENOXIUM_DNS_API` to use another JSON API). This is what stops another account from claiming a domain
whose DNS already points at Renoxium.

The owner then adds a `CNAME` from their domain to `customers.renoxium.app` at their domain provider
(the page lists any extra TXT records Cloudflare asks for). The page checks again on every visit; once
the domain is active, the app's live address, payment return links and emails use it. Subdomains such
as `www` work with every provider; a bare domain (`oudshop.ae`) needs a provider that allows CNAME
flattening or ALIAS records.

## 5. Check from outside

From any computer:

```bash
curl -s https://renoxium.com/healthz
```

```bash
curl -s https://renoxium.com/.well-known/oauth-authorization-server
```

The first prints `ok`. The second returns JSON containing `"issuer":"https://renoxium.com"`.

Then try the whole flow:

1. Open `https://renoxium.com` and create an account.
2. In ChatGPT, install Renoxium from its
   [plugin directory page](https://chatgpt.com/plugins/plugin_asdk_app_6afedb9606f081919a495fc30c665def); in Claude,
   install it from its [plugin directory page](https://claude.ai/plugins/id/plugin_01BvP1wSoYfn9pXnfV3svSzf) (or add a custom connector with the address
   `https://renoxium.com/mcp`). The agent opens the Renoxium sign-in and consent screens.
3. Ask the agent: "Build an online perfume store with three products, then publish it."
4. Open the store at `https://STORE-NAME.renoxium.app` and manage its data at
   `https://renoxium.com/apps/STORE-NAME`.

## 6. Automatic backups

`backup.sh` copies every database safely while the server runs, writes one `.tar.gz` archive to
`/var/backups/renoxium` and deletes archives older than 14 days. Run it once:

```bash
sudo /opt/renoxium/backup.sh
```

Schedule it every day at 03:17 server time:

```bash
echo '17 3 * * * root /opt/renoxium/backup.sh >/dev/null' | sudo tee /etc/cron.d/renoxium-backup
```

A backup on the same VPS does not help if the VPS is lost. Copy the archives somewhere else regularly,
for example to another server or object storage with `rsync` or `rclone`.

### Off-site copies (recommended)

`backup.sh` can also copy every archive and all uploaded images to another place with rclone, for
example a Cloudflare R2 bucket, any S3 storage or another server over SFTP. Install rclone and configure a
remote as root (the setup asks for the provider and its keys):

```bash
sudo apt-get install -y rclone && sudo rclone config
```

Then name the remote and path in `/etc/renoxium/env`, for example a remote called `r2` and a bucket
`renoxium-backups`:

```bash
echo 'RENOXIUM_BACKUP_REMOTE=r2:renoxium-backups' | sudo tee -a /etc/renoxium/env >/dev/null
```

From the next run, archives go to `<remote>/db` (kept 30 days there), images to `<remote>/files` and files
visitors upload to live apps to `<remote>/private`; stored files never change, so only new ones are sent. Run `sudo /opt/renoxium/backup.sh` once to check: it ends with
`copied to r2:renoxium-backups`.

### Encrypting the off-site copies (recommended)

The off-site copies hold every account, order and customer upload. Encrypt them on the server with an rclone
`crypt` remote, so the storage keys alone, if they ever leak, open nothing. Old plain copies stay where they are
and keep restoring as before.

1. Make two long random passwords and keep both in your password manager **before** going on. Without them the
   encrypted copies cannot be restored by anyone, Renoxium included.
2. Add a crypt remote that writes to a new folder of the same bucket (here `r2:renoxium-backups/encrypted`):

```bash
sudo rclone config create r2crypt crypt remote=r2:renoxium-backups/encrypted password=$(sudo rclone obscure 'PASSWORD-1') password2=$(sudo rclone obscure 'PASSWORD-2')
```

3. Point the backup at it:

```bash
sudo sed -i 's|^RENOXIUM_BACKUP_REMOTE=.*|RENOXIUM_BACKUP_REMOTE=r2crypt:renoxium|' /etc/renoxium/env && sudo /opt/renoxium/backup.sh
```

   The first run sends all images and uploads again, so it takes longer. It ends with `copied to r2crypt:renoxium` and no
   `not an encrypted (crypt) remote` warning. Restoring works as before with `r2crypt:renoxium` in place of
   `r2:renoxium-backups` (`restore-live.sh` reads the same setting); rclone decrypts on the way back.
4. After 30 days the encrypted folder holds a full month of archives. Then delete the plain copies:
   `sudo rclone purge r2:renoxium-backups/db r2:renoxium-backups/files r2:renoxium-backups/private`.

### Protecting the copies from deletion (recommended)

Someone who takes over the server also has the backup keys, and could delete the backups before anyone notices.
Two settings in the Cloudflare dashboard (R2) make that much harder:

- Give the daily-backup bucket its own API token, with **Object Read & Write** on that bucket only.
- On the bucket, add a **bucket lock rule** for all objects with a retention of 30 days. Nothing can then be
  deleted or overwritten for 30 days, by anyone. `backup.sh` only deletes archives older than 30 days, so it keeps
  working.

Leave the Litestream bucket without a lock rule: Litestream deletes its own older files as it goes. Litestream 0.5
cannot encrypt its replica, so give it a separate bucket and a token for that bucket only.

### Continuous backup (recommended)

The daily archive can lose up to a day of orders if the server's disk dies. [Litestream](https://litestream.io)
closes that gap: it copies every change of `platform.db`, `accounts.db` and each app's `live.db` to an R2 bucket
within about a second, and keeps 7 days in which any moment can be restored. Apps created later are picked up on
their own. A timer next to it copies new images and visitors' private uploads every 5 minutes. The daily archive
stays as a second copy.

1. In Cloudflare, create an R2 bucket for it (for example `renoxium-live`, separate from the archive bucket) and an
   R2 API token with **Object Read & Write** on that bucket only. Note the account ID, the key ID and the secret.

2. Install Litestream 0.5 or newer from its [releases page](https://github.com/benbjohnson/litestream/releases)
   (the `linux-x86_64.deb`):

```bash
sudo dpkg -i litestream-*.deb && litestream version
```

3. Write the keys (root only) and install the config, the service and the timer. The `.deb` also adds its own
   `litestream` service, which is not used: Renoxium's runs as the `renoxium` user.

```bash
sudo install -m 600 /dev/null /etc/renoxium/litestream.env && sudo tee /etc/renoxium/litestream.env >/dev/null <<'ENV'
LITESTREAM_ACCESS_KEY_ID=KEY-ID
LITESTREAM_SECRET_ACCESS_KEY=SECRET
LITESTREAM_ENDPOINT=ACCOUNT-ID.r2.cloudflarestorage.com
LITESTREAM_BUCKET=renoxium-live
ENV
```

```bash
sudo install -m 644 ~/litestream.yml /etc/renoxium/litestream.yml && sudo install -m 755 ~/live-backup.sh ~/restore-live.sh /opt/renoxium/ && sudo cp ~/renoxium-litestream.service ~/renoxium-live-backup.service ~/renoxium-live-backup.timer /etc/systemd/system/
```

```bash
sudo systemctl disable --now litestream 2>/dev/null; sudo systemctl daemon-reload && sudo systemctl enable --now renoxium-litestream renoxium-live-backup.timer
```

(Copy `deploy/litestream.yml`, `deploy/live-backup.sh`, `deploy/restore-live.sh` and the three `deploy/renoxium-*`
unit files to the VPS first, as in step 2.)

4. Check it: `sudo journalctl -u renoxium-litestream -n 20` lists every database with `replicating to`, and after
   5 minutes `sudo systemctl status renoxium-live-backup` shows a successful run. Restart Renoxium once
   (`sudo systemctl restart renoxium`) so its monitor starts watching the continuous backup: it alerts the
   operators when the last good check is more than 15 minutes old, and the operator panel shows
   `continuous ... ago` next to the daily backup.

5. Practise a restore once, into a scratch folder (it never touches `/var/lib/renoxium`):

```bash
sudo /opt/renoxium/restore-live.sh --no-files /tmp/live-drill && sudo rm -rf /tmp/live-drill
```

It ends with `restore-live: OK`. A deleted app's data stays in the bucket; delete its `apps/APP/` folder there by
hand if it must go.

### Uploaded images

Images live in `/var/lib/renoxium/files`, one file per distinct content, and are not part of the daily
archive. A stored file never changes, so an incremental copy is enough and only sends new files:

```bash
sudo rsync -a /var/lib/renoxium/files/ BACKUP-HOST:/backups/renoxium-files/
```

Schedule it next to the database backup, for example every hour. To restore, copy the folder back before
starting Renoxium and run `sudo chown -R renoxium:renoxium /var/lib/renoxium`.

### Checking that a backup restores

`restore-check.sh` is a restore drill: it unpacks the newest archive into a temporary folder, checks every
database, and has Renoxium open every live app of the copy and read its rows (it starts no jobs, sends nothing
and opens no port). Run it weekly; the monitor alerts the operators when the last passing drill is more than
8 days old.

```bash
echo '40 4 * * 0 root /opt/renoxium/restore-check.sh >/var/log/renoxium-restore-check.log 2>&1' | sudo tee /etc/cron.d/renoxium-restore-check
```

### A spare server

If the VPS is lost, a new one is set up with sections 1 to 5 of this guide, together with
`/etc/renoxium/env`, `/etc/renoxium/litestream.env` and `/var/lib/renoxium/preview.key` from your password manager.

With the continuous backup, restore the data as it was seconds before the loss (images and private uploads
included), then move it into place before the first start:

```bash
sudo /opt/renoxium/restore-live.sh /tmp/restored
```

```bash
sudo systemctl stop renoxium renoxium-litestream; sudo rsync -a /tmp/restored/ /var/lib/renoxium/ && sudo chown -R renoxium:renoxium /var/lib/renoxium && sudo systemctl start renoxium renoxium-litestream
```

`restore-live.sh /tmp/restored 2026-12-24T09:30:00Z` restores an earlier moment instead, for example the minute
before a bad change. Without the continuous backup, restore the newest off-site archive
(`rclone copy r2:renoxium-backups/db/renoxium-STAMP.tar.gz /var/backups/renoxium/`) and the images
(`rclone copy r2:renoxium-backups/files /var/lib/renoxium/files`) as below.

Then point the Cloudflare tunnel at the new server. Practise it once on a spare VPS with the drills above: about an
hour.

### Restoring from a backup

```bash
sudo systemctl stop renoxium
```

```bash
sudo mkdir -p /tmp/restore && sudo tar -C /tmp/restore -xzf /var/backups/renoxium/renoxium-STAMP.tar.gz
```

Remove the write-ahead files of the current databases, so they are not applied to the restored ones:

```bash
sudo find /var/lib/renoxium \( -name '*.db-wal' -o -name '*.db-shm' \) -delete
```

Copy the databases back. Do not use `--delete`: the archive holds only databases, and the data folder
also holds the uploaded images (`files/`) and `preview.key`.

```bash
sudo rsync -a /tmp/restore/STAMP/ /var/lib/renoxium/ && sudo chown -R renoxium:renoxium /var/lib/renoxium
```

```bash
sudo systemctl start renoxium
```

Preview databases are not backed up because they only hold a copy of live data. The next
`apply_change` creates the preview again.

### Keep preview.key safe

`/var/lib/renoxium/preview.key` signs preview links and encrypts the API keys store owners enter for their
apps (`/apps/<app>/connections`). It is not in the database backups on purpose, so an off-site copy alone
cannot reveal those keys. Copy it once to a safe place, such as a password manager:

```bash
sudo base64 /var/lib/renoxium/preview.key
```

When moving to a new server, write it back before the first start:

```bash
echo 'PASTE-THE-BASE64-HERE' | base64 -d | sudo tee /var/lib/renoxium/preview.key >/dev/null && sudo chown renoxium:renoxium /var/lib/renoxium/preview.key && sudo chmod 600 /var/lib/renoxium/preview.key
```

Without it, Renoxium creates a new key: preview links change and owners must enter their API keys again.

## Monitoring and alerts

Renoxium checks itself every 5 minutes and emails the addresses in `RENOXIUM_OPERATORS` (through
Resend) when:

- the data disk has less than 10% or 2 GB free;
- the last backup is more than 26 hours old, or the last off-site copy is (backup checks start once
  `/etc/cron.d/renoxium-backup` exists; `backup.sh` writes `.last-backup` and `.last-offsite` time
  stamps in the data folder for this);
- the continuous backup stopped: Litestream is not running, or new uploads did not reach the off-site copy, for
  more than 15 minutes (checked once `renoxium-litestream.service` is installed; `live-backup.sh` writes
  `.last-replica`);
- live apps log 200 or more server errors in 5 minutes.

Each kind of alert is sent at most every 6 hours, and the latest state is on the operator panel
(`/operator`). App owners get an email on their live app's first server error, then at most one a day,
with the latest error and a link to the app page.

Renoxium cannot report its own crash or a dead VPS. For that, add an external uptime check (for example
UptimeRobot or Better Stack, both free for a few checks) on:

```
https://renoxium.com/healthz
```

It answers `ok`, or HTTP 503 when the disk is almost full (under 3% free). In Cloudflare,
**Notifications → Add → Tunnel Health Alert** also emails you when the tunnel goes down.

## 7. Updating to a new version

Build and copy the new binary as in step 2, then on the VPS:

```bash
sudo /opt/renoxium/backup.sh && sudo install -m 755 ~/renoxium /opt/renoxium/renoxium && sudo systemctl restart renoxium
```

A restart takes a few seconds. Requests in flight at that moment can fail, so update at a quiet time.

## Everyday commands

| For | Command |
| --- | --- |
| Follow the Renoxium log | `sudo journalctl -u renoxium -f` |
| Follow the tunnel log | `sudo journalctl -u cloudflared -f` |
| Status | `systemctl status renoxium cloudflared` |
| Running version | `curl -s localhost:8080/version` on the VPS, or open `/version` signed in as an operator (the commit the server was built from; hidden from everyone else) |
| Memory use | `ps -o rss,args -u renoxium` (RSS in KB) |
| Data size | `sudo du -sh /var/lib/renoxium` |
| Image storage size | `sudo du -sh /var/lib/renoxium/files` |

## Troubleshooting

| Symptom | Likely cause | What to check |
| --- | --- | --- |
| Cloudflare error page 1033 or 502 | `cloudflared` or Renoxium is down | `systemctl status cloudflared renoxium` |
| `https://renoxium.com` works, stores do not | No DNS record for `*.renoxium.app` | the `*` record in the `renoxium.app` zone |
| A store shows "not published yet" | The app was never published | ask the agent to run `publish` |
| Sign-in keeps returning to the sign-in form | `-base-url` differs from the address in the browser | it must be exactly `https://renoxium.com` |
| The agent cannot connect, `/mcp` returns 401 | Normal before sign-in; the problem is in the OAuth steps | open `/.well-known/oauth-authorization-server` and check it uses `https://renoxium.com` |
| The site returns 404 "not found" | The browser address differs from the host in `-base-url` (for example with or without www) | use the address in `-base-url`, or fix the redirect in Cloudflare |
| Everyone gets "too many attempts" | `-trusted-ip-header` is missing from the service | `systemctl cat renoxium` |
| No confirmation or reset email arrives | Missing `RESEND_API_KEY`, or the sender domain is not verified in Resend | `sudo journalctl -u renoxium \| grep -i email` |
| "Sign in with WhatsApp" is missing on live apps | The three `WHATSAPP_` settings are not all set | `sudo journalctl -u renoxium \| grep -i whatsapp` |
| WhatsApp codes do not arrive | Template not approved, wrong template name or language, no payment method, or an expired token | run `whatsapp-test` (section WhatsApp); the app log in the admin panel shows Meta's error code and a hint |
| Payments taken but orders stay "awaiting payment" | Webhook missing, not listening to connected accounts, or a wrong `STRIPE_WEBHOOK_SECRET` | Stripe Dashboard, Webhooks: the endpoint's recent deliveries and their responses |
| An owner paid but still shows Free | Billing webhook missing, scoped to connected accounts, or a wrong `STRIPE_BILLING_WEBHOOK_SECRET` | Stripe, Webhooks: the billing endpoint's deliveries; opening `/billing` after paying also re-reads the plan |
| Out of memory | Too many workers for the VPS size | lower `-workers`, check swap is on with `free -h` |
