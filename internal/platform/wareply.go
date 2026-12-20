package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
)

// The "reply" job answers a customer's message. Phase 1 sends a fixed test
// text; the AI agent replaces it later.

const (
	whatsAppTestReply = "Thanks, your message was received. (test reply)"
	whatsAppTextOnly  = "Sorry, I can only read text messages for now."
)

// whatsAppReply handles a "reply" job, whose payload names the customer's
// message: {"message_id": N}.
func (p *Platform) whatsAppReply(ctx context.Context, j WhatsAppJob) error {
	var in struct {
		MessageID int64 `json:"message_id"`
	}
	if err := json.Unmarshal(j.Payload, &in); err != nil {
		return fmt.Errorf("reply job payload: %w", err)
	}
	conv, err := p.conversation(j.TenantID, j.ConversationID)
	if err != nil {
		return fmt.Errorf("reply job conversation: %w", err)
	}
	acc, err := p.whatsAppAccount(j.TenantID, conv.AccountID)
	if err != nil {
		return fmt.Errorf("reply job account: %w", err)
	}
	if !acc.AgentEnabled {
		return nil
	}
	msg, err := p.waMessage(j.TenantID, j.ConversationID, in.MessageID)
	if err != nil {
		return fmt.Errorf("reply job message %d: %w", in.MessageID, err)
	}
	text := whatsAppTestReply
	if msg.Kind != "text" {
		text = whatsAppTextOnly
	}
	if _, err := p.SendWhatsAppText(ctx, j.TenantID, j.ConversationID, "agent", text); err != nil {
		return err
	}
	slog.Info("whatsapp agent replied", "tenant", j.TenantID, "conversation", j.ConversationID)
	return nil
}
