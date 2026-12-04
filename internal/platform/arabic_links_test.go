package platform_test

import (
	"html"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/examples"
	"github.com/arif-rachim/renoxium/internal/appdef"
)

var hrefRE = regexp.MustCompile(`\bhref="([^"]*)"`)

// The examples wrote href="/?c={{.value}}{{$.amp}}" with amp "&lang=ar":
// html/template escaped it into the value (/?c=Amber%26lang%3dar), so a
// category link on an Arabic page opened the English page with an empty
// category. Every example with Arabic pages keeps lang=ar as its own
// parameter, and a category link from the Arabic home page opens the
// Arabic page of that category.
func TestArabicCategoryLinksStayArabic(t *testing.T) {
	withCategories := map[string]bool{"store-uae": true, "home-service-uae": true, "reservation-uae": true, "listings-uae": true}
	for _, ex := range examples.All() {
		def, problems := appdef.Parse(ex.JSON)
		if len(problems) > 0 || def.SEO == nil || !slices.Contains(def.SEO.Languages, "ar") {
			continue
		}
		t.Run(ex.Name, func(t *testing.T) {
			e := newExampleEnv(t, ex.Name, func(def *appdef.App) {
				if ex.Name == "home-service-uae" { // the boutique layout has no category tabs
					def.Seed["business"][0]["font"] = "modern"
				}
			})
			home := e.get("/?lang=ar", "")
			if home.Status != 200 {
				t.Fatalf("GET /?lang=ar: %d", home.Status)
			}
			var category *url.URL
			for _, m := range hrefRE.FindAllStringSubmatch(home.Body, -1) {
				href := html.UnescapeString(m[1])
				if low := strings.ToLower(href); strings.Contains(low, "%26") && strings.Contains(low, "%3d") && !strings.Contains(low, "next=") {
					t.Errorf("link with an escaped & and = in a value: %s", href)
				}
				u, err := url.Parse(href)
				if err != nil || !strings.HasPrefix(href, "/") || strings.HasPrefix(href, "/_rx/") || category != nil {
					continue
				}
				q := u.Query()
				for _, k := range []string{"c", "type", "purpose", "category"} {
					if _, ok := q[k]; ok {
						category = u
					}
				}
			}
			if category == nil {
				if withCategories[ex.Name] {
					t.Fatal("no category link on the Arabic home page")
				}
				return
			}
			if category.Query().Get("lang") != "ar" {
				t.Fatalf("category link %s drops lang=ar", category)
			}
			page := e.get(category.RequestURI(), "")
			if page.Status != 200 || !strings.Contains(page.Body, `lang="ar"`) {
				t.Fatalf("GET %s: %d, not the Arabic page", category.RequestURI(), page.Status)
			}
		})
	}
}
