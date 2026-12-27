package examples

import (
	"embed"
	"sort"
)

// Photos for the template demos only. The templates themselves keep empty
// image seeds, so an agent copying one (get_example) uploads the owner's
// own photos; the platform uploads these to the demo-<example> apps after
// every reset instead. Sources and licences are in demo-images/CREDITS.md.

//go:embed demo-images/*.webp demo-images/*.png
var demoImages embed.FS

// DemoImageSet gives some rows of one table photos in a demo: Rows maps the
// value of Key in a seed row to that row's image columns and their files in
// demo-images/.
type DemoImageSet struct {
	Table string
	Key   string
	Rows  map[string]map[string]string
}

var demoImageSets = map[string][]DemoImageSet{
	"catering-uae": {{Table: "business", Key: "name", Rows: map[string]map[string]string{
		"Majlis Table": {"hero_image": "catering-hero.png", "dessert_image": "catering-plate-dessert.png", "mezze_image": "catering-plate-mezze.png", "story_image": "catering-story.webp"},
	}}, {Table: "packages", Key: "name", Rows: map[string]map[string]string{
		"Office Lunch":     {"image": "catering-plate-office.png"},
		"Majlis Gathering": {"image": "catering-plate-majlis.png"},
		"Grand Feast":      {"image": "catering-plate-feast.png"},
	}}},
	"garage-uae": {{Table: "business", Key: "name", Rows: map[string]map[string]string{
		"Redline Garage": {"hero_image": "garage-car.png", "story_image": "garage-story.webp"},
	}}, {Table: "services", Key: "name", Rows: map[string]map[string]string{
		"Foam wash":             {"image": "garage-wash.webp"},
		"Interior deep clean":   {"image": "garage-interior.webp"},
		"Polish & ceramic coat": {"image": "garage-polish.webp"},
		"Oil & filter service":  {"image": "garage-service.webp"},
		"Brake check & pads":    {"image": "garage-brakes.webp"},
	}}},
	"florist-uae": {{Table: "business", Key: "name", Rows: map[string]map[string]string{
		"Violette": {"hero_image": "fl-cut-bouquet.png", "story_image": "fl-studio.webp"},
	}}, {Table: "products", Key: "name", Rows: map[string]map[string]string{
		"Lilac Dream":         {"image": "fl-lilac.webp"},
		"Blush Peonies":       {"image": "fl-peony.webp"},
		"Cloud of Carnations": {"image": "fl-blush.webp"},
		"Violet Tulips":       {"image": "fl-tulips.webp"},
		"Garden Hatbox":       {"image": "fl-hatbox.webp"},
		"Midnight Romance":    {"image": "fl-romance.webp"},
		"White Orchid":        {"image": "fl-orchid.webp"},
		"Rose Birthday Cake":  {"image": "fl-cake.webp"},
		"Lavender Pot":        {"image": "fl-lavender.webp"},
	}}},
	"wholesale-uae": {{Table: "business", Key: "name", Rows: map[string]map[string]string{
		"Souq Supply Co.": {"hero_image": "ws-hero.webp", "band_image": "ws-band.webp", "story_image": "ws-warehouse.webp"},
	}}, {Table: "products", Key: "name", Rows: map[string]map[string]string{
		"Extra virgin olive oil":      {"image": "ws-olive-oil.webp"},
		"Medjool dates":               {"image": "ws-dates.webp"},
		"Black pepper, whole":         {"image": "ws-pepper.webp"},
		"Seven spice blend":           {"image": "ws-herbs.webp"},
		"Sidr honey":                  {"image": "ws-honey.webp"},
		"Aged basmati rice":           {"image": "ws-rice.webp"},
		"Pulses & grains mix":         {"image": "ws-grains.webp"},
		"Arabica beans, medium roast": {"image": "ws-coffee.webp"},
	}}},
	"dental-uae": {{Table: "business", Key: "name", Rows: map[string]map[string]string{
		"Lumen Clinic": {"hero_image": "lumen-hero.webp", "story_image": "lumen-room.webp"},
	}}, {Table: "treatments", Key: "name", Rows: map[string]map[string]string{
		"Check-up & hygiene clean":    {"image": "lumen-checkup.webp"},
		"Teeth whitening":             {"image": "lumen-whitening.webp"},
		"Clear aligners consultation": {"image": "lumen-aligners.webp"},
		"Signature hydrating facial":  {"image": "lumen-facial.webp"},
		"Skin renewal peel":           {"image": "lumen-skin.webp"},
		"Laser hair removal":          {"image": "lumen-laser.webp"},
	}}},
	"kids-uae": {{Table: "business", Key: "name", Rows: map[string]map[string]string{
		"Little Meadow": {"story_image": "kids-story.webp"},
	}}, {Table: "programs", Key: "name", Rows: map[string]map[string]string{
		"Little Sprouts nursery":       {"image": "kids-nursery.webp"},
		"Seedlings pre-KG":             {"image": "kids-phonics.webp"},
		"Messy art club":               {"image": "kids-art.webp"},
		"Little explorers garden club": {"image": "kids-nature.webp"},
		"Montessori maths & STEM":      {"image": "kids-montessori.webp"},
		"Homework & reading club":      {"image": "kids-tutoring.webp"},
	}}},
	"pet-uae": {{Table: "business", Key: "name", Rows: map[string]map[string]string{
		"Sage & Paw": {"hero_image": "pet-hero-dog.png", "cat_image": "pet-cat.png", "puppy_image": "pet-puppy.png", "story_image": "pet-story.webp"},
	}}, {Table: "services", Key: "name", Rows: map[string]map[string]string{
		"Bath & blow-dry":   {"image": "pet-blowdry.webp"},
		"Full groom":        {"image": "pet-trim.webp"},
		"Puppy first groom": {"image": "pet-puppy-cut.webp"},
		"Cat spa":           {"image": "pet-cat-spa.webp"},
		"De-shed treatment": {"image": "pet-brush.webp"},
	}}, {Table: "suites", Key: "name", Rows: map[string]map[string]string{
		"Cosy room":    {"image": "pet-suite-cosy.webp"},
		"Deluxe suite": {"image": "pet-suite-deluxe.webp"},
		"Cat lounge":   {"image": "pet-suite-cat.webp"},
	}}},
	"mealprep-uae": {{Table: "business", Key: "name", Rows: map[string]map[string]string{
		"Basil Box": {"hero_image": "mealprep-hero.png", "story_image": "mealprep-story.webp"},
	}}, {Table: "meals", Key: "name", Rows: map[string]map[string]string{
		"Pineapple chicken bowl":    {"image": "mealprep-bowl-pineapple.png"},
		"Spicy chicken crunch":      {"image": "mealprep-bowl-chicken.png"},
		"Chicken caesar lite":       {"image": "mealprep-bowl-caesar.png"},
		"Falafel & beetroot hummus": {"image": "mealprep-bowl-falafel.png"},
		"Salmon poke":               {"image": "mealprep-bowl-poke.png"},
		"Sesame salmon salad":       {"image": "mealprep-bowl-salmon.png"},
	}}},
	"gym-uae": {{Table: "business", Key: "name", Rows: map[string]map[string]string{
		"Grit House": {"hero_image": "gym-floor.webp", "athlete_image": "gym-athlete.png", "story_image": "gym-story.webp"},
	}}, {Table: "programs", Key: "name", Rows: map[string]map[string]string{
		"Strength Club":   {"image": "gym-strength.webp"},
		"HIIT 45":         {"image": "gym-hiit.webp"},
		"Boxing Basics":   {"image": "gym-boxing.webp"},
		"Lower Body Burn": {"image": "gym-legs.webp"},
		"Mobility Flow":   {"image": "gym-mobility.webp"},
	}}},
	"laundry-uae": {{Table: "business", Key: "name", Rows: map[string]map[string]string{
		"Fold & Co.": {"hero_image": "laundry-hero.webp", "story_image": "laundry-story.webp", "hanging_image": "laundry-hanging.webp"},
	}}},
	"salon-uae": {{Table: "business", Key: "name", Rows: map[string]map[string]string{
		"Reyan Spa": {"hero_image": "salon-hero.webp", "story_image": "salon-story.webp", "interior_image": "salon-interior.webp"},
	}}, {Table: "services", Key: "name", Rows: map[string]map[string]string{
		"Blow-dry":             {"image": "salon-blow-dry.webp"},
		"Haircut & styling":    {"image": "salon-haircut.webp"},
		"Root colour":          {"image": "salon-hair-colour.webp"},
		"Signature facial":     {"image": "salon-facial.webp"},
		"Face & scalp massage": {"image": "salon-face-massage.webp"},
		"Gel manicure":         {"image": "salon-gel-manicure.webp"},
		"Nail art":             {"image": "salon-nail-art.webp"},
		"Hot stone massage":    {"image": "salon-hot-stone.webp"},
	}}},
	"restaurant-uae": {{Table: "restaurant", Key: "name", Rows: map[string]map[string]string{
		"Sumac House": {"hero_image": "restaurant-mixed-grill.webp", "story_image": "restaurant-story.webp"},
	}}, {Table: "dishes", Key: "name", Rows: map[string]map[string]string{
		"Hummus with warm bread": {"image": "restaurant-hummus.webp"},
		"Fattoush":               {"image": "restaurant-fattoush.webp"},
		"Falafel plate":          {"image": "restaurant-falafel.webp"},
		"Charcoal mixed grill":   {"image": "restaurant-mixed-grill.webp"},
		"Half grilled chicken":   {"image": "restaurant-grilled-chicken.webp"},
		"Chicken machboos":       {"image": "restaurant-machboos.webp"},
		"Lamb biryani":           {"image": "restaurant-lamb-biryani.webp"},
		"Kunafa":                 {"image": "restaurant-kunafa.webp"},
		"Mint lemonade":          {"image": "restaurant-mint-lemonade.webp"},
	}}},
	"store-uae": {{Table: "store", Key: "name", Rows: map[string]map[string]string{
		"Al Noor Perfumes": {"hero_image": "store-hero.webp", "story_image": "store-story.webp", "decor_image": "store-flower-frangipani.png"},
	}}, {Table: "products", Key: "name", Rows: map[string]map[string]string{
		"Royal Oud":    {"image": "store-royal-oud.webp", "image2": "store-bakhoor.webp", "image3": "store-hero.webp"},
		"White Musk":   {"image": "store-white-musk.webp"},
		"Amber Night":  {"image": "store-amber-night.webp"},
		"Oud Gift Set": {"image": "store-oud-gift-set.webp"},
	}}},
	"booking-uae": {
		{Table: "business", Key: "name", Rows: map[string]map[string]string{
			"Lamsa Beauty Lounge": {"hero_image": "booking-hero.webp", "story_image": "booking-story.webp", "interior_image": "booking-moroccan-bath.webp"},
		}},
		{Table: "services", Key: "name", Rows: map[string]map[string]string{
			"Haircut & Blow-dry":      {"image": "booking-haircut.webp"},
			"Root Colour":             {"image": "booking-hair-colour.webp"},
			"Classic Manicure":        {"image": "booking-manicure.webp"},
			"Gel Manicure & Pedicure": {"image": "booking-gel-nails.webp"},
			"Signature Facial":        {"image": "booking-facial.webp"},
			"Moroccan Bath":           {"image": "booking-moroccan-bath.webp"},
		}},
		{Table: "classes", Key: "name", Rows: map[string]map[string]string{
			"Everyday Makeup Workshop": {"image": "booking-makeup-class.webp"},
			"Kids' Braiding Club":      {"image": "booking-braiding-class.webp"},
		}},
	},
	"home-service-uae": {{Table: "business", Key: "name", Rows: map[string]map[string]string{
		"Bayti Home Services": {"hero_image": "home-hero.webp", "story_image": "home-story.webp", "interior_image": "home-sofa.webp"},
	}}, {Table: "services", Key: "name", Rows: map[string]map[string]string{
		"Home cleaning":                       {"image": "home-cleaning.webp"},
		"Deep cleaning (1-bedroom apartment)": {"image": "home-deep-cleaning.webp"},
		"Sofa shampoo cleaning":               {"image": "home-sofa.webp"},
		"AC service":                          {"image": "home-ac.webp"},
		"Handyman":                            {"image": "home-handyman.webp"},
		"Pest control (apartment)":            {"image": "home-pest-control.webp"},
	}}},
	"reservation-uae": {{Table: "business", Key: "name", Rows: map[string]map[string]string{
		"Sahara Bay Tours & Rentals": {"hero_image": "tour-hero.webp", "hero_front": "tour-hero-front.png", "story_image": "tour-story.webp"},
	}}, {Table: "items", Key: "name", Rows: map[string]map[string]string{
		"Evening Desert Safari with BBQ Dinner": {"image": "tour-safari.webp"},
		"Marina Dhow Dinner Cruise":             {"image": "tour-dhow.webp"},
		"Sunset Yacht Trip":                     {"image": "tour-yacht.webp"},
		"Nissan Sunny":                          {"image": "car-sedan.webp"},
		"Nissan Patrol":                         {"image": "car-suv.webp"},
		"Gold Chiavari Chair":                   {"image": "party-chairs.webp"},
		"Arabic Majlis Tent 5 x 5 m":            {"image": "party-majlis-tent.webp"},
		"Bouncy Castle 4 x 4 m":                 {"image": "party-bouncy-castle.webp"},
	}}},
	"quote-portal-uae": {{Table: "business", Key: "name", Rows: map[string]map[string]string{
		"Bayan Business Setup": {"hero_image": "quote-hero.webp", "story_image": "quote-story.webp"},
	}}, {Table: "packages", Key: "name", Rows: map[string]map[string]string{
		"Mainland LLC company setup": {"image": "quote-mainland.webp"},
		"Free-zone company setup":    {"image": "quote-free-zone.webp"},
		"Golden Visa application":    {"image": "quote-golden-visa.webp"},
		"Trade licence renewal":      {"image": "quote-licence-renewal.webp"},
		"VAT registration":           {"image": "quote-vat.webp"},
		"Monthly bookkeeping":        {"image": "quote-bookkeeping.webp"},
	}}},
	"delivery-tracking": {{Table: "shop", Key: "name", Rows: map[string]map[string]string{
		"Jouri Flowers": {"hero_image": "delivery-hero.webp", "story_image": "delivery-story.webp"},
	}}, {Table: "deliveries", Key: "code", Rows: map[string]map[string]string{
		"ABC123": {"image": "delivery-peony.webp"},
		"ROSE24": {"image": "delivery-roses.webp"},
		"ORCH88": {"image": "delivery-orchid.webp"},
		"TULIP5": {"image": "delivery-tulips.webp"},
		"BDAY07": {"image": "delivery-birthday.webp"},
	}}},
	"clinic-queue-uae": {{Table: "clinic", Key: "name", Rows: map[string]map[string]string{
		"Shifa Family Clinic": {"hero_image": "clinic-hero.webp", "story_image": "clinic-story.webp", "interior_image": "clinic-interior.webp"},
	}}},
	"listings-uae": {{Table: "agency", Key: "name", Rows: map[string]map[string]string{
		"Marsa Homes": {"hero_image": "listings-hero.webp", "story_image": "listings-story.webp", "interior_image": "listing-living-room.webp"},
	}}, {Table: "listings", Key: "reference", Rows: map[string]map[string]string{
		"MH-1001": {"image1": "listing-living-room.webp", "image2": "listing-kitchen.webp", "image3": "listing-bedroom.webp", "permit_qr": "listings-permit-qr.webp"},
		"MH-1002": {"image1": "listing-apartment-1.webp", "image2": "listing-kitchen.webp", "permit_qr": "listings-permit-qr.webp"},
		"MH-1003": {"image1": "listing-apartment-2.webp", "image2": "listing-bedroom.webp", "permit_qr": "listings-permit-qr.webp"},
		"MH-1004": {"image1": "listing-villa-1.webp", "image2": "listing-living-room.webp", "permit_qr": "listings-permit-qr.webp"},
		"MH-1005": {"image1": "listing-burj-view.webp", "image2": "listing-apartment-3.webp", "permit_qr": "listings-permit-qr.webp"},
		"MH-1006": {"image1": "listing-townhouse.webp", "image2": "listing-kitchen.webp", "permit_qr": "listings-permit-qr.webp"},
		"MH-1007": {"image1": "listing-villa-2.webp", "image2": "listing-bedroom.webp", "permit_qr": "listings-permit-qr.webp"},
		"MH-1008": {"image1": "listing-office.webp", "permit_qr": "listings-permit-qr.webp"},
		"MH-1009": {"image1": "listing-villa-3.webp"},
		"MH-1010": {"image1": "listing-apartment-3.webp", "image2": "listing-bedroom.webp", "permit_qr": "listings-permit-qr.webp"},
		"MH-1011": {"image1": "listing-apartment-1.webp", "image2": "listing-living-room.webp", "permit_qr": "listings-permit-qr.webp"},
		"MH-1012": {"image1": "listing-retail.webp", "permit_qr": "listings-permit-qr.webp"},
	}}},
}

// extraDemoImages are photos only the demo's extra rows use (internal/platform's
// demoExtras, e.g. the four products store-uae's demo adds), so the demo-images
// check knows them.
var extraDemoImages = []string{"store-bakhoor.webp", "store-musk-tahara.webp", "store-amber-oud.webp", "store-discovery-set.webp"}

// DemoImages returns the photo sets of an example's demo, nil for none.
func DemoImages(example string) []DemoImageSet { return demoImageSets[example] }

// DemoImage returns a demo photo by its file name in demo-images/.
func DemoImage(file string) ([]byte, error) { return demoImages.ReadFile("demo-images/" + file) }

// DemoImageFiles lists every demo photo file, sorted.
func DemoImageFiles() []string {
	entries, _ := demoImages.ReadDir("demo-images")
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.Name())
	}
	sort.Strings(out)
	return out
}

// brandAliases are short forms of an example business's name that its
// texts use besides the full name (in English and Arabic), such as "Welcome
// to Reyan" for Reyan Spa. A copy for a real business gets its own name in
// their place.
var brandAliases = map[string][]string{
	"salon-uae":  {"Reyan", "ريان"},
	"garage-uae": {"Redline"},
}

// BrandAliases gives the short forms of an example business's name.
func BrandAliases(example string) []string { return brandAliases[example] }
