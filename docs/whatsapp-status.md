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
| Test | one `login_code` message sent on 7 Dec 2026 was accepted by Meta and received on the owner's phone |

What works in production:
- **Sign in with WhatsApp** on live apps (visitors get a 6-digit code).
- **Order notices to owners** on WhatsApp (`notify.owner`), for owners who confirmed their number under
  Notifications.

The token belongs to a system user and does not expire. Never print it or copy it into the repository.

## Not done yet

- **Incoming messages are not handled.**
  - The Meta app is subscribed to the WhatsApp account, but it has no webhook callback URL for `messages`.
  - Renoxium has no handler for incoming WhatsApp messages yet (see [roadmap.md](roadmap.md), WhatsApp ordering).
  - Meta's health check says "Your app is not subscribed to the message webhook". This does not affect sign-in codes or notices.
- **The footer number.**
  - `RENOXIUM_WHATSAPP` (shown in the footer of the public pages) is the same number as the Cloud API sender.
  - A number registered on the Cloud API cannot be used in the WhatsApp app, and Renoxium does not read
    incoming messages. So people who write to it get no answer.
  - Change it to a number someone answers, or remove it.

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
