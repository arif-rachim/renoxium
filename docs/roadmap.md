# Renoxium roadmap

Last updated: **20 December 2026**.

Renoxium is one place behind every channel a UAE small business sells through: its own website, its customers'
AI assistants and WhatsApp. Orders, bookings and payments from all of them land in the same app, admin panel and
calendar.

## Where Renoxium stands

| | State |
| --- | --- |
| Meta | Renoxium FZC is a **Meta Tech Provider** (onboarding completed 20 Dec 2026). Business verified; App Review approved with **advanced access** for `whatsapp_business_messaging` and `whatsapp_business_management`; Meta app live and published |
| WhatsApp | Renoxium's own number +971 50 731 8075 is live on the Cloud API for sign-in codes, owner notices and incoming messages (see [whatsapp-status.md](whatsapp-status.md)) |
| AI assistants | Renoxium is listed as a plugin in the ChatGPT and Claude directories |
| Merchants | No active merchants yet, so Renoxium is its own first customer ("tenant zero") |

## Channels

| Channel | Today | Next |
| --- | --- | --- |
| Website | Customers browse, order, book and pay (cards, cash on delivery) | "Chat with our agent on WhatsApp" button on renoxium.com |
| Customers' AI assistants (ChatGPT, Claude) | Per-app public MCP tools: find products, check free times, get the link to book or pay | Book and pay without leaving the chat (agentic checkout), item 5 |
| WhatsApp | Customers sign in with a WhatsApp code; owners get a WhatsApp message for each order; one daily automatic answer on Renoxium's number | An AI agent answers on Renoxium's number (item 1), then on each merchant's own number (items 2 and 3) |

## Order of work

1. **WhatsApp AI agent v1 on Renoxium's number** (now)
2. **Merchants connect their own number** with Embedded Signup
3. **Agent actions on live store data** (catalog, stock, orders)
4. **Template messages** for replies outside the 24-hour window
5. **Book and pay inside AI assistants**

Milestone along the way: qualify for Meta's **Tech Partner** tier (see the end of this page).

## 1. WhatsApp AI agent v1 (now)

**Goal:** an AI agent on Renoxium's own WhatsApp number answers questions from prospective merchants. It is built
as a multi-tenant module from day one, so any merchant can later connect their own number. The live agent doubles as
the product demo: renoxium.com links to it.

**Scope:** one tenant, one number, text only, knowledge the owner can edit, and a human takeover switch. The agent
replaces today's daily automatic answer on +971 50 731 8075.

**Done when:**
- A message to the number is stored once and answered by the agent from Renoxium's profile and knowledge; a question
  the knowledge does not cover gets an honest "I don't know" and an offer to hand over to a person.
- The owner can pause the agent on a conversation, reply by hand, and edit the knowledge from an admin screen.
- Nothing is sent outside WhatsApp's 24-hour customer service window.
- A visitor reaches the agent from renoxium.com in one tap, and the page says the chat is answered by an AI agent.

**Phases and issues:**

| Phase | What | Issues |
| --- | --- | --- |
| 0 | Setup on the server: token, IDs, webhook secret, LLM key (owner tasks) | #118 |
| 1 | Messaging pipeline: webhook, per-tenant tables, ordered job queue, send client | #119 (#120-#124) |
| 2 | Agent: LLM interface (Anthropic first), prompt from profile + knowledge + history, handover tool, fallback, daily cap | #125 (#126-#131) |
| 3 | Takeover and admin screen: conversations, human mode, manual reply, knowledge editor, on/off switch | #132 (#133-#136) |
| 4 | Launch on the website: WhatsApp button, AI notice and privacy policy, rate limits and alerts, review of first chats | #137 (#138-#141) |

**Ground rules:** the server, never the model, decides which tenant's data is loaded (from the receiving number);
customer text is untrusted input; the customer-facing agent only gets read-mostly tools; access tokens are encrypted
at rest and never logged.

## 2. Merchants connect their own number

**Goal:** a business owner connects a WhatsApp Business number from their Renoxium account through Meta's Embedded
Signup, fills in business knowledge, and the agent answers that business's customers. Issues #142 (#143-#147).

**Done when:** a second business connects its own number end to end without manual database work, its messages
reach its own tenant, and its agent cannot read Renoxium's knowledge or conversations. Numbers that stay on the
WhatsApp Business app (coexistence mode) are supported.

Merchants add their own payment method to their WhatsApp account; Renoxium does not pay for their messages. Check
Meta's weekly onboarding limit before starting.

## 3. Agent actions on live store data

**Goal:** a customer asks "Do you have Royal Oud 100 ml?" or "Haircut tomorrow after 5?" and gets live price, stock
or free times from the app's own tables, and can end with an order or booking draft that the customer confirms.
Issues #148 (#149-#151).

The tools reuse each app's own read-only tools, scoped to the tenant by the server. Nothing is created without the
customer's confirmation. Card payments use the existing `payments.checkout` link; cash on delivery and pay-at-venue
need no link.

## 4. Template messages

Approved template messages so a business can reach a customer after the 24-hour window closes (for example an order
update). Still no marketing broadcasts.

## 5. Book and pay inside AI assistants

Today a customer's assistant finds products and free times through the app's public MCP tools and hands over a link.
Next: let the assistant create the order or booking (with the customer's confirmation) and complete payment through
the agentic commerce protocols that ChatGPT and other assistants support, once they are available in the UAE.
Until then, the link stays the safe default.

## Milestone: Meta Tech Partner

Tech Provider is the first tier. Meta's dashboard lists these criteria for the upgrade to **Tech Partner**:
- at least 2,500 messages a day, on a 7-day average;
- at least 10 monthly active customers (businesses using Renoxium's WhatsApp features);
- a quality metric of at least 90%.

Items 1 to 3 are the path there: merchants connecting their own numbers is what brings the active customers and the
message volume.

## Risks

- **Agent reliability** is the largest risk: an agent that invents prices or promises. Mitigation: answer only from
  the business's context, hand over when unsure, live data only through tools.
- **Cross-tenant leaks:** every table and query carries the tenant, with a test that one tenant cannot read another.
- **LLM cost and spam:** rate limit per contact and a daily cap per tenant.
- **WhatsApp quality rating:** reply only to inbound messages in v1; no broadcasts.
- **PDPL:** conversations are personal data; retention, export and deletion like other app data.

## Changes from the earlier plan

- The earlier version of this page put non-AI menu flows (`on_whatsapp` scripts with list and button messages) first
  and AI later. The order is now reversed: the AI agent comes first, because it works for any business without
  per-template flows and it serves as Renoxium's own demo. Menu flows may return later as an option inside the agent.
- A separate WhatsApp roadmap drafted on 8 Dec 2026 (never merged) is superseded by this page and issues #118-#151.

## Not planned

- WhatsApp groups, media and voice messages (the agent replies with a polite text fallback), marketing broadcasts.
- Instagram DM ordering: revisit after merchants are live on WhatsApp, using the same conversation model.
