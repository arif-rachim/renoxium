package web_test

import (
	"net/http"
	"strings"
	"testing"
)

// The Academy lists the course's lessons, each with its own page that plays
// the video and links the lessons before and after it.
func TestAcademy(t *testing.T) {
	e := newEnv(t)
	r, _ := http.Get(e.base + "/academy")
	page := read(t, r)
	if r.StatusCode != 200 || strings.Count(page, `class="ac-card"`) != 21 || !strings.Contains(page, `href="/academy/course-introduction">Start the course`) ||
		!strings.Contains(page, "Part 6") || !strings.Contains(page, `aria-current="page">Academy`) {
		t.Fatalf("academy: %d %s", r.StatusCode, page)
	}

	r, _ = http.Get(e.base + "/academy/make-it-yours")
	page = read(t, r)
	for _, want := range []string{"https://www.youtube-nocookie.com/embed/AfCdBwK69lA", "<h1>Make it yours</h1>", "Lesson 04",
		`href="/academy/build-a-salon-booking-site" rel="prev"`, `href="/academy/photos-and-logo" rel="next"`, `aria-current="page"><span class="n">04</span>`} {
		if !strings.Contains(page, want) {
			t.Errorf("lesson page lacks %s", want)
		}
	}
	r, _ = http.Get(e.base + "/academy/rename-and-delete")
	if page := read(t, r); !strings.Contains(page, "You finished the course") || strings.Contains(page, `rel="next"`) {
		t.Error("the last lesson ends with signing up")
	}
	if r, _ := http.Get(e.base + "/academy/nope"); r.StatusCode != 404 {
		t.Errorf("unknown lesson: %d", r.StatusCode)
	}

	r, _ = http.Get(e.base + "/sitemap.xml")
	if page := read(t, r); !strings.Contains(page, "/academy</loc>") || !strings.Contains(page, "/academy/clinic-queue</loc>") {
		t.Error("the sitemap lists the academy and its lessons")
	}
	r, _ = http.Get(e.base + "/pricing")
	if page := read(t, r); !strings.Contains(page, `href="/academy">Academy</a>`) {
		t.Error("the menu links the academy")
	}
}

// Signed in, the Academy opens inside the owner's panel, with Academy in its
// menu, and asks for no account.
func TestAcademySignedIn(t *testing.T) {
	e := newEnv(t)
	c := e.browser()
	e.signup(c, "omar@shop.ae")
	r, _ := c.Get(e.base + "/")
	if page := read(t, r); !strings.Contains(page, `href="/academy"`) {
		t.Error("the owner's menu links the academy")
	}
	r, _ = c.Get(e.base + "/academy")
	page := read(t, r)
	if r.StatusCode != 200 || !strings.Contains(page, `class="sidenav"`) || !strings.Contains(page, "omar@shop.ae") ||
		strings.Count(page, `class="ac-card"`) != 21 || strings.Contains(page, "Create account") {
		t.Fatalf("signed-in academy: %d %s", r.StatusCode, page)
	}
	r, _ = c.Get(e.base + "/academy/rename-and-delete")
	page = read(t, r)
	if !strings.Contains(page, "youtube-nocookie.com/embed/eZ1M_vPwbTA") || !strings.Contains(page, "Go to your apps") ||
		strings.Contains(page, "/signup") || !strings.Contains(page, `class="sidenav"`) {
		t.Errorf("signed-in lesson: %s", page)
	}
}
