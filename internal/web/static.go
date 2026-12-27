package web

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"net/http"
	"path"
	"time"
	"unicode"
)

// Screenshots of the template demos shown on the public site pages, and the
// short screen recordings of ChatGPT with Renoxium on the home page,
// embedded in the binary; see static/img/CREDITS.md.
//
//go:embed static/img/*.webp static/img/*.mp4
var staticFiles embed.FS

// staticVersion holds a short content hash per file, added to its URL so
// the files can be cached as immutable and still change on a deploy.
var staticVersion = func() map[string]string {
	m := map[string]string{}
	entries, _ := fs.ReadDir(staticFiles, "static/img")
	for _, e := range entries {
		b, _ := staticFiles.ReadFile("static/img/" + e.Name())
		sum := sha256.Sum256(b)
		m[e.Name()] = hex.EncodeToString(sum[:5])
	}
	return m
}()

func staticURL(file string) string {
	return "/static/img/" + file + "?v=" + staticVersion[file]
}

func (s *Site) registerStatic() {
	s.mux.HandleFunc("GET /static/img/{file}", serveStatic)
}

func serveStatic(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	ctype := map[string]string{".webp": "image/webp", ".mp4": "video/mp4"}[path.Ext(name)]
	if _, ok := staticVersion[name]; !ok || ctype == "" {
		http.NotFound(w, r)
		return
	}
	b, err := staticFiles.ReadFile("static/img/" + name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	// ServeContent answers Range requests, which Safari needs to play a video.
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(b))
}

// screen is a screenshot of a template demo: a phone screen (600x1298)
// unless W and H say otherwise.
type screen struct {
	File, Alt string
	W, H      int
}

func (s screen) Src() string { return staticURL(s.File) }

func phone(file, alt string) screen { return screen{File: file, Alt: alt, W: 600, H: 1298} }

var screens = map[string]screen{
	"store-uae":         phone("screen-store-home.webp", "The home page of the Al Noor Perfumes demo shop: a photo of a perfume spray bottle with dried petals in sunlight, then Premium perfume collection, Oud, musk and amber from the UAE for every moment in a script line, a Discover the collection button and the numbers 8 products, 4 collections and prices from AED 60"),
	"store-ar":          phone("screen-store-home-ar.webp", "The Al Noor Perfumes demo shop in Arabic: Find your signature scent, with four perfume collections in arched photos framed by thin gold lines, laid out right to left"),
	"booking-uae":       phone("screen-booking.webp", "The home page of the Lamsa Beauty Lounge demo: Where calm meets care, Hair, nails and skincare in Jumeirah, every visit, a Book an appointment button, a sample rating, the numbers 6 services, 3 categories, 3 specialists and 2 classes, and a rounded photo of a calm spa bathroom"),
	"home-service-uae":  phone("screen-home-service.webp", "The home page of the Bayti Home Services demo: Cleaning, AC, handyman, Home care, done right, Book a visit and How it works buttons, a sample rating, the numbers 6 services, 5 areas served and 2 crews, and an arched photo of a calm living room with a eucalyptus sprig"),
	"reservation-uae":   phone("screen-reservation.webp", "The home page of the Sahara Bay Tours and Rentals demo: the giant word DESERT behind a photo of camels on the dunes, with Dunes at sunset, the Marina by night, a See tours and rentals button, and a white search box for what, date and guests with a terracotta Search button"),
	"quote-portal-uae":  phone("screen-quote-portal.webp", "The home page of the Bayan Business Setup demo in warm espresso and brass: Your company in Dubai, set up clearly, with Ask for a quote and See services and prices buttons, a Licensed in the UAE line and a photo of a desk with a glowing lamp in a tall arch"),
	"listings-uae":      phone("screen-listing.webp", "The home page of the Marsa Homes demo: Homes in Dubai, known street by street, with Browse properties and List your property buttons, a photo of Downtown Dubai at sunset and a search bar for purpose, location, type and price"),
	"clinic-queue-uae":  phone("screen-clinic.webp", "The home page of the Shifa Family Clinic demo in deep blue on pale blue: See a doctor today. Skip the waiting room., a Take a number button, a See the queue now button and a photo of a smiling patient talking with her dentist, with A008 to Room 1 called on a chip over the photo"),
	"delivery-tracking": phone("screen-delivery.webp", "Delivery #1 of the Jouri Flowers demo for Mariam: the courier's position on a dark plum map of Dubai and the progress Preparing, On the way, Delivered, with On the way reached"),
	"restaurant-uae":    phone("screen-restaurant.webp", "The home page of the Sumac House restaurant demo: charcoal grilled kebabs and mezze plates scattered on deep green with the line Charcoal, spice and slow-cooked rice and an Order now button"),
	"salon-uae":         phone("screen-salon.webp", "The home page of the Reyan Spa demo: a woman having a facial in a round photo on dark green with the script line Welcome to Reyan and a Book a visit button"),
	"laundry-uae":       phone("screen-laundry.webp", "The home page of the Fold & Co. laundry demo: LAUNDRY, HANDLED. in large serif type on cream, folded towels in an arched photo and the flat-rate bag price AED 75"),
	"gym-uae":           phone("screen-gym.webp", "The home page of the Grit House gym demo: the giant words DO THE WORK with a head coach in a black shirt standing in front of WORK, and Join now and See timetable buttons"),
	"catering-uae":      phone("screen-catering.webp", "The home page of the Majlis Table catering demo: Food that gathers people beside a platter of rice and lamb seen from above on a soft peach shape, with Build your menu and Book a tasting buttons"),
	"mealprep-uae":      phone("screen-mealprep.webp", "The home page of the Basil Box meal plans demo: FRESH BOWLS in giant green letters behind a colourful salad bowl, with delivered every morning in script"),
	"garage-uae":        phone("screen-garage.webp", "The home page of the Redline Garage demo: the word REDLINE in chrome letters over a red sports car on a dark dial of car care services with their prices"),
	"pet-uae":           phone("screen-pet.webp", "The home page of the Sage & Paw pet spa demo: Pampered pets, happy humans beside a golden retriever on a sage green shape, with Book a groom and Book a stay buttons"),
	"kids-uae":          phone("screen-kids.webp", "The home page of the Little Meadow nursery demo: Grow kind, curious little people beside a hand-drawn house, trees and children on green hills, with Find a programme and Book a free trial buttons"),
	"florist-uae":       phone("screen-florist.webp", "The home page of the Violette florist demo: a giant serif occasion word behind a cut-out violet bouquet, drifting lilac petals and a Shop button for the occasion"),
	"dental-uae":        phone("screen-dental.webp", "The home page of the Lumen Clinic dental and aesthetic clinic demo: Calm care for a confident smile beside a smiling woman in her forties in an arched photo on sage, with Book a visit and Plans buttons"),
	"wholesale-uae":     phone("screen-wholesale.webp", "The home page of the Souq Supply Co. wholesale demo: The pantry behind Dubai kitchens in cream serif over a dark photo of fruit in a wooden bowl, with an Open a trade account button and a delivery calendar of the next delivery days"),
	"admin-calendar": {File: "screen-admin-calendar.webp", W: 1400, H: 1055,
		Alt: "The owner's admin panel of the Lamsa Beauty Lounge demo: the bookings calendar for one day, one lane each for Layla, Maryam and Priya, with nine appointments from 10:00 to 19:00, each with the customer's name and service, marked confirmed or pending"},
}

// screensAR are the same demos in Arabic, for the Arabic home page.
var screensAR = map[string]screen{
	"store-uae":        phone("screen-store-home-ar.webp", "متجر عطور النور التجريبي بالعربية: فئات العطور بصور مقوّسة وحقل بحث وبطاقات عطور بأسعارها بالدرهم، من اليمين إلى اليسار"),
	"booking-uae":      phone("screen-booking-ar.webp", "الصفحة الرئيسية لتجربة صالون لمسة بيوتي لاونج بالعربية: عناية بالشعر والأظافر والبشرة في جميرا، مع زر احجزي موعداً"),
	"home-service-uae": phone("screen-home-service-ar.webp", "الصفحة الرئيسية لتجربة بيتي للخدمات المنزلية بالعربية: تنظيف وتكييف وصيانة، مع زر احجز زيارة وصورة لغرفة معيشة مرتبة"),
	"reservation-uae":  phone("screen-reservation-ar.webp", "الصفحة الرئيسية لتجربة صحارى باي للرحلات والتأجير بالعربية: رحلات سفاري وجولات بحرية وتأجير سيارات، مع صورة لقافلة جمال تعبر الكثبان"),
	"quote-portal-uae": phone("screen-quote-portal-ar.webp", "الصفحة الرئيسية لتجربة بيان لتأسيس الأعمال بالعربية: شركتك في دبي بتأسيس واضح، مع زر اطلب عرض سعر وصورة مكتب ومصباح مضاء داخل قوس"),
	"clinic-queue-uae": phone("screen-clinic-ar.webp", "الصفحة الرئيسية لتجربة عيادة شفاء العائلية بالعربية بالأزرق الداكن على الأزرق الفاتح: قابل الطبيب اليوم. ودون قاعة انتظار.، مع زر احصل على رقم وصورة مريضة مبتسمة مع طبيب الأسنان"),
	"listings-uae":     phone("screen-listing-ar.webp", "الصفحة الرئيسية لتجربة مرسى هومز بالعربية: منازل في دبي نعرفها شارعاً شارعاً، مع زر تصفح العقارات وصورة لوسط دبي عند الغروب"),
	"admin-calendar": {File: "screen-admin-calendar.webp", W: 1400, H: 1055,
		Alt: "لوحة تحكم صالون لمسة التجريبي: تقويم الحجوزات ليوم واحد، بعمود لكل من ليلى ومريم وبريا، وتسعة مواعيد من 10:00 إلى 19:00 مع اسم العميلة والخدمة وحالة الحجز"},
}

// demoNameAR names each demo on the Arabic home page.
var demoNameAR = map[string]string{
	"store-uae":        "تجربة متجر العطور",
	"booking-uae":      "تجربة الصالون",
	"home-service-uae": "تجربة تنظيف المنازل",
	"reservation-uae":  "تجربة رحلات السفاري",
	"quote-portal-uae": "تجربة تأسيس الشركات",
	"listings-uae":     "تجربة الوسيط العقاري",
	"clinic-queue-uae": "تجربة طابور العيادة",
}

// screensWide are the demos' home pages at desktop size (960x600), for the
// template cards in the console.
var screensWide = map[string]screen{
	"store-uae":         wide("wide-store-home.webp", "The Al Noor Perfumes demo shop on a desktop"),
	"booking-uae":       wide("wide-booking.webp", "The Lamsa Beauty Lounge demo on a desktop"),
	"home-service-uae":  wide("wide-home-service.webp", "The Bayti Home Services demo on a desktop"),
	"reservation-uae":   wide("wide-reservation.webp", "The Sahara Bay Tours and Rentals demo on a desktop"),
	"quote-portal-uae":  wide("wide-quote-portal.webp", "The Bayan Business Setup demo on a desktop"),
	"listings-uae":      wide("wide-listing.webp", "The Marsa Homes demo on a desktop"),
	"clinic-queue-uae":  wide("wide-clinic.webp", "The Shifa Family Clinic queue demo on a desktop"),
	"delivery-tracking": wide("wide-delivery.webp", "The Jouri Flowers delivery tracking demo on a desktop: Your flowers, on their way, beside pink peonies on a dark plum page"),
	"restaurant-uae":    wide("wide-restaurant.webp", "The Sumac House restaurant demo on a desktop"),
	"salon-uae":         wide("wide-salon.webp", "The Reyan Spa demo on a desktop"),
	"laundry-uae":       wide("wide-laundry.webp", "The Fold & Co. laundry demo on a desktop"),
	"gym-uae":           wide("wide-gym.webp", "The Grit House gym demo on a desktop"),
	"catering-uae":      wide("wide-catering.webp", "The Majlis Table catering demo on a desktop"),
	"mealprep-uae":      wide("wide-mealprep.webp", "The Basil Box meal plans demo on a desktop"),
	"garage-uae":        wide("wide-garage.webp", "The Redline Garage demo on a desktop"),
	"pet-uae":           wide("wide-pet.webp", "The Sage & Paw pet spa demo on a desktop"),
	"kids-uae":          wide("wide-kids.webp", "The Little Meadow nursery demo on a desktop"),
	"florist-uae":       wide("wide-florist.webp", "The Violette florist demo on a desktop"),
	"dental-uae":        wide("wide-dental.webp", "The Lumen Clinic dental and aesthetic clinic demo on a desktop"),
	"wholesale-uae":     wide("wide-wholesale.webp", "The Souq Supply Co. wholesale demo on a desktop"),
}

// screensWideAR are the same demos in Arabic, for the Arabic home page.
var screensWideAR = map[string]screen{
	"store-uae":         wide("wide-store-home-ar.webp", "متجر عطور النور التجريبي بالعربية على شاشة حاسوب"),
	"booking-uae":       wide("wide-booking-ar.webp", "تجربة صالون لمسة بيوتي لاونج بالعربية على شاشة حاسوب"),
	"home-service-uae":  wide("wide-home-service-ar.webp", "تجربة بيتي للخدمات المنزلية بالعربية على شاشة حاسوب"),
	"reservation-uae":   wide("wide-reservation-ar.webp", "تجربة صحارى باي للرحلات والتأجير بالعربية على شاشة حاسوب"),
	"quote-portal-uae":  wide("wide-quote-portal-ar.webp", "تجربة بيان لتأسيس الأعمال بالعربية على شاشة حاسوب"),
	"listings-uae":      wide("wide-listing-ar.webp", "تجربة مرسى هومز بالعربية على شاشة حاسوب"),
	"delivery-tracking": wide("wide-delivery-ar.webp", "تجربة تتبع توصيل زهور جوري بالعربية على شاشة حاسوب"),
	"clinic-queue-uae":  wide("wide-clinic-ar.webp", "تجربة طابور عيادة شفاء العائلية بالعربية على شاشة حاسوب"),
}

func wide(file, alt string) screen { return screen{File: file, Alt: alt, W: 960, H: 600} }

// exampleJob is what the owner does with each template, as the landing
// page and the gallery group them, in their words.
var exampleJob = map[string]string{
	"store-uae":         "I sell products",
	"booking-uae":       "I take bookings",
	"home-service-uae":  "I take bookings",
	"reservation-uae":   "I take bookings",
	"quote-portal-uae":  "I send quotes",
	"listings-uae":      "I send quotes",
	"clinic-queue-uae":  "I serve walk-ins",
	"delivery-tracking": "I deliver",
}

// demoName names each demo by the business it runs, for links on the
// landing page.
var demoName = map[string]string{
	"store-uae":        "Perfume shop demo",
	"booking-uae":      "Salon demo",
	"home-service-uae": "Home cleaning demo",
	"reservation-uae":  "Desert safari demo",
	"quote-portal-uae": "Business setup demo",
	"listings-uae":     "Property broker demo",
	"clinic-queue-uae": "Clinic queue demo",
}

// sitePath is one of the three ways in on the landing page: what the owner
// does, and the demos that show it.
type sitePath struct {
	ID, Title, Text string
	Screen          screen // a desktop screenshot
	Phone           screen // the same demo on a phone, shown on small screens
	Demos           []demoLink
}

type demoLink struct{ Label, URL string }

func (s *Site) sitePaths(cards []galleryCard, ar bool) []sitePath {
	byName := map[string]galleryCard{}
	for _, c := range cards {
		byName[c.Name] = c
	}
	pick := func(names ...string) []demoLink {
		var out []demoLink
		for _, n := range names {
			if c, ok := byName[n]; ok {
				if ar {
					out = append(out, demoLink{Label: demoNameAR[n], URL: c.DemoURL + "/?lang=ar"})
					continue
				}
				out = append(out, demoLink{Label: demoName[n], URL: c.DemoURL + "/"})
			}
		}
		return out
	}
	phones := screens
	if ar {
		phones = screensAR
	}
	withPhones := func(paths []sitePath) []sitePath {
		for i, p := range paths {
			paths[i].Phone = phones[pathExample[p.ID]]
		}
		return paths
	}
	if ar {
		return withPhones([]sitePath{
			{ID: "sell", Title: "أبيع منتجات", Screen: screensWideAR["store-uae"], Demos: pick("store-uae"),
				Text: "سلة ودفع بالبطاقة أو نقداً عند الاستلام. للعطور والبوتيكات والكعك."},
			{ID: "book", Title: "أستقبل حجوزات", Screen: screensWideAR["booking-uae"], Demos: pick("booking-uae", "home-service-uae", "reservation-uae"),
				Text: "يختار العميل موعداً ويدفع عربوناً. للصالونات والتنظيف ورحلات السفاري."},
			{ID: "quote", Title: "أرسل عروض أسعار", Screen: screensWideAR["quote-portal-uae"], Demos: pick("quote-portal-uae", "listings-uae"),
				Text: "يطلب العميل عرضاً ويقبله ويدفع عربوناً. لتأسيس الشركات والعقارات."},
			{ID: "walkin", Title: "أستقبل الزوار بلا موعد", Screen: screensWideAR["clinic-queue-uae"], Demos: pick("clinic-queue-uae"),
				Text: "رقم من الهاتف، ورسالة واتساب عندما يقترب الدور. للعيادات والحلاقين."},
		})
	}
	return withPhones([]sitePath{
		{ID: "sell", Title: "I sell products", Screen: screensWide["store-uae"], Demos: pick("store-uae"),
			Text: "Cart and checkout, card or cash on delivery. For perfumes, boutiques and cakes."},
		{ID: "book", Title: "I take bookings", Screen: screensWide["booking-uae"], Demos: pick("booking-uae", "home-service-uae", "reservation-uae"),
			Text: "Customers pick a time and pay a deposit. For salons, cleaning and safaris."},
		{ID: "quote", Title: "I send quotes", Screen: screensWide["quote-portal-uae"], Demos: pick("quote-portal-uae", "listings-uae"),
			Text: "Clients ask, accept and pay a deposit online. For business setup and property."},
		{ID: "walkin", Title: "I serve walk-ins", Screen: screensWide["clinic-queue-uae"], Demos: pick("clinic-queue-uae"),
			Text: "A number on their phone, a WhatsApp message near their turn. For clinics and barbers."},
	})
}

// pathExample is the demo whose screenshot shows each way in.
var pathExample = map[string]string{"sell": "store-uae", "book": "booking-uae", "quote": "quote-portal-uae", "walkin": "clinic-queue-uae"}

// trade is one kind of business on the landing page: what its customers do
// on the site and what the owner gets, shown with the demo that fits it.
type trade struct {
	ID, Tab, Example  string
	Customers, Owner  []string
	Screen            screen // a desktop screenshot
	Phone             screen // the same demo on a phone, shown on small screens
	DemoURL, AdminURL string
}

var trades = []trade{
	{ID: "salon", Tab: "Salons and spas", Example: "booking-uae",
		Customers: []string{"Pick a service, a stylist and a free time", "Pay a deposit by card, or pay at the salon", "Join a class with limited seats, billed per term or monthly", "Cancel in time and the deposit is refunded at once"},
		Owner:     []string{"A day calendar with one lane per stylist", "No double bookings: free times come from your hours and each stylist's bookings", "Tomorrow's schedule by email every evening", "Move or cancel a booking and the customer is emailed"}},
	{ID: "shop", Tab: "Shops", Example: "store-uae",
		Customers: []string{"Browse by category, search and filter", "Choose a size or option with its own price and stock", "Pay by card or cash on delivery, with discount codes", "Pick a delivery date for made-to-order cakes or flowers"},
		Owner:     []string{"Every order with its status in your panel", "A delivery fee, and free delivery above an amount you set", "Stock for each product option", "Tax invoices once you add your TRN"}},
	{ID: "home", Tab: "Home services", Example: "home-service-uae",
		Customers: []string{"Choose a service, an area and an arrival window", "Add a photo of the problem", "Book weekly or two-weekly visits, paid by card automatically", "Follow the crew on a map on the day"},
		Owner:     []string{"A set number of crews per window, so you are never overbooked", "A phone page for each crew: on the way, arrived, completed, cash collected", "Area surcharges added to the price", "Cancellations before your cut-off are refunded automatically"}},
	{ID: "tours", Tab: "Tours and rentals", Example: "reservation-uae",
		Customers: []string{"Book seats on a dated departure, with adult and child prices", "Rent a car or equipment by the day, with a weekly price", "Add extras such as a child seat or delivery", "Get a voucher to show on the day"},
		Owner:     []string{"Seats and stock counted from the reservations, never oversold", "A deposit online and the balance on the day", "A security deposit as a card hold you release or capture at the return", "Tomorrow's departures, handovers and returns by email"}},
	{ID: "property", Tab: "Property brokers", Example: "listings-uae",
		Customers: []string{"Search by sale or rent, community, bedrooms and price", "See the permit number and QR code on every listing", "Request a viewing or ask a question without signing in", "Call or WhatsApp the agent from the listing"},
		Owner:     []string{"Leads in your panel with a follow-up status", "Viewings in a calendar, one lane per agent", "A listing without a permit number stays hidden", "A daily summary by email"}},
	{ID: "services", Tab: "Business services", Example: "quote-portal-uae",
		Customers: []string{"Send an enquiry with a target date and a budget", "Read your quote and accept it online", "Pay the deposit and the balance by card or bank transfer", "Follow progress and share documents in a private portal"},
		Owner:     []string{"Write quotes in your panel, with 5% VAT added or included", "A payments ledger for each quote", "Clients are emailed when you update a quote", "Card payments refunded when you cancel a quote, if you choose"}},
	{ID: "clinics", Tab: "Clinics and walk-ins", Example: "clinic-queue-uae",
		Customers: []string{"Take a number on their phone from a QR code, or at the reception tablet", "See how many are ahead and the estimated wait, live", "Get one WhatsApp message when two patients are ahead", "Follow their place in English or Arabic"},
		Owner:     []string{"A waiting-room screen for your TV that calls numbers to rooms", "Call next, call again or mark a no-show from a staff page", "The queue starts empty every morning", "Patients per day and the average wait, by email every night"}},
}

// tradesAR are the same kinds of business in Arabic, in the same order.
var tradesAR = []trade{
	{ID: "salon", Tab: "الصالونات والسبا", Example: "booking-uae",
		Customers: []string{"اختيار الخدمة والمصففة والوقت المتاح", "دفع عربون بالبطاقة، أو الدفع في الصالون", "الانضمام إلى حصة بمقاعد محدودة، تُدفع لكل فصل أو شهرياً", "عند الإلغاء في الوقت المحدد يُستردّ العربون فوراً"},
		Owner:     []string{"تقويم يومي بعمود لكل مصففة", "لا حجوزات مزدوجة: الأوقات المتاحة تُحسب من ساعات عملك وحجوزات كل مصففة", "جدول الغد يصلك بالبريد الإلكتروني كل مساء", "عند نقل حجز أو إلغائه يصل العميل بريد إلكتروني"}},
	{ID: "shop", Tab: "المتاجر", Example: "store-uae",
		Customers: []string{"التصفح حسب الفئة مع البحث والتصفية", "اختيار مقاس أو خيار له سعره ومخزونه", "الدفع بالبطاقة أو نقداً عند الاستلام، مع رموز الخصم", "اختيار تاريخ التوصيل للكعك أو الزهور المصنوعة حسب الطلب"},
		Owner:     []string{"كل طلب مع حالته في لوحتك", "رسوم توصيل، وتوصيل مجاني فوق مبلغ تحدده", "مخزون لكل خيار من خيارات المنتج", "فواتير ضريبية بعد إضافة رقم التسجيل الضريبي"}},
	{ID: "home", Tab: "الخدمات المنزلية", Example: "home-service-uae",
		Customers: []string{"اختيار الخدمة والمنطقة وفترة الوصول", "إضافة صورة للمشكلة", "حجز زيارات أسبوعية أو كل أسبوعين تُدفع بالبطاقة تلقائياً", "متابعة الفريق على الخريطة يوم الزيارة"},
		Owner:     []string{"عدد محدد من الفرق لكل فترة، فلا تتجاوز الحجوزات طاقتك", "صفحة على الهاتف لكل فريق: في الطريق، وصل، اكتمل، استُلم النقد", "رسوم إضافية حسب المنطقة تُضاف إلى السعر", "الإلغاء قبل المهلة التي تحددها يُستردّ مبلغه تلقائياً"}},
	{ID: "tours", Tab: "الجولات والتأجير", Example: "reservation-uae",
		Customers: []string{"حجز مقاعد في رحلة بتاريخ محدد، بسعر للبالغين وسعر للأطفال", "استئجار سيارة أو معدات باليوم، مع سعر أسبوعي", "إضافات مثل مقعد طفل أو التوصيل", "قسيمة تُعرض يوم الرحلة"},
		Owner:     []string{"المقاعد والمخزون تُحسب من الحجوزات، فلا بيع زائد", "عربون عبر الإنترنت والباقي يوم الرحلة", "مبلغ تأمين كحجز على البطاقة تحرّره أو تخصم منه عند الإرجاع", "رحلات الغد وعمليات التسليم والإرجاع تصلك بالبريد الإلكتروني"}},
	{ID: "property", Tab: "الوسطاء العقاريون", Example: "listings-uae",
		Customers: []string{"البحث حسب البيع أو الإيجار والمنطقة وعدد الغرف والسعر", "رقم التصريح ورمز QR ظاهران في كل إعلان", "طلب معاينة أو طرح سؤال دون تسجيل الدخول", "الاتصال بالوكيل أو مراسلته على واتساب من صفحة الإعلان"},
		Owner:     []string{"العملاء المحتملون في لوحتك مع حالة المتابعة", "المعاينات في تقويم بعمود لكل وكيل", "الإعلان الذي لا يحمل رقم تصريح يبقى مخفياً", "ملخص يومي بالبريد الإلكتروني"}},
	{ID: "services", Tab: "خدمات الأعمال", Example: "quote-portal-uae",
		Customers: []string{"إرسال استفسار مع التاريخ المطلوب والميزانية", "قراءة عرض السعر وقبوله عبر الإنترنت", "دفع العربون والباقي بالبطاقة أو بالتحويل البنكي", "متابعة سير العمل ومشاركة المستندات في بوابة خاصة"},
		Owner:     []string{"كتابة عروض الأسعار في لوحتك، مع إضافة ضريبة 5% أو شمولها", "سجل مدفوعات لكل عرض سعر", "يصل العميل بريد إلكتروني عند تحديث عرض السعر", "استرداد مدفوعات البطاقة عند إلغاء العرض، إن اخترت ذلك"}},
	{ID: "clinics", Tab: "العيادات والزوار بلا موعد", Example: "clinic-queue-uae",
		Customers: []string{"أخذ رقم من الهاتف عبر رمز QR أو من جهاز الاستقبال", "معرفة عدد من قبلهم والانتظار المتوقع مباشرة", "رسالة واحدة على واتساب عندما يكون قبلهم مريضان", "متابعة الدور بالعربية أو الإنجليزية"},
		Owner:     []string{"شاشة لقاعة الانتظار على التلفاز تنادي الأرقام إلى الغرف", "نداء التالي أو إعادة النداء أو تسجيل الغياب من صفحة الموظفين", "الطابور يبدأ فارغاً كل صباح", "عدد المرضى في اليوم ومتوسط الانتظار بالبريد كل ليلة"}},
}

// siteTrades fills the trades with their demos; a trade whose demo is not
// in the gallery is left out.
func (s *Site) siteTrades(cards []galleryCard, ar bool) []trade {
	byName := map[string]galleryCard{}
	for _, c := range cards {
		byName[c.Name] = c
	}
	var out []trade
	list, shots, phones, query := trades, screensWide, screens, ""
	if ar {
		list, shots, phones, query = tradesAR, screensWideAR, screensAR, "?lang=ar"
	}
	for _, t := range list {
		c, ok := byName[t.Example]
		if !ok {
			continue
		}
		t.Screen, t.Phone, t.DemoURL, t.AdminURL = shots[t.Example], phones[t.Example], c.DemoURL+"/"+query, c.AdminURL
		out = append(out, t)
	}
	return out
}

// suits joins the kinds of business a template suits into one sentence
// part: "beauty salons and barbers, spas and clinics".
func suits(kinds []string) string {
	out := ""
	for i, k := range kinds {
		r := []rune(k)
		if len(r) > 1 && unicode.IsUpper(r[0]) && unicode.IsLower(r[1]) {
			r[0] = unicode.ToLower(r[0])
		}
		if i > 0 {
			out += ", "
		}
		out += string(r)
	}
	return out
}
