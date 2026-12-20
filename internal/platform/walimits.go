package platform

import (
	"fmt"
	"log/slog"
	"time"
)

// Limits on what one customer can make the agent do: replies per hour and
// per day, and a loop detector for another bot (or a stuck phone) that
// answers every reply at once or repeats itself.

var (
	defaultContactPerHour = 20
	defaultContactPerDay  = 60
	// A loop: loopSameText identical customer messages in a row, or
	// loopFastReplies customer messages in a row each within loopFastWithin
	// of our reply before it. The contact is then not answered for loopPause.
	loopSameText    = 3
	loopFastReplies = 5
	loopFastWithin  = 3 * time.Second
	loopPause       = 24 * time.Hour
)

const reasonLoop = "the agent stopped answering what looks like an automatic loop"

// contactLimited returns why the agent must not answer this customer now,
// or "" when it may. history is the conversation, oldest first.
func (p *Platform) contactLimited(j WhatsAppJob, history []WAMessage) (string, error) {
	var contactID, pausedUntil int64
	var waID string
	if err := p.db.QueryRow(`SELECT k.id, k.wa_id, k.paused_until FROM wa_contacts k JOIN wa_conversations c ON c.contact_id = k.id AND c.tenant_id = k.tenant_id
		WHERE c.tenant_id = ? AND c.id = ?`, j.TenantID, j.ConversationID).Scan(&contactID, &waID, &pausedUntil); err != nil {
		return "", err
	}
	if time.Now().Unix() < pausedUntil {
		return "contact paused after a possible loop", nil
	}
	if isLoop(history) {
		if _, err := p.db.Exec(`UPDATE wa_contacts SET paused_until = ? WHERE tenant_id = ? AND id = ?`,
			time.Now().Add(loopPause).Unix(), j.TenantID, contactID); err != nil {
			return "", err
		}
		slog.Warn("whatsapp agent paused for a contact: possible loop", "tenant", j.TenantID, "conversation", j.ConversationID)
		if err := p.flagForOwner(j.TenantID, j.ConversationID, reasonLoop); err != nil {
			slog.Error("flag whatsapp conversation", "err", err)
		}
		return "possible loop", nil
	}
	perHour, perDay := p.cfg.ContactPerHour, p.cfg.ContactPerDay
	if perHour <= 0 {
		perHour = defaultContactPerHour
	}
	if perDay <= 0 {
		perDay = defaultContactPerDay
	}
	key := "wa-contact:" + j.TenantID + ":" + waID
	if !p.allowDurable(key+":h", perHour, time.Hour) {
		return fmt.Sprintf("more than %d agent replies to this contact in an hour", perHour), nil
	}
	if !p.allowDurable(key+":d", perDay, 24*time.Hour) {
		return fmt.Sprintf("more than %d agent replies to this contact in a day", perDay), nil
	}
	return "", nil
}

// isLoop reports a conversation whose latest customer messages repeat the
// same text, or each came right after our reply.
func isLoop(history []WAMessage) bool {
	var in []int // indexes of the customer's messages, newest first
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Direction == "in" {
			in = append(in, i)
		}
	}
	same := 0
	for _, i := range in {
		if history[i].Body == "" || history[i].Body != history[in[0]].Body {
			break
		}
		same++
	}
	fast := 0
	for _, i := range in {
		prev := i - 1
		if prev < 0 || history[prev].Direction != "out" || history[prev].Author != "agent" || history[i].At.Sub(history[prev].At) > loopFastWithin {
			break
		}
		fast++
	}
	return same >= loopSameText || fast >= loopFastReplies
}
