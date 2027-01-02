package platform

import (
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/internal/sandbox"
)

func newMembersPlatform(t *testing.T, dir string) *Platform {
	t.Helper()
	p, err := New(Config{DataDir: dir, AppsDomain: "renoxium.test", PublicScheme: "https"}, sandbox.NewGoja())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

// addMember inserts a member row directly, as an accepted invitation would.
func addMember(t *testing.T, p *Platform, app, email, userID, role, status string, mayPublish bool) {
	t.Helper()
	if _, err := p.db.Exec(`INSERT INTO app_members (app, email, user_id, role, status, may_publish, invited_by) VALUES (?, ?, ?, ?, ?, ?, 'usr_a')`,
		app, email, userID, role, status, mayPublish); err != nil {
		t.Fatal(err)
	}
}

// Staff rows of the older app_staff table move to app_members once.
func TestMembersMigrateStaff(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "platform.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`CREATE TABLE app_staff (app TEXT NOT NULL, email TEXT NOT NULL, added_by TEXT NOT NULL,
			created_at TEXT NOT NULL DEFAULT (datetime('now')), PRIMARY KEY (app, email))`,
		`INSERT INTO app_staff (app, email, added_by) VALUES ('omar-shop', 'sara@shop.ae', 'usr_a')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	p := newMembersPlatform(t, dir)
	if staff, _ := p.Staff("omar-shop"); len(staff) != 1 || staff[0] != "sara@shop.ae" || !p.IsStaff("omar-shop", "SARA@shop.ae") {
		t.Fatalf("staff after migration: %v", staff)
	}
	// A removed staff member does not come back when the platform starts again.
	if err := p.RemoveStaff("omar-shop", "sara@shop.ae"); err != nil {
		t.Fatal(err)
	}
	if err := p.ensureMembersTable(); err != nil {
		t.Fatal(err)
	}
	if p.IsStaff("omar-shop", "sara@shop.ae") {
		t.Fatal("removed staff came back")
	}
}

// Editors and staff share one pool of seats.
func TestMembersSharedPool(t *testing.T) {
	p := newMembersPlatform(t, t.TempDir())
	if _, err := p.CreateApp("usr_a", "omar-shop"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < GrantedStaff-1; i++ {
		addMember(t, p, "omar-shop", "ed"+string(rune('a'+i))+"@shop.ae", "usr_e"+string(rune('a'+i)), RoleEditor, MemberActive, false)
	}
	if err := p.AddStaff("omar-shop", "sam@shop.ae", "usr_a"); err != nil {
		t.Fatal(err)
	}
	if err := p.AddStaff("omar-shop", "one-more@shop.ae", "usr_a"); err == nil {
		t.Fatal("over the limit")
	}
	if err := p.AddStaff("omar-shop", "eda@shop.ae", "usr_a"); err == nil {
		t.Fatal("an editor became staff")
	}
	// RemoveStaff leaves editors alone.
	p.RemoveStaff("omar-shop", "eda@shop.ae")
	if p.MemberCount("omar-shop") != GrantedStaff {
		t.Fatalf("members: %d", p.MemberCount("omar-shop"))
	}
	if got := p.WorkSeatsNeeded("omar-shop"); got != GrantedStaff-WorkAppUsers {
		t.Fatalf("seats: %d", got)
	}
}

func TestCan(t *testing.T) {
	p := newMembersPlatform(t, t.TempDir())
	if _, err := p.CreateApp("usr_a", "omar-shop"); err != nil {
		t.Fatal(err)
	}
	addMember(t, p, "omar-shop", "ed@shop.ae", "usr_ed", RoleEditor, MemberActive, false)
	addMember(t, p, "omar-shop", "pub@shop.ae", "usr_pub", RoleEditor, MemberActive, true)
	addMember(t, p, "omar-shop", "staff@shop.ae", "", RoleStaff, MemberActive, false)
	addMember(t, p, "omar-shop", "pending@shop.ae", "usr_pend", RoleEditor, MemberPending, true)
	callers := map[string]Caller{
		"owner":             {UserID: "usr_a", Email: "omar@shop.ae", EmailConfirmed: true},
		"editor":            {UserID: "usr_ed", Email: "ed@shop.ae", EmailConfirmed: true},
		"publisher":         {UserID: "usr_pub", Email: "other@shop.ae", EmailConfirmed: true}, // matched by account, not email
		"staff":             {UserID: "usr_st", Email: "staff@shop.ae", EmailConfirmed: true},
		"pending":           {UserID: "usr_pend", Email: "pending@shop.ae", EmailConfirmed: true},
		"stranger":          {UserID: "usr_x", Email: "x@shop.ae", EmailConfirmed: true},
		"unconfirmed staff": {UserID: "usr_st2", Email: "staff@shop.ae"},
	}
	const ok, no, nf = "ok", "forbidden", "notfound"
	all := []Action{ActRead, ActEdit, ActPreview, ActData, ActPublish, ActActivity, ActNotifications, ActManage}
	want := map[string][]string{ // in the order of all
		"owner":             {ok, ok, ok, ok, ok, ok, ok, ok},
		"editor":            {ok, ok, ok, ok, no, ok, ok, no},
		"publisher":         {ok, ok, ok, ok, ok, ok, ok, no},
		"staff":             {no, no, no, ok, no, no, no, no},
		"pending":           {nf, nf, nf, nf, nf, nf, nf, nf},
		"stranger":          {nf, nf, nf, nf, nf, nf, nf, nf},
		"unconfirmed staff": {nf, nf, nf, nf, nf, nf, nf, nf},
	}
	for name, c := range callers {
		for i, a := range all {
			err := p.Can(c, "omar-shop", a)
			got := ok
			switch {
			case errors.Is(err, ErrForbidden):
				got = no
			case errors.Is(err, ErrNotFound):
				got = nf
			case err != nil:
				got = err.Error()
			}
			if got != want[name][i] {
				t.Errorf("%s %s: got %s, want %s", name, a, got, want[name][i])
			}
		}
	}
	if err := p.Can(callers["editor"], "omar-shop", ActPublish); err == nil || !strings.Contains(err.Error(), "ask the app's owner") {
		t.Errorf("publish message: %v", err)
	}
}

func TestSharedApps(t *testing.T) {
	p := newMembersPlatform(t, t.TempDir())
	for _, a := range []string{"omar-shop", "noor-books", "sara-cafe"} {
		if _, err := p.CreateApp("usr_a", a); err != nil {
			t.Fatal(err)
		}
	}
	addMember(t, p, "omar-shop", "ed@shop.ae", "usr_ed", RoleEditor, MemberActive, false)
	addMember(t, p, "noor-books", "ed@shop.ae", "", RoleStaff, MemberActive, false)
	addMember(t, p, "sara-cafe", "ed@shop.ae", "usr_ed", RoleEditor, MemberPending, false)
	apps, roles, err := p.SharedApps(Caller{UserID: "usr_ed", Email: "ed@shop.ae", EmailConfirmed: true})
	if err != nil || len(apps) != 2 || apps[0].App != "noor-books" || roles[0] != RoleStaff || apps[1].App != "omar-shop" || roles[1] != RoleEditor {
		t.Fatalf("shared: %v %+v %v", err, apps, roles)
	}
	if apps, _, _ := p.SharedApps(Caller{UserID: "usr_a"}); len(apps) != 0 {
		t.Fatalf("owner's shared: %+v", apps)
	}
}

func TestMembersInviteExpiry(t *testing.T) {
	p := newMembersPlatform(t, t.TempDir())
	if _, err := p.CreateApp("usr_a", "omar-shop"); err != nil {
		t.Fatal(err)
	}
	token, err := p.InviteEditor("omar-shop", "Sara@Shop.ae", "usr_a", true)
	if err != nil {
		t.Fatal(err)
	}
	p.db.Exec(`UPDATE app_members SET invite_expires = 1 WHERE email = 'sara@shop.ae'`)
	if _, err := p.AcceptInvite(token, Caller{UserID: "usr_s", Email: "sara@shop.ae", EmailConfirmed: true}); !errors.Is(err, ErrInviteExpired) {
		t.Fatalf("expired: %v", err)
	}
	// Inviting again renews the link.
	token, _ = p.InviteEditor("omar-shop", "sara@shop.ae", "usr_a", true)
	if _, err := p.AcceptInvite(token, Caller{UserID: "usr_s", Email: "sara@shop.ae"}); err == nil {
		t.Fatal("unconfirmed email accepted")
	}
	if app, err := p.AcceptInvite(token, Caller{UserID: "usr_s", Email: "sara@shop.ae", EmailConfirmed: true}); err != nil || app != "omar-shop" {
		t.Fatalf("accept: %v", err)
	}
	if role, may := p.RoleOf(Caller{UserID: "usr_s"}, "omar-shop"); role != RoleEditor || !may {
		t.Fatalf("role: %s %v", role, may)
	}
}

func TestTransferRules(t *testing.T) {
	p := newMembersPlatform(t, t.TempDir())
	if _, err := p.CreateApp("usr_a", "omar-shop"); err != nil {
		t.Fatal(err)
	}
	addMember(t, p, "omar-shop", "sara@shop.ae", "usr_s", RoleEditor, MemberActive, false)
	addMember(t, p, "omar-shop", "sam@shop.ae", "", RoleStaff, MemberActive, false)
	if _, err := p.StartTransfer("omar-shop", "usr_a", "sam@shop.ae"); err == nil {
		t.Fatal("transfer to staff")
	}
	p.db.Exec(`UPDATE apps SET plan_kind = 'work', work_status = 'active' WHERE name = 'omar-shop'`)
	if _, err := p.StartTransfer("omar-shop", "usr_a", "sara@shop.ae"); err == nil || !strings.Contains(err.Error(), "End the plan first") {
		t.Fatalf("paid work app: %v", err)
	}
	p.db.Exec(`UPDATE apps SET plan_kind = '', work_status = '' WHERE name = 'omar-shop'`)
	token, err := p.StartTransfer("omar-shop", "usr_a", "sara@shop.ae")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.AcceptTransfer(token, Caller{UserID: "usr_x"}, "omar@shop.ae"); err == nil {
		t.Fatal("someone else accepted")
	}
	p.ownerOf("omar-shop") // cached before the move
	if app, err := p.AcceptTransfer(token, Caller{UserID: "usr_s"}, "omar@shop.ae"); err != nil || app != "omar-shop" {
		t.Fatalf("accept: %v", err)
	}
	if p.CheckOwner("usr_s", "omar-shop") != nil || p.ownerOf("omar-shop") != "usr_s" {
		t.Fatal("owner not changed")
	}
	if role, may := p.RoleOf(Caller{UserID: "usr_a"}, "omar-shop"); role != RoleEditor || !may {
		t.Fatalf("old owner: %s %v", role, may)
	}
	if role, _ := p.RoleOf(Caller{UserID: "usr_s"}, "omar-shop"); role != RoleOwner {
		t.Fatal("new owner kept an editor row over ownership")
	}
	if _, err := p.AcceptTransfer(token, Caller{UserID: "usr_s"}, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("used offer: %v", err)
	}
}

func TestActivityCleanup(t *testing.T) {
	p := newMembersPlatform(t, t.TempDir())
	p.RecordActivity("omar-shop", Caller{UserID: "usr_a"}, "omar@shop.ae", "web", "publish", "version 1")
	p.db.Exec(`INSERT INTO app_audit (app, at, actor, actor_label, channel, action, detail) VALUES ('omar-shop', 1, 'usr_a', 'omar', 'web', 'old', '')`)
	p.cleanAudit()
	got, err := p.Activity("omar-shop", 10)
	if err != nil || len(got) != 1 || got[0].Action != "publish" || got[0].ActorLabel != "omar@shop.ae" {
		t.Fatalf("activity: %v %+v", err, got)
	}
}

// After an app moves to a plan with fewer seats, the newest members beyond
// the limit keep their rows but lose access until the owner upgrades or
// removes others.
func TestMembersOverLimitLoseAccess(t *testing.T) {
	p, err := New(Config{DataDir: t.TempDir(), AppsDomain: "renoxium.test", PublicScheme: "https",
		OwnerPlan: func(string) string { return "free" }}, sandbox.NewGoja())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	if _, err := p.CreateApp("usr_a", "omar-shop"); err != nil {
		t.Fatal(err)
	}
	// Four members, added while the app was a paid work app.
	for i, m := range []struct{ email, user, role string }{
		{"first@shop.ae", "", RoleStaff}, {"second@shop.ae", "usr_ed2", RoleEditor},
		{"third@shop.ae", "", RoleStaff}, {"fourth@shop.ae", "usr_ed4", RoleEditor},
	} {
		if _, err := p.db.Exec(`INSERT INTO app_members (app, email, user_id, role, status, invited_by, created_at) VALUES ('omar-shop', ?, ?, ?, 'active', 'usr_a', ?)`,
			m.email, m.user, m.role, "2027-01-0"+string(rune('1'+i))+" 10:00:00"); err != nil {
			t.Fatal(err)
		}
	}
	// Now a shop: ShopStaff (2) members.
	if err := p.SetAppKind("omar-shop", KindShop); err != nil {
		t.Fatal(err)
	}
	if !p.IsStaff("omar-shop", "first@shop.ae") || p.IsStaff("omar-shop", "third@shop.ae") {
		t.Fatal("staff within and beyond the limit")
	}
	if r, _ := p.RoleOf(Caller{UserID: "usr_ed2"}, "omar-shop"); r != RoleEditor {
		t.Fatalf("second member's role = %q", r)
	}
	if r, _ := p.RoleOf(Caller{UserID: "usr_ed4"}, "omar-shop"); r != "" {
		t.Fatalf("fourth member's role = %q, want none", r)
	}
	if apps, _, _ := p.SharedApps(Caller{UserID: "usr_ed4", Email: "fourth@shop.ae", EmailConfirmed: true}); len(apps) != 0 {
		t.Fatalf("shared apps beyond the limit: %+v", apps)
	}
	ms, _ := p.Members("omar-shop")
	if len(ms) != 4 || ms[1].OverLimit || !ms[2].OverLimit || !ms[3].OverLimit || p.OverLimitCount("omar-shop") != 2 {
		t.Fatalf("members: %+v", ms)
	}
	// Removing the first member brings the third back.
	if err := p.RemoveStaff("omar-shop", "first@shop.ae"); err != nil {
		t.Fatal(err)
	}
	if !p.IsStaff("omar-shop", "third@shop.ae") {
		t.Fatal("the third member did not get access back")
	}
}
