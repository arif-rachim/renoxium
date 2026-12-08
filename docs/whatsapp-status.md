# WhatsApp on renoxium.com: status

Last checked: **7 December 2026**. This page records the state of the production WhatsApp setup, so that agents
and people working on Renoxium do not have to find it again. The setup steps themselves are in
[deploy-ubuntu.md](deploy-ubuntu.md#whatsapp-sign-in-codes-optional).

## Now: live

| | State |
|---|---|
| Sending number | +971 50 731 8075, display name "Renoxium (FZC)" |
| WhatsApp Business Account | review **APPROVED**, status **ACTIVE**, can send messages |
| Number | **CONNECTED** to the Cloud API, messaging tier **TIER_250** (250 new recipients per 24 hours; Meta raises it with use and quality) |
| Business verification | verified |
| Templates | `login_code` (Authentication, `en`) and `owner_notice` (Utility, `en`), both **APPROVED** |
| Server settings | `WHATSAPP_TOKEN`, `WHATSAPP_PHONE_NUMBER_ID`, `WHATSAPP_OTP_TEMPLATE=login_code`, `WHATSAPP_NOTICE_TEMPLATE=owner_notice`, `WHATSAPP_NOTICE_LANGUAGE=en` in `/etc/renoxium/env` |
| Incoming messages | **on** since 7 Dec 2026: `WHATSAPP_APP_SECRET` and `WHATSAPP_VERIFY_TOKEN` set; webhook `https://www.renoxium.com/whatsapp/webhook` verified in the Meta app; field `messages` subscribed (Meta also subscribed the account, template and number-quality fields, which Renoxium acknowledges and ignores) |
| Sign-in to renoxium.com | WhatsApp or email code; WhatsApp codes only to `WHATSAPP_SIGNIN_COUNTRIES=971,966,965,973,974,968,62` (GCC and Indonesia); Cloudflare Turnstile on (`TURNSTILE_SITE_KEY`, `TURNSTILE_SECRET`) |
| Meta app | "Renoxium (FZC)", App ID `1114432124284531`, **Published** (checked 8 Dec); webhook subscription on API v27.0 |
| IDs | WhatsApp Business Account `2029948074375399`; phone number ID `1481658825023190` (not secrets) |
| System user | `renoxium-whatsapp`, admin; Full access to the app and to the WhatsApp account. Which permissions the current token carries cannot be read in Business settings without generating a new token |
| App Review | whatsapp_business_management and whatsapp_business_messaging: Standard access ("Ready for testing"); Advanced access **not submitted** (8 Dec) |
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

## Not done yet

- **Account page for Meta App Review** (`/operator/whatsapp/account`, for the whatsapp_business_management
  permission): built, but needs `WHATSAPP_WABA_ID` (and optionally `WHATSAPP_APP_ID`) in `/etc/renoxium/env`, a
  token with whatsapp_business_management, and one visit plus one test template (`order_update`, `en`) from
  production, so that the four calls (phone numbers, templates list, template create, subscribed apps) are on
  Meta's record. Setup: [deploy-ubuntu.md](deploy-ubuntu.md#whatsapp-account-page-optional).

- **The footer number.**
  - `RENOXIUM_WHATSAPP` (shown in the footer of the public pages) is the same number as the Cloud API sender.
  - A number registered on the Cloud API cannot be used in the WhatsApp app. People who write to it get the
    automatic answer and an operator answers from `/operator/whatsapp`.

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
