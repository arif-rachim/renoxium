# Renoxium video ad (efficiency and productivity), made with Claude Code

An ad for business owners: how Renoxium takes the daily manual work off them and their team
(efficiency and productivity), so they spend their time on the business, not on chats and paperwork.
Made entirely in code (Remotion, React), with motion graphics and live-looking simulations
built from Renoxium's real pages.

## How long

| Version | Length | Where |
|---|---|---|
| **Main video** | **90 seconds** | Home page, YouTube, WhatsApp, sales meetings |
| Short cut | 30 seconds | YouTube ads, LinkedIn |
| Vertical | 15 seconds, 9:16 | Instagram and TikTok stories, Reels |

90 seconds is enough to show a full working day, and short enough that a busy owner watches to the end.
Business owners decide in the first 5 seconds, so the hook and the brand come first.

## The angle: efficiency and productivity

The ad does not sell "a website". It sells **time back**: the same daily tasks every owner does by hand,
done for them.

| Done by hand today | With Renoxium |
|---|---|
| Answering "how much?" and "are you free at 5?" all day | Customers see prices and free times, and can ask their own AI assistant |
| Copying orders from chats into a notebook | Every order and booking is recorded, with a WhatsApp message to the owner |
| Writing invoices and working out VAT | Tax invoices with 5% VAT, in AED |
| Chasing payments | Card payments straight to the owner's account, or cash on delivery |
| "Where is my order?" calls | The customer follows the courier on a map, live |
| Bookings in a paper diary | Customers pick a time; it lands in the calendar |
| Staff asking the owner for everything | Staff work in one admin panel, without access to payments |
| A crowded waiting room | Customers take a number online and get a WhatsApp message near their turn |

**Never put a number on the time saved** ("save 10 hours a week"): we have not measured it.
Show the tasks disappearing instead, and let the owner do the maths.

## The story (90 seconds): one working day

| Seconds | Scene | On screen (max 7 words) | Voice-over |
|---|---|---|---|
| 0–7 | **Hook.** Split screen, fast: the owner answers the same price question in chat, copies an order into a notebook, types VAT on a calculator, a phone rings "Where's my order?". A clock spins | "Busy all day, but not growing?" | "Answering the same questions. Copying orders. Working out VAT. Chasing deliveries." |
| 7–12 | **Brand.** The pile of chats, notes and receipts folds into the Renoxium logo | "Let the work do itself" | "Renoxium takes that work off your hands." |
| 12–24 | **Set up by chat.** An AI assistant chat is typed letter by letter: business name, products, AED prices, delivery fee. A phone beside it builds the site part by part. "Publish" is pressed | "Describe it. Check it. Go live." | "Tell ChatGPT or Claude what you sell. Renoxium builds your website. You check it, then press Publish." |
| 24–35 | **Questions answer themselves.** A customer opens the site: prices, a calendar with free times; a booking is made and drops into the owner's calendar. The "Answer price questions" task on the owner's to-do list ticks itself off | "Prices and free times, answered" | "Customers see your prices and free times, and book on their own. It lands in your calendar." |
| 35–48 | **Orders without typing.** A customer pays by card; the order appears in the admin panel; a tax invoice with VAT builds itself; a WhatsApp banner "New order" drops on the owner's phone. "Copy orders" and "Write invoices" tick off | "No more copying orders by hand" | "Orders, payments and VAT invoices are recorded for you. You get a WhatsApp message for each one." |
| 48–58 | **No more "where is it?" calls.** A map; the courier marker moves in real time; the customer's phone mirrors it. The ringing phone from the hook goes quiet. "Answer delivery calls" ticks off | "Customers follow the delivery live" | "Customers follow the courier on a map, live. Fewer calls for you." |
| 58–70 | **The team works without you.** A staff member updates an order in the admin panel on their phone; a payments tab shows a lock for staff. Then quick panels: a quote accepted with a deposit; a clinic queue number counting down on a TV, a WhatsApp banner "2 ahead of you" | "Your team, one panel" | "Your staff work from one panel, without seeing your payments. Quotes, bookings and queues run on their own." |
| 70–80 | **Time back.** The to-do list is now all ticked; the clock slows; the owner steps away from the counter to serve a customer face to face. Then: "Shop: no monthly fee, 2% of card payments" and "Work app: AED 99 a month" | "More time for your business" | "Less paperwork, more time for customers. A shop has no monthly fee: 2% of card payments only. No credits." |
| 80–90 | **Call to action.** Logo, renoxium.com, a "Try a demo" button pulses | "Try a demo at renoxium.com" | "See it work for your business. Try a demo at renoxium.com." |

The owner and customers are fictional (Al Noor Perfumes and the other demo businesses). Never present them as real customers.

## The prompt for Claude Code

Paste this into Claude Code in an empty folder:

```text
Build a 90-second video ad for Renoxium with Remotion (React, TypeScript), 1920x1080 at 30 fps,
plus two cuts from the same scenes: 30 seconds 16:9 and 15 seconds 9:16 (1080x1920).

AUDIENCE: owners of small businesses in the UAE (shops, salons, home services, clinics, B2B services)
who take orders in WhatsApp today. Not technical. Business benefit first, technology never.

GOAL: an ad about EFFICIENCY and PRODUCTIVITY. Follow one owner through a working day and show the
manual tasks disappearing one by one: answering the same price and availability questions, copying
orders from chats, writing VAT invoices, chasing payments, "where is my order?" calls, staff asking
the owner for everything. End with the owner having time back for customers and growth.
Never state a number of hours or percentage saved (it has not been measured); show it instead.

RECURRING DEVICE: the owner's to-do list sits in a corner of the screen from the hook onwards.
Each scene ticks one task off automatically with a small check animation; by the end it is empty.
A wall clock spins fast in the hook and slows down by the end.

PRODUCT FACTS (use only these; never add numbers, features or promises):
- Renoxium builds and hosts a business website through a chat with ChatGPT or Claude,
  the assistant the owner already has (Claude's free plan is enough).
- Shops, bookings, home services, reservations, quotes with a deposit, clinic and barber queues.
- English and Arabic, AED prices with 5% VAT, cash on delivery, card payments straight to the
  owner's own Stripe account.
- A WhatsApp message to the owner for every order and booking.
- Customers see prices and free times and book on their own; bookings land in the owner's calendar.
- Customers can ask their own AI assistant (ChatGPT or Claude) and get the site's real prices and free times.
- Tax invoices with 5% VAT in AED.
- Staff accounts in the admin panel, without access to payments.
- Work apps (AED 99 a month): customer list, queue, attendance, portal.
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
- Transitions: chat bubbles fold into the logo; phone frames glide between scenes.

MOTION DIRECTION (agency quality, never boring):
The bar is a premium product launch film from a top motion studio, not a slideshow or a template.
Energetic and modern, but always clean and easy to follow.
- Rhythm: cut to the music. Pick a 110-120 BPM track and put every scene change, text reveal and
  check-mark on a beat. A new visual event every 1.5-3 seconds; nothing sits still longer than that.
- Camera: a virtual camera that is always moving. Slow push-ins on the phone, parallax between
  foreground UI, the device and the background, and a 3D phone (@remotion/three or CSS perspective)
  that tilts and turns as it travels between scenes. Fast camera moves get motion blur
  (@remotion/motion-blur).
- Transitions, never a plain cross-fade:
  - match cuts (the chat bubble becomes the order card, the notebook line becomes the admin row,
    the spinning clock becomes the "2 ahead" counter);
  - whip pans with blur;
  - mask wipes in the shape of UI elements (a card expands to fill the screen);
  - the gold accent line drawing itself and leading the eye into the next scene.
- Kinetic typography: words reveal through masks, line by line or word by word, with one key word in
  gold. Big, bold type that fills the frame for the hook and the end line. Words slide in on the beat,
  never typed slowly as plain text.
- Easing: no linear motion anywhere. Custom curves (strong ease-out, cubic-bezier(0.16, 1, 0.3, 1))
  for entrances, springs with a small overshoot for UI elements (Remotion spring, damping 12-18),
  and anticipation before big moves. Stagger lists and cards by 2-4 frames.
- Depth and finish: soft drop shadows under floating UI, shallow depth of field (background blur when
  the phone is the subject), a gentle light sweep across the phone glass at key moments, subtle film
  grain (@remotion/noise) and a slightly warm colour grade. Ink #13203a backgrounds for the dramatic
  scenes, mist and white for the calm "after" scenes, so the day visibly gets lighter.
- The hook must feel chaotic (fast split screens, shaking phone, overlapping notifications, the clock
  spinning), then everything snaps into order with the logo. The contrast between the messy "before"
  and the calm "after" carries the whole ad.
- The to-do list check-marks: a satisfying draw-on tick, a small scale pop and a soft click sound,
  each one on a beat.
- Sound design: a whoosh on each camera move, soft UI clicks and taps, a notification chime on every
  WhatsApp-style banner, a riser into the logo and a clean hit on the end line. Royalty-free only.
- Avoid what makes motion look cheap: default fades, everything bouncing, clip-art icons, stock
  "business people" footage, rainbow gradients, text that wobbles, or more than two typefaces.
- Keep it readable: one focal point at a time, text on screen long enough to read twice, and
  every animation serves the message.

QUALITY CHECK BEFORE RENDERING:
- Render a 6-second test of the hook and the logo snap first, at full quality, and show me.
- Watch every scene at 0.25x speed and fix any jump, pop, overlap or text that is hard to read.
- Check the 9:16 cut on a real phone size.

DESIGN (Renoxium brand):
- Colours: ink #13203a (text, dark backgrounds), gold #b8892e (accent, one thing per scene),
  mist #eef1f5 (backgrounds), white #ffffff, slate #4b5870 (secondary text).
- Font: Readex Pro (Google Fonts), which covers both English and Arabic.
- A faint Islamic geometric pattern in gold at 6% opacity behind title scenes.
- Large type: on-screen text at least 64 px on 1080p; never more than 7 words per card.

SOUND AND TEXT:
- Captions burned in for every voice-over line (most people watch without sound).
- Put the voice-over lines in one file (voiceover.json) with start and end times per scene,
  so a recorded or generated voice (confident, warm, Gulf English) can be dropped in later as voiceover.mp3.
- Music: modern, upbeat, royalty-free (110-120 BPM), ducked to -18 dB under the voice-over.
- Make an Arabic version from the same scenes with Arabic captions (right to left), using
  the landing page's line "يدفع لك عميلك أولاً، ثم تدفع لنا." for the main message.
  Mark the Arabic text for a native speaker to check.

CUTS:
- 30 s: hook (5 s), brand (3 s), orders without typing (8 s), live delivery (6 s), time back (4 s),
  call to action (4 s).
- 15 s 9:16: hook with the spinning clock (4 s), the to-do list ticking itself off over an order and a
  WhatsApp message (6 s), "More time for your business" (2 s), logo and renoxium.com (3 s). Keep text out of the top 250 px and bottom 340 px.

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

- [ ] Every claim is in the product facts. No number of hours or percentage of time saved.
- [ ] No competitor names, and no ChatGPT, Claude, WhatsApp or Stripe logos.
- [ ] Phone and laptop screens are built on real Renoxium screenshots.
- [ ] The businesses shown are the demo businesses, not presented as real customers.
- [ ] The Arabic version has been checked by a native speaker.
- [ ] Shown to three or five owners: can they say in one sentence what Renoxium does for them?
