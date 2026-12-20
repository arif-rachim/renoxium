package platform

import (
	"errors"
	"fmt"
	"strings"
)

// GrantedStaff is how many members (staff and editors) each app of a
// granted account (or of a server without plans) may have. On free and
// member accounts members come with the app's kind: ShopStaff for a shop,
// WorkAppUsers (up to WorkAppMaxUsers, paid per seat) for a work app.
const GrantedStaff = 10

// Roles a person can have on an app. The owner is apps.owner; editors and
// staff are rows of app_members.
const (
	RoleOwner  = "owner"
	RoleEditor = "editor"
	RoleStaff  = "staff"
)

// Member statuses: an editor is pending until they accept the invitation.
const (
	MemberActive  = "active"
	MemberPending = "pending"
)

// Member is a person who helps run an app.
type Member struct {
	Email, UserID, Role, Status, InvitedBy string
	MayPublish                             bool
	InviteExpires                          int64
	CreatedAt                              string
}

func (p *Platform) ensureStaffTable() error {
	_, err := p.db.Exec(`CREATE TABLE IF NOT EXISTS app_staff (app TEXT NOT NULL, email TEXT NOT NULL, added_by TEXT NOT NULL,
		created_at TEXT NOT NULL DEFAULT (datetime('now')), PRIMARY KEY (app, email))`)
	return err
}

// ensureMembersTable creates app_members and copies the rows of the older
// app_staff table into it once. app_staff is kept but no longer written.
func (p *Platform) ensureMembersTable() error {
	for _, stmt := range []string{
		`CREATE TABLE IF NOT EXISTS app_members (app TEXT NOT NULL, email TEXT NOT NULL, user_id TEXT NOT NULL DEFAULT '',
			role TEXT NOT NULL, may_publish INTEGER NOT NULL DEFAULT 0, status TEXT NOT NULL, invited_by TEXT NOT NULL,
			invite_hash TEXT NOT NULL DEFAULT '', invite_expires INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL DEFAULT (datetime('now')), PRIMARY KEY (app, email))`,
		`CREATE INDEX IF NOT EXISTS app_members_user ON app_members(user_id)`,
		`INSERT OR IGNORE INTO app_members (app, email, role, status, invited_by, created_at)
			SELECT app, email, 'staff', 'active', added_by, created_at FROM app_staff`,
		// Copied once: a staff member removed later must not come back on the next start.
		`DELETE FROM app_staff`,
	} {
		if _, err := p.db.Exec(stmt); err != nil {
			return err
		}
	}
	return nil
}

// Members lists everyone who helps run an app, pending invitations too.
func (p *Platform) Members(app string) ([]Member, error) {
	rows, err := p.db.Query(`SELECT email, user_id, role, status, invited_by, may_publish, invite_expires, created_at
		FROM app_members WHERE app = ? ORDER BY created_at, email`, app)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Member{}
	for rows.Next() {
		var m Member
		if err := rows.Scan(&m.Email, &m.UserID, &m.Role, &m.Status, &m.InvitedBy, &m.MayPublish, &m.InviteExpires, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// MemberCount is how many seats an app's members use, pending ones included.
func (p *Platform) MemberCount(app string) int {
	var n int
	p.db.QueryRow(`SELECT count(*) FROM app_members WHERE app = ?`, app).Scan(&n)
	return n
}

// Staff lists the emails with staff access to an app.
func (p *Platform) Staff(app string) ([]string, error) {
	rows, err := p.db.Query(`SELECT email FROM app_members WHERE app = ? AND role = 'staff' AND status = 'active' ORDER BY created_at, email`, app)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var e string
		if err := rows.Scan(&e); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// StaffLimit is how many members (staff and editors together) the app may have.
func (p *Platform) StaffLimit(app string) int {
	return p.staffLimitFor(app, p.ownerOf(app))
}

// staffLimitFor is StaffLimit as it would be if owner owned the app.
func (p *Platform) staffLimitFor(app, owner string) int {
	if p.cfg.OwnerPlan == nil || p.planOf(owner) == planGranted {
		return GrantedStaff
	}
	switch {
	case p.workPaid(app) && p.cfg.WorkSeats:
		return WorkAppMaxUsers
	case p.workPaid(app):
		return WorkAppUsers
	case p.appKind(app) == KindShop:
		return ShopStaff
	}
	return 0
}

// checkNewMember validates an email for a new member of app and checks the
// member limit. It returns the normalized email.
func (p *Platform) checkNewMember(app, email string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if _, ok := normalizeEmail(email); !ok {
		return "", errors.New("enter a valid email address")
	}
	if limit := p.StaffLimit(app); p.MemberCount(app) >= limit {
		if limit == 0 {
			return "", fmt.Errorf("staff and editors come with a shop or a work app; choose one at %s/apps/%s/plan", p.cfg.SiteURL, app)
		}
		if limit == WorkAppMaxUsers && p.workPaid(app) {
			return "", fmt.Errorf("a work app may have at most %d staff members and editors for now", limit)
		}
		if p.appKind(app) == KindShop {
			return "", fmt.Errorf("a shop may have %d staff members and editors; for more, make %s a work app at %s/apps/%s/plan", limit, app, p.cfg.SiteURL, app)
		}
		return "", fmt.Errorf("this app may have %d staff members and editors; for more, contact Renoxium at %s/support", limit, p.cfg.SiteURL)
	}
	return email, nil
}

// AddStaff gives an email staff access to an app, within the plan's limit.
func (p *Platform) AddStaff(app, email, by string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	var role string
	if p.db.QueryRow(`SELECT role FROM app_members WHERE app = ? AND email = ?`, app, email).Scan(&role) == nil {
		if role == RoleStaff {
			return nil
		}
		return errors.New("this person is already an editor of the app")
	}
	email, err := p.checkNewMember(app, email)
	if err != nil {
		return err
	}
	_, err = p.db.Exec(`INSERT OR IGNORE INTO app_members (app, email, role, status, invited_by) VALUES (?, ?, 'staff', 'active', ?)`, app, email, by)
	return err
}

// RemoveStaff ends an email's staff access.
func (p *Platform) RemoveStaff(app, email string) error {
	_, err := p.db.Exec(`DELETE FROM app_members WHERE app = ? AND email = ? AND role = 'staff'`, app, strings.ToLower(email))
	return err
}

// IsStaff reports whether an email has staff access to an app.
func (p *Platform) IsStaff(app, email string) bool {
	var n int
	p.db.QueryRow(`SELECT count(*) FROM app_members WHERE app = ? AND email = ? AND role = 'staff' AND status = 'active'`, app, strings.ToLower(email)).Scan(&n)
	return n > 0
}

// StaffApps lists the apps an email has staff access to.
func (p *Platform) StaffApps(email string) ([]AppInfo, error) {
	rows, err := p.db.Query(`SELECT app FROM app_members WHERE email = ? AND role = 'staff' AND status = 'active' ORDER BY app`, strings.ToLower(email))
	if err != nil {
		return nil, err
	}
	var names []string
	for rows.Next() {
		var n string
		rows.Scan(&n)
		names = append(names, n)
	}
	rows.Close()
	out := []AppInfo{}
	for _, n := range names {
		if info, err := p.Info(n); err == nil {
			out = append(out, info)
		}
	}
	return out, nil
}
