# WhatsApp AI agent: pricing proposal for merchants

Date: 2026-12-21. **Status:** prices AED 249 / 549 / 1,299 approved on 2026-12-22 and
built (plans, 14-day trial, monthly reply quota with 80% and 100% notices, prompt caching). Not built yet: extra
replies, yearly billing. Still open: a discount for shop or work app owners, and the setup service.

## Goal

Price the WhatsApp AI agent that Renoxium offers to merchants (Embedded Signup, `docs/whatsapp-embedded-signup.md`)
so that:

- a small UAE merchant pays a monthly fee instead of the AED 5,000-50,000 an agency charges to build an agent;
- every package covers Renoxium's real cost (Anthropic tokens, server, Stripe) even in the worst case;
- the price is easy to compare with Wati and respond.io, which merchants already know.

## How the agent is paid for today

From the code (`internal/platform/plans.go`, `appplan.go`):

| What | Price |
|---|---|
| Free account | up to 3 apps |
| Shop app | 2% of each card payment (`ShopFeePercent`) |
| Work app | AED 99 a month, 5 staff included, AED 25 per extra staff, at most 10 (`WorkAppPriceAED`) |
| Granted account | nothing |
| WhatsApp agent | no price yet; capped at 500 replies a day per merchant (`DefaultAgentDailyCap`) and 2,000 a day for the whole server (`DefaultAgentGlobalDailyCap`) |

The agent belongs to a Renoxium account (tenant), not to one app, so it is priced as an **add-on per connected
WhatsApp number**, separate from the shop fee and the work app subscription.

## Who pays what

Renoxium is a Meta **Tech Provider**: each merchant adds their own card in WhatsApp Manager and **pays Meta directly**
for their messages (`docs/whatsapp-embedded-signup.md`, step 5). Meta's fees never pass through Renoxium, so they are
not in Renoxium's cost below. They are still part of what the merchant spends, so the comparison with the market
includes them.

## Cost inputs (checked 2026-12-21)

**Anthropic, `claude-haiku-5-5`:** USD 0.10 per million input tokens and USD 0.50 per million output tokens (prompts up
to 100K tokens). Cached input is read at a tenth of the input price.

**Meta, UAE** (per delivered message since July 2025; Meta changed the rules again on 1 Oct 2026):

| Message | Price per message | Note |
|---|---|---|
| Service (free-form reply within 24 h of the customer's message) | about USD 0.0157 / AED 0.0576 | the first **1,000 per number per month are free**; charged from the 1,001st since 1 Oct 2026 |
| Utility template | about USD 0.0157 / AED 0.0576 | no longer free inside the service window since 1 Oct 2026 |
| Marketing template | about USD 0.0576 (sources differ, up to AED 0.21) | raised for the UAE on 1 Oct 2025 and 1 Oct 2026 |

Every agent reply is one service message. Meta's own page links the rate cards without listing the UAE figures; the
amounts above are from rate-card summaries by Meta partners, so check Meta's AED rate card (new card effective
1 Jan 2027) before publishing prices.

**Stripe UAE:** 2.9% + AED 1 per domestic card charge (+1% for international cards).

**Server:** the platform runs on one small VPS (`docs/deploy-ubuntu.md`). The agent adds a queue job and a few
SQLite rows per reply, so its share is a few dirham per merchant a month. The figures below allow AED 3-25.

## Cost of one agent reply

One reply sends the rules, the knowledge (at most 30,000 characters, `KnowledgeMaxBytes`), the last 20 messages and
the tools, with `effort: low` and at most 3 model calls (5 when the store tools are on).

| | Input tokens | Output tokens | Cost |
|---|---|---|---|
| Typical: 1.3 calls of about 7,800 input and 400 output tokens | 10,100 | 520 | USD 0.0013 = **AED 0.005** |
| Worst: 5 calls of 12,000 input and 400 output tokens (full knowledge, store tools) | 60,000 | 2,000 | USD 0.007 = **AED 0.026** |
| Typical with prompt caching (rules, tools and knowledge cached) | | | about **AED 0.002** |

So **Meta's fee for one reply (AED 0.0576) is about 12 times Renoxium's AI cost** once a merchant passes 1,000 replies
a month. The AI itself is cheap; the limits exist mostly to bound the worst case and abuse.

`wa_agent_runs` records the tokens of every reply, so these estimates can be replaced with real averages after the
first week of the live agent on Renoxium's own number (issue #141).

## The market in the UAE

| Option | Up front | Monthly | Meta fees | AI agent |
|---|---|---|---|---|
| Agency custom build ([TrangoTech](https://trangotech.ae/blog/whatsapp-ai-chatbot-for-uae-businesses-setup-cost/), [Brandstory](https://www.brandstory.ae/blogs/whatsapp-chatbot-cost-in-uae-2026-build-run-maintain-budgets/), [Codingclave](https://codingclave.com/blog/whatsapp-chatbot-development-cost-dubai-2026), [Suffescom](https://www.suffescom.ae/blog/chatbot-development-cost-in-uae)) | AED 5,000-50,000 (simple agents usually 20,000-50,000) | AED 300-2,500+ running costs | extra | built to order |
| Wati Growth / Pro / Business ([Capterra](https://www.capterra.com/p/204314/WATI/pricing/), [CostBench](https://www.costbench.com/software/live-chat/wati/)) | none | USD 59-69 / 119-149 / 279-349 (AED 215-1,280) | extra, about 20% markup | AI co-pilot credits, more on higher tiers |
| respond.io Starter / Growth / Advanced ([Capterra](https://www.capterra.com/p/179311/Rocketbots/pricing/), [Macha](https://www.getmacha.com/blog/respond-io-pricing-explained)) | none | USD 79-99 / 159-199 / 279-349 (AED 290-1,280) | extra, at cost | chat AI agents from Growth only, paid in credits (2-5 per reply) |

Prices of Wati and respond.io depend on yearly or monthly billing and the sources disagree slightly; both sell seats
for a team inbox, while Renoxium sells an agent that answers alone and hands over to the owner.

## Proposed packages

All prices in AED, per connected WhatsApp number, per month, billed through Stripe like the work app. Meta's fees are
paid by the merchant to Meta. "Replies" means messages the agent sends (a row in `wa_agent_runs` that sent a
message); a handover message counts, the owner's own messages do not.

| | **Agent Starter** | **Agent Growth** | **Agent Pro** |
|---|---|---|---|
| Price | **149** | **349** | **899** |
| Agent replies a month | 1,000 | 5,000 | 20,000 |
| Store tools (products, orders from the linked live app) | read-only | read-only + actions the owner allows | read-only + actions the owner allows |
| Knowledge | 30,000 characters | 30,000 characters | 30,000 characters |
| Owner inbox, handover, opt-out | yes | yes | yes |
| Model | Haiku | Haiku | Haiku, Opus on request (priced separately) |
| Extra replies | 25 per 500 | 25 per 500 | 25 per 500 |
| Merchant's Meta fees at the full quota (about) | 0 (inside the free 1,000) | 230 | 1,095 |

Starter's 1,000 replies match Meta's 1,000 free service messages, so a small merchant pays **AED 149 in total** and
nothing to Meta for replies.

### Renoxium's margin

Cost = AI + Stripe (2.9% + AED 1) + server share.

| Package | Price | Cost, typical | Margin, typical | Cost, worst case | Margin, worst case |
|---|---|---|---|---|---|
| Starter | 149 | 13 | 91% | 34 | 77% |
| Growth | 349 | 43 | 88% | 148 | 58% |
| Pro | 899 | 146 | 84% | 566 | 37% |

The worst case assumes every reply of the month uses 5 model calls with full knowledge, which real chats do not do.
Prompt caching (below) cuts the AI cost by more than half and keeps Pro above 60% even then. Extra replies at
AED 0.05 each stay above the worst-case cost of AED 0.026.

### Other terms

- **Free trial:** 14 days or 200 replies, whichever comes first, card saved at the start (as for members today).
- **Yearly billing:** 10 months' price for 12 months.
- **Setup:** free and self-serve through Embedded Signup. Optional "we set it up for you" (knowledge written from the
  merchant's menu or catalogue, store linked, tested): **AED 499 once**, still far under an agency build.
- **When the quota runs out:** the agent stops replying and the owner gets the messages in the inbox and a WhatsApp
  and email alert, unless they turned on extra replies (with a monthly ceiling they choose).
- **Granted accounts** get Starter included, like their apps.

### Against the market, for a merchant with 5,000 replies a month

| | Monthly to the provider | Meta | Total |
|---|---|---|---|
| Renoxium Agent Growth | 349 | about 230 | **about 580** |
| respond.io Growth (AI agents start here) | about 585-730 + contacts over 1,000 | about 230 | about 815-960+ |
| Wati Pro | about 440-550 | about 275 (with markup) | about 715-825 |
| Agency build | 300-2,500 running + 5,000-50,000 once | about 230 | 530-2,730 a month plus the build |

## Options considered

1. **Add-on per number, three packages (proposed).** Clear, matches the competitors' shape, covers costs.
2. **One package only**, for example AED 199 with 2,000 replies. Simplest to explain and build; a large merchant pays
   too little and a tiny one too much.
3. **Agent free for shops, paid by the 2% fee.** Attractive message ("your shop gets an agent"), but the 2% fee does
   not grow with the number of replies, a shop with few sales and many questions costs money, and most WhatsApp
   questions do not end in a card payment through Renoxium.
4. **Pay per reply only** (for example AED 0.10 a reply, no monthly fee). Fair, but merchants cannot predict the bill and
   Renoxium gets no steady income.

## Code work once the packages are decided (not done here)

1. Stripe prices for the three packages, the trial and extra replies; constants next to `WorkAppPriceAED`.
2. An agent subscription per tenant (status, package, period), set by Stripe's webhook like the work app.
3. A monthly reply quota per package next to the daily cap (`AgentDailyCap`); Pro's 20,000 a month needs a daily cap
   above 500, and the server-wide cap of 2,000 a day must rise with the number of paying merchants.
4. Quota alerts at 80% and 100%, and the stop-or-extra choice on `/account/whatsapp/agent`.
5. Prompt caching in `internal/llm/anthropic.go`: mark the rules, tools and knowledge with `cache_control` so repeat
   calls read them at a tenth of the price (none is set today).
6. The prices in the agent's Pricing knowledge (`renoxium wa-reseed`), the landing page section `#whatsapp-agent`
   (now "Coming soon") and `/features`.

## Decisions for the owner

1. Packages: the three above, one package, or other prices.
2. Whether shops or work apps get a discount on the agent.
3. Whether to offer the AED 499 setup service.
4. What happens when the quota runs out: stop by default (proposed) or extra replies by default.

## Sources

- Meta, WhatsApp Business Platform pricing: https://developers.facebook.com/docs/whatsapp/pricing
- UAE service and utility rates after 1 Oct 2026: https://blog.getmanifest.ai/whatsapp-service-message-pricing-october-2026/,
  https://zena.fictoralabs.ae/whatsapp-pricing-uae/, https://www.majleads.com/blog/whatsapp-business-api-pricing-2026-per-message-rates-uae,
  https://sleekflow.io/blog/whatsapp-business-price-uae
- Stripe UAE: https://support.stripe.com/questions/how-much-does-stripe-cost-in-the-uae
- Wati: https://www.capterra.com/p/204314/WATI/pricing/, https://www.costbench.com/software/live-chat/wati/
- respond.io: https://www.capterra.com/p/179311/Rocketbots/pricing/, https://www.getmacha.com/blog/respond-io-pricing-explained
- Agencies: see the market table.
