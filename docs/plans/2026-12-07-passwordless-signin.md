# Passwordless sign-in: WhatsApp or email code

**Status:** built (7 Dec 2026). Differences from the plan below:
- `/forgot` and `/reset` stay, for older password accounts and for self-hosted servers, whose admin still
  signs in with a password; the main sign-in page no longer links to them.
- Deleting an account, an app, or renaming one asks for the password only when the account has one;
  accounts without a password confirm by typing the name. A fresh code before these actions is not built yet.
- Staff and operator access need a confirmed email (they are granted by email address).
- The form has two tabs instead of one field: **WhatsApp** (a searchable country list, then the number without
  its leading 0) and **Email**. The list shows only the countries WhatsApp codes may go to
  (`WHATSAPP_SIGNIN_COUNTRIES`, `*` for all). The same field is used on `/account`.
- **No PIN.** It was built, then removed: a code every time is simpler. The only other way in is
  "Sign in with email and password", for accounts that have a password (such as the app reviewers').
- **Name.** After the first code (and on the dashboard until given) the account is asked for a first name
  (required) and last name (optional: not everyone has one). Shown in the sidebar; changed on `/account`.
- **Changing** the email or number replaces it after a code; the confirmed email gets a notice.
- **Merging.** Adding an email or number that belongs to another account offers a merge when the two do not
  clash (only one has the other kind of identifier) and one of them is empty (no apps, free plan, no Stripe
  customer, no staff access by an email that would be lost). The empty one is deleted; the code sent to the
  added email or number confirms it, and the kept account's email is told. Anything else: "ask us at /support".
- The public header says "Start free" (was "Create account") and hides its sign-in links on the sign-in pages.

## Goal

Signing in to renoxium.com is one step: type a WhatsApp number or an email address, receive a 6-digit code,
type it. A number or address that has no account yet gets one at that moment. No password.

## Decisions

- **One form, two kinds of identifier.** The sign-in page has one field ("WhatsApp number or email"). A value
  with `@` is an email; anything else goes through `whatsapp.Normalize` (a UAE local number such as
  `050 123 4567` becomes `+97150...`). `/signup` redirects to `/login`.
- **A code, not a link.** WhatsApp sends the approved `login_code` Authentication template (6 digits and a "copy
  code" button); a link would need a new template, and Meta does not allow links in Authentication templates.
  Email sends the same 6-digit code, plus a link that fills it in, so it works from another device too.
- **Account on first code.** A correct code for an unknown number or address creates the account then, never
  before: sending a code creates nothing, so bots asking for codes leave no accounts behind.
- **Linking.** On `/account`: "Add WhatsApp number" and "Add email", each confirmed with a code. After that either
  one signs in to the same account. A number or address that already belongs to another account is refused with
  "sign in with it instead"; accounts are never merged automatically.
- **Email is asked for, not required.** An account made with WhatsApp works without an email. The dashboard asks
  for one where it is needed: Stripe payouts, billing receipts, and owner notices by email. Until then those
  pages show "Add your email first".
- **Optional PIN.** On `/account`: "Set a 6-digit PIN". With a PIN, the sign-in page offers "Sign in with PIN"
  for that identifier (number or email + PIN), skipping the message. 5 wrong PINs lock PIN sign-in for an hour;
  the code always works. The PIN is hashed like the password is today.
- **Existing passwords.** Accounts that have a password keep it working as a hidden option ("Use password
  instead") for 90 days, then it is removed. `/forgot` and `/reset` go away: the code is the recovery.

## Anti-spam

Every WhatsApp code costs money and counts against the 250-new-recipients-a-day tier, so:

- **Cloudflare Turnstile** on "Send code" (both kinds). The server checks the token with
  `challenges.cloudflare.com/turnstile/v0/siteverify` before sending anything. Settings: `TURNSTILE_SITE_KEY`,
  `TURNSTILE_SECRET`; without them (local development) the check is skipped.
- **Limits** (persisted, like the app-visitor limits in `internal/platform/phone.go`):
  - 3 codes per identifier per hour, 10 per day;
  - 10 codes per IP address per hour;
  - a site-wide daily cap on WhatsApp codes (default 200), after which the page offers email only and the
    operator gets an alert;
  - 5 wrong guesses per code, 20 per identifier per hour; a code works for 10 minutes and once.
- Countries: WhatsApp codes only to country codes on an allow list (default: the GCC), since abuse with
  premium-rate destinations is the common attack on OTP senders. Others are told to use email.

## Changes

1. **accounts:** `users.email` becomes nullable (SQLite: rebuild the table in a migration), add `phone TEXT UNIQUE`,
   `pin_hash`, and a `sign_in_codes` table (identifier, code hash, expires, attempts). Functions: `SendCode`
   bookkeeping, `CheckCode(identifier, code) (User, created bool, err)`, `LinkPhone`, `LinkEmail`, `SetPIN`,
   `AuthenticatePIN`.
2. **web:** new `/login` (identifier → code → signed in), Turnstile widget and check, `/account` link and PIN
   forms, OAuth `/oauth/authorize` uses the same flow (agents connecting to the MCP server).
3. **Everything that reads `u.Email`:** operators (allow listing by phone too), billing, Stripe onboarding,
   notification emails, growth figures, account export. Each must handle an account without email.
4. **Operator panel:** accounts list shows phone and email.
5. **Docs:** deploy-ubuntu (Turnstile keys), privacy policy (phone number is now account data).

## Done when

- A new person signs up with only a WhatsApp number in under 30 seconds, and with only an email the same way.
- The same person adds the other one on `/account` and can then sign in with either.
- Sending 4 codes to one number within an hour is refused; a request without a valid Turnstile token sends nothing.
- An agent can still connect through OAuth with the new sign-in.
- Existing accounts with a password still sign in during the transition.

## Open

- The country allow list for WhatsApp codes: GCC only, or GCC plus Indonesia, India, Pakistan, Philippines?
