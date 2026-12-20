package platform

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/arif-rachim/renoxium/internal/whatsapp"
)

// ErrPermanent wraps a send error that trying again will not fix, such as a
// closed 24-hour window or an undeliverable number.
var ErrPermanent = errors.New("whatsapp will not deliver this message")

// errSuperseded is returned when a pre-send check finds the answer is no
// longer wanted (the conversation moved on).
var errSuperseded = errors.New("whatsapp reply superseded")

// SendKey returns a fresh random key for a send that is not retried by a job.
func SendKey(prefix string) string {
	b := make([]byte, 12)
	rand.Read(b)
	return prefix + ":" + hex.EncodeToString(b)
}

// SendWhatsAppText sends text in a tenant's conversation with that tenant's
// own token. key makes the send idempotent ("job:<id>" for a job, "owner:"
// plus a random part for an owner's reply): the outgoing row is stored as
// pending before Meta is called, so a retry with the same key resends the
// stored text, or does nothing when it was already sent. An empty key gets
// a random one. author is agent or owner. Errors that a retry will not fix
// wrap ErrPermanent. The token never appears in the returned error.
func (p *Platform) SendWhatsAppText(ctx context.Context, tenantID string, conversationID int64, author, text, key string) (int64, error) {
	return p.sendWhatsAppText(ctx, tenantID, conversationID, author, text, key, nil)
}

// outItem is one message to send under its own idempotency key.
type outItem struct {
	Key, Text string
}

// sendWhatsAppText is SendWhatsAppText with an optional check (see sendParts).
func (p *Platform) sendWhatsAppText(ctx context.Context, tenantID string, conversationID int64, author, text, key string,
	check func(tx *sql.Tx) (bool, error)) (int64, error) {
	if key == "" {
		key = SendKey("auto")
	}
	ids, err := p.sendParts(ctx, tenantID, conversationID, author, []outItem{{Key: key, Text: text}}, check)
	var id int64
	if len(ids) > 0 {
		id = ids[0]
	}
	return id, err
}

// sendParts sends messages in order. Their rows are stored as pending in one
// transaction first, together with check: when check reports false nothing
// is stored or sent and errSuperseded is returned. Keys already stored are
// not stored again: a pending one is resent with its stored text, a sent one
// is skipped. Sending stops at the first error.
func (p *Platform) sendParts(ctx context.Context, tenantID string, conversationID int64, author string, items []outItem,
	check func(tx *sql.Tx) (bool, error)) ([]int64, error) {
	conv, err := p.conversation(tenantID, conversationID)
	if err != nil {
		return nil, fmt.Errorf("whatsapp conversation %d: %w", conversationID, err)
	}
	acc, err := p.whatsAppAccount(tenantID, conv.AccountID)
	if err != nil {
		return nil, fmt.Errorf("whatsapp account of conversation %d: %w", conversationID, err)
	}
	token, err := p.WhatsAppAccountToken(tenantID, acc.PhoneNumberID)
	if err != nil {
		return nil, err
	}
	rows, err := p.prepareOutbound(tenantID, conversationID, author, items, check)
	if err != nil {
		return nil, err
	}
	api := whatsapp.CloudAPI{Token: token, PhoneNumberID: acc.PhoneNumberID, BaseURL: p.cfg.WhatsAppBaseURL}
	var ids []int64
	for _, r := range rows {
		ids = append(ids, r.id)
		if r.err != nil {
			return ids, r.err
		}
		if r.body == "" {
			continue // already sent
		}
		wamid, sendErr := api.SendTextID(ctx, conv.WAID, r.body)
		if sendErr == nil {
			if _, err := p.db.Exec(`UPDATE wa_messages SET wa_message_id = ?, status = 'sent', error = '', at = ? WHERE id = ? AND status = 'pending'`,
				wamid, time.Now().Unix(), r.id); err != nil {
				return ids, err
			}
			continue
		}
		msg := strings.ReplaceAll(sendErr.Error(), token, "[token]")
		if whatsapp.Retryable(sendErr) {
			p.db.Exec(`UPDATE wa_messages SET error = ? WHERE id = ?`, clipBytes(msg, 1000), r.id)
			return ids, errors.New(msg)
		}
		p.db.Exec(`UPDATE wa_messages SET status = 'failed', error = ? WHERE id = ?`, clipBytes(msg, 1000), r.id)
		p.flagForOwner(tenantID, conversationID)
		return ids, fmt.Errorf("%w: %s", ErrPermanent, msg)
	}
	return ids, nil
}

// preparedRow is a stored outgoing row: body is the text still to send
// ("" when it went out already); err is set for a row that failed for good.
type preparedRow struct {
	id   int64
	body string
	err  error
}

func (p *Platform) prepareOutbound(tenantID string, conversationID int64, author string, items []outItem,
	check func(tx *sql.Tx) (bool, error)) ([]preparedRow, error) {
	tx, err := p.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var out []preparedRow
	checked := check == nil
	for _, it := range items {
		var r preparedRow
		var status, body, errText string
		err := tx.QueryRow(`SELECT id, status, body, error FROM wa_messages WHERE send_key = ? AND tenant_id = ? AND conversation_id = ?`,
			it.Key, tenantID, conversationID).Scan(&r.id, &status, &body, &errText)
		switch {
		case err == nil && status == "pending":
			r.body = body // an earlier try did not finish: send the stored text
		case err == nil && status == "failed":
			r.err = fmt.Errorf("%w: %s", ErrPermanent, errText)
		case err == nil:
			// already sent
		case !errors.Is(err, sql.ErrNoRows):
			return nil, err
		default:
			if !checked {
				ok, err := check(tx)
				if err != nil {
					return nil, err
				}
				if !ok {
					return nil, errSuperseded
				}
				checked = true
			}
			res, err := tx.Exec(`INSERT INTO wa_messages (tenant_id, conversation_id, direction, kind, body, status, author, send_key, at)
				VALUES (?, ?, 'out', 'text', ?, 'pending', ?, ?, ?)`, tenantID, conversationID, it.Text, author, it.Key, time.Now().Unix())
			if err != nil {
				return nil, err
			}
			r.id, _ = res.LastInsertId()
			r.body = it.Text
		}
		out = append(out, r)
	}
	return out, tx.Commit()
}
