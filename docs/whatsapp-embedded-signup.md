# WhatsApp Embedded Signup (Tech Provider)

How a merchant connects their own WhatsApp number to Renoxium, as Meta documents it on 2026-12-20 (checked again 2027-01-01). Renoxium's Meta app is a Tech Provider, so merchants pay Meta for their own messages and Renoxium uses one business token per merchant.

Sources (all read on 2026-12-20):

- Overview and limits: https://developers.facebook.com/documentation/business-messaging/whatsapp/embedded-signup/overview
- Implementation (v4): https://developers.facebook.com/documentation/business-messaging/whatsapp/embedded-signup/implementation
- Version 5: https://developers.facebook.com/documentation/business-messaging/whatsapp/embedded-signup/version-5
- Tech Provider onboarding: https://developers.facebook.com/documentation/business-messaging/whatsapp/embedded-signup/onboarding-customers-as-a-tech-provider
- WhatsApp Business app users (coexistence): https://developers.facebook.com/documentation/business-messaging/whatsapp/embedded-signup/onboarding-business-app-users
- Access tokens: https://developers.facebook.com/documentation/business-messaging/whatsapp/access-tokens
- Subscribed apps API: https://developers.facebook.com/documentation/business-messaging/whatsapp/reference/whatsapp-business-account/subscribed-apps-api
- account_update webhook: https://developers.facebook.com/documentation/business-messaging/whatsapp/webhooks/reference/account_update

Meta serves each page as Markdown when `.md` is added to the URL, which is handy for checking again.

## Version

Embedded Signup v2 and v3 were turned off on 2026-10-15; sessions that ask for them run as v4. v5 was released on 2026-10-20 and changes the session info object (`messaging_account_ids`, `primary_waac_ids`, `is_on_biz_app` instead of `waba_id`) and turns WhatsApp Business app onboarding on by default.

**Renoxium uses v4** with `featureType: "whatsapp_business_app_onboarding"`: it returns `waba_id` and `phone_number_id` in the shape the onboarding pages document, and it allows coexistence. Moving to v5 later only changes the browser script and the parsing of the session object.

## 1. App dashboard setup (owner task)

1. **Facebook Login for Business > Settings > Client OAuth settings**: set to Yes: Client OAuth login, Web OAuth login, Enforce HTTPS, Embedded Browser OAuth Login, use Strict Mode for redirect URIs, Login with the JavaScript SDK.
2. Add `renoxium.com` (and any test domain, HTTPS only) to **Allowed domains** and **Valid OAuth redirect URIs**. Without this, the flow returns no IDs and no code.
3. **Facebook Login for Business > Configurations > Create from template**: "WhatsApp Embedded Signup Configuration With 60 Expiration Token". Select only the WhatsApp assets (no catalogs, pages, ad accounts), so merchants do not stop at a screen they do not understand. Copy the configuration ID into `WHATSAPP_ES_CONFIG_ID`.
4. **WhatsApp > Configuration > Webhook fields**: subscribe `messages`, `account_update` (required: it fires when a merchant finishes the flow), `phone_number_quality_update`, and for coexistence also `smb_message_echoes`, `history` and `smb_app_state_sync` (Renoxium stores the synced chats and contacts, see section 6). Subscribe the last two only once a server with their handlers is live.

Server env: `WHATSAPP_APP_ID` (app ID, shown at the top of the dashboard), `WHATSAPP_APP_SECRET` (already set for webhook signatures), `WHATSAPP_ES_CONFIG_ID`, and optionally `WHATSAPP_SIGNUP_API_VERSION` (Graph version of the signup calls and of `FB.init`; default `v27.0`, the latest version, released 2026-11-04). The version of the sending calls stays `WHATSAPP_API_VERSION`.

## 2. Browser: launch and results

```html
<script async defer crossorigin="anonymous" src="https://connect.facebook.net/en_US/sdk.js"></script>
<script>
window.fbAsyncInit = function () {
  FB.init({ appId: '<APP_ID>', autoLogAppEvents: true, xfbml: true, version: 'v27.0' });
};
FB.login(function (response) {
  if (response.authResponse) { const code = response.authResponse.code; /* send to server */ }
}, {
  config_id: '<CONFIGURATION_ID>',
  response_type: 'code',
  override_default_response_type: true,
  extras: { setup: {}, featureType: 'whatsapp_business_app_onboarding', sessionInfoVersion: '3' }
});
</script>
```

Two separate results come back to the page:

- The **code**, in the `FB.login` callback, only when the merchant clicks Finish. **It expires after 5 minutes**, so the page posts it to the server at once.
- The **session info**, as a `message` event. Check `event.origin` ends with `facebook.com` and `data.type === 'WA_EMBEDDED_SIGNUP'`:
  - `event: 'FINISH'` (new Cloud API number) or `'FINISH_WHATSAPP_BUSINESS_APP_ONBOARDING'` (coexistence): `data.phone_number_id`, `data.waba_id`, `data.business_id`. Closing the popup on the last screen also counts as finished, but then there is no code.
  - `event: 'CANCEL'`: `data.current_step` (screen the merchant left on).
  - `event: 'ERROR'`: `data.error_message`, `data.error_code`, `data.session_id`, `data.timestamp`.

`FINISH_ONLY_WABA` belongs to the old `only_waba_sharing` flow and is not documented for v4; Renoxium still accepts it (the number is then taken from the WABA).

The two arrive in either order. Renoxium's page (`/account/whatsapp/connect`) opens a signup try (`POST /account/whatsapp/connect/start`, in the same click that calls `FB.login`, so the popup is not blocked), posts the code the moment it has it (`/connect/code`), and posts the session event separately (`/connect/event`) with the same try ID. Each call answers the try's status as JSON; the page polls `GET /connect/status` while the server works. The origin check parses `event.origin` as a URL and accepts only `https:` with host `facebook.com` or `*.facebook.com`.

The page offers two buttons: a new number (`extras: {setup: {}}`) and a WhatsApp Business app number (`featureType: "whatsapp_business_app_onboarding"`, `sessionInfoVersion: "3"`).

## 3. Server: onboarding calls

All server to server, in `internal/platform/wasignups.go`. Graph version v27.0 (the docs' examples mix v21.0 and v27.0; v27.0 is current). Each try is a row in `wa_signups`, bound to the tenant and user who started it; steps done are kept, so a failed step runs again from where it stopped. A refused code is never tried again. The IDs from the browser are hints only: the server checks each one with the token.

1. **Exchange the code** for the business token:
   `GET https://graph.facebook.com/v27.0/oauth/access_token?client_id=<APP_ID>&client_secret=<APP_SECRET>&code=<CODE>`
   Answer: `{"access_token":"<BUSINESS_TOKEN>","token_type":"bearer"}`.
   Then **check the token** (Renoxium's own step): `GET /debug_token?input_token=<BUSINESS_TOKEN>&access_token=<APP_ID>|<APP_SECRET>`. `app_id` must be Renoxium's, `is_valid` true, and the WABA must be in the `target_ids` of `whatsapp_business_management` or `whatsapp_business_messaging` in `granular_scopes`. `expires_at` (0 = never) is stored with the number. Then `GET /<WABA_ID>/phone_numbers?fields=id,display_phone_number,verified_name,is_on_biz_app,platform_type`: the number must be in it; without a number from the browser, a single number is taken and several are offered to the owner to pick. `is_on_biz_app` decides coexistence when Meta sends it. A WABA or number of another tenant is refused. `GET /<WABA_ID>?fields=owner_business_info` gives the business portfolio ID.
2. **Subscribe the app** to the merchant's WABA:
   `POST /v27.0/<WABA_ID>/subscribed_apps` with `Authorization: Bearer <BUSINESS_TOKEN>`. Answer: `{"success":true}`. Until this is done, no webhooks arrive for that merchant.
3. **Register the number** (skip for coexistence, where the number is already registered):
   `POST /v27.0/<PHONE_NUMBER_ID>/register` with JSON `{"messaging_product":"whatsapp","pin":"<6 digits>"}`. The PIN becomes the number's two-step verification PIN; Renoxium generates a random one, keeps it encrypted in the try before calling Meta (a retry sends the same PIN), and stores it encrypted with the number. The owner can show it ("Show the two-step verification PIN" on the agent page, a POST that renders it, never in a URL). When Meta answers 133005 (PIN mismatch: the number already has a PIN), the page asks the owner for it. A number this tenant disconnected keeps its PIN in `wa_disconnects`, so connecting it again reuses it.
4. **Read the number** (Renoxium's own step): `GET /v27.0/<PHONE_NUMBER_ID>?fields=display_phone_number,verified_name` to show the merchant which number is connected and to match quality webhooks. For coexistence, `fields=is_on_biz_app,platform_type` answers `true` and `CLOUD_API` when both work.
5. **Payment method** (merchant task): the merchant adds a card in WhatsApp Manager > Overview (https://business.facebook.com/wa/manage/home/). Help page: https://www.facebook.com/business/help/488291839463771. Renoxium shows this link after connecting.

Permissions come from the Login for Business configuration (template above); the app already has advanced access to `whatsapp_business_messaging` and `whatsapp_business_management`.

## 4. The business token

- Type: business integration system user access token, scoped to one onboarded merchant. Meta: useful "without having to rely on input from an app user, or requiring future re-authentication".
- Lifetime: not stated on the access tokens page. The configuration template is named "With 60 Expiration Token". Renoxium reads `expires_at` from `debug_token` at connect and stores it (`wa_accounts.token_expires_at`). See [VERIFY].
- Renoxium stores it encrypted (`seal`) in `wa_accounts`, like tenant zero's token. A token error (Graph code 190) already marks the number `broken` and emails the owner (Phase 4, #157); the fix for the merchant is to connect again.

## 5. Disconnect

- Renoxium side: `DELETE /v27.0/<WABA_ID>/subscribed_apps` with the business token stops all webhooks for that WABA immediately. Answer 200 `{"success":true}`. Errors seen in the reference: 403 (no permission, for example already removed) and 422 code 100 ("subscription is required for active integrations").
- Then delete the token. The merchant's number stays registered with Meta; Renoxium just stops using it.
- Merchant side, coexistence: the merchant can disconnect in the WhatsApp Business app (Settings > Account > Business Platform > Disconnect Account). Meta then sends `account_update` with event `PARTNER_REMOVED` (optional `disconnection_info`). The Deregister API does not work for coexistence numbers.
- Renoxium treats `PARTNER_REMOVED` like a disconnect from the dashboard (Phase 4 already marks the number `restricted` for `ACCOUNT_OFFBOARDED` and `ACCOUNT_DELETED`). The number row and token are deleted, so nothing more is sent, and `wa_disconnects` keeps it shown as "Disconnected" (with the reason) on the connect page until it is connected again.
- Webhooks are routed by `phone_number_id` and must name the number's own WABA (entry ID); one that names another WABA reaches no tenant.

## 6. Coexistence (number stays in the WhatsApp Business app)

- Requires WhatsApp Business app 2.24.17 or newer. The merchant confirms a code in the app during the flow.
- The finish event is `FINISH_WHATSAPP_BUSINESS_APP_ONBOARDING`; `waba_id` keeps the old WhatsApp Business account ID. Skip registration.
- Throughput is fixed at 20 messages per second. Group chats, broadcast lists, disappearing messages and view-once are not supported on the API side; broadcast lists in the app become read-only.
- Messages the merchant sends from the app (or a supported linked device) arrive as `smb_message_echoes` webhooks:

```json
{"object":"whatsapp_business_account","entry":[{"id":"<WABA_ID>","changes":[{"field":"smb_message_echoes","value":{
  "messaging_product":"whatsapp",
  "metadata":{"display_phone_number":"15550783881","phone_number_id":"106540352242922"},
  "message_echoes":[{"from":"15550783881","to":"16505551234","id":"wamid.HBgL...","timestamp":"1700255121",
    "type":"text","text":{"body":"Here's the info you requested!"}}]}}]}]}
```

  `to` is left out when the customer's phone number is not available; then only `to_user_id` (business-scoped user ID) is present. Renoxium skips echoes without `to`, because conversations are keyed by phone number.
- Messages sent from the app are free and do not open or extend the 24-hour window. Only a customer message after onboarding opens it.
- History and contacts: `POST /<PHONE_NUMBER_ID>/smb_app_data` with `{"messaging_product":"whatsapp","sync_type":"smb_app_state_sync"}`, then `"history"`, once each, within 24 hours of onboarding; the answer's `request_id` is kept (`wa_accounts.sync_contacts_id`, `sync_history_id`). Renoxium asks right after connecting; each request is claimed in the row before Meta is called, so it is never sent twice. A failed request is asked again by the hourly sweep of the job queue or the owner's "Try the sync again" button, until 24 hours have passed.
- The `history` webhook (chunks with `phase`, `chunk_order`, `progress`) is stored as old messages of each customer's conversation, inbound or from the business, without a job, without waking the agent and without opening the 24-hour window. Threads without a phone number are skipped. Error 2593109 means the business declined; it is shown to the owner. `smb_app_state_sync` contacts (`action: add`) set the contact's name. History older than `WA_RETENTION` is pruned like any message.
- Error 131060 on an inbound `messages` webhook is expected for a user's first message or an unsupported linked device; the message is only in the app.

## 7. Onboarding limits

- Default: 10 new WhatsApp accounts in a rolling 7-day window. With Business Verification, App Review and Access Verification done: 200 per rolling 7 days (Renoxium has the first two; see [VERIFY]). More than 200 needs Meta Business Partner status.
- Current count: WhatsApp Manager > Partner overview. Meta emails when the limit is near.
- New merchant numbers start with the lowest messaging limits.

## [VERIFY]

Points the docs do not settle, to check in the dashboard or with a test portfolio:

1. Business token lifetime: never expires, or 60 days as the template name suggests. The stored `token_expires_at` answers it after the first real connect. If it expires, the merchant must reconnect; Phase 4's `broken` health already catches the 190 error.
2. Whether Access Verification is done for Renoxium's app, which sets the weekly limit at 10 or 200 (WhatsApp Manager > Partner overview).
3. Whether `DELETE subscribed_apps` with the business token works after the merchant removed Renoxium on their side (expected: 403, treated as already removed).
4. Whether the existing app-level webhook URL receives merchant webhooks without an override (expected yes; the override is only for a different URL).
5. Whether the Login for Business template includes everything `register` needs for a new number, tested end to end with a second business portfolio.
6. The exact `account_update` payload when a merchant finishes the flow (the implementation page says it fires; not used by Renoxium, which checks the IDs with the token).
7. Whether `GET /<WABA_ID>/phone_numbers` returns `is_on_biz_app` for coexistence numbers (the onboarding page documents it on the number itself); without it Renoxium falls back to the finish event.
8. The size of real `history` webhooks; the webhook accepts bodies up to 8 MB.
