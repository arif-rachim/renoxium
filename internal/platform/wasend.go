package platform

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/arif-rachim/renoxium/internal/whatsapp"
)

// SendWhatsAppText sends text in a tenant's conversation with that tenant's
// own token and stores the message: status sent with Meta's message ID, or
// failed with the reason. author is agent or owner. The token never appears
// in the returned error.
func (p *Platform) SendWhatsAppText(ctx context.Context, tenantID string, conversationID int64, author, text string) (int64, error) {
	conv, err := p.conversation(tenantID, conversationID)
	if err != nil {
		return 0, fmt.Errorf("whatsapp conversation %d: %w", conversationID, err)
	}
	acc, err := p.whatsAppAccount(tenantID, conv.AccountID)
	if err != nil {
		return 0, fmt.Errorf("whatsapp account of conversation %d: %w", conversationID, err)
	}
	token, err := p.WhatsAppAccountToken(tenantID, acc.PhoneNumberID)
	if err != nil {
		return 0, err
	}
	api := whatsapp.CloudAPI{Token: token, PhoneNumberID: acc.PhoneNumberID, BaseURL: p.cfg.WhatsAppBaseURL}
	wamid, sendErr := api.SendTextID(ctx, conv.WAID, text)
	if sendErr != nil {
		msg := strings.ReplaceAll(sendErr.Error(), token, "[token]")
		if _, err := p.recordOutbound(tenantID, conversationID, author, text, "", "failed", msg); err != nil {
			return 0, errors.Join(errors.New(msg), err)
		}
		return 0, errors.New(msg)
	}
	return p.RecordOutbound(tenantID, conversationID, author, text, wamid, "sent")
}
