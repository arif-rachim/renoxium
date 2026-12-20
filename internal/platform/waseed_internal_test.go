package platform

import (
	"fmt"
	"strings"
	"testing"
)

// The seed's pricing is text, so it must follow the constants the site
// shows: change a price and this test points at the seed.
func TestRenoxiumSeedPricing(t *testing.T) {
	var pricing string
	for _, e := range seedSections(renoxiumSeed) {
		if e.Title == "Pricing" {
			pricing = e.Body
		}
	}
	for _, want := range []string{
		fmt.Sprintf("takes %d%% of each card payment", FreePlanFeePercent),
		fmt.Sprintf("on AED 1,000 of card sales Renoxium takes AED %d", 1000*FreePlanFeePercent/100),
		fmt.Sprintf("A shop includes %d staff", ShopStaff),
		fmt.Sprintf("AED %d a month per app, %d staff included, each extra staff member AED %d a month", WorkAppPriceAED, WorkAppUsers, WorkSeatPriceAED),
		fmt.Sprintf("up to %d apps", AppsPerPlan[planFree]),
		fmt.Sprintf("with up to %d apps", MaxAppsPerOwner),
	} {
		if !strings.Contains(pricing, want) {
			t.Errorf("seed pricing lacks %q (update internal/platform/waseed/renoxium.md)", want)
		}
	}
}
