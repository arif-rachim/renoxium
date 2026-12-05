# Renoxium explainer video, made with Claude Code

A video for business owners: how Renoxium makes them money and saves them time.
Made entirely in code (Remotion, React), with motion graphics and live-looking simulations
built from Renoxium's real pages.

## How long

| Version | Length | Where |
|---|---|---|
| **Main video** | **90 seconds** | Home page, YouTube, WhatsApp, sales meetings |
| Short cut | 30 seconds | YouTube ads, LinkedIn |
| Vertical | 15 seconds, 9:16 | Instagram and TikTok stories, Reels |

90 seconds is enough to show four real situations, and short enough that a busy owner watches to the end.
Business owners decide in the first 5 seconds, so the hook and the brand come first.

## The story (90 seconds)

| Seconds | Scene | On screen (max 7 words) | Voice-over |
|---|---|---|---|
| 0–6 | **Hook.** A WhatsApp chat floods with messages; one order slides away and fades | "Lost an order in the chat again?" | "Still taking orders in WhatsApp chats? Some get lost." |
| 6–12 | **Brand.** The chat bubbles fold into the Renoxium logo | "Your online business, end to end" | "Renoxium: your online business, end to end, from one chat." |
| 12–27 | **Built by chat.** An AI assistant chat is typed letter by letter: the shop name, products, AED prices, delivery fee. A phone frame beside it builds the shop part by part (header, products, cart) | "Describe it. It's built." | "Tell ChatGPT or Claude what you sell. Renoxium builds your website, in English and Arabic, with AED prices and VAT." |
| 27–33 | **You decide.** A private preview on the phone, a "Publish" button pressed, the address appears | "Check it, then go live" | "Nothing goes live until you check it and press Publish." |
| 33–48 | **Money in.** A customer adds to cart and pays by card. A counter ticks up "AED 0 → AED 350". The owner's phone lights up with a WhatsApp message "New order" | "Paid by card. Told on WhatsApp." | "Customers pay by card, straight to your account, or cash on delivery. You get a WhatsApp message for every order." |
| 48–60 | **Live tracking.** A map; the courier marker moves along the road in real time; the customer's screen follows | "Customers follow the courier live" | "Your customers follow the delivery on a map, live." |
| 60–70 | **Bookings, quotes, queues.** Three quick panels: a calendar slot fills; a quote is accepted with a deposit; a clinic queue number counts down on a TV screen | "Bookings. Quotes. Queues." | "Bookings, quotes with a deposit, even a waiting-room queue. It fits your trade." |
| 70–80 | **The model.** A large "2%" drops in; a simple line: "AED 1,000 in card sales → AED 20 to Renoxium" | "You get paid first. Then we do." | "No monthly fee for a shop. No credits. Renoxium takes 2% only when a customer pays you by card." |
| 80–90 | **Call to action.** Logo, renoxium.com, a "Try a demo" button pulses | "Try a demo at renoxium.com" | "Try a demo today at renoxium.com." |

The owner and customers are fictional (Al Noor Perfumes and the other demo businesses). Never present them as real customers.

## The prompt for Claude Code

Paste this into Claude Code in an empty folder:

```text
Build a 90-second explainer video for Renoxium with Remotion (React, TypeScript), 1920x1080 at 30 fps,
plus two cuts from the same scenes: 30 seconds 16:9 and 15 seconds 9:16 (1080x1920).

AUDIENCE: owners of small businesses in the UAE (shops, salons, home services, clinics, B2B services)
who take orders in WhatsApp today. Not technical. Business benefit first, technology never.

GOAL: in 90 seconds, show how Renoxium makes them money and saves them time:
fewer lost orders, card payments, a WhatsApp message for every order, live delivery tracking,
and no monthly fee for a shop until customers pay.

PRODUCT FACTS (use only these; never add numbers, features or promises):
- Renoxium builds and hosts a business website through a chat with ChatGPT or Claude,
  the assistant the owner already has (Claude's free plan is enough).
- Shops, bookings, home services, reservations, quotes with a deposit, clinic and barber queues.
- English and Arabic, AED prices with 5% VAT, cash on delivery, card payments straight to the
  owner's own Stripe account.
- A WhatsApp message to the owner for every order and booking.
- Customers can follow the courier on a map in real time.
- Clinic queue: take a number online, follow it live, WhatsApp message when two ahead, called on a TV screen.
- Nothing goes live until the owner checks the private preview and presses Publish.
- The owner's own address (e.g. www.yourshop.ae) and an admin panel on the phone.
- Simple site free. Shop: no monthly fee, 2% of card payments only (AED 1,000 in card sales = AED 20).
  Work app: AED 99 a month. No credits, no limit on changes.
- Website: renoxium.com

STORYBOARD: follow the scene table below exactly (seconds, on-screen text, voice-over).
[paste the "The story (90 seconds)" table from this document]

REAL SCREENS FIRST:
1. With Playwright, open https://renoxium.com/templates and the demos it links to
   (perfume shop, salon, delivery tracking, clinic queue, business setup quotes).
   Take screenshots at 2x on a 390x844 phone and on a 1280x800 desktop: home, product, cart,
   checkout, the owner's panel, the tracking map, the queue TV screen.
2. Use these screenshots as the base of every phone and laptop frame.
   Animate on top of them (highlights, cursor, taps, counters), never invent a different interface.
3. Where a moment cannot be captured (the WhatsApp message, the AI chat), build a simple, clean
   recreation: a generic chat bubble UI with no app logo, labelled in text only.
   Do not use the ChatGPT, Claude, WhatsApp or Stripe logos.

MOTION GRAPHICS AND REAL-TIME SIMULATION:
- Chat typing: characters appear at a human pace with a blinking caret; replies stream in word by word.
- Site building: the shop assembles section by section (header, product grid, cart) with spring motion,
  synced to the chat lines that describe it.
- Money counter: AED 0 counts up to the order total with a soft tick; the card pay button presses.
- Notification: a phone slides in, a WhatsApp-style banner "New order: 2x Oud Royal, AED 350"
  drops down with a short haptic shake.
- Live map: an SVG road map; the courier marker moves along a path with interpolate() and easing,
  the ETA ticks down, the customer's phone mirrors the same position.
- Queue: a large number counts down on a TV frame; "2 ahead" triggers a WhatsApp-style banner.
- The "2%" scene: the number drops in, then a single line of arithmetic writes itself.
- Transitions: chat bubbles fold into the logo; phone frames glide between scenes. Calm, confident,
  never flashy. No more than one main movement on screen at a time.

DESIGN (Renoxium brand):
- Colours: ink #13203a (text, dark backgrounds), gold #b8892e (accent, one thing per scene),
  mist #eef1f5 (backgrounds), white #ffffff, slate #4b5870 (secondary text).
- Font: Readex Pro (Google Fonts), which covers both English and Arabic.
- A faint Islamic geometric pattern in gold at 6% opacity behind title scenes.
- Large type: on-screen text at least 64 px on 1080p; never more than 7 words per card.

SOUND AND TEXT:
- Captions burned in for every voice-over line (most people watch without sound).
- Put the voice-over lines in one file (voiceover.json) with start and end times per scene,
  so a recorded or generated voice (calm, warm, Gulf English) can be dropped in later as voiceover.mp3.
- Leave space for soft background music at -20 dB; no copyrighted tracks.
- Make an Arabic version from the same scenes with Arabic captions (right to left), using
  the landing page's line "يدفع لك عميلك أولاً، ثم تدفع لنا." for the main message.
  Mark the Arabic text for a native speaker to check.

CUTS:
- 30 s: hook, brand, built by chat (short), money in, the 2% scene, call to action.
- 15 s 9:16: hook (3 s), money in with the WhatsApp message (6 s), "You get paid first. Then we do." (3 s),
  logo and renoxium.com (3 s). Keep text out of the top 250 px and bottom 340 px.

RULES:
- No fake testimonials, customer names presented as real, sales figures or "fastest / cheapest / #1".
- Do not name or show any competitor.
- Every claim must be in the product facts above.

DELIVER:
1. The Remotion project with one composition per version (Main90, Cut30, Vertical15, Main90Arabic).
2. Render all four to MP4 (H.264) in out/.
3. A still frame of every scene as PNG so I can review the story before watching.
4. A short list of anything you had to recreate instead of capture.
Start by capturing the screenshots and showing me the still frames; render the videos after I approve.
```

## Before it goes out

- [ ] Every claim is in the product facts.
- [ ] No competitor names, and no ChatGPT, Claude, WhatsApp or Stripe logos.
- [ ] Phone and laptop screens are built on real Renoxium screenshots.
- [ ] The businesses shown are the demo businesses, not presented as real customers.
- [ ] The Arabic version has been checked by a native speaker.
- [ ] Shown to three or five owners: can they say in one sentence what Renoxium does for them?
