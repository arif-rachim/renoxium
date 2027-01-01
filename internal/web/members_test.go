package web_test

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/internal/appdef"
)

var inviteRE = regexp.MustCompile(`/(invite|transfer)/([A-Za-z0-9_-]+)`)

// countMail counts the emails with a tag sent to an address.
func countMail(e *env, to, tag string) int {
	if e.mail.wait != nil {
		e.mail.wait()
	}
	e.mail.mu.Lock()
	defer e.mail.mu.Unlock()
	n := 0
	for _, m := range e.mail.sent {
		if m.To == to && m.Tag == tag {
			n++
		}
	}
	return n
}

// editorEnv is a published app "omar-shop" owned by omar@shop.ae.
func editorEnv(t *testing.T) (*env, *http.Client) {
	e := newEnv(t)
	owner := e.browser()
	e.signup(owner, "omar@shop.ae")
	e.publishDef(owner, "omar-shop", &appdef.App{
		Tables:    []appdef.Table{{Name: "products", Columns: []appdef.Column{{Name: "name", Type: "text"}}}},
		Seed:      map[string][]map[string]any{"products": {{"name": "Oud"}}},
		Templates: map[string]string{"t": "shop"}, Routes: []appdef.Route{{Method: "GET", Path: "/", Template: "t"}}})
	return e, owner
}

// invite invites addr as an editor and returns the link's path.
func invite(t *testing.T, e *env, owner *http.Client, addr string, mayPublish bool) string {
	t.Helper()
	v := url.Values{"csrf": {e.csrf(owner, "/apps/omar-shop/members")}, "email": {addr}, "role": {"editor"}}
	if mayPublish {
		v.Set("may_publish", "1")
	}
	r, _ := owner.PostForm(e.base+"/apps/omar-shop/members", v)
	if body := read(t, r); r.StatusCode != 303 {
		t.Fatalf("invite: %d %s", r.StatusCode, body)
	}
	m := inviteRE.FindString(e.mail.last(t, addr, "editor_invite").Text)
	if m == "" {
		t.Fatal("no link in the invitation")
	}
	return m
}

func TestMembersInviteEditor(t *testing.T) {
	e, owner := editorEnv(t)
	link := invite(t, e, owner, "sara@shop.ae", false)
	if r, _ := owner.Get(e.base + "/apps/omar-shop/members"); !strings.Contains(read(t, r), "invited, not accepted yet") {
		t.Fatal("pending invitation not shown")
	}

	// Another account cannot accept it.
	other := e.browser()
	e.signup(other, "nadia@shop.ae")
	if r, _ := other.Get(e.base + link); !strings.Contains(read(t, r), "This invitation is for sara@shop.ae") {
		t.Fatal("wrong account not told")
	}
	if r, _ := other.PostForm(e.base+link, url.Values{"csrf": {e.csrf(other, "/")}}); r.StatusCode != 400 {
		t.Fatalf("wrong account accepted: %d", r.StatusCode)
	}
	if r, _ := other.Get(e.base + "/apps/omar-shop"); r.StatusCode != 404 {
		t.Fatalf("wrong account got in: %d", r.StatusCode)
	}

	sara := e.browser()
	e.signup(sara, "sara@shop.ae")
	if r, _ := sara.Get(e.base + link); !strings.Contains(read(t, r), "can see and change all of this app's data") {
		t.Fatal("invite page without the data warning")
	}
	if r, _ := sara.PostForm(e.base+link, url.Values{"csrf": {e.csrf(sara, link)}}); r.StatusCode != 303 || r.Header.Get("Location") != "/apps/omar-shop" {
		t.Fatalf("accept: %d", r.StatusCode)
	}
	if countMail(e, "omar@shop.ae", "editor_joined") != 1 {
		t.Fatal("owner not told the editor joined")
	}
	// The link works once.
	if r, _ := sara.Get(e.base + link); r.StatusCode != 404 {
		t.Fatalf("used link: %d", r.StatusCode)
	}

	get := func(c *http.Client, path string) (int, string) {
		r, _ := c.Get(e.base + path)
		return r.StatusCode, read(t, r)
	}
	if code, page := get(sara, "/"); code != 200 || !strings.Contains(page, "Shared with you") || !strings.Contains(page, "Editor") {
		t.Fatal("console does not show the app as Editor")
	}
	if code, page := get(sara, "/apps/omar-shop"); code != 200 || !strings.Contains(page, "You are an editor of this app") || strings.Contains(page, "/apps/omar-shop/payments") {
		t.Fatalf("editor overview: %d", code)
	}
	for _, path := range []string{"/apps/omar-shop/preview", "/apps/omar-shop/t/products", "/apps/omar-shop/activity", "/apps/omar-shop/notifications"} {
		if code, _ := get(sara, path); code != 200 && code != 303 {
			t.Errorf("editor %s: %d", path, code)
		}
	}
	for _, path := range []string{"/apps/omar-shop/payments", "/apps/omar-shop/plan", "/apps/omar-shop/domain", "/apps/omar-shop/connections", "/apps/omar-shop/api",
		"/apps/omar-shop/members", "/apps/omar-shop/rename", "/apps/omar-shop/delete", "/apps/omar-shop/export", "/apps/omar-shop/transfer",
		"/apps/omar-shop/publish?version=1"} {
		if code, page := get(sara, path); code != 403 || !strings.Contains(page, "editor") {
			t.Errorf("editor reached %s: %d", path, code)
		}
	}

	// Allowed to publish, the editor publishes; the owner hears once an hour.
	r, _ := owner.PostForm(e.base+"/apps/omar-shop/members/publish", url.Values{"csrf": {e.csrf(owner, "/apps/omar-shop/members")}, "email": {"sara@shop.ae"}, "may_publish": {"1"}})
	if r.StatusCode != 303 {
		t.Fatalf("allow publishing: %d", r.StatusCode)
	}
	for i := 0; i < 2; i++ {
		path := "/apps/omar-shop/publish?version=1"
		r, _ := sara.PostForm(e.base+"/apps/omar-shop/publish", url.Values{"csrf": {e.csrf(sara, path)}, "version": {"1"}})
		if body := read(t, r); r.StatusCode != 200 || !strings.Contains(body, "is live") {
			t.Fatalf("editor publish: %d %s", r.StatusCode, body)
		}
	}
	if n := countMail(e, "omar@shop.ae", "editor_published"); n != 1 {
		t.Fatalf("publish notices: %d", n)
	}
	if _, page := get(owner, "/apps/omar-shop/activity"); !strings.Contains(page, "Member joined") || !strings.Contains(page, "Published") || !strings.Contains(page, "sara@shop.ae") {
		t.Fatal("activity page misses the editor's actions")
	}

	// Removing the editor ends access at once.
	owner.PostForm(e.base+"/apps/omar-shop/members/remove", url.Values{"csrf": {e.csrf(owner, "/apps/omar-shop/members")}, "email": {"sara@shop.ae"}})
	if code, _ := get(sara, "/apps/omar-shop"); code != 404 {
		t.Fatalf("removed editor: %d", code)
	}
}

func TestMembersInviteRules(t *testing.T) {
	e, owner := editorEnv(t)
	post := func(v url.Values) (int, string) {
		v.Set("csrf", e.csrf(owner, "/apps/omar-shop/members"))
		r, _ := owner.PostForm(e.base+"/apps/omar-shop/members", v)
		return r.StatusCode, read(t, r)
	}
	if code, body := post(url.Values{"email": {"omar@shop.ae"}, "role": {"editor"}}); code != 400 || !strings.Contains(body, "already own") {
		t.Fatalf("owner invited: %d", code)
	}
	if code, _ := post(url.Values{"email": {"sam@shop.ae"}}); code != 303 {
		t.Fatalf("staff: %d", code)
	}
	if code, body := post(url.Values{"email": {"sam@shop.ae"}, "role": {"editor"}}); code != 400 || !strings.Contains(body, "already staff") {
		t.Fatalf("staff invited as editor: %d", code)
	}
	// The older address still shows the page.
	if r, _ := owner.Get(e.base + "/apps/omar-shop/staff"); r.StatusCode != 200 {
		t.Fatalf("/staff: %d", r.StatusCode)
	}
	// Activity is for the owner and editors only.
	staff := e.browser()
	e.signup(staff, "sam@shop.ae")
	if r, _ := staff.Get(e.base + "/apps/omar-shop/activity"); r.StatusCode != 404 {
		t.Fatalf("staff activity: %d", r.StatusCode)
	}
}

func TestTransferApp(t *testing.T) {
	e, owner := editorEnv(t)
	link := invite(t, e, owner, "sara@shop.ae", false)
	sara := e.browser()
	e.signup(sara, "sara@shop.ae")
	sara.PostForm(e.base+link, url.Values{"csrf": {e.csrf(sara, link)}})

	offer := func(confirm string) (int, string) {
		r, _ := owner.PostForm(e.base+"/apps/omar-shop/transfer", url.Values{"csrf": {e.csrf(owner, "/apps/omar-shop/transfer")}, "to": {"sara@shop.ae"}, "confirm": {confirm}})
		return r.StatusCode, read(t, r)
	}
	if code, _ := offer("wrong"); code != 400 {
		t.Fatalf("unconfirmed offer: %d", code)
	}
	if code, body := offer("omar-shop"); code != 200 || !strings.Contains(body, "Offer sent") {
		t.Fatalf("offer: %d %s", code, body)
	}
	tlink := inviteRE.FindString(e.mail.last(t, "sara@shop.ae", "transfer_offer").Text)
	if r, _ := owner.Get(e.base + tlink); !strings.Contains(read(t, r), "This offer is for sara@shop.ae") {
		t.Fatal("owner could accept their own offer")
	}
	if r, _ := sara.PostForm(e.base+tlink, url.Values{"csrf": {e.csrf(sara, tlink)}}); r.StatusCode != 303 {
		t.Fatalf("accept transfer: %d %s", r.StatusCode, read(t, r))
	}
	if countMail(e, "omar@shop.ae", "transfer_done") != 1 {
		t.Fatal("old owner not told")
	}
	// Sara owns it now; Omar is an editor who may publish.
	if r, _ := sara.Get(e.base + "/apps/omar-shop/payments"); r.StatusCode != 200 {
		t.Fatalf("new owner payments: %d", r.StatusCode)
	}
	if r, _ := owner.Get(e.base + "/apps/omar-shop/payments"); r.StatusCode != 403 {
		t.Fatalf("old owner payments: %d", r.StatusCode)
	}
	if r, _ := owner.Get(e.base + "/apps/omar-shop/publish?version=1"); r.StatusCode != 200 {
		t.Fatalf("old owner publish page: %d", r.StatusCode)
	}
	if r, _ := sara.Get(e.base + "/apps/omar-shop/activity"); !strings.Contains(read(t, r), "Took over the app") {
		t.Fatal("transfer not in the activity log")
	}
}

// TestMembersByWhatsApp adds staff by WhatsApp number: the owner gets a link
// to send on WhatsApp, and the person signs in with that number to join.
func TestMembersByWhatsApp(t *testing.T) {
	e, owner := editorEnv(t)
	v := url.Values{"csrf": {e.csrf(owner, "/apps/omar-shop/members")}, "method": {"whatsapp"}, "country": {"AE"}, "phone": {"050 123 4567"}, "role": {"staff"}}
	r, _ := owner.PostForm(e.base+"/apps/omar-shop/members", v)
	loc := r.Header.Get("Location")
	if read(t, r); r.StatusCode != 303 || !strings.Contains(loc, "shared=") {
		t.Fatalf("add by number: %d %s", r.StatusCode, loc)
	}
	r, _ = owner.Get(e.base + loc)
	page := read(t, r)
	if !strings.Contains(page, "971501234567</strong>") || !strings.Contains(page, "https://wa.me/971501234567?text=") || !strings.Contains(page, "Send on WhatsApp") {
		t.Fatalf("share box missing:\n%s", page)
	}
	link := inviteRE.FindString(page[strings.Index(page, "invite-link"):])
	if link == "" || !strings.HasPrefix(link, "/invite/") {
		t.Fatal("no invitation link on the page")
	}
	// The share box is shown once per link: a reload of the plain page has none.
	if r, _ := owner.Get(e.base + "/apps/omar-shop/members"); strings.Contains(read(t, r), "Send on WhatsApp") {
		t.Fatal("share box shown without the redirect")
	}
	if r, _ := owner.Get(e.base + "/apps/omar-shop/members"); !strings.Contains(read(t, r), "has not opened the link yet") {
		t.Fatal("not-joined staff not marked")
	}

	// An email account cannot take it.
	other := e.browser()
	e.signup(other, "nadia@shop.ae")
	if r, _ := other.Get(e.base + link); !strings.Contains(read(t, r), "in to Renoxium with that WhatsApp number") {
		t.Fatal("wrong account not told to use the number")
	}

	// The number's owner signs in with WhatsApp and opens the app.
	staff := e.browser()
	e.signIn(staff, "+971501234567", "/")
	if r, _ := staff.Get(e.base + link); !strings.Contains(read(t, r), "Help run omar-shop") {
		t.Fatal("staff invite page")
	}
	if r, _ := staff.PostForm(e.base+link, url.Values{"csrf": {e.csrf(staff, link)}}); r.StatusCode != 303 || r.Header.Get("Location") != "/apps/omar-shop" {
		t.Fatalf("join: %d", r.StatusCode)
	}
	if r, _ := staff.Get(e.base + "/apps/omar-shop/t/products"); r.StatusCode != 200 {
		t.Fatalf("staff data: %d", r.StatusCode)
	}
	if r, _ := staff.Get(e.base + "/apps/omar-shop/payments"); r.StatusCode == 200 {
		t.Fatalf("staff payments: %d", r.StatusCode)
	}
	if r, _ := owner.Get(e.base + "/apps/omar-shop/members"); strings.Contains(read(t, r), "has not opened the link yet") {
		t.Fatal("joined staff still marked")
	}
	// Removing the number ends access.
	owner.PostForm(e.base+"/apps/omar-shop/members/remove", url.Values{"csrf": {e.csrf(owner, "/apps/omar-shop/members")}, "email": {"+971501234567"}})
	if r, _ := staff.Get(e.base + "/apps/omar-shop/t/products"); r.StatusCode != 404 {
		t.Fatalf("removed staff: %d", r.StatusCode)
	}
}

// TestMembersStaffLink: staff added by email get the invitation link too,
// and the owner can make a new one.
func TestMembersStaffLink(t *testing.T) {
	e, owner := editorEnv(t)
	r, _ := owner.PostForm(e.base+"/apps/omar-shop/members", url.Values{"csrf": {e.csrf(owner, "/apps/omar-shop/members")}, "email": {"sam@shop.ae"}})
	read(t, r)
	first := inviteRE.FindString(e.mail.last(t, "sam@shop.ae", "staff_invite").Text)
	if first == "" {
		t.Fatal("staff email has no invitation link")
	}
	r, _ = owner.PostForm(e.base+"/apps/omar-shop/members/link", url.Values{"csrf": {e.csrf(owner, "/apps/omar-shop/members")}, "email": {"sam@shop.ae"}})
	loc := r.Header.Get("Location")
	if read(t, r); r.StatusCode != 303 {
		t.Fatalf("new link: %d", r.StatusCode)
	}
	r, _ = owner.Get(e.base + loc)
	page := read(t, r)
	second := inviteRE.FindString(page[strings.Index(page, "invite-link"):])
	if second == "" || second == first {
		t.Fatal("no new link")
	}
	sam := e.browser()
	e.signup(sam, "sam@shop.ae")
	if r, _ := sam.Get(e.base + first); r.StatusCode != 404 {
		t.Fatalf("old link still works: %d", r.StatusCode)
	}
	if r, _ := sam.PostForm(e.base+second, url.Values{"csrf": {e.csrf(sam, second)}}); r.StatusCode != 303 {
		t.Fatalf("join: %d", r.StatusCode)
	}
}
