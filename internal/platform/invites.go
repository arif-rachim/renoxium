package platform

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// InviteValidity is how long an editor's invitation link works.
const InviteValidity = 7 * 24 * time.Hour

// ErrInviteExpired is returned for an invitation link older than InviteValidity.
var ErrInviteExpired = errors.New("this invitation expired: ask the app's owner to invite you again")

// newInviteToken returns a random link token and the hash stored for it.
func newInviteToken() (token, hash string) {
	b := make([]byte, 32)
	rand.Read(b)
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, hashInviteToken(token)
}

func hashInviteToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// ownerEmail is the confirmed email of the app owner's account, as far as
// the platform knows it (through Config.OwnerEmail), or "".
func (p *Platform) ownerEmail(app string) string {
	if p.cfg.OwnerEmail == nil {
		return ""
	}
	addr, ok := p.cfg.OwnerEmail(p.ownerOf(app))
	if !ok {
		return ""
	}
	return strings.ToLower(addr)
}

// InviteEditor invites an email to edit an app. The person accepts with
// the returned token (sent to them in a link); until then the invitation
// is pending and uses a seat. Inviting a pending email again renews its link.
func (p *Platform) InviteEditor(app, email, by string, mayPublish bool) (string, error) {
	email = contactOf(email)
	if email != "" && email == p.ownerEmail(app) {
		return "", errors.New("you already own this app")
	}
	token, hash := newInviteToken()
	expires := time.Now().Add(InviteValidity).Unix()
	var status, role string
	err := p.db.QueryRow(`SELECT status, role FROM app_members WHERE app = ? AND email = ?`, app, email).Scan(&status, &role)
	switch {
	case err == nil && status == MemberPending:
		_, err = p.db.Exec(`UPDATE app_members SET invite_hash = ?, invite_expires = ?, may_publish = ?, invited_by = ? WHERE app = ? AND email = ?`,
			hash, expires, mayPublish, by, app, email)
		return token, err
	case err == nil && role == RoleEditor:
		return "", errors.New("this person is already an editor of the app")
	case err == nil:
		return "", errors.New("this person is already staff of the app: remove them as staff first")
	case !errors.Is(err, sql.ErrNoRows):
		return "", err
	}
	email, err = p.checkNewMember(app, email)
	if err != nil {
		return "", err
	}
	_, err = p.db.Exec(`INSERT INTO app_members (app, email, role, status, may_publish, invited_by, invite_hash, invite_expires) VALUES (?, ?, 'editor', 'pending', ?, ?, ?, ?)`,
		app, email, mayPublish, by, hash, expires)
	return token, err
}

// Invite is what an invitation link shows before it is accepted. Email
// is the invited email address or WhatsApp number; Role is editor or staff.
type Invite struct {
	App, Email, InvitedBy, Role string
	MayPublish, Expired         bool
}

// IsPhone reports whether the invitation went to a WhatsApp number.
func (i Invite) IsPhone() bool { return strings.HasPrefix(i.Email, "+") }

// InviteLink makes a new invitation link for a member who has not joined
// yet: a pending editor, or staff who never opened their link. It replaces
// the member's earlier link.
func (p *Platform) InviteLink(app, contact string) (string, error) {
	token, hash := newInviteToken()
	res, err := p.db.Exec(`UPDATE app_members SET invite_hash = ?, invite_expires = ? WHERE app = ? AND email = ?
		AND (status = 'pending' OR (role = 'staff' AND user_id = ''))`, hash, time.Now().Add(InviteValidity).Unix(), app, contactOf(contact))
	if n, _ := rowsAffected(res, err); n == 0 {
		if err != nil {
			return "", err
		}
		return "", ErrNotFound
	}
	return token, nil
}

// InviteOf returns the pending invitation of a token, or ErrNotFound.
func (p *Platform) InviteOf(token string) (Invite, error) {
	var inv Invite
	var expires int64
	if token == "" {
		return inv, ErrNotFound
	}
	err := p.db.QueryRow(`SELECT app, email, invited_by, role, may_publish, invite_expires FROM app_members WHERE invite_hash = ?
		AND (status = 'pending' OR role = 'staff')`,
		hashInviteToken(token)).Scan(&inv.App, &inv.Email, &inv.InvitedBy, &inv.Role, &inv.MayPublish, &expires)
	if err != nil {
		return inv, ErrNotFound
	}
	inv.Expired = time.Now().Unix() > expires
	return inv, nil
}

// AcceptInvite makes the caller an active editor (or staff member) of the
// invitation's app. The caller must be signed in with the invited,
// confirmed email or the invited WhatsApp number.
func (p *Platform) AcceptInvite(token string, c Caller) (string, error) {
	inv, err := p.InviteOf(token)
	if err != nil {
		return "", err
	}
	if inv.Expired {
		return "", ErrInviteExpired
	}
	if !c.Matches(inv.Email) {
		return "", fmt.Errorf("this invitation is for %s: %s", inv.Email, inv.SignInHint())
	}
	if c.UserID == "" || p.CheckOwner(c.UserID, inv.App) == nil {
		return "", errors.New("you already own this app")
	}
	res, err := p.db.Exec(`UPDATE app_members SET user_id = ?, status = 'active', invite_hash = '', invite_expires = 0 WHERE app = ? AND email = ?
		AND (status = 'pending' OR role = 'staff')`, c.UserID, inv.App, inv.Email)
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "", ErrNotFound
	}
	return inv.App, nil
}

// Matches reports whether the caller proved contact: their confirmed
// email, or their WhatsApp number.
func (c Caller) Matches(contact string) bool {
	if strings.HasPrefix(contact, "+") {
		return c.Phone != "" && c.Phone == contact
	}
	return c.EmailConfirmed && c.Email != "" && strings.ToLower(c.Email) == contact
}

// SignInHint tells the invited person how to sign in to accept.
func (i Invite) SignInHint() string {
	if i.IsPhone() {
		return "sign in to Renoxium with that WhatsApp number to accept"
	}
	return "sign in with that email address (and confirm it) to accept"
}

// SetMayPublish allows or stops an editor publishing the app.
func (p *Platform) SetMayPublish(app, email string, v bool) error {
	res, err := p.db.Exec(`UPDATE app_members SET may_publish = ? WHERE app = ? AND email = ? AND role = 'editor'`, v, app, contactOf(email))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// RemoveMember ends anyone's access to the app, whatever their role, and
// cancels a pending invitation.
func (p *Platform) RemoveMember(app, email string) error {
	_, err := p.db.Exec(`DELETE FROM app_members WHERE app = ? AND email = ?`, app, contactOf(email))
	return err
}

// CancelInvite withdraws a pending invitation.
func (p *Platform) CancelInvite(app, email string) error {
	_, err := p.db.Exec(`DELETE FROM app_members WHERE app = ? AND email = ? AND status = 'pending'`, app, contactOf(email))
	return err
}

// Member returns one member of an app by email, or ErrNotFound.
func (p *Platform) Member(app, email string) (Member, error) {
	var m Member
	err := p.db.QueryRow(`SELECT email, user_id, role, status, invited_by, may_publish, invite_expires, created_at FROM app_members WHERE app = ? AND email = ?`,
		app, contactOf(email)).Scan(&m.Email, &m.UserID, &m.Role, &m.Status, &m.InvitedBy, &m.MayPublish, &m.InviteExpires, &m.CreatedAt)
	if err != nil {
		return m, ErrNotFound
	}
	return m, nil
}
