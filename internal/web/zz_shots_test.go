//go:build shots

package web_test

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/platform"
)

// TestShotsDump saves the HTML of screens that need special data (WhatsApp
// inbox, calendar, pick, invitation, transfer offer) for a local design audit.
// go test -tags shots -run TestShotsDump ./internal/web/  → $SHOTS_OUT/*.html
func TestShotsDump(t *testing.T) {
	out := os.Getenv("SHOTS_OUT")
	if out == "" {
		out = "/tmp/shots2"
	}
	os.MkdirAll(out, 0o755)
	a := newOwnerEnv(t)
	e := a.env
	owner := a.owner
	names := []string{"Fatima Al Mansoori from the Northern Emirates Trading Company", "Omar", "Layla Hassan", "Noura"}
	for i, n := range names {
		p := waPayload(fmt.Sprintf("wamid.s%d", i), fmt.Sprintf("97150123456%d", i), "Hello, do you deliver to Ras Al Khaimah tomorrow morning before 10? I need three bottles of Royal Oud for a wedding gift, please confirm the price with delivery.", time.Now().Add(-time.Duration(i)*time.Hour))
		p = strings.Replace(p, `"profile":{"name":"Fatima"}`, `"profile":{"name":"`+n+`"}`, 1)
		a.post(p, "app-secret")
	}
	a.idle()
	conv := a.conversation()
	save := func(c *http.Client, name, path string) {
		r, err := c.Get(e.base + path)
		if err != nil {
			t.Fatal(err)
		}
		body := read(t, r)
		body = strings.Replace(body, "<head>", `<head><base href="`+e.base+`/">`, 1)
		os.WriteFile(filepath.Join(out, name+".html"), []byte(body), 0o644)
		t.Logf("%s %s %d", name, path, r.StatusCode)
	}
	save(owner, "wa_inbox", "/account/whatsapp")
	save(owner, "wa_conversation", fmt.Sprintf("/account/whatsapp/%d", conv))
	save(owner, "wa_agent", "/account/whatsapp/agent")

	publishSalon(e, owner, "salma-salon-and-beauty-lounge")
	cal := "/apps/salma-salon-and-beauty-lounge/t/bookings/calendar"
	save(owner, "calendar_week", cal+"?date=2026-12-03")
	save(owner, "calendar_day", cal+"?view=day&date=2026-12-03")
	save(owner, "calendar_month", cal+"?view=month&date=2026-12-03")

	pk, err := e.p.SavePickFor("salma-salon-and-beauty-lounge", platform.Pick{URL: "/?x=1", Note: "make the booking button bigger and gold, it is hard to see on my phone", Element: platform.PickElement{Src: "bookings:1", Tag: "h2", Text: "Book an appointment with our senior stylist today"},
		Trail: []platform.PickStep{{URL: "/", Text: "Home"}}})
	if err != nil {
		t.Fatal(err)
	}
	save(owner, "pick", "/pick/"+pk.Code)

	// An editor invitation and a transfer offer, seen by the invited person.
	v := url.Values{"csrf": {e.csrf(owner, "/apps/salma-salon-and-beauty-lounge/members")}, "email": {"sara@salon.ae"}, "role": {"editor"}}
	owner.PostForm(e.base+"/apps/salma-salon-and-beauty-lounge/members", v)
	link := regexp.MustCompile(`/invite/[A-Za-z0-9_-]+`).FindString(e.mail.last(t, "sara@salon.ae", "editor_invite").Text)
	sara := e.browser()
	e.signup(sara, "sara@salon.ae")
	save(sara, "invite", link)
	sara.PostForm(e.base+link, url.Values{"csrf": {e.csrf(sara, link)}})
	owner.PostForm(e.base+"/apps/salma-salon-and-beauty-lounge/transfer", url.Values{"csrf": {e.csrf(owner, "/apps/salma-salon-and-beauty-lounge/transfer")}, "to": {"sara@salon.ae"}, "confirm": {"salma-salon-and-beauty-lounge"}})
	tlink := regexp.MustCompile(`/transfer/[A-Za-z0-9_-]+`).FindString(e.mail.last(t, "sara@salon.ae", "transfer_offer").Text)
	save(sara, "transfer_offer", tlink)
	save(owner, "transfer_pending", "/apps/salma-salon-and-beauty-lounge/transfer")
	save(owner, "members_with_editor", "/apps/salma-salon-and-beauty-lounge/members")

	se, _ := newSignupEnv(t, true)
	fc := se.browser()
	se.signup(fc, "florist@shop.test")
	r, _ := fc.Get(se.base + "/account/whatsapp/connect")
	body := read(t, r)
	os.WriteFile(filepath.Join(out, "wa_connect.html"), []byte(body), 0o644)
	t.Logf("wa_connect %d", r.StatusCode)
}
