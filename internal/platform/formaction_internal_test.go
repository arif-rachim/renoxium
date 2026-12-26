package platform

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// A redirect after a form may only go where the pages' form-action lets
// browsers go; anything else opens from a page of the app's own.
func TestFormTargetAllowed(t *testing.T) {
	p := &Platform{cfg: Config{AppsDomain: "renoxium.test", PublicScheme: "https"}}
	r := httptest.NewRequest("POST", "https://shop.renoxium.test/pay", nil)
	for target, want := range map[string]bool{
		"/thanks": true, "https://shop.renoxium.test/x": true, "https://shop--id.renoxium.test/login": true,
		"https://checkout.stripe.com/c/pay/1": true, "https://wa.me/971500000000": true,
		"https://pay.shop.example/c/1": false, "https://other.renoxium.test/": false, "javascript:alert(1)": true,
	} {
		if got := p.formTargetAllowed("shop", Live, r, target); got != want {
			t.Errorf("%s: %v, want %v", target, got, want)
		}
	}
	out := leavePage(`https://pay.shop.example/c/1?a="b"`)
	if out.status != 200 || strings.Contains(string(out.body), `"b"`) || !strings.Contains(string(out.body), "url=https://pay.shop.example/c/1") {
		t.Fatalf("leave page: %s", out.body)
	}
}
