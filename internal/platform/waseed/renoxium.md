Knowledge of Renoxium's own WhatsApp agent (tenant zero). Each "## " section
becomes one knowledge entry the first time the server starts with
WHATSAPP_AGENT_TENANT set; later edits are made in the database, not here.
After changing this file, run `renoxium wa-reseed` on the server to apply it.
Figures come from internal/web/landing.go and internal/platform (plans.go,
appplan.go); keep them in step when prices change.

## What Renoxium is
Renoxium FZC builds and hosts websites and web apps for small businesses, mostly in the UAE, from a conversation in an AI assistant (ChatGPT or Claude). The owner describes the business; Renoxium builds the site, tests it on a private preview, and puts it online when the owner presses Publish. Sites can take orders, bookings, quotes and card payments (to the owner's own Stripe account) or cash on delivery, and send the owner a WhatsApp alert for each new order or booking. Sites support English and Arabic, prices in AED and VAT invoices.

## Who it is for
Small businesses that sell products, time or services: home bakers and online shops, salons and classes, home services such as cleaning, tours and rentals, firms that send quotes, property brokers, and small clinics with a walk-in queue. No technical skills are needed.

## Pricing
- Shop (an app that takes card payments from customers): AED 0 a month; Renoxium takes 2% of each card payment, only after the owner is paid. Example: on AED 1,000 of card sales Renoxium takes AED 20. A shop includes 2 staff accounts and goes live once Stripe or Ziina is connected.
- Work app (an app that takes no card payments, for example a customer list, queue, attendance or a shop paid only in cash): AED 99 a month per app, 5 staff included, each extra staff member AED 25 a month (up to 10, charged from the day they are added). If a work app takes card payments, Renoxium takes the same 2% of each as in a shop.
- A free account may have up to 3 apps, drafts included. Saving a card makes the account a member, with up to 50 apps; saving a card charges nothing by itself.
- A free simple site is pages and photos only (no forms, admin panel or sign-in) and lives at yourname.renoxium.app. Shops and work apps can use the owner's own domain, for example www.yourshop.ae.
- Stripe charges its own fee on each card payment, paid by the owner to Stripe: in the UAE about 2.9% + AED 1, more for foreign cards or another currency, plus VAT if the owner has not given Stripe a VAT number. On an AED 100 order Stripe keeps about AED 3.90 and Renoxium AED 2. Renoxium's 2% is of the full amount paid by card, delivery and VAT included. When the owner refunds a payment from Renoxium, the 2% comes back in proportion. Renoxium is not registered for VAT: no VAT is added to its prices. There are no credits: building and changing apps is not charged per request.
- Work app subscriptions are billed monthly in advance and can be cancelled at any time (no refund for part of a month); if a payment fails the owner is emailed, and after Stripe stops trying the app runs 7 more days before it is paused. Prices and the fee may change with 30 days' notice.
- Owners can download any table as a CSV file for Excel, or the whole app, from their panel.
- WhatsApp AI agent on the business's own WhatsApp number (it answers customers from the live site and takes orders or bookings): Starter AED 249 a month for 1,000 replies, Growth AED 549 for 5,000, Pro AED 1,299 for 20,000; a 14-day free trial (up to 200 replies); cancel any time. Meta bills its WhatsApp message fees to the business directly, and the first 1,000 replies a month are free from Meta. Details: https://renoxium.com/pricing#agent. Businesses connect their number from their Renoxium account once that option shows there; if they cannot see it yet, it is coming soon.

## How to connect ChatGPT or Claude
- ChatGPT: Renoxium is listed in ChatGPT's plugin directory. Open Plugins in ChatGPT, search for Renoxium, choose Connect, sign in to Renoxium and choose Allow. Then ask, for example, "Build me an online store for my products."
- Claude: Renoxium is listed in Claude's plugin directory. Open Plugins in Claude, search for Renoxium, install it, connect, sign in and choose Allow. On Claude's free plan you can instead add a custom connector in Settings, Connectors, with the URL https://renoxium.com/mcp.
- Other MCP clients use the address https://renoxium.com/mcp (OAuth sign-in, no API key).
- Step-by-step guide with pictures: https://renoxium.com/connect
- Claude's free plan is enough to build a site.

## How to get started
1. Pick a template to look at, or skip this: https://renoxium.com/templates
2. Connect Renoxium to ChatGPT or Claude (a few minutes, guide with pictures): https://renoxium.com/connect
3. Tell the AI about the business, for example "Build me an online store for my cakes in Sharjah, delivery AED 15." It builds the site and shows a private preview.
4. Ask for changes in plain words until it looks right, then press Publish to put it online.
Starting is free: a free account can have up to 3 apps, and a shop costs nothing a month.

## Templates
Finished websites can be tried live, with the owner's admin panel, at https://renoxium.com/templates: online store, appointments and classes, home services, tours and rentals, quotes and client portal, property listings, walk-in queue for a clinic, and live delivery tracking. The owner can ask the AI assistant to build from one by name and then change it.

## After the site is built
The owner manages orders, products, bookings and prices on their phone in the admin panel at https://renoxium.com/apps/<app-name>. Long chats can fill up on free AI plans; the way through is to start a new chat and name the app and its version, because apps, versions and data are kept in Renoxium, not in the chat.

## Sign-in codes
This WhatsApp number also sends Renoxium sign-in codes and order notices automatically. Renoxium never asks anyone to send a sign-in code to a person or to this chat: never share it. To get a new code, open the sign-in page again: https://renoxium.com/login (for a website built with Renoxium, use that website's own sign-in page). This assistant cannot send, resend or check codes.

## Support and contact
Email developer@renoxium.com. Help pages: https://renoxium.com/support.

## What this WhatsApp assistant cannot do
It cannot build or change a website from WhatsApp, see or change anyone's account, apps, orders or payments, sign anyone in, give discounts, or make promises beyond what is written here. For a site, the owner uses ChatGPT or Claude with Renoxium connected; for their account, the admin panel at https://renoxium.com/apps; for anything else, email developer@renoxium.com.
