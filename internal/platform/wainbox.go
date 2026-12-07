package platform

import (
	"database/sql"
	"time"

	"github.com/arif-rachim/renoxium/internal/whatsapp"
)

// Messages people send to Renoxium's own WhatsApp number (the one that
// sends sign-in codes and owner notices) are kept here for the operator,
// who answers them from the operator panel.

// WhatsAppMessage is one message in the operator's WhatsApp inbox: from a
// person (Outgoing false) or an answer sent from the panel (Outgoing true).
type WhatsAppMessage struct {
	ID        int64
	Phone     string // the person's number in E.164 form
	Name      string // their WhatsApp profile name
	Kind      string // text, image, ..., or "reply" for answers
	Text      string
	At        time.Time
	Outgoing  bool
	Handled   bool
	AutoReply bool // the answer was the automatic one
}

func (p *Platform) ensureWhatsAppInbox() error {
	_, err := p.db.Exec(`CREATE TABLE IF NOT EXISTS whatsapp_inbox (id INTEGER PRIMARY KEY, wamid TEXT UNIQUE, phone TEXT NOT NULL,
		name TEXT NOT NULL DEFAULT '', kind TEXT NOT NULL, text TEXT NOT NULL, at INTEGER NOT NULL, outgoing INTEGER NOT NULL DEFAULT 0,
		handled INTEGER NOT NULL DEFAULT 0, auto INTEGER NOT NULL DEFAULT 0);
		CREATE INDEX IF NOT EXISTS whatsapp_inbox_phone ON whatsapp_inbox (phone, at)`)
	return err
}

// whatsappTextMax is the longest text kept for one message.
const whatsappTextMax = 4096

// RecordWhatsAppMessage stores an incoming message. isNew is false when
// Meta delivered the same message before.
func (p *Platform) RecordWhatsAppMessage(m whatsapp.Incoming) (isNew bool, err error) {
	text := m.Text
	if len(text) > whatsappTextMax {
		text = text[:whatsappTextMax]
	}
	res, err := p.db.Exec(`INSERT INTO whatsapp_inbox (wamid, phone, name, kind, text, at) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (wamid) DO NOTHING`,
		m.ID, m.From, clipRunes(m.Name, 100), m.Type, text, m.Time.Unix())
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// RecordWhatsAppReply stores an answer sent to phone. Answering marks the
// person's earlier messages handled, unless it was the automatic answer.
func (p *Platform) RecordWhatsAppReply(phone, text string, auto bool) error {
	now := time.Now().Unix()
	if _, err := p.db.Exec(`INSERT INTO whatsapp_inbox (phone, kind, text, at, outgoing, handled, auto) VALUES (?, 'reply', ?, ?, 1, 1, ?)`,
		phone, text, now, auto); err != nil {
		return err
	}
	if auto {
		return nil
	}
	_, err := p.db.Exec(`UPDATE whatsapp_inbox SET handled = 1 WHERE phone = ? AND outgoing = 0`, phone)
	return err
}

// WhatsAppAutoReplied reports whether phone got the automatic answer within
// the last period.
func (p *Platform) WhatsAppAutoReplied(phone string, period time.Duration) bool {
	var n int
	p.db.QueryRow(`SELECT count(*) FROM whatsapp_inbox WHERE phone = ? AND auto = 1 AND at > ?`, phone, time.Now().Add(-period).Unix()).Scan(&n)
	return n > 0
}

// WhatsAppLastIncoming is when phone last wrote, or the zero time.
func (p *Platform) WhatsAppLastIncoming(phone string) time.Time {
	var at sql.NullInt64
	p.db.QueryRow(`SELECT max(at) FROM whatsapp_inbox WHERE phone = ? AND outgoing = 0`, phone).Scan(&at)
	if !at.Valid {
		return time.Time{}
	}
	return time.Unix(at.Int64, 0)
}

// WhatsAppInbox lists the latest messages, newest first.
func (p *Platform) WhatsAppInbox(limit int) ([]WhatsAppMessage, error) {
	rows, err := p.db.Query(`SELECT id, phone, name, kind, text, at, outgoing, handled, auto FROM whatsapp_inbox ORDER BY at DESC, id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WhatsAppMessage{}
	for rows.Next() {
		var m WhatsAppMessage
		var at int64
		if err := rows.Scan(&m.ID, &m.Phone, &m.Name, &m.Kind, &m.Text, &at, &m.Outgoing, &m.Handled, &m.AutoReply); err != nil {
			return nil, err
		}
		m.At = time.Unix(at, 0).UTC()
		out = append(out, m)
	}
	return out, rows.Err()
}

// WhatsAppUnhandled counts incoming messages nobody has answered or marked.
func (p *Platform) WhatsAppUnhandled() int {
	var n int
	p.db.QueryRow(`SELECT count(*) FROM whatsapp_inbox WHERE outgoing = 0 AND handled = 0`).Scan(&n)
	return n
}

// HandleWhatsAppThread marks every message from phone handled.
func (p *Platform) HandleWhatsAppThread(phone string) error {
	res, err := p.db.Exec(`UPDATE whatsapp_inbox SET handled = 1 WHERE phone = ? AND outgoing = 0`, phone)
	if err == nil {
		if n, _ := res.RowsAffected(); n == 0 {
			err = sql.ErrNoRows
		}
	}
	return err
}

func clipRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
