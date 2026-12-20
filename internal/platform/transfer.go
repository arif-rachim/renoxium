package platform

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Handing an app to another account. The owner offers it to one of the
// app's active editors; the editor accepts through an emailed link. On
// acceptance the editor becomes the owner and the old owner an editor.
// A paid work app cannot move: its Stripe subscription belongs to the old
// owner's Stripe customer and cannot change hands.

// TransferValidity is how long a transfer offer works.
const TransferValidity = 7 * 24 * time.Hour

const transferSchema = `CREATE TABLE IF NOT EXISTS app_transfers (app TEXT PRIMARY KEY, to_user TEXT NOT NULL, to_email TEXT NOT NULL,
	by_user TEXT NOT NULL, token_hash TEXT NOT NULL, expires INTEGER NOT NULL)`

// Transfer is a pending offer of an app to an editor.
type Transfer struct {
	App, ToUser, ToEmail, ByUser string
	Expired                      bool
}

// checkTransfer says why app may not move to the editor toUser now, or nil.
func (p *Platform) checkTransfer(app, toUser string) error {
	if p.IsDemo(app) {
		return errors.New("template demos cannot be transferred")
	}
	if p.workPaid(app) {
		return fmt.Errorf("a work app with an active plan cannot be transferred: its subscription is billed to you. End the plan first at %s/apps/%s/plan, or contact Renoxium at %s/support",
			p.cfg.SiteURL, app, p.cfg.SiteURL)
	}
	var n int
	p.db.QueryRow(`SELECT count(*) FROM app_members WHERE app = ? AND user_id = ? AND role = 'editor' AND status = 'active'`, app, toUser).Scan(&n)
	if n == 0 || toUser == "" {
		return errors.New("an app can only be transferred to one of its active editors")
	}
	var count int
	if err := p.db.QueryRow(`SELECT count(*) FROM apps WHERE owner = ?`, toUser).Scan(&count); err != nil {
		return err
	}
	if err := p.appLimitError(toUser, count); err != nil {
		return fmt.Errorf("the new owner cannot take another app: %w", err)
	}
	// After the move the old owner takes the new owner's editor seat.
	if limit := p.staffLimitFor(app, toUser); p.MemberCount(app) > limit {
		return fmt.Errorf("the new owner's plan allows %d staff members and editors on this app, and it has %d: remove some first", limit, p.MemberCount(app))
	}
	return nil
}

// StartTransfer offers app to its active editor toEmail and returns the
// token of the link the editor accepts with. A new offer replaces an older one.
func (p *Platform) StartTransfer(app, byUser, toEmail string) (string, error) {
	m, err := p.Member(app, toEmail)
	if err != nil || m.Role != RoleEditor || m.Status != MemberActive {
		return "", errors.New("an app can only be transferred to one of its active editors")
	}
	if err := p.checkTransfer(app, m.UserID); err != nil {
		return "", err
	}
	token, hash := newInviteToken()
	_, err = p.db.Exec(`INSERT OR REPLACE INTO app_transfers (app, to_user, to_email, by_user, token_hash, expires) VALUES (?, ?, ?, ?, ?, ?)`,
		app, m.UserID, m.Email, byUser, hash, time.Now().Add(TransferValidity).Unix())
	return token, err
}

// PendingTransfer returns the app's pending offer, or ErrNotFound.
func (p *Platform) PendingTransfer(app string) (Transfer, error) {
	return p.transferWhere(`app = ?`, app)
}

// TransferOf returns the offer of a token, or ErrNotFound.
func (p *Platform) TransferOf(token string) (Transfer, error) {
	if token == "" {
		return Transfer{}, ErrNotFound
	}
	return p.transferWhere(`token_hash = ?`, hashInviteToken(token))
}

func (p *Platform) transferWhere(cond string, arg any) (Transfer, error) {
	var t Transfer
	var expires int64
	if err := p.db.QueryRow(`SELECT app, to_user, to_email, by_user, expires FROM app_transfers WHERE `+cond, arg).
		Scan(&t.App, &t.ToUser, &t.ToEmail, &t.ByUser, &expires); err != nil {
		return t, ErrNotFound
	}
	t.Expired = time.Now().Unix() > expires
	return t, nil
}

// CancelTransfer withdraws the app's pending offer.
func (p *Platform) CancelTransfer(app string) error {
	_, err := p.db.Exec(`DELETE FROM app_transfers WHERE app = ?`, app)
	return err
}

// AcceptTransfer makes the caller the owner of the offered app. The old
// owner stays on as an editor who may publish, under oldOwnerEmail (their
// confirmed email; "" leaves them off the members). It returns the app.
func (p *Platform) AcceptTransfer(token string, c Caller, oldOwnerEmail string) (string, error) {
	t, err := p.TransferOf(token)
	if err != nil {
		return "", err
	}
	if t.Expired {
		return "", errors.New("this offer expired: ask the app's owner to offer it again")
	}
	if c.UserID != t.ToUser {
		return "", fmt.Errorf("this offer is for %s: sign in with that account to accept", t.ToEmail)
	}
	if err := p.checkTransfer(t.App, c.UserID); err != nil {
		return "", err
	}
	oldOwner := p.ownerOf(t.App)
	tx, err := p.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	steps := []struct {
		q    string
		args []any
	}{
		{`UPDATE apps SET owner = ? WHERE name = ? AND owner = ?`, []any{c.UserID, t.App, oldOwner}},
		{`DELETE FROM app_members WHERE app = ? AND user_id = ?`, []any{t.App, c.UserID}},
		{`DELETE FROM app_transfers WHERE app = ?`, []any{t.App}},
	}
	if e := strings.ToLower(oldOwnerEmail); e != "" {
		steps = append(steps, struct {
			q    string
			args []any
		}{`INSERT OR REPLACE INTO app_members (app, email, user_id, role, status, may_publish, invited_by) VALUES (?, ?, ?, 'editor', 'active', 1, ?)`,
			[]any{t.App, e, oldOwner, c.UserID}})
	}
	for _, s := range steps {
		if _, err := tx.Exec(s.q, s.args...); err != nil {
			return "", err
		}
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	p.owners.Delete(t.App)
	return t.App, nil
}
