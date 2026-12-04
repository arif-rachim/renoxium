package platform

import (
	"strings"
	"testing"
)

// Without a browser: each kind of blocked host gets its own reason.
func TestBlockedHostChecksSayWhy(t *testing.T) {
	checks := strings.Join(blockedHostChecks([]string{"api.mapbox.com", "images.example.net", "data.example.com"},
		map[string]bool{"images.example.net": true, "data.example.com": false}), "\n")
	for _, want := range []string{
		"the map from api.mapbox.com is missing only in this screenshot",
		"images from images.example.net are missing: the preview's test browser loads only the preview itself and public CDNs",
		"upload it with upload_file and store the /_rx/files/ url",
		"the page tried to reach data.example.com from the browser",
	} {
		if !strings.Contains(checks, want) {
			t.Errorf("missing %q in %s", want, checks)
		}
	}
	if strings.Contains(checks, "reach images.example.net") {
		t.Errorf("an image host is told to use http.fetch: %s", checks)
	}
}
