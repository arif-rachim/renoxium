package ziina

import (
	"encoding/hex"
	"testing"
)

func TestValidSignature(t *testing.T) {
	body := []byte(`{"event":"payment_intent.status.updated"}`)
	sig := hex.EncodeToString(Sign(body, "s3cret"))
	if !ValidSignature(body, sig, "s3cret") {
		t.Fatal("good signature refused")
	}
	for _, c := range []struct{ body, sig, secret string }{
		{string(body), sig, "other"}, {string(body) + " ", sig, "s3cret"}, {string(body), "zz", "s3cret"}, {string(body), "", "s3cret"}, {string(body), sig, ""},
	} {
		if ValidSignature([]byte(c.body), c.sig, c.secret) {
			t.Fatalf("accepted %+v", c)
		}
	}
}

func TestNewUUID(t *testing.T) {
	u := NewUUID()
	if len(u) != 36 || u[14] != '4' || u == NewUUID() {
		t.Fatalf("uuid %q", u)
	}
}
