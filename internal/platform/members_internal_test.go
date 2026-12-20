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
