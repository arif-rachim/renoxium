# Sign in by sending a WhatsApp message

**Status:** built (20 Dec 2026). Setup: [deploy-ubuntu.md](../deploy-ubuntu.md), "Continue with WhatsApp".

## Goal

Signing in or creating an account on renoxium.com takes one tap and one "send": a "Continue with WhatsApp" button
opens WhatsApp with a short message already written to Renoxium's number. The person sends it, and the browser that
asked is signed in. No number to type, no country list, no code, no robot check.

## Why

- Today a person types their number, picks a country, passes Turnstile, waits for a template and copies a 6-digit
  code. Every code is a paid Authentication message (about AED 0.058 in the UAE), so codes go only to Gulf numbers
  (`WHATSAPP_SIGNIN_COUNTRIES`).
- A message the person sends costs Renoxium nothing, and it proves the number: Meta tells us who sent it. So the
  button can work for every country, Indonesia included, without the cost or SMS-pumping risk of sending codes.
- Meta has no official "Login with WhatsApp" for websites. One-tap and zero-tap autofill work only in native Android
  apps, so on the web the choice is a copied code or a message the person sends.

## How it works

1. `/login` shows **Continue with WhatsApp** above the code form. It posts to `POST /login/whatsapp` (CSRF, per-IP
   limit), which makes a sign-in request: a random code such as `RX-K7P2-XQ9M`, valid 5 minutes, bound to the
   browser by a cookie that holds a second random secret. Only hashes are stored (`wa_signins` in the accounts
   database).
2. The waiting page `/login/whatsapp` has an **Open WhatsApp** button: `https://wa.me/<number>?text=` with
   "Sign me in to Renoxium: RX-K7P2-XQ9M". On a computer wa.me opens WhatsApp Desktop or Web, which sends from the
   same number, so no QR code is needed. The page asks `GET /login/whatsapp/status` every 2 seconds.
3. The webhook sees a message to Renoxium's sign-in number whose text holds a sign-in code. It is taken out before
   the agent and the inbox (it is never stored as a conversation and never reaches the model). A pending, unexpired
   request becomes "confirmed" with the sender's number; the sender gets a free reply:
   "You're signed in to Renoxium. Go back to your browser. Not you? Reply STOP within 10 minutes."
   An unknown or expired code gets "That sign-in request has expired. Open renoxium.com/login and try again."
4. The status answer turns `ready`; the page posts `POST /login/whatsapp/finish` (CSRF + the browser cookie). The
   account of that number is found or created exactly as with a code (`accounts.SignInVerified`), the session starts,
   and the person goes on to `next` (OAuth for ChatGPT and Claude included). The request is then used up.
5. **STOP** from that number within 10 minutes of a confirmed request deletes the session it made.

## Decisions

- **The browser waits; nothing secret is sent back.** The reply carries no link or code, so it is a plain service
  message within the window the person just opened. Meta requires Authentication templates for codes, and this
  flow sends none.
- **Phishing.** Someone could ask a victim to send an attacker's message. Limits: the code lasts 5 minutes and works
  once; the message tells people to send it only to sign in themselves; the reply names it as a sign-in and offers
  STOP; operator accounts (`RENOXIUM_OPERATORS`) cannot be entered this way.
- **Number.** The sign-in number is `WHATSAPP_SIGNIN_NUMBER` (digits), defaulting to `RENOXIUM_AGENT_WHATSAPP`.
  The button shows only when that number and the webhook (`WHATSAPP_APP_SECRET`) are set.
- **Codes stay.** The 6-digit code form and email stay for people who prefer them and for numbers whose `wa_id`
  differs from their phone number.
- **Not in this step:** the same button for visitors of shop apps (it would cut Renoxium's per-code cost there),
  Arabic text on the sign-in page, a QR code on the waiting page.

## Issues

Parent #180 with sub-issues #181 (store: `wa_signins`, `SignInVerified`), #182 (button, waiting page, status,
finish) and #183 (webhook: catch the code, reply, STOP).
