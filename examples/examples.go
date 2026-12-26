// Package examples holds complete app definitions that agents can read with
// the get_example tool and that tests apply end to end.
package examples

import (
	_ "embed"
	"sort"
)

var (
	//go:embed catalog.json
	catalog []byte
	//go:embed tasks.json
	tasks []byte
	//go:embed delivery-tracking.json
	deliveryTracking []byte
	//go:embed store-uae.json
	storeUAE []byte
	//go:embed quote-portal-uae.json
	quotePortalUAE []byte
	//go:embed home-service-uae.json
	homeServiceUAE []byte
	//go:embed reservation-uae.json
	reservationUAE []byte
	//go:embed booking-uae.json
	bookingUAE []byte
	//go:embed listings-uae.json
	listingsUAE []byte
	//go:embed clinic-queue-uae.json
	clinicQueueUAE []byte
	//go:embed restaurant-uae.json
	restaurantUAE []byte
	//go:embed gym-uae.json
	gymUAE []byte
	//go:embed catering-uae.json
	cateringUAE []byte
	//go:embed mealprep-uae.json
	mealprepUAE []byte
	//go:embed garage-uae.json
	garageUAE []byte
	//go:embed pet-uae.json
	petUAE []byte
	//go:embed kids-uae.json
	kidsUAE []byte
	//go:embed dental-uae.json
	dentalUAE []byte
	//go:embed florist-uae.json
	floristUAE []byte
	//go:embed wholesale-uae.json
	wholesaleUAE []byte
	//go:embed laundry-uae.json
	laundryUAE []byte
	//go:embed salon-uae.json
	salonUAE []byte
	//go:embed agent-data.json
	agentData []byte
)

// Example is one complete app definition.
type Example struct {
	Name        string
	Description string // for building agents: what the example does and how to adapt it
	JSON        []byte
	// Gallery puts the example in the public template gallery with a live
	// demo. Nil keeps it for agents only.
	Gallery *GalleryInfo
}

// GalleryInfo is how the template gallery presents an example to business
// owners: plain words, no technical terms.
type GalleryInfo struct {
	Title   string   // e.g. "Salon and class booking"
	Summary string   // one or two sentences
	For     []string // kinds of business it suits, e.g. "Beauty salons"
	Order   int      // position in the gallery, lowest first
}

var gallery = map[string]GalleryInfo{
	"store-uae": {Order: 1, Title: "Online store",
		Summary: "A shop with a catalog, cart and checkout: card payment or cash on delivery, AED prices with VAT, discount codes, sizes and colours, invoices, in English and Arabic.",
		For:     []string{"Perfume and fashion shops", "Electronics and accessories", "Cakes and flowers to order"}},
	"booking-uae": {Order: 2, Title: "Appointments and classes",
		Summary: "Customers pick a service, a staff member and a free time, or enrol in a class with limited seats; deposits by card, reminders and a daily schedule for you.",
		For:     []string{"Beauty salons and barbers", "Spas and clinics", "Academies and tutors"}},
	"home-service-uae": {Order: 3, Title: "Home services",
		Summary: "Bookings by area and arrival window, crews dispatched from their phones, live status for the customer, repeat visits and card or cash payment.",
		For:     []string{"Cleaning", "AC servicing and pest control", "Handyman and movers"}},
	"reservation-uae": {Order: 4, Title: "Tours and rentals",
		Summary: "Seats on dated departures or items rented by the day, with deposits, extras, vouchers, document uploads and automatic refunds on cancellation.",
		For:     []string{"Desert safaris and yacht trips", "Car rental", "Party and event rentals"}},
	"quote-portal-uae": {Order: 5, Title: "Quotes and client portal",
		Summary: "Clients send an enquiry, you send a quote, they accept and pay a deposit online, then follow progress and upload their documents in a private portal.",
		For:     []string{"Business setup and PRO services", "Accounting firms", "Event planners and photographers"}},
	"listings-uae": {Order: 6, Title: "Property listings",
		Summary: "Search homes to buy or rent, listing pages with permit numbers, and viewing requests that land in your calendar with one lane per agent.",
		For:     []string{"Real-estate brokers", "Property agents", "Car dealers"}},
	"clinic-queue-uae": {Order: 7, Title: "Walk-in queue",
		Summary: "Patients take a number on their phone or at reception, follow their place live and get a WhatsApp message when two are ahead; a TV screen calls numbers to rooms. No payments: a work app.",
		For:     []string{"GP, dental and physio clinics", "Barbers and walk-in salons", "Service counters and typing centres"}},
	"restaurant-uae": {Order: 9, Title: "Restaurant and café ordering",
		Summary: "Guests scan the QR code on their table or order pickup and delivery from your own site, with add-ons, live order status, a kitchen screen and loyalty stamps, and no commission to delivery apps.",
		For:     []string{"Restaurants and cafés", "Cloud kitchens", "Bakeries and juice bars"}},
	"garage-uae": {Order: 15, Title: "Car wash, detailing and garage bookings",
		Summary: "Drivers book a wash, detailing or a service by car size and time, follow their car on a live job card with before and after photos, approve extra work before it is done, and pay by card or at the garage; a monthly wash club brings them back.",
		For:     []string{"Car wash and detailing studios", "Independent garages and service centres", "Tyre, AC and quick-service shops"}},
	"florist-uae": {Order: 20, Title: "Florist and gift shop, same-day",
		Summary: "Customers pick a gift by occasion, choose a size and a delivery slot today or later (each slot takes a set number of orders), write a card in English or Arabic, send it anonymously if they like, and pay by card; the studio works through the day by slot, and saved birthdays bring a reminder every year.",
		For:     []string{"Florists and flower studios", "Gift and hamper shops", "Cake and dessert boutiques"}},
	"wholesale-uae": {Order: 19, Title: "B2B wholesale ordering portal",
		Summary: "Restaurants, cafés and shops apply for a trade account; once approved they see their own tier prices with volume breaks, order by the carton above a minimum, pick a delivery day, and pay by card or on account with net terms; invoices, one-tap reorder and a dispatch page for the warehouse.",
		For:     []string{"Food and pantry wholesalers", "HORECA distributors", "Packaging and cleaning supply traders"}},
	"dental-uae": {Order: 18, Title: "Dental and aesthetic clinic",
		Summary: "Patients book a treatment and a free time online, pay a small card deposit (refunded if they cancel in time), accept a short consent note where needed, and buy treatment plans paid in full or monthly; the front desk marks arrivals, and patients get reminders and a check-up recall.",
		For:     []string{"Dental clinics", "Aesthetic and skin clinics", "Laser and beauty clinics"}},
	"kids-uae": {Order: 17, Title: "Nursery, kids clubs and tutoring",
		Summary: "Parents save their child once, enrol for the term and pay in full or in monthly instalments, join a waitlist that offers freed places automatically, or book a trial class; teachers mark arrivals and pick-ups (only by listed people) and share moments, and parents follow it all in a parent app.",
		For:     []string{"Nurseries and early learning centres", "After-school clubs and activity centres", "Tutoring centres"}},
	"pet-uae": {Order: 16, Title: "Pet grooming, hotel and daycare",
		Summary: "Pet parents save their pet's profile once, book grooming by size and time or nights in the pet hotel (only with vaccines valid until check-out), pay by card or at pick-up, and follow a live report card with photos and moods from the team; a monthly grooming club brings them back.",
		For:     []string{"Pet groomers and pet spas", "Pet hotels, boarding and daycare", "Mobile grooming vans"}},
	"mealprep-uae": {Order: 14, Title: "Meal plan subscriptions",
		Summary: "Customers start a weekly meal plan by card, pick their bowls for each day or leave it to the chef, skip a day before the cutoff and get that day back, and the kitchen sees what to cook and where to deliver.",
		For:     []string{"Meal prep and healthy food kitchens", "Diet and fitness meal services", "Cloud kitchens with weekly plans"}},
	"catering-uae": {Order: 13, Title: "Catering menus and events",
		Summary: "Customers build a menu per guest online, pay a deposit to hold the date and the balance before the event, book a tasting, and the kitchen sees every confirmed event with its dishes.",
		For:     []string{"Caterers and event kitchens", "Office lunch services", "Home chefs who cater majlis nights and weddings"}},
	"gym-uae": {Order: 12, Title: "Gym memberships and classes",
		Summary: "Members join by card each month or year, book classes from a weekly timetable with a waitlist, and check in at the front desk with their member code.",
		For:     []string{"Gyms and training clubs", "Boxing, HIIT and CrossFit-style boxes", "Yoga and boutique fitness studios"}},
	"laundry-uae": {Order: 11, Title: "Laundry pickup and delivery",
		Summary: "Customers fill a basket from the price list, book a pickup window and follow their bag live until it is back, with monthly bag plans.",
		For:     []string{"Laundries and dry cleaners", "Laundry pickup services", "Ironing and pressing shops"}},
	"salon-uae": {Order: 10, Title: "Spa and salon with packages",
		Summary: "Clients book a treatment with their favourite therapist, pay a deposit or nothing, and buy packages of sessions that they use one booking at a time.",
		For:     []string{"Spas and massage centres", "Hair and nail salons", "Aesthetic and skincare studios"}},
	"delivery-tracking": {Order: 8, Title: "Live delivery tracking",
		Summary: "Your courier shares their location from their phone and the customer follows the delivery on a live map.",
		For:     []string{"Restaurants and grocers", "Couriers", "Any business that delivers"}},
}

func init() {
	for name, g := range gallery {
		e, ok := all[name]
		if !ok {
			panic("examples: gallery entry for unknown example " + name)
		}
		g := g
		e.Gallery = &g
		all[name] = e
	}
}

var all = map[string]Example{
	"agent-data": {Name: "agent-data", Description: "A data app for a business that only wants the WhatsApp agent: no web pages, " +
		"only tables the owner keeps in the admin panel (business details, services with AED prices, customers, bookings with a calendar) and tools " +
		"the WhatsApp agent uses once the owner links the app as its store (Agent settings, Store for live answers): store_info and my_bookings read, " +
		"book and cancel_booking change data and run only after the customer replies YES. Tool scripts read the customer of the chat from req.whatsapp " +
		"{wa_id, name}, which the platform sets from the conversation, so a customer only sees and changes their own bookings; called through /mcp, " +
		"where req.whatsapp is null, they refuse. A GET /api/bookings route with auth api_key gives the day's bookings to the owner's other systems. " +
		"To reuse it, change the business and services seed rows; for orders instead of bookings, rename the bookings table and its tools.", JSON: agentData},
	"booking-uae": {Name: "booking-uae", Description: "A complete booking site for UAE businesses that sell time, ready to customise: appointments with a staff member " +
		"(beauty salons, barbershops, spas) and group classes with limited seats (academies, training centres, tutors). Free times are worked out from the " +
		"opening hours, each service's duration and each staff member's bookings, and checked again when booking; classes refuse enrolments when full. " +
		"AED prices including 5% VAT, an online deposit by card (Stripe; 0 to 100% of the price) or pay at the venue, bookings for signed-in customers " +
		"with cancellation until a set number of hours before (what was paid by card is refunded at once), classes billed per term or monthly by card " +
		"(a subscription the customer can stop), emails to the customer when the owner moves, confirms or cancels a booking in the admin panel " +
		"(cancelling refunds it; a moved booking is checked for double booking), printable receipts (a UAE tax invoice once the TRN is set), " +
		"confirmation and day-before reminder emails, tomorrow's schedule emailed to the owner every evening, read-only tools for customers' AI assistants, English and Arabic " +
		"(right to left). Change the business, services, staff, classes and texts tables' seed rows and keep the scripts: " +
		"a salon fills services and staff and may leave classes empty; an academy fills classes and may leave services and staff empty.", JSON: bookingUAE},
	"catalog": {Name: "catalog", Description: "A small shop: product list, product page with an order form, and a JSON API.", JSON: catalog},
	"quote-portal-uae": {Name: "quote-portal-uae", Description: "Quote-to-payment client portal for UAE service firms that sell by quotation " +
		"(business setup and PRO consultants, accounting and tax firms, event and wedding planners, photographers, small agencies): " +
		"packages with starting prices, enquiries from signed-in visitors, quotes the owner writes in the admin panel (lines as JSON, 5% VAT added on top " +
		"or included), online acceptance recorded with name and time, deposit and balance by card (payments.checkout, on_payment) or bank transfer " +
		"the owner marks paid, a payments ledger, progress updates and messages per quote, printable receipts (UAE tax invoices once the TRN is set), " +
		"emails to clients right after the owner changes a row in the admin panel (on_admin_change, with an hourly job retrying emails over the daily limit), shared helpers in lib, a daily summary for the owner, read-only MCP tools, " +
		"English and Arabic (right to left). To reuse it, change the seed rows of business, packages and texts and keep the scripts: " +
		"for an event planner or photographer, replace the packages (e.g. wedding planning, corporate event, half-day shoot) with their categories, " +
		"set prices_include_vat to 1 when selling to private clients, adjust deposit_percent, and reword the how_* and message_hint texts " +
		"(the enquiry form already has a target date and a budget). Signed-in clients attach documents to a quote (passport copy, Emirates ID, trade licence) " +
		"as private uploads (file column, /_rx/upload.js, ownership checked with files.get, at most 20 per quote; the owner opens them in the admin panel and is notified). " +
		"Setting a quote to cancelled refunds its card payments with payments.refund when the owner ticks refund_on_cancel (otherwise the money stays recorded); " +
		"refunds keep the amount paid and record refunded_amount in the ledger, are emailed to the client and shown in the portal.", JSON: quotePortalUAE},
	"reservation-uae": {Name: "reservation-uae", Description: "A complete reservation site for UAE businesses that sell dated inventory, ready to customise. " +
		"Each item is sold in one of two ways (items.mode): departure = seats on dated departures with adult and child prices (desert safari, dhow cruise, " +
		"yacht trip, city tour); range = a quantity rented from a start date to an end date with a price per day, optional weekly price, minimum days and a " +
		"refundable security deposit (car rental, party and event equipment). Availability is never counted down: " +
		"it is added up from the reservations, so cancelled, failed, expired and refunded reservations free their seats or stock by themselves. " +
		"AED prices including 5% VAT, optional extras per booking, person or day, an online card deposit (business.deposit_percent: 100 = pay in full, 0 = nothing online) " +
		"through Stripe with the balance due on the day, or reserve now and pay later, reservations for signed-in customers with cancellation inside the " +
		"free-cancellation window (what was paid is refunded automatically with payments.refund), a printable voucher (a tax invoice once the TRN is set) showing the licence number, " +
		"confirmation and day-before reminder emails, a daily job that sends the owner tomorrow's departures, handovers and returns and expires unpaid reservations, " +
		"read-only MCP tools, English and Arabic (right to left). " +
		"Security deposit: with business.deposit_hold_enabled it is a card hold the customer authorises on the reservation page from 6 days before the start " +
		"(holds last about 7 days; the daily job emails the link), and at the return the owner sets reservations.deposit_action to release, or to capture with a " +
		"damage_amount; with it off, the deposit is collected at handover. Rentals in the category Cars, or items with needs_documents, tell the customer to bring " +
		"the documents the rental needs: they are checked in person at handover and nothing is uploaded online. An on_admin_change hook emails " +
		"the customer when the owner confirms, changes dates, marks a no-show or cancels (refunding the payment and releasing the hold). Shared helpers are in lib. " +
		"Dates: the seeded departures have no date; they repeat on weekdays (departures.weekdays: daily, or e.g. fri,sat) at departures.time, so the sample is always in the future. " +
		"For a one-off departure set departures.date to YYYY-MM-DD (UAE local date) and leave weekdays empty. " +
		"To customise, change the seed rows of business and texts, then: tour operator = items with mode departure plus departures and extras, and delete the range items; " +
		"car rental = items with mode range (stock = cars of that model, price_day, price_week, min_days, security_deposit) and extras such as child seat or delivery, " +
		"and leave departures empty; party rental = items with mode range (stock = pieces owned) and a delivery extra. Keep the scripts. " +
		"Not possible on the platform, so not in the example: later automatic charges of a saved card.", JSON: reservationUAE},
	"store-uae": {Name: "store-uae", Description: "A complete online store for the UAE, ready to customise: catalog with photos and categories, cart, " +
		"AED prices including 5% VAT, a delivery fee (store.delivery_fee) with an optional free-delivery threshold (store.free_delivery_over; " +
		"set it to 0 or leave it empty for a flat fee on every order), checkout with card payment (Stripe) or cash on delivery, " +
		"orders for signed-in shoppers (email or WhatsApp sign-in), printable invoices (a UAE tax invoice once the store's TRN is set), " +
		"discount codes, product options such as sizes with their own price and stock (variants table), English and Arabic (right to left), " +
		"a modern feel (motion, a slide-in cart, search and filters without reloading, a swipeable photo gallery: products.image plus the optional image2 and image3). " +
		"For made-to-order goods (cakes, flowers, catering) set store.preorder_days: shoppers then choose a delivery or pickup date that many days ahead. " +
		"Change the store, products, variants, coupons and texts tables' seed rows.", JSON: storeUAE},
	"delivery-tracking": {Name: "delivery-tracking", Description: "Live delivery tracking: the courier opens a private link on their phone and shares " +
		"their location; the customer follows the courier on a map that moves in real time (realtime.publish and EventSource), " +
		"and the owner is told when it is delivered. Deliveries, tracking codes and courier keys are managed in the admin panel.", JSON: deliveryTracking},
	"home-service-uae": {Name: "home-service-uae", Description: "A complete booking and dispatch site for a UAE home-service company, ready to customise for cleaning, " +
		"AC servicing, pest control, handyman, movers or laundry pickup: services priced per hour, per unit or fixed, areas served with surcharges, " +
		"date and arrival-window picker with a limited number of crews per window, AED prices including 5% VAT, card payment (Stripe) or cash on completion, " +
		"weekly and 2-weekly repeat visits booked by a daily job, optionally paid automatically by card (payments.subscribe, each renewal pays the next visit), " +
		"an optional private photo of the problem (visitor upload), bookings for signed-in customers with live status and the crew on a map, " +
		"a private phone page for each crew (on the way, arrived, completed, cash collected), cancellation before a cut-off with automatic card refunds, " +
		"admin-panel hooks (setting the crew emails the customer, cancelling refunds and emails, status changes reach the live page), printable receipts " +
		"(a UAE tax invoice once the TRN is set), email confirmations and reminders, owner notices, tools for customers' AI assistants, shared script helpers in lib, " +
		"English and Arabic (right to left). Change the business, services, zones, crews and texts tables' seed rows.", JSON: homeServiceUAE},
	"listings-uae": {Name: "listings-uae", Description: "A property listings and lead-capture site for a UAE real-estate brokerage or agent, ready to customise " +
		"(no online payments): search by sale or rent, type, community, bedrooms and price with sorting and pages, listing pages with gallery, " +
		"AED prices, agent card with call and WhatsApp buttons, and forms to request a viewing or ask a question; leads go to the owner by " +
		"email (and WhatsApp notices) and into the admin panel with a follow-up status, with spam limits for forms that need no sign-in. " +
		"Regulatory fields are first-class: each listing shows its advertising permit number and QR code (Trakheesi in Dubai, ADREC in Abu Dhabi), " +
		"the office number (ORN) and the agent's broker number (BRN), and a listing without a permit number is hidden from visitors. " +
		"Viewing requests appear in an admin calendar by day, one lane per agent (spam and lost leads hidden); when the owner sets a lead to " +
		"viewing booked with a date and time, on_admin_change emails the visitor a confirmation with the listing and the agent's contact. " +
		"English and Arabic (right to left), a daily summary for the owner, read-only tools for buyers' AI assistants, and shared helpers in lib. " +
		"Change the agency, agents, listings and texts tables' seed rows; it also suits car dealers or other listing-and-lead businesses by changing the listing fields.", JSON: listingsUAE},
	"clinic-queue-uae": {Name: "clinic-queue-uae", Description: "A walk-in queue for a small UAE clinic, ready to customise (no payments, so it is a work app): " +
		"GP, dental and physiotherapy clinics, and also barbers or a service counter. Patients take a number without signing in, on their phone " +
		"(from a QR code at reception) or at a reception tablet (/kiosk): name, mobile number and the service or doctor. Their ticket page " +
		"(/ticket?k=<secret>) shows the number, the patients ahead and an estimated wait (minutes per patient divided by the doctors seeing " +
		"that service), updating live from one public realtime channel (public:queue, codes and counts only, never names). A waiting-room " +
		"screen for a TV (/screen) shows the numbers called and their rooms, with a chime, the next numbers and a QR code to take a number. " +
		"Staff call the next patient, call again, mark done or no-show on /staff (signed-in visitors whose email the owner lists in the staff " +
		"table) or in the admin panel (on_admin_change sets the times and room and updates the screens). When a patient has notify_ahead " +
		"(default 2) patients ahead they are told once with whatsapp.send (clinic.whatsapp_alerts; within the plan's WhatsApp messages, " +
		"falling back to email when it throws) and by email when they gave one. Every ticket belongs to a UAE day, so the queue starts empty " +
		"each morning; a job at 00:05 closes what was left, writes daily_stats (patients, seen, no-shows, average and longest wait, busiest " +
		"hour), wipes contact details older than keep_contact_days and emails the owner yesterday's numbers; /staff/report shows the last 14 days. " +
		"Opening hours, closed days, the last number before closing and a daily limit come from the clinic row. English and Arabic (right to left), " +
		"read-only tools for patients' AI assistants. To customise, change the seed rows of clinic, services (one ticket letter each, minutes " +
		"per patient, how many see them at once), rooms (the letters each room calls) and texts, and keep the scripts: a barber has one service " +
		"per barber and one room (chair) each; a typing centre has counters as rooms.", JSON: clinicQueueUAE},
	"restaurant-uae": {Name: "restaurant-uae", Description: "Direct ordering for a UAE restaurant, café or cloud kitchen, ready to customise, so guests order from the " +
		"restaurant's own site instead of a delivery app: a menu by category (dishes with photo, price with VAT, vegetarian, spicy, calories, " +
		"signature and new badges, sold out today), add-ons per dish or per category (pick-one groups such as size, and extras with a price), " +
		"and an order kept in the browser until it is placed. Three ways to order: dine-in (each table has a QR code to /t/CODE, so the order " +
		"goes to that table; /kitchen/tables prints the cards), pickup (as soon as possible or a 15-minute slot today, from preparation time and " +
		"opening hours, including hours past midnight) and delivery (areas with a fee and minimum order). Card payment online or pay later at the " +
		"counter or on delivery; promo codes; loyalty stamps (every Nth completed order gets a percent off). The guest's order page shows the " +
		"status live (realtime channel order-<id>: received, preparing, ready, completed); staff whose email is in the staff table open " +
		"/kitchen, a kitchen screen with New, Preparing and Ready columns that updates live (channel kitchen) with an optional sound, and move " +
		"orders on with one tap or from the admin panel (on_admin_change sets the times, refunds cancelled card orders and updates both pages). " +
		"Receipts become UAE tax invoices once the TRN is filled; unpaid card orders expire after 30 minutes; the owner gets each order and a " +
		"nightly summary with best sellers. Its own dark, organic design (plates scattered across the hero, wave dividers, motion) follows the " +
		"restaurant's background and accent colours. English and Arabic (right to left), read-only tools for guests' AI assistants. To " +
		"customise, change the seed rows of restaurant, dishes, addons, dining_tables, delivery_areas, staff and texts, and keep the scripts.", JSON: restaurantUAE},
	"catering-uae": {Name: "catering-uae", Description: "Catering for events and office lunches in the UAE, ready to customise, with its own warm, organic design " +
		"(cream and terracotta, dishes seen from above sitting on slowly morphing blobs and turning as the page scrolls, wave dividers, a handwritten line, a moving strip of occasions). " +
		"Menus (packages: price per guest, minimum and maximum guests, how many starters, mains and desserts to choose) are built at /menus/<id> from the dishes table " +
		"(some with a supplement per guest) plus extras (per event or per guest) and a delivery area fee; prices always come from the database. Placing the request makes a quote " +
		"(quotes, code MT-1001) that holds the date once the deposit (deposit_percent) is paid by card; the balance is paid by card before the event (reminder email balance_days before). " +
		"Each day takes events_per_day events, booked min_days_notice ahead. Customers cancel online until cancel_days before (paid amounts refunded with payments.refund); the owner setting " +
		"an event to cancelled refunds it too. Paid tastings for two (tastings, tasting_price) are credited against the next deposit. The quote page prints as a quote, or a tax invoice once paid " +
		"with a TRN. Staff see the coming two weeks of events with their dishes at /kitchen. English and Arabic (right to left), read-only tools for AI assistants. " +
		"To customise, change the seed rows of business, packages, dishes, extras, zones and texts, and keep the scripts.", JSON: cateringUAE},
	"mealprep-uae": {Name: "mealprep-uae", Description: "Weekly meal plan subscriptions for a UAE healthy food kitchen, ready to customise, with its own bright, bold design " +
		"(butter yellow and deep green, a giant headline with a cut-out bowl in front of it and a handwritten line over it, a rotating stamp, twinkling sparkles, a tilted moving strip, " +
		"bowls on morphing blobs that turn as the page scrolls, a calorie guide that suggests a plan). Plans (plans: price a week, meals a day 1-3, days a week 5-7, calories) start at /plans/<id> " +
		"with an area (zones, weekly fee), address, delivery window, first day and allergens to avoid, then a weekly card subscription (payments.subscribe, reference sub-<id>; renewed adds a week, " +
		"renewal_failed pauses deliveries). Meals (meals: course breakfast/lunch/dinner, calories, macros, tags, allergens, weekdays served) form the daily menu at /menu. At /me customers change " +
		"the bowl of each course for a coming day or keep the chef's pick (bowls without their allergens, in turn day by day), skip a day (its share of the week, price / days a week, is refunded with " +
		"payments.refund) and stop at the end of the paid week; changes close at cutoff_hour the evening before. Staff see what to cook (counts per bowl) and the delivery list at /kitchen; " +
		"a nightly job tells the owner tomorrow's numbers. English and Arabic (right to left), read-only tools for AI assistants. " +
		"To customise, change the seed rows of business, plans, meals, zones and texts, and keep the scripts.", JSON: mealprepUAE},
	"garage-uae": {Name: "garage-uae", Description: "Bookings and live job cards for a UAE car wash, detailing studio or garage, ready to customise, with its own dark, high-gloss design " +
		"(a red glow, a giant chrome word with a cut-out car driving in and turning as the page scrolls, a half-circle dial of numbered services, photo cards that zoom, a tilted live job card). " +
		"Services (services: category detail/service/repair, duration, price per car size sedan/suv/large, covered by the wash club or not) are booked at /services/<id>: car size, a day and a free time " +
		"(slots from open_time to close_time every slot_minutes, bays cars at once, open_days), car and contact, then card now (payments.checkout, reference job-<id>-1), pay at the garage, or a club wash. " +
		"Each booking (jobs, code RG-1001) has a job card at /jobs/<id> with status steps (booked, checked in, in progress, quality check, ready, collected), extra work the staff propose " +
		"(job_items) that the customer approves or declines before it is added to the total, before and after photos (job_photos, added in the admin panel) and paying the balance by card. " +
		"Customers cancel online until cancel_hours before (card payments refunded, a club wash returned); the owner setting a booking to cancelled refunds it too. The wash club (clubs) is a monthly " +
		"card subscription (reference club-<id>) with washes a month. Staff move jobs on and propose extra work at /garage; emails go out when extra work needs approval and when the car is ready, " +
		"a day before, and reminder_months after a service. English and Arabic (right to left), read-only tools for AI assistants. " +
		"To customise, change the seed rows of business, services, clubs and texts, and keep the scripts.", JSON: garageUAE},
	"florist-uae": {Name: "florist-uae", Description: "Same-day flowers and gifts for a UAE florist, ready to customise, with its own soft lilac design (a giant serif occasion word " +
		"behind a swaying cut-out bouquet that cycles Birthday, Romance, Thanks and more, violet petals that drift and float apart on scroll, occasion chips that filter the gifts and change the word, " +
		"gift photos in morphing organic masks, a delivery van driving a dashed route, a handwritten card that writes itself, a studio photo in an arch, a bobbing calendar and wave dividers). " +
		"Gifts (products: kind bouquet/box/plant/cake, occasions, price, grand_price, available) are ordered with a delivery day and slot (slots: start_time, end_time, capacity per day, fee; " +
		"a slot today closes prep_minutes before it starts), the recipient, a card message (200 characters, English or Arabic, optionally anonymous) and the sender, and paid by card " +
		"(reference ord-<id>, the slot is held for an hour). Customers follow each gift (confirmed, being arranged, on the way, delivered) with the card as it will be read, cancel until the day " +
		"before for a refund, and save yearly dates (reminders) for an email remind_days before. /desk is the studio page by slot with each card to write. English and Arabic (right to left), " +
		"read-only tools for AI assistants. To customise, change the seed rows of business, products, slots and texts, and keep the scripts.", JSON: floristUAE},
	"wholesale-uae": {Name: "wholesale-uae", Description: "A B2B wholesale ordering portal for a UAE pantry supplier, ready to customise, with its own dark, rustic market design (a low-key produce photo (hero_image) that slowly zooms behind a serif " +
		"headline with golden dust drifting up, a wave edge into warm cream, a delivery calendar of the next five delivery days that overlaps the hero, round aisle photos that open the " +
		"catalog on their category, a sand shelf of product cards with an olive add button that turns, a dark banner (band_image) with a swaying pennant, line-icon steps, " +
		"a warehouse photo in an arch and a wavy olive footer). Trade accounts (accounts: status pending/approved/rejected, tier_id, credit_enabled, credit_limit, net_days) are approved " +
		"automatically (business.auto_approve, Standard tier, card only) or by the owner in the admin panel; prices stay hidden until then. Products (products: category, pack, unit_price per carton, volume_qty and volume_price, moq, stock) get the tier's " +
		"discount (tiers.discount_pct). The cart (cart_items) checks the minimum order and stock, adds a delivery fee below free_delivery_from and VAT; orders are paid by card (reference ord-<id>) " +
		"or on account within the credit limit with an invoice due net_days later, invoices on account are paid by card later (inv-<id>-<n>). Stock is held when ordering and released on cancel or " +
		"when an unpaid card order lapses (job every 15 minutes); daily reminders for invoices due and overdue; /desk is the dispatch page (placed, packed, out for delivery, delivered, with an email when it leaves). " +
		"Setting an order to cancelled in the admin panel refunds card payments and restocks; approving an account emails a welcome. English and Arabic (right to left), read-only tools for AI assistants. " +
		"To customise, change the seed rows of business, tiers, products and texts, and keep the scripts.", JSON: wholesaleUAE},
	"dental-uae": {Name: "dental-uae", Description: "Online booking for a UAE dental and aesthetic clinic, ready to customise, with its own calm, organic design " +
		"(a warm stone page, a portrait photo in a breathing arch with a drawn leaf sprig growing beside it, frosted cards overlapping the hero, a treatment list whose photo follows the pointer, " +
		"a soft sage band with a four-step process that draws itself, plans, reviews, questions and a rounded call-to-action). Treatments (treatments: category dental/aesthetic, duration_min, price, " +
		"deposit, an optional consent note the patient must tick, recall_months) are booked at /treatments/<id>: a day and a free time (open_time to close_time every slot_minutes, chairs at once, open_days); " +
		"the deposit is paid by card (payments.checkout, reference dep-<id>) and the rest at the clinic. Treatment plans (plans: sessions of one treatment, price, instalments 1 to 3) are bought from the home page " +
		"in full or in monthly parts (reference plan-<id>-<part>, parts due every 30 days, a reminder 3 days before) and each session is then booked with no payment. Patients see and cancel visits at /me " +
		"until cancel_hours before (deposit refunded, plan session returned); the owner setting an appointment or a plan to cancelled refunds it too. The front desk (staff table) marks arrived, done or no-show " +
		"at /desk (a no-show keeps the deposit). Emails: booked, the day before, plan parts, and a check-up recall recall_months after a done treatment. Bookings and payments only, no medical records. " +
		"English and Arabic (right to left), read-only tools for AI assistants. To customise, change the seed rows of business, treatments, plans, testimonials, faqs and texts, and keep the scripts.", JSON: dentalUAE},
	"kids-uae": {Name: "kids-uae", Description: "Term enrolment for a UAE nursery, kids' club or tutoring centre, ready to customise, with its own soft, hand-drawn design " +
		"(a cream page with a pale blue cloud shape, a line-drawn house, trees, sun and children on layered green hills, a pond with a swimming duck, services in soft changing blobs, " +
		"photos in organic shapes and reviews on hand-drawn cards). Parents keep their children (children: birth_date, allergies, pickup list of people allowed to collect them) at /family. " +
		"Programmes (programs: kind nursery/class/tutoring, age_from to age_to at the term start, term_fee, instalments 1 to 3, capacity places, class days, trial_spots and trial_price) " +
		"are enrolled at /programs/<id>: with a place, the term is paid by card in full or in monthly parts (payments.checkout, reference enr-<id>-<part>, parts due every 30 days from term_start, " +
		"a reminder email 3 days before); when full, the child joins the waitlist, and a freed place (a cancel, or the owner raising capacity) is offered to the next child for offer_hours. " +
		"Trial classes are booked on the class days (free or paid, reference trial-<id>). Each enrolment gets a number (LM-1001). Parents cancel before the term starts (card payments refunded); " +
		"the owner setting an enrolment to cancelled refunds it too. Teachers (staff table) mark arrivals and pick-ups at /classroom (only by people on the child's pick-up list or the parent; " +
		"the parent gets an email), mark trial children and share moments (photos added in the admin panel) that parents see in the parent app. English and Arabic (right to left), " +
		"read-only tools for AI assistants. To customise, change the seed rows of business, programs, testimonials and texts, and keep the scripts.", JSON: kidsUAE},
	"pet-uae": {Name: "pet-uae", Description: "Grooming and pet hotel bookings for a UAE pet spa, ready to customise, with its own soft, organic design " +
		"(a cream page, a sage shape that keeps changing form with a cut-out dog breaking out of it, walking paw prints, a turning badge, photos in blob shapes, wavy section edges and a cat peeking over the hotel). " +
		"Visitors keep their pets (pets: species dog/cat, breed, size small/medium/large, vaccine_until) at /bookings and pick one, or add a new one, in every booking form. " +
		"Grooming (services: species dog/cat/both, duration, price per size, covered by the grooming club or not) is booked at /groom/<id>: a day and a free time (open_time to close_time every slot_minutes, " +
		"tables pets at once, open_days). The hotel (suites: species, price_night, capacity places a night) is booked at /stay/<id>: a check-in day and nights, only if every night has a place and the pet's " +
		"vaccines are valid until check-out. Card now (payments.checkout, reference bk-<id>-1), pay at pick-up, or a club groom. Each booking (bookings, code SP-1001) has a report card at /bookings/<id> " +
		"with steps (booked, checked in, being pampered or staying, ready, home again), updates the team posts with a mood (updates; photos added in the admin panel) and paying the balance by card. " +
		"Customers cancel online until cancel_hours before (card payments refunded, a club groom returned); the owner setting a booking to cancelled refunds it too. The grooming club (clubs) is a monthly " +
		"card subscription (reference club-<id>) with grooms a month. Staff see the day's grooms and the pets in the hotel at /desk, move them on and post updates; emails go out for each update, " +
		"when the pet is ready, a day before, and 14 days before a pet's vaccines run out. English and Arabic (right to left), read-only tools for AI assistants. " +
		"To customise, change the seed rows of business, services, suites, clubs and texts, and keep the scripts.", JSON: petUAE},
	"gym-uae": {Name: "gym-uae", Description: "Memberships and class booking for a UAE gym or studio, ready to customise, with its own dark, loud design " +
		"(giant condensed words with a cut-out athlete standing in front of them, a red glow, a tilted moving strip, numbers that count up, programs that turn from grey to colour). " +
		"Memberships (memberships table) are card subscriptions, monthly or yearly (payments.subscribe, reference member-<id>), with N classes a period or unlimited, " +
		"refilled on each renewal; past-due members cannot book. The weekly timetable (classes: weekday, start, minutes, capacity, coach, intensity) shows the next seven days " +
		"with places left; members book with their membership, others pay a drop-in (drop_in_price) by card; full classes have a waitlist that moves up when someone cancels " +
		"(until cancel_hours before; drop-ins refunded, classes given back). Each member gets a code (GH-2001) on a member pass at /me; staff check members in at /desk, " +
		"which marks today's class attended. Evening email of tomorrow's numbers, English and Arabic (right to left), read-only tools for AI assistants. " +
		"To customise, change the seed rows of business, memberships, classes, coaches and texts, and keep the scripts.", JSON: gymUAE},
	"laundry-uae": {Name: "laundry-uae", Description: "Laundry and dry cleaning with pickup and delivery for the UAE, ready to customise, with its own light, " +
		"cream concierge design (huge serif headline, curved photo frame, a spinning free-pickup seal, soap bubbles, a van driving along the steps, swinging plan tags). " +
		"The price list (items: per item, per kg, per bag or per m², in category tabs) fills a basket kept in the browser; /order picks the area (zones with fees), " +
		"a day and a pickup window (first_slot to last_slot, slot_hours long, orders_per_slot each, from /api/slots), express (express_percent, back next day) and card " +
		"or cash on delivery. Prices, fees, minimum and free delivery are always computed on the server. Each order gets a bag tag code and is followed live " +
		"(scheduled, picked up, cleaning, ready, out for delivery, delivered; emails at ready and on the way). Staff listed in staff use /board to move orders on. " +
		"Monthly bag plans (plans, payments.subscribe, reference plan-<id>) refill bags_left each month and pay bag items at checkout; cancelling gives bags and card " +
		"payments back. Daily route email, expiry of unpaid card orders, receipts that become tax invoices with a TRN, English and Arabic (right to left), and " +
		"read-only tools for AI assistants. To customise, change the seed rows of business, items, zones, plans and texts, and keep the scripts.", JSON: laundryUAE},
	"salon-uae": {Name: "salon-uae", Description: "Bookings and session packages for a UAE spa or salon, ready to customise, with its own dark, calm design " +
		"(organic photo shapes, round service photos, palm leaves, script headings, drifting light and slow motion). It books like booking-uae: a service, " +
		"a staff member or anyone, a date and a free time from opening hours, durations and existing bookings; a deposit by card (deposit_percent) or pay at " +
		"the venue; cancellation with automatic refunds until cancellation_hours before; reminders; optional weekly classes (workshops). On top it sells " +
		"packages: N sessions of one service at a lower price (packages table), paid by card (reference package-<id>) and valid for valid_days; the " +
		"client's packages are in client_packages (pending until paid, then active with sessions used). When booking that service the client picks " +
		"Use my package: a session is taken at once and the booking is confirmed with nothing to pay; cancelling (by the client or in the admin panel) " +
		"gives the session back. /packages sells them, /packages/mine shows sessions left as dots. English and Arabic (right to left), read-only tools " +
		"for clients' AI assistants. To customise, change the seed rows of business, services, staff, packages and texts, and keep the scripts.", JSON: salonUAE},
	"tasks": {Name: "tasks", Description: "Create, edit, toggle and delete records: forms, path parameters, boolean columns, filters and counts.", JSON: tasks},
}

// Get returns an example by name.
func Get(name string) (Example, bool) {
	e, ok := all[name]
	return e, ok
}

// All returns every example, sorted by name.
func All() []Example {
	out := make([]Example, 0, len(all))
	for _, e := range all {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Gallery returns the examples shown in the public template gallery, in
// gallery order.
func Gallery() []Example {
	var out []Example
	for _, e := range all {
		if e.Gallery != nil {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Gallery.Order != out[j].Gallery.Order {
			return out[i].Gallery.Order < out[j].Gallery.Order
		}
		return out[i].Name < out[j].Name
	})
	return out
}
