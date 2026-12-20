package main

import (
	"context"
	"errors"
	"testing"

	"github.com/arif-rachim/renoxium/internal/accounts"
	"github.com/arif-rachim/renoxium/internal/email"
)

type sentMail struct{ list []email.Message }

func (s *sentMail) Send(_ context.Context, m email.Message) error {
	s.list = append(s.list, m)
	return nil
}

func TestWhatsAppOwnerNotify(t *testing.T) {
	users := map[string]accounts.User{
		"confirmed":   {ID: "confirmed", Email: "owner@shop.test", EmailConfirmed: true},
		"unconfirmed": {ID: "unconfirmed", Email: "new@shop.test"},
		"phone-only":  {ID: "phone-only", Phone: "+971500000001"},
	}
	user := func(id string) (accounts.User, error) {
		u, ok := users[id]
		if !ok {
			return u, errors.New("no such account")
		}
		return u, nil
	}
	mail := &sentMail{}
	notify := whatsAppOwnerNotify(user, mail)
	for _, id := range []string{"confirmed", "unconfirmed", "phone-only", "missing"} {
		notify(context.Background(), id, "WhatsApp: Fatima needs you", "link")
	}
	if len(mail.list) != 1 {
		t.Fatalf("%d emails, want 1", len(mail.list))
	}
	if m := mail.list[0]; m.To != "owner@shop.test" || m.Tag != "whatsapp_handover" || m.FromName != "Renoxium" || m.Subject != "WhatsApp: Fatima needs you" {
		t.Fatalf("email %+v", m)
	}
}
