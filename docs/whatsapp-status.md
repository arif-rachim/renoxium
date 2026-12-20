# WhatsApp on renoxium.com: status

Last updated: **20 December 2026** (Meta business, App Review and Tech Provider state). The number, account and
template rows were last checked on the server on 7 and 8 December 2026. This page records the state of the production
WhatsApp setup, so that agents and people working on Renoxium do not have to find it again. The setup steps themselves are in
[deploy-ubuntu.md](deploy-ubuntu.md#whatsapp-sign-in-codes-optional).

## Now: live

| | State |
|---|---|
| Sending number | +971 50 731 8075, display name "Renoxium (FZC)" |
| WhatsApp Business Account | review **APPROVED**, status **ACTIVE**, can send messages |
| Number | **CONNECTED** to the Cloud API, messaging tier **TIER_250** (250 new recipients per 24 hours; Meta raises it with use and quality) |
| Business verification | Renoxium FZC **verified** (business portfolio `986504810491721`) |
| Meta Tech Provider | onboarding **complete** (20 Dec 2026); WhatsApp use case added to the Meta app. Renoxium FZC may now onboard businesses' own WhatsApp accounts once Embedded Signup is built |
| Templates | `login_code` (Authentication, `en`) and `owner_notice` (Utility, `en`), both **APPROVED** |
| Server settings | `WHATSAPP_TOKEN`, `WHATSAPP_PHONE_NUMBER_ID`, `WHATSAPP_OTP_TEMPLATE=login_code`, `WHATSAPP_NOTICE_TEMPLATE=owner_notice`, `WHATSAPP_NOTICE_LANGUAGE=en` in `/etc/renoxium/env` |
| Incoming messages | **on** since 7 Dec 2026: `WHATSAPP_APP_SECRET` and `WHATSAPP_VERIFY_TOKEN` set; webhook `https://www.renoxium.com/whatsapp/webhook` verified in the Meta app; field `messages` subscribed (Meta also subscribed the account, template and number-quality fields, which Renoxium acknowledges and ignores) |
| Sign-in to renoxium.com | WhatsApp or email code; WhatsApp codes only to `WHATSAPP_SIGNIN_COUNTRIES=971,966,965,973,974,968,62` (GCC and Indonesia); Cloudflare Turnstile on (`TURNSTILE_SITE_KEY`, `TURNSTILE_SECRET`) |
| Meta app | "Renoxium (FZC)", App ID `1114432124284531`, **Live**; webhook subscription on API v27.0 |
| IDs | WhatsApp Business Account `2029948074375399`; phone number ID `1481658825023190` (not secrets) |
| System user | `renoxium-whatsapp`, admin; Full access to the app and to the WhatsApp account. Which permissions the current token carries cannot be read in Business settings without generating a new token |
| App Review | whatsapp_business_management and whatsapp_business_messaging: Advanced access **approved** (recorded 20 Dec 2026) |
| Test | one `login_code` message sent on 7 Dec 2026 was accepted by Meta and received on the owner's phone; a message from the owner's phone to the number got the automatic answer and was logged as `whatsapp message received` |

What works in production:
- **Sign in with WhatsApp** on live apps (visitors get a 6-digit code).
- **Order notices to owners** on WhatsApp (`notify.owner`), for owners who confirmed their number under
  Notifications.
- **Sign in to renoxium.com** with a WhatsApp code (countries above) or an email code.
- **Incoming messages:** one automatic answer a day per number (`WHATSAPP_AUTO_REPLY` replaces the text), an
  email to the abuse address, and the inbox at `/operator/whatsapp`, where the operator answers within 24 hours
  of the person's last message.

The token belongs to a system user and does not expire. Never print it or copy it into the repository.

- **Account page** (`/operator/whatsapp/account`): lists the numbers, templates and webhook subscriptions, and can
  submit a Utility template. It made the whatsapp_business_management calls Meta's App Review needed. Setup:
  [deploy-ubuntu.md](deploy-ubuntu.md#whatsapp-account-page-optional).

## Not done yet

- **WhatsApp AI agent v1** (issues #118 to #151, parent issue per phase: #118, #119, #125, #132, #137, #142, #148).
  No code yet. The agent answers on Renoxium's own number, +971 50 731 8075, and replaces the daily automatic
  answer. Order and priorities are in the [roadmap](roadmap.md).
- **Embedded Signup** (phase 5, #142): lets a business owner link their own WhatsApp Business account to Renoxium.
  Allowed now that Tech Provider onboarding is complete, but not built.
- **Privacy policy and data-deletion page**: when the agent goes live, they must say that WhatsApp messages are
  answered by an AI model and name its provider as a processor. Today they describe sign-in codes, notices and
  messages kept for the operator, which is still accurate.

- **The footer number.**
  - `RENOXIUM_WHATSAPP` (shown in the footer of the public pages) is the same number as the Cloud API sender.
  - A number registered on the Cloud API cannot be used in the WhatsApp app. People who write to it get the
    automatic answer and an operator answers from `/operator/whatsapp`, until the agent replaces the automatic answer.

## History

- **18 Nov 2026:**
  - business verified; both templates approved; payment method added; number verified by OTP;
  - registering the number failed with error 100 "Phone Link to WABA Failed - Unverified WABA", because Meta's
    review of the WhatsApp Business Account was still **PENDING**.
- **18 Nov to 6 Dec:**
  - The review stayed PENDING. The account health showed error 141008 "The WABA status is not active".
  - Sending failed with error 1 "An unknown error has occurred" (HTTP 500), which Renoxium showed as a 502 on WhatsApp sign-in.
  - Every self-service path to open a Meta support case dead-ended.
- **7 Dec 2026, 08:00 UTC:**
  - The review was **APPROVED**.
  - A daily check on the server (`renoxium-waba-check.timer`, now disabled) registered the number on the Cloud API.
- **7 Dec 2026, about 12:00 UTC:**
  - The account status moved from ONBOARDING to **ACTIVE**, a few hours after the approval.
  - The app was subscribed to the account, the notice template was set, and the test message went through.
- **7 Dec 2026, about 16:00 UTC:**
  - PR #77 (passwordless sign-in, WhatsApp inbox) deployed; Turnstile keys, sign-in countries, app secret and
    verify token added; webhook verified in the Meta app; a message from the owner's phone got the automatic answer.
  - The callback URL must use `www.renoxium.com`: the apex answers 301, so the check should not depend on a redirect.

- **8 to 20 Dec 2026:**
  - Advanced access for whatsapp_business_messaging and whatsapp_business_management requested in App Review and approved.
  - Renoxium FZC completed Meta Tech Provider onboarding and added the WhatsApp use case to the app.
  - The WhatsApp AI agent v1 plan was split into issues #118 to #151.

## Checking the state again

These are read-only calls; run them on the server and never print the token:

```bash
sudo bash -c 'set -a; . /etc/renoxium/env; set +a
  curl -s -H "Authorization: Bearer $WHATSAPP_TOKEN" \
    "https://graph.facebook.com/v23.0/$WHATSAPP_PHONE_NUMBER_ID?fields=status,platform_type,quality_rating,messaging_limit_tier,health_status"'
```

| Field | Healthy value |
|---|---|
| `status` | `CONNECTED` |
| `platform_type` | `CLOUD_API` |
| `health_status.can_send_message` | `AVAILABLE` |

The WhatsApp account's ID is in WhatsApp Manager. Query it with `?fields=status,account_review_status,health_status`; the healthy values are `ACTIVE` and `APPROVED`.

If sending fails, check [the error table in deploy-ubuntu.md](deploy-ubuntu.md#whatsapp-sign-in-codes-optional) first.
