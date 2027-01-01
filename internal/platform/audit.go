package platform

import (
	"context"
	"log/slog"
	"strings"
	"time"
)

// The activity log of an app: who changed, published or managed it, when,
// and through which channel ("web", or "mcp:<client>" for an assistant).

const (
	// ActivityKeep is how long activity entries are kept.
	ActivityKeep = 365 * 24 * time.Hour
	// ActivityMaxRows is the most entries kept per app; older ones go first.
	ActivityMaxRows = 5000
)

// ActivityEntry is one line of an app's activity log.
type ActivityEntry struct {
	At                                         int64
	Actor, ActorLabel, Channel, Action, Detail string
}

// Time is when the entry was written, in UTC.
func (e ActivityEntry) Time() string { return time.Unix(e.At, 0).UTC().Format("2 Jan 2006 15:04 UTC") }

func (p *Platform) ensureAuditTable() error {
	for _, stmt := range []string{
		`CREATE TABLE IF NOT EXISTS app_audit (id INTEGER PRIMARY KEY, app TEXT NOT NULL, at INTEGER NOT NULL, actor TEXT NOT NULL,
			actor_label TEXT NOT NULL, channel TEXT NOT NULL, action TEXT NOT NULL, detail TEXT NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS app_audit_app_at ON app_audit (app, at)`,
	} {
		if _, err := p.db.Exec(stmt); err != nil {
			return err
		}
	}
	return nil
}

// RecordActivity records an action in the app's activity log. It never fails the
// caller: a write that fails is logged.
func (p *Platform) RecordActivity(app string, c Caller, label, channel, action, detail string) {
	if label == "" {
		label = c.Email
	}
	if _, err := p.db.Exec(`INSERT INTO app_audit (app, at, actor, actor_label, channel, action, detail) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		app, time.Now().Unix(), c.UserID, label, channel, action, detail); err != nil {
		slog.Error("audit", "app", app, "action", action, "err", err)
	}
}

// Activity returns the app's newest activity entries first.
func (p *Platform) Activity(app string, limit int) ([]ActivityEntry, error) {
	rows, err := p.db.Query(`SELECT at, actor, actor_label, channel, action, detail FROM app_audit WHERE app = ? ORDER BY at DESC, id DESC LIMIT ?`, app, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ActivityEntry{}
	for rows.Next() {
		var e ActivityEntry
		if err := rows.Scan(&e.At, &e.Actor, &e.ActorLabel, &e.Channel, &e.Action, &e.Detail); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ActivityPage is one page of the app's activity, newest first, narrowed to
// entries whose person, action or detail holds search, with the total.
func (p *Platform) ActivityPage(app, search string, page, size int) ([]ActivityEntry, int, error) {
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = AdminPageSize
	}
	where, args := `WHERE app = ?`, []any{app}
	if search = strings.TrimSpace(search); search != "" {
		like := "%" + likeEscape(search) + "%"
		where += ` AND (actor_label LIKE ? ESCAPE '\' OR action LIKE ? ESCAPE '\' OR detail LIKE ? ESCAPE '\' OR channel LIKE ? ESCAPE '\')`
		args = append(args, like, like, like, like)
	}
	var total int
	if err := p.db.QueryRow(`SELECT count(*) FROM app_audit `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := p.db.Query(`SELECT at, actor, actor_label, channel, action, detail FROM app_audit `+where+` ORDER BY at DESC, id DESC LIMIT ? OFFSET ?`, append(args, size, (page-1)*size)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []ActivityEntry{}
	for rows.Next() {
		var e ActivityEntry
		if err := rows.Scan(&e.At, &e.Actor, &e.ActorLabel, &e.Channel, &e.Action, &e.Detail); err != nil {
			return nil, 0, err
		}
		out = append(out, e)
	}
	return out, total, rows.Err()
}

// cleanAudit deletes entries older than ActivityKeep and keeps at most
// ActivityMaxRows per app.
func (p *Platform) cleanAudit() {
	p.db.Exec(`DELETE FROM app_audit WHERE at < ?`, time.Now().Add(-ActivityKeep).Unix())
	p.db.Exec(`DELETE FROM app_audit WHERE id IN (SELECT id FROM (SELECT id, row_number() OVER (PARTITION BY app ORDER BY at DESC, id DESC) AS n FROM app_audit) WHERE n > ?)`, ActivityMaxRows)
}

// Actor is who makes a change, carried in the request's context so the
// stored version and the activity log name them.
type Actor struct {
	UserID, Label, Channel string
}

type actorKey struct{}

// WithActor returns ctx carrying the actor of the changes made with it.
func WithActor(ctx context.Context, a Actor) context.Context {
	return context.WithValue(ctx, actorKey{}, a)
}

// ActorOf returns the actor ctx carries, if any.
func ActorOf(ctx context.Context) (Actor, bool) {
	a, ok := ctx.Value(actorKey{}).(Actor)
	return a, ok
}

// versionAuthor returns the label of whoever saved a version, or "".
func (p *Platform) versionAuthor(app string, n int) string {
	var label string
	p.db.QueryRow(`SELECT author_label FROM versions WHERE app = ? AND n = ?`, app, n).Scan(&label)
	return label
}
