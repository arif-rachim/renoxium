package platform

import (
	"testing"
	"time"
)

// SavePickForTest saves a pick on an app's preview, as the picker's request
// does.
func SavePickForTest(t *testing.T, p *Platform, app string, in Pick) (Pick, error) {
	t.Helper()
	st, err := p.loadStage(app, Preview)
	if err != nil || st == nil {
		t.Fatalf("preview of %s: %v", app, err)
	}
	return p.SavePick(st, in)
}

// AgePickForTest makes a pick look d older than it is.
func AgePickForTest(t *testing.T, p *Platform, code string, d time.Duration) {
	t.Helper()
	var created string
	if err := p.db.QueryRow(`SELECT created_at FROM picks WHERE code = ?`, code).Scan(&created); err != nil {
		t.Fatal(err)
	}
	at, err := time.Parse(pickTime, created)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.db.Exec(`UPDATE picks SET created_at = ? WHERE code = ?`, at.Add(-d).Format(pickTime), code); err != nil {
		t.Fatal(err)
	}
}

// PickCountForTest counts the stored picks of an app.
func PickCountForTest(t *testing.T, p *Platform, app string) int {
	t.Helper()
	var n int
	if err := p.db.QueryRow(`SELECT count(*) FROM picks WHERE app = ?`, app).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
