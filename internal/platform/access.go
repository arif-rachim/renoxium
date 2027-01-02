package platform

import (
	"errors"
	"fmt"
	"strings"
)

// Action is something a person can do on an app. Can decides who may.
type Action string

const (
	// ActRead reads the definition, outline, parts, logs and picks.
	ActRead Action = "read"
	// ActEdit changes the definition and uploads files.
	ActEdit Action = "edit"
	// ActPreview uses the private preview and its test tools.
	ActPreview Action = "preview"
	// ActData sees and edits data in the admin panel.
	ActData Action = "data"
	// ActPublish makes a version live.
	ActPublish Action = "publish"
	// ActActivity reads the app's activity log.
	ActActivity Action = "activity"
	// ActNotifications reads and clears the owner's notifications of the app.
	ActNotifications Action = "notifications"
	// ActManage covers payments, plan, domain, connections, members, rename,
	// delete, export and ownership transfer: the owner's alone.
	ActManage Action = "manage"
)

// ErrForbidden is returned to a member of an app for an action their role
// does not allow.
var ErrForbidden = errors.New("only the app's owner can do this")

// errPublishForbidden is ErrForbidden for an editor who may not publish.
var errPublishForbidden = fmt.Errorf("ask the app's owner to publish, or to allow you to publish: %w", ErrForbidden)

// Caller is the signed-in person asking for an action.
type Caller struct {
	UserID, Email  string
	EmailConfirmed bool
	// Phone is the account's WhatsApp number (E.164), proved with a code.
	Phone string
}

// RoleOf returns the caller's role on app ("" for none) and whether they
// may publish it. Editors are matched by account, staff by account, by
// confirmed email or by WhatsApp number.
func (p *Platform) RoleOf(c Caller, app string) (role string, mayPublish bool) {
	if c.UserID != "" && p.CheckOwner(c.UserID, app) == nil {
		return RoleOwner, true
	}
	if c.UserID != "" {
		var r, contact string
		var mp bool
		if p.db.QueryRow(`SELECT role, may_publish, email FROM app_members WHERE app = ? AND user_id = ? AND status = 'active'`, app, c.UserID).Scan(&r, &mp, &contact) == nil &&
			!p.overLimit(app, contact) {
			return r, r == RoleEditor && mp
		}
	}
	if c.EmailConfirmed && c.Email != "" && p.IsStaff(app, c.Email) {
		return RoleStaff, false
	}
	if c.Phone != "" && p.IsStaff(app, c.Phone) {
		return RoleStaff, false
	}
	return "", false
}

// Can returns nil when the caller may do a on app, ErrForbidden (wrapped)
// when they are a member whose role does not allow it, and ErrNotFound when
// they have no role, so apps of others look like apps that do not exist.
func (p *Platform) Can(c Caller, app string, a Action) error {
	role, mayPublish := p.RoleOf(c, app)
	switch role {
	case RoleOwner:
		return nil
	case RoleEditor:
		switch a {
		case ActRead, ActEdit, ActPreview, ActData, ActActivity, ActNotifications:
			return nil
		case ActPublish:
			if mayPublish {
				return nil
			}
			return errPublishForbidden
		}
		return ErrForbidden
	case RoleStaff:
		if a == ActData {
			return nil
		}
		return ErrForbidden
	}
	return fmt.Errorf("app %q: %w", app, ErrNotFound)
}

// SharedApps lists the apps the caller helps run as an active editor or
// staff member (not the ones they own), with the role on each.
func (p *Platform) SharedApps(c Caller) ([]AppInfo, []string, error) {
	rows, err := p.db.Query(`SELECT app, role, email FROM app_members WHERE status = 'active' AND ((user_id != '' AND user_id = ?) OR (role = 'staff' AND email = ? AND ?)
		OR (role = 'staff' AND email = ? AND ?)) ORDER BY app`, c.UserID, strings.ToLower(c.Email), c.EmailConfirmed && c.Email != "", c.Phone, c.Phone != "")
	if err != nil {
		return nil, nil, err
	}
	type entry struct{ app, role, contact string }
	var list []entry
	seen := map[string]bool{}
	for rows.Next() {
		var e entry
		if err := rows.Scan(&e.app, &e.role, &e.contact); err != nil {
			rows.Close()
			return nil, nil, err
		}
		if !seen[e.app] {
			seen[e.app] = true
			list = append(list, e)
		}
	}
	rows.Close()
	apps, roles := []AppInfo{}, []string{}
	for _, e := range list {
		if c.UserID != "" && p.CheckOwner(c.UserID, e.app) == nil {
			continue
		}
		if p.overLimit(e.app, e.contact) {
			continue // beyond the app's plan limit: no access
		}
		if info, err := p.Info(e.app); err == nil {
			apps = append(apps, info)
			roles = append(roles, e.role)
		}
	}
	return apps, roles, nil
}
