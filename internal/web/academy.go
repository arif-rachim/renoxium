package web

import (
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"
)

// The Academy is the video course "Build Your Business App by Chatting with
// ChatGPT" from the Renoxium YouTube channel: one salon, from a single message
// to a live booking site. The videos stay on YouTube; each lesson has its own
// page here with the video, the lesson before and after, and the whole course.

const academyPlaylist = "https://www.youtube.com/playlist?list=PLffyQNmX1jXc"

type academyLesson struct {
	Num      int
	Slug     string
	Title    string
	Summary  string
	Video    string // YouTube video ID
	Duration string // m:ss
	Module   string
}

type academyModule struct {
	Title, Intro string
	Lessons      []academyLesson
	Part         int // 1 for the first module
}

// academyCourse is the course in order; its lessons are numbered 0 to 20 as
// on YouTube.
var academyCourse = []academyModule{
	{Title: "Get started", Intro: "What Renoxium is, and how to add it to ChatGPT.", Lessons: []academyLesson{
		{Slug: "course-introduction", Title: "Course introduction", Video: "Ub8ZljDSohQ", Duration: "1:43",
			Summary: "What you will build in this course: a beauty salon's booking site, from one message to live."},
		{Slug: "add-renoxium-to-chatgpt", Title: "Add Renoxium to ChatGPT", Video: "hnSkwX4esTo", Duration: "0:57",
			Summary: "Connect Renoxium to ChatGPT. It works on the free plan."},
		{Slug: "what-can-renoxium-build", Title: "What can Renoxium build?", Video: "Or0uBid0uN8", Duration: "0:48",
			Summary: "The kinds of business apps you can ask for."},
	}},
	{Title: "Build your site", Intro: "From one message to a site that is yours.", Lessons: []academyLesson{
		{Slug: "build-a-salon-booking-site", Title: "Build a salon booking site", Video: "kjn2Tqcw9HE", Duration: "0:44",
			Summary: "Build a booking site from one message, on a private preview only you can see."},
		{Slug: "make-it-yours", Title: "Make it yours", Video: "AfCdBwK69lA", Duration: "1:13",
			Summary: "Your services, prices, staff and opening hours, in English and Arabic."},
		{Slug: "photos-and-logo", Title: "Photos and logo", Video: "6dkrXQqvnqw", Duration: "1:17",
			Summary: "Add your own photos and logo."},
		{Slug: "make-it-look-good", Title: "Make it look good", Video: "Pda23UcruWs", Duration: "0:38",
			Summary: "Change the look of your site."},
	}},
	{Title: "Test and publish", Intro: "Try it as a customer and as the owner, then go live.", Lessons: []academyLesson{
		{Slug: "test-like-a-customer", Title: "Test like a customer", Video: "pGyY7asmzlY", Duration: "0:27",
			Summary: "Try the site the way a customer would."},
		{Slug: "test-what-the-owner-does", Title: "Test what the owner does", Video: "ZDt6SNbpEzo", Duration: "0:48",
			Summary: "Check what you, the owner, see and do."},
		{Slug: "publish-your-site", Title: "Publish your site", Video: "XUoBD1YSsq8", Duration: "0:53",
			Summary: "Make it live. Nothing goes live until you confirm."},
	}},
	{Title: "Your admin panel", Intro: "Run the business from one panel.", Lessons: []academyLesson{
		{Slug: "admin-overview", Title: "Admin panel overview", Video: "2wXsIQGqwR0", Duration: "0:26",
			Summary: "A tour of your admin panel."},
		{Slug: "admin-data", Title: "Your data", Video: "tGndAt_kqh8", Duration: "0:46",
			Summary: "Your bookings and other data, and the calendar."},
		{Slug: "admin-payments-and-plan", Title: "Payments and plan", Video: "wh--6GJID5g", Duration: "0:29",
			Summary: "Card payments and your app's plan."},
		{Slug: "admin-customers", Title: "Customers", Video: "EqyMI-A8dzU", Duration: "0:16",
			Summary: "The customers who signed up on your site."},
		{Slug: "admin-settings", Title: "Settings", Video: "8R7ftD_tjP0", Duration: "0:35",
			Summary: "Staff, notifications and your own domain."},
	}},
	{Title: "When something goes wrong", Intro: "What to do, and what to ask your assistant.", Lessons: []academyLesson{
		{Slug: "checkout-fails", Title: "When checkout fails", Video: "lCxodf4VzuA", Duration: "0:38",
			Summary: "What to do when a customer cannot complete checkout."},
		{Slug: "other-things-that-go-wrong", Title: "Other things that go wrong", Video: "-raDaljImuo", Duration: "1:24",
			Summary: "Other problems you may meet, and how to fix them."},
	}},
	{Title: "Bonus", Intro: "More kinds of apps, and managing them.", Lessons: []academyLesson{
		{Slug: "online-shop", Title: "An online shop", Video: "tpFm4NxAU-Q", Duration: "1:29",
			Summary: "Build an online shop."},
		{Slug: "clinic-queue", Title: "A clinic queue", Video: "Qt3Nsg9d1jo", Duration: "0:47",
			Summary: "Build a walk-in queue for a clinic."},
		{Slug: "app-from-scratch", Title: "An app from scratch", Video: "BWmFRHzJyVE", Duration: "0:38",
			Summary: "Build an app that does not start from a template."},
		{Slug: "rename-and-delete", Title: "Rename and delete an app", Video: "eZ1M_vPwbTA", Duration: "0:45",
			Summary: "Give an app a new name, or delete it."},
	}},
}

// academyLessons is every lesson in order, with its number and module.
var academyLessons = func() []academyLesson {
	var all []academyLesson
	for mi := range academyCourse {
		m := &academyCourse[mi]
		m.Part = mi + 1
		for li := range m.Lessons {
			l := &m.Lessons[li]
			l.Num, l.Module = len(all), m.Title
			all = append(all, *l)
		}
	}
	return all
}()

// academyMinutes is the course's length, rounded to whole minutes.
func academyMinutes() int {
	secs := 0
	for _, l := range academyLessons {
		m, s, _ := strings.Cut(l.Duration, ":")
		mm, _ := strconv.Atoi(m)
		ss, _ := strconv.Atoi(s)
		secs += mm*60 + ss
	}
	return (secs + 30) / 60
}

func init() {
	publicPages = append(publicPages, "/academy")
	for _, l := range academyLessons {
		publicPages = append(publicPages, "/academy/"+l.Slug)
	}
}

func (s *Site) registerAcademy() {
	s.mux.HandleFunc("GET /academy", s.academyIndex)
	s.mux.HandleFunc("GET /academy/{lesson}", s.academyLesson)
}

func (s *Site) academyIndex(w http.ResponseWriter, r *http.Request) {
	data := map[string]any{"Course": academyCourse, "Count": len(academyLessons), "Minutes": academyMinutes(),
		"First": academyLessons[0], "Playlist": academyPlaylist}
	// Signed in, the course opens inside the owner's panel, like Templates.
	if u, ok := s.currentUser(r); ok && s.SingleApp == "" {
		data["Shell"] = s.ownerShell(u, "Academy", "/academy", s.csrfToken(w, r))
		render(w, http.StatusOK, "academy_app", data)
		return
	}
	for k, v := range s.landingData(false) {
		data[k] = v
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	landingPages.ExecuteTemplate(w, "academy", data)
}

func (s *Site) academyLesson(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("lesson")
	i := -1
	for n, l := range academyLessons {
		if l.Slug == slug {
			i = n
		}
	}
	if i < 0 {
		http.NotFound(w, r)
		return
	}
	l := academyLessons[i]
	data := map[string]any{"Lesson": l, "Course": academyCourse, "Count": len(academyLessons), "Playlist": academyPlaylist,
		"Title": fmt.Sprintf("%s | Renoxium Academy", l.Title)}
	if i > 0 {
		data["Prev"] = academyLessons[i-1]
	}
	if i+1 < len(academyLessons) {
		data["Next"] = academyLessons[i+1]
	}
	if u, ok := s.currentUser(r); ok && s.SingleApp == "" {
		data["SignedIn"] = true
		data["Shell"] = s.ownerShell(u, l.Title, "/academy", s.csrfToken(w, r))
		render(w, http.StatusOK, "academy_lesson_app", data)
		return
	}
	for k, v := range s.landingData(false) {
		data[k] = v
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	landingPages.ExecuteTemplate(w, "academy-lesson", data)
}

// academyShared are the parts of the course pages that the public site and
// the owner's panel both show.
const academyShared = `
{{define "academy-css"}}<style>
.ac-hero{padding-bottom:clamp(24px,4vw,40px)}
.ac-meta{display:flex;flex-wrap:wrap;gap:8px 20px;color:var(--slate);font-size:15px;margin:0 0 24px}
.ac-meta b{color:var(--ink);font-weight:600}
.ac-cta{display:flex;flex-wrap:wrap;gap:12px}
.ac-mod{display:grid;gap:20px;padding:clamp(28px,4vw,44px) 0;border-top:1px solid var(--line)}
.ac-mod:first-child{border-top:0;padding-top:0}
.ac-mod header p{margin:4px 0 0;color:var(--slate)}
.ac-mod h2{font-size:clamp(22px,2.4vw,28px);margin:0}
.ac-mod .ac-step{display:block;font-size:13px;font-weight:600;letter-spacing:.08em;text-transform:uppercase;color:var(--gold-text,#85650f);margin-bottom:6px}
.ac-grid{list-style:none;margin:0;padding:0;display:grid;gap:20px;grid-template-columns:repeat(auto-fill,minmax(240px,1fr))}
.ac-card a{display:block;color:var(--ink);text-decoration:none}
.ac-thumb{position:relative;display:block;aspect-ratio:16/9;border-radius:10px;overflow:hidden;background:var(--mist);border:1px solid var(--line)}
.ac-thumb img{width:100%;height:100%;object-fit:cover;display:block;transition:transform .3s}
.ac-card a:hover .ac-thumb img{transform:scale(1.03)}
.ac-dur{position:absolute;inset-inline-end:8px;bottom:8px;background:rgb(19 32 58 / .85);color:#fff;font-size:12.5px;font-weight:500;padding:2px 7px;border-radius:6px;font-variant-numeric:tabular-nums}
.ac-play{position:absolute;inset:0;margin:auto;width:52px;height:52px;border-radius:50%;background:rgb(255 255 255 / .92);display:grid;place-items:center;box-shadow:0 6px 18px -8px rgb(0 0 0 / .5);opacity:0;transition:opacity .2s}
.ac-play::before{content:"";margin-inline-start:4px;border-style:solid;border-width:9px 0 9px 15px;border-color:transparent transparent transparent var(--ink)}
.ac-card a:hover .ac-play,.ac-card a:focus-visible .ac-play{opacity:1}
.ac-card strong{display:block;margin-top:10px;font-weight:600;line-height:1.35}
.ac-card .ac-num{color:var(--slate);font-weight:500;font-variant-numeric:tabular-nums;margin-inline-end:6px}
.ac-card span.s{display:block;color:var(--slate);font-size:14.5px;line-height:1.5;margin-top:2px}
.ac-lesson{display:grid;gap:clamp(24px,4vw,48px);padding-top:clamp(20px,3vw,32px);padding-bottom:clamp(48px,6vw,80px)}
@media(min-width:1000px){.ac-lesson{grid-template-columns:minmax(0,1fr) 340px;align-items:start}}
.ac-crumb{font-size:14.5px;color:var(--slate);margin:0 0 14px}.ac-crumb a{color:inherit}
.ac-video{position:relative;aspect-ratio:16/9;border-radius:12px;overflow:hidden;background:#000}
.ac-video iframe{position:absolute;inset:0;width:100%;height:100%;border:0}
.ac-lesson h1{font-size:clamp(26px,3.2vw,38px);line-height:1.15;letter-spacing:-.02em;margin:22px 0 8px}
.ac-lesson .ac-sum{font-size:18px;line-height:1.55;color:var(--slate);margin:0 0 18px;max-width:40em}
.ac-nav{display:flex;flex-wrap:wrap;gap:12px;justify-content:space-between;margin-top:24px;padding-top:20px;border-top:1px solid var(--line)}
.ac-nav a{display:flex;flex-direction:column;gap:2px;max-width:48%;text-decoration:none;color:var(--ink)}
.ac-nav a small{color:var(--slate);font-size:13px}
.ac-nav a.nx{text-align:end;margin-inline-start:auto}
.ac-side{border:1px solid var(--line);border-radius:12px;padding:16px 0;max-height:none}
@media(min-width:1000px){.ac-side{position:sticky;top:88px;max-height:calc(100vh - 110px);overflow:auto}}
.ac-side h2{font-size:16px;margin:0 18px 8px}
.ac-side h3{font-size:12.5px;font-weight:600;letter-spacing:.08em;text-transform:uppercase;color:var(--slate);margin:16px 18px 4px}
.ac-side ol{list-style:none;margin:0;padding:0}
.ac-side li a{display:flex;gap:10px;padding:7px 18px;color:var(--ink);text-decoration:none;font-size:14.5px;line-height:1.4}
.ac-side li a:hover{background:var(--mist)}
.ac-side li a[aria-current]{background:var(--mist);box-shadow:inset 3px 0 0 var(--gold);font-weight:600}
.ac-side .n{color:var(--slate);font-variant-numeric:tabular-nums;min-width:1.6em}
.ac-side .d{margin-inline-start:auto;color:var(--slate);font-size:13px;font-variant-numeric:tabular-nums}
.ac-try{margin-top:28px;padding:20px;border-radius:12px;background:var(--mist)}
.ac-try p{margin:0 0 12px}
.own-ac{--ink:var(--fg);--slate:var(--muted);--mist:var(--bg)}
.own-ac .ac-meta{margin:10px 0 0}
.own-ac.ac-lesson{padding-top:0;padding-bottom:24px}
.own-ac .ac-side{background:var(--card)}
@media(min-width:1000px){.own-ac .ac-side{top:0;max-height:calc(100vh - 120px)}}
.own-ac .ac-mods{margin-top:28px}
</style>{{end}}

{{define "academy-modules"}}<div class="ac-mods">{{range $i, $m := .Course}}<section class="ac-mod" aria-labelledby="mod-{{$i}}"><header><span class="ac-step">Part {{$m.Part}}</span><h2 id="mod-{{$i}}">{{$m.Title}}</h2><p>{{$m.Intro}}</p></header>
<ol class="ac-grid">{{range $m.Lessons}}<li class="ac-card"><a href="/academy/{{.Slug}}"><span class="ac-thumb"><img src="https://i.ytimg.com/vi/{{.Video}}/mqdefault.jpg" alt="" loading="lazy" width="320" height="180"><span class="ac-play" aria-hidden="true"></span><span class="ac-dur">{{.Duration}}</span></span><strong><span class="ac-num">{{printf "%02d" .Num}}</span>{{.Title}}</strong><span class="s">{{.Summary}}</span></a></li>{{end}}</ol></section>
{{end}}</div>{{end}}

{{define "academy-player"}}<p class="ac-crumb"><a href="/academy">Academy</a> · {{.Lesson.Module}} · Lesson {{printf "%02d" .Lesson.Num}}</p>
<div class="ac-video"><iframe src="https://www.youtube-nocookie.com/embed/{{.Lesson.Video}}?rel=0" title="{{.Lesson.Title}}" allow="accelerometer; autoplay; clipboard-write; encrypted-media; gyroscope; picture-in-picture; web-share" referrerpolicy="strict-origin-when-cross-origin" allowfullscreen loading="lazy"></iframe></div>
<h1>{{.Lesson.Title}}</h1>
<p class="ac-sum">{{.Lesson.Summary}}</p>
<p class="ac-meta"><span>{{.Lesson.Duration}}</span><a href="https://www.youtube.com/watch?v={{.Lesson.Video}}" rel="noopener">Watch on YouTube</a></p>
<nav class="ac-nav" aria-label="Lessons">{{with .Prev}}<a href="/academy/{{.Slug}}" rel="prev"><small>← Previous</small>{{.Title}}</a>{{end}}{{with .Next}}<a class="nx" href="/academy/{{.Slug}}" rel="next"><small>Next →</small>{{.Title}}</a>{{else}}{{if .SignedIn}}<a class="nx" href="/"><small>You finished the course →</small>Go to your apps</a>{{else}}<a class="nx" href="/signup"><small>You finished the course →</small>Create your account</a>{{end}}{{end}}</nav>{{end}}

{{define "academy-side"}}<aside class="ac-side" aria-label="All lessons"><h2>All {{.Count}} lessons</h2>
{{range .Course}}<h3>{{.Title}}</h3><ol>{{range .Lessons}}<li><a href="/academy/{{.Slug}}"{{if eq .Slug $.Lesson.Slug}} aria-current="page"{{end}}><span class="n">{{printf "%02d" .Num}}</span><span>{{.Title}}</span><span class="d">{{.Duration}}</span></a></li>{{end}}</ol>{{end}}
</aside>{{end}}
`

var _ = template.Must(landingPages.Parse(academyShared + `
{{define "academy"}}{{template "lhead" "Renoxium Academy: build your business app by chatting with ChatGPT"}}{{template "landing-css"}}{{template "academy-css"}}{{template "og" .Base}}</head><body>
{{template "nav" "academy"}}
<main id="main">
<section class="hero page-head ac-hero" aria-labelledby="hero-h"><div class="wrap">
<h1 id="hero-h">Renoxium Academy</h1>
<p class="how-it">Build a real website for your business just by chatting with ChatGPT. No coding, no web designer. Follow one beauty salon from a single message to a live booking site.</p>
<p class="ac-meta"><span><b>{{.Count}}</b> short lessons</span><span><b>{{.Minutes}}</b> minutes in all</span><span>Real recordings of ChatGPT; the waiting is cut</span></p>
<div class="ac-cta"><a class="btn" href="/academy/{{.First.Slug}}">Start the course</a><a class="btn line" href="{{.Playlist}}" rel="noopener">Watch on YouTube</a></div>
</div></section>
<section class="block band" aria-label="Lessons"><div class="wrap">{{template "academy-modules" .}}</div></section>
{{template "page-end" "en"}}
</main>
{{template "footer" .Legal}}
{{template "landing-js"}}
</body></html>{{end}}

{{define "academy-lesson"}}{{template "lhead" .Title}}{{template "landing-css"}}{{template "academy-css"}}{{template "og" .Base}}</head><body>
{{template "nav" "academy"}}
<main id="main"><div class="wrap ac-lesson">
<article>{{template "academy-player" .}}
<div class="ac-try"><p><strong>Try it as you watch.</strong> Create a free account, then add Renoxium to ChatGPT or Claude.</p><a class="btn sm" href="/signup">Create your account</a></div>
</article>
{{template "academy-side" .}}
</div></main>
{{template "footer" .Legal}}
{{template "landing-js"}}
</body></html>{{end}}
`))

var _ = template.Must(pages.Parse(academyShared + `
{{define "academy_app"}}{{template "owntop" .}}{{template "owncss"}}{{template "academy-css"}}<div class="own-ac">
<div class="pagehead"><div><h1>Academy</h1><p class="sub">Build your business app by chatting with ChatGPT: follow one beauty salon from a single message to a live booking site.</p>
<p class="ac-meta"><span><b>{{.Count}}</b> short lessons</span><span><b>{{.Minutes}}</b> minutes in all</span></p></div>
<div class="acts"><a class="button" href="/academy/{{.First.Slug}}">Start the course</a><a class="button secondary" href="{{.Playlist}}" rel="noopener">Watch on YouTube</a></div></div>
{{template "academy-modules" .}}</div>
{{template "appbottom"}}{{end}}

{{define "academy_lesson_app"}}{{template "owntop" .}}{{template "owncss"}}{{template "academy-css"}}<div class="own-ac ac-lesson">
<article>{{template "academy-player" .}}</article>
{{template "academy-side" .}}</div>
{{template "appbottom"}}{{end}}
`))
