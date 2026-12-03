package platform_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"net/url"
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/internal/applog"
	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/platform"
)

func pngBytes(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	return buf.Bytes()
}

// files.publish makes one private photo a public image a link holder can
// see (a token page shows it signed out), on live and on preview; PDFs stay
// private, the private file is unchanged, and the publish is logged.
func TestFilesPublishMakesOnePhotoPublic(t *testing.T) {
	def := rentalApp()
	def.Tables = append(def.Tables, appdef.Table{Name: "jobs", Columns: []appdef.Column{{Name: "photo", Type: "image"}, {Name: "token", Type: "text"}}})
	def.Scripts["share"] = `function handle(req) {
		const f = files.get(req.form.id);
		if (!f || f.user_id !== req.user.id) return {status: 400, text: "upload again"};
		const url = files.publish(f.id);
		db.exec("INSERT INTO jobs (photo, token) VALUES (?, 'tok')", url);
		return {json: {url: url}};
	}`
	def.Scripts["token"] = `function handle(req) { const j = db.query("SELECT photo FROM jobs WHERE token = ?", req.params.t)[0]; return {json: j || null} }`
	def.Scripts["missing"] = `function handle(req) { return {json: {url: files.publish("pf_00000000000000000000000000000000")}} }`
	def.Routes = append(def.Routes, appdef.Route{Method: "POST", Path: "/share", Script: "share", Auth: "user"},
		appdef.Route{Method: "GET", Path: "/t/:t", Script: "token"}, appdef.Route{Method: "GET", Path: "/missing", Script: "missing"})
	p, _ := newAuthPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "rental")
	if res, err := p.ApplyChange(ctx, "rental", def); err != nil || !res.OK {
		t.Fatal(err, res)
	}
	if _, err := p.Publish("rental", 0); err != nil {
		t.Fatal(err)
	}
	host := "rental.renoxium.test"

	// Live: a signed-in visitor's photo, published by the script.
	staff := signedInVisitor(t, p, host, "staff@mail.ae")
	photo := decodeUpload(t, staff.upload("site.jpg", "image/jpeg", jpegBytes(t), nil))
	w := staff.do("POST", "/share", url.Values{"id": {photo.ID}})
	var out struct{ URL string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || !strings.HasPrefix(out.URL, platform.FilesPrefix) || !strings.HasSuffix(out.URL, ".jpg") {
		t.Fatalf("publish on live: %d %s", w.Code, w.Body.String())
	}
	guest := newVisitor(t, p, host)
	if w := guest.do("GET", "/t/tok", nil); !strings.Contains(w.Body.String(), out.URL) {
		t.Fatalf("token page: %s", w.Body.String())
	}
	img := guest.do("GET", out.URL, nil)
	if img.Code != 200 || img.Header().Get("Content-Type") != "image/jpeg" || !strings.Contains(img.Header().Get("Cache-Control"), "public") {
		t.Fatalf("signed-out image: %d %v", img.Code, img.Header())
	}
	// The private file itself stays private and in place.
	if w := guest.do("GET", platform.PrivatePrefix+photo.ID, nil); w.Code != 404 {
		t.Fatalf("private file to a guest: %d", w.Code)
	}
	if _, err := p.PrivateFileInfo("rental", platform.Live, photo.ID); err != nil {
		t.Fatalf("private file gone after publish: %v", err)
	}
	logs, _ := p.Logs("rental", applog.Filter{Limit: 50})
	logged := false
	for _, e := range logs {
		logged = logged || strings.Contains(e.Message, "files.publish: visitor #") && strings.Contains(e.Message, photo.ID) && strings.Contains(e.Message, out.URL)
	}
	if !logged {
		t.Fatal("files.publish not logged")
	}
	// A PDF stays private; an unknown id gives null.
	pdf := decodeUpload(t, staff.upload("plan.pdf", "application/pdf", pdfBytes, nil))
	if w := staff.do("POST", "/share", url.Values{"id": {pdf.ID}}); w.Code < 400 || strings.Contains(w.Body.String(), platform.FilesPrefix) {
		t.Fatalf("publish a PDF: %d %s", w.Code, w.Body.String())
	}
	if w := guest.do("GET", "/missing", nil); w.Body.String() != `{"url":null}` {
		t.Fatalf("unknown id: %s", w.Body.String())
	}

	// Preview (rebuilt from live, its visitors included): the same, through the test tools.
	if res, err := p.ApplyChange(ctx, "rental", def); err != nil || !res.OK {
		t.Fatal(err, res)
	}
	res, err := p.TestRequest(ctx, "rental", platform.TestRequestInput{Method: "POST", Path: platform.UploadPath, UserEmail: "staff@mail.ae",
		Files: map[string]platform.TestFile{"file": {Name: "p.png", Type: "image/png", Base64: base64.StdEncoding.EncodeToString(pngBytes(t))}}})
	var prev uploaded
	if err != nil || res.Status != 200 || json.Unmarshal([]byte(res.Body), &prev) != nil {
		t.Fatalf("preview upload: %v %+v", err, res)
	}
	res, err = p.TestRequest(ctx, "rental", platform.TestRequestInput{Method: "POST", Path: "/share", UserEmail: "staff@mail.ae", Form: map[string]string{"id": prev.ID}})
	if err != nil || res.Status != 200 || !strings.Contains(res.Body, platform.FilesPrefix) {
		t.Fatalf("publish on preview: %v %+v", err, res)
	}
	var shared struct{ URL string }
	json.Unmarshal([]byte(res.Body), &shared)
	shown, err := p.TestRequest(ctx, "rental", platform.TestRequestInput{Path: shared.URL})
	if err != nil || shown.Status != 200 {
		t.Fatalf("published preview image: %q %v %+v", shared.URL, err, shown)
	}
}
