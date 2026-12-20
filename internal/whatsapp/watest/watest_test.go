package watest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/whatsapp"
)

func TestFakeMeta(t *testing.T) {
	f := NewFakeMeta(t)
	f.Then(Answer{}, Answer{Status: 503}, Answer{Code: 131047}, Answer{Sleep: 200 * time.Millisecond})
	api := whatsapp.CloudAPI{Token: "tok", PhoneNumberID: "111", BaseURL: f.URL}
	ctx := context.Background()
	if id, err := api.SendTextID(ctx, "+971500000001", "one"); err != nil || id == "" {
		t.Fatalf("ok answer: %q %v", id, err)
	}
	if _, err := api.SendTextID(ctx, "+971500000001", "two"); err == nil || !whatsapp.Retryable(err) {
		t.Fatalf("503: %v", err)
	}
	var we *whatsapp.Error
	if _, err := api.SendTextID(ctx, "+971500000001", "three"); !errors.As(err, &we) || we.Code != 131047 || whatsapp.Retryable(err) {
		t.Fatalf("131047: %v", err)
	}
	short, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if _, err := api.SendTextID(short, "+971500000001", "four"); err == nil {
		t.Fatal("slow answer did not time out")
	}
	if got := f.Texts(); len(got) != 4 || got[0] != "one" || f.Sent()[0].Auth != "Bearer tok" {
		t.Fatalf("sent %+v", f.Sent())
	}
}
