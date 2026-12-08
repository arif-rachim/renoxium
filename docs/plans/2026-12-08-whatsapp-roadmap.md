# WhatsApp roadmap: from notices to shop agents

**Status:** plan (8 Dec 2026). Nothing in phases 1 to 5 is built yet.

## Where we are

Renoxium's own number (+971 50 731 8075) is live on the Cloud API (`docs/whatsapp-status.md`):

- sign-in codes for renoxium.com and for visitors of live apps (`login_code`);
- order and owner notices (`owner_notice`, `whatsapp.send` from app scripts);
- incoming messages: one automatic answer a day, an email to the operator, answers from `/operator/whatsapp`.

Every live app can already have public **tools** (`appdef.Tool`, served at `/mcp` on the app's address) that
shoppers' ChatGPT or Claude call: `search_products`, `get_product` and the like. Visitors already sign in with
their phone number, and apps already take card payments.

## Where we are going

A shopper writes to **the shop's own WhatsApp number**: "do you have chocolate cake? two please". An agent
answers with the shop's real catalogue, builds the order, sends a payment link or takes cash on delivery, and
hands the chat to the owner when needed. The owner sees every conversation in the app's admin panel and can
take over at any time.

```
Shopper (WhatsApp) ──► Meta Cloud API ──► POST /whatsapp/webhook
                                              │ route by phone_number_id
                         ┌────────────────────┴───────────────────┐
                  Renoxium's number                          a shop's number
                  (support agent, operator inbox)            (that app's agent)
                                                                  │
                                       conversation (app, shopper's number): history,
                                       cart, state (agent / owner), the shopper's visitor account
                                                                  │
                                       agent loop: a small Claude model with tool use, allowed
                                       ONLY that app's tools + platform tools (cart, order,
                                       payment link, my orders, hand over to the owner)
                                                                  │
                                       reply: text, buttons, lists, product images
```

### Rules every phase keeps

- **Business function only.** Since 15 Jan 2026 Meta's WhatsApp Business terms bar general-purpose AI
  assistants; bots that serve a business (answers, orders, support) stay allowed. Each agent answers for one
  shop (or for Renoxium's own service) and refuses unrelated requests. Building apps stays in ChatGPT or Claude.
- **Facts come from tools.** Prices, stock, hours and order status only from tool results; when a tool finds
  nothing, the agent says so. An order is confirmed by the shopper ("reply YES") before it is created.
- **Messages are untrusted.** A shopper's text never changes the agent's instructions or tools; tools act only
  for that shopper (their cart, their orders), never across apps.
- **Owner in control.** Every conversation is visible to the owner; "take over" pauses the agent for that chat;
  the agent hands over by itself when unsure, asked for a person, or on a complaint.
- **Costs are capped.** Tokens and Meta fees are metered per app and capped per plan; a kill switch per app and
  site-wide.
- **Same tools everywhere.** The tools an app has for ChatGPT and Claude are the ones its WhatsApp agent uses:
  built once, used in three places.

## Phase 0: Meta groundwork (now, alongside phase 1)

The slow part is outside the code, so it starts first.

- Publish the Meta app (needs the data-deletion URL from #78) and keep the number's quality rating green.
- Apply as a Meta **Tech Provider** (needed for Embedded Signup in phase 4); the business is already verified.
- Templates for later phases: an order update (Utility) in English and Arabic.
- Try Meta's WhatsApp Business Tools MCP (Sep 2026) for template and webhook housekeeping.

**Done when:** the app is published and the Tech Provider application is submitted.

## Phase 1: the agent engine, on Renoxium's own number

Build and prove the engine where mistakes cost least: Renoxium's support number.

- `whatsapp_conversations` and `whatsapp_turns` tables: per number, history, state, token use.
- Agent loop in Go on the Anthropic Messages API with tool use; a small model by default (Haiku class),
  a bigger one only when a conversation needs it; a short rolling history.
- Tools: Renoxium's answers (plans, pricing, how to connect, sign-in help), the sender's account status (the
  WhatsApp number is already verified by WhatsApp), hand over to the operator inbox (`/operator/whatsapp`).
- Greetings and "ok / thanks" answered without the model; per-number limits; a daily cost cap.
- An evaluation set (about 50 real-style questions in English, Arabic, Indonesian) run in CI against a fake
  model and by hand against the real one.

**Done when:** most support questions are answered correctly without the operator, every answer is logged
with its tools and cost, and the operator can take over a chat.

## Phase 2: shop agents, pilot

Two or three pilot shops, with numbers added by the operator under Renoxium's WhatsApp Business Account
(display name = the shop's name). No self-serve yet.

- **Routing:** `whatsapp_numbers` (phone_number_id → app), managed in the operator panel.
- **Definition:** a `whatsapp` section in the app definition: on/off, instructions (tone, languages,
  policies), greeting, opening hours, which tools the agent may use. The building agent (ChatGPT, Claude)
  sets it like any other part of the app.
- **Platform tools:** `cart_add`, `cart_view`, `cart_clear`, `create_order` (through the app's own checkout
  script), `payment_link` (Stripe, as checkout does today), `my_orders`, `hand_over`.
- **Shopper identity:** the sender's number signs them in as the app's visitor (the phone sign-in accounts
  that exist), so orders carry their name and history.
- **Owner:** a WhatsApp inbox in the app's admin panel: conversations, take over / give back, answer by hand;
  new-order notices as today.
- **Builder MCP:** `try_whatsapp` (chat with the agent on the preview, like `try_page`), conversations in
  `get_logs`, and a test conversation reset.
- **Limits:** conversations and tokens per app per month by plan; per-shopper limits.

**Done when:** a pilot shop takes real orders end to end on WhatsApp, the owner takes over a chat from the
admin panel, and the cost per conversation is known.

## Phase 3: the owner's assistant on WhatsApp

Owners already get notices from Renoxium's number; let them answer back with business commands, from the
number confirmed on their account:

- "new orders?", "mark #12 delivered", "chocolate cake is sold out", "today's sales";
- each command is a tool on the owner's own app, with a confirmation for anything that changes data;
- no app building here: that stays in ChatGPT and Claude (and outside Meta's general-purpose AI ban).

**Done when:** an owner runs a day of orders from WhatsApp without opening the dashboard.

## Phase 4: self-serve

- **Embedded Signup** (after Tech Provider approval): "Connect WhatsApp" in the dashboard; the owner logs in
  with Facebook and connects their own number and WhatsApp Business Account. Webhooks for every connected
  number arrive at the same endpoint and route by phone_number_id.
- **Meta fees:** service conversations (the shopper writes first) are free within 24 hours; business-started
  messages are paid by the shop's own WhatsApp Business Account (their payment method in Meta), so Renoxium
  does not resell them.
- **Templates per app** for order updates and reminders, in English and Arabic, created through the API.
- **Interactive messages:** list and button replies, product cards with photos.
- Opt-in marketing messages only after the shopper agreed, through templates.

**Done when:** a new shop connects its number and switches the agent on without the operator.

## Phase 5: quality and scale

- Watch each number's quality rating and messaging tier; pause the agent on a falling rating.
- Conversation analytics in the dashboard: orders, sales and hand-overs from WhatsApp.
- Better answers: per-app evaluation sets, tuned instructions, caching of catalogue answers.

## Open decisions

1. **Numbers:** each shop on its own number (recommended), or one Renoxium number for all shops.
2. **Ordering:** completed in the chat (order + payment link), or the agent sends the checkout page.
3. **Meta fees for business-started messages:** on the shop's own Meta account (recommended), or through
   Renoxium's plan.
4. **Pilot shops and languages:** which shops first; English and Arabic, plus Indonesian?
5. **Model and provider:** Claude (recommended, small model by default); the price per conversation decides
   the plan limits.
