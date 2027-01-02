package web

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/arif-rachim/renoxium/internal/accounts"
	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/files"
	"github.com/arif-rachim/renoxium/internal/platform"
)

func (s *Site) registerAdmin() {
	s.mux.HandleFunc("GET /apps/{app}", s.adminApp)
	s.mux.HandleFunc("GET /apps/{app}/cover.jpg", s.appCoverImage)
	s.mux.HandleFunc("GET /apps/{app}/sales", s.adminApp)
	s.mux.HandleFunc("GET /apps/{app}/status", s.adminApp)
	s.mux.HandleFunc("GET /apps/{app}/t/{table}", s.adminList)
	s.mux.HandleFunc("GET /apps/{app}/t/{table}/calendar", s.adminCalendar)
	s.mux.HandleFunc("GET /apps/{app}/t/{table}/export.csv", s.adminTableCSV)
	s.mux.HandleFunc("GET /apps/{app}/t/{table}/new", s.adminForm)
	s.mux.HandleFunc("POST /apps/{app}/t/{table}/new", s.adminSave)
	s.mux.HandleFunc("GET /apps/{app}/t/{table}/{id}", s.adminForm)
	s.mux.HandleFunc("POST /apps/{app}/t/{table}/{id}", s.adminSave)
	s.mux.HandleFunc("POST /apps/{app}/t/{table}/{id}/delete", s.adminDelete)
	s.mux.HandleFunc("GET /apps/{app}/visitors", s.adminVisitors)
	s.mux.HandleFunc("POST /apps/{app}/visitors/{id}/delete", s.adminDeleteVisitor)
	s.mux.HandleFunc("GET /pick/{code}", s.pickPage)
	s.mux.HandleFunc("GET /pick/{code}/", s.pickPage)
	s.mux.HandleFunc("GET /apps/{app}/preview", s.adminPreview)
	s.mux.HandleFunc("GET /apps/{app}/data-stage", s.adminDataStage)
	s.mux.HandleFunc("GET /apps/{app}/preview/{page...}", s.adminPreview)
	s.mux.HandleFunc("GET /apps/{app}/publish", s.publishForm)
	s.mux.HandleFunc("GET /apps/{app}/files/{id}", s.adminPrivateFile)
	s.mux.HandleFunc("POST /apps/{app}/publish", s.publishConfirm)
}

func (s *Site) publishLink(app string, version int) string {
	return fmt.Sprintf("%s/apps/%s/publish?version=%d", s.base, app, version)
}

// publishForm asks the owner to confirm a publish their agent asked for.
func (s *Site) publishForm(w http.ResponseWriter, r *http.Request) {
	u, app, ok := s.allowed(w, r, platform.ActPublish)
	if !ok {
		return
	}
	version, err := strconv.Atoi(r.URL.Query().Get("version"))
	if err != nil || version < 1 {
		notFound(w, err)
		return
	}
	if _, _, err := s.platform.Definition(app, version); err != nil {
		notFound(w, err)
		return
	}
	info, err := s.platform.Info(app)
	if err != nil {
		serverError(w, err)
		return
	}
	pl, _ := s.platform.AppPlan(app)
	if pl.Problem == "" {
		pl.Ready = true
	}
	sh := s.shell(r, u, app, "Publish", "/apps/"+app, false)
	sh.PreviewData = false // the page is about what goes live, not the preview's test data
	starting := s.platform.StartingRows(app, version)
	def, _, _ := s.platform.Definition(app, version)
	labels := tableLabels(def)
	public, link := s.platform.PublicReadsOf(app, version), s.platform.LinkReadsOf(app, version)
	var seeds []seedChoice
	for _, t := range sortedKeys(starting) {
		seeds = append(seeds, seedChoice{Table: t, Label: labels(t), Rows: starting[t]})
	}
	render(w, http.StatusOK, "publish", map[string]any{"Shell": sh, "Info": info, "Version": version, "CSRF": s.csrfToken(w, r),
		"Rollback": version < info.LiveVersion, "Plan": pl, "Unsaved": unsavedText(s.platform.UnsavedPreviewChanges(app), labels),
		"PublicTables": readTables(public, labels), "Public": platform.PublicReadsText(public),
		"LinkTables": readTables(link, labels), "Link": platform.LinkReadsText(link),
		"Seeds": seeds, "GoLive": s.platform.PublishWarnings(app, version)})
}

// seedChoice is a table whose starting rows go live with a publish.
type seedChoice struct {
	Table, Label string
	Rows         int
}

// tableLabels names an app's tables as the owner sees them in the menu.
func tableLabels(def *appdef.App) func(string) string {
	return func(name string) string {
		if def != nil {
			for _, t := range def.Tables {
				if t.Name == name {
					return tableLabel(t)
				}
			}
		}
		return label(name)
	}
}

// readTables is the tables some pages show, by their labels, each once: "Products, Shop texts".
func readTables(reads []platform.PublicRead, labels func(string) string) string {
	var out []string
	for _, r := range reads {
		for _, t := range r.Tables {
			if l := labels(t); !slices.Contains(out, l) {
				out = append(out, l)
			}
		}
	}
	return strings.Join(out, ", ")
}

// unsavedText lists preview-only edits in words: "Products #3 (price changed); Orders #9 (added)".
func unsavedText(edits []platform.PreviewEdit, labels func(string) string) string {
	var parts []string
	for _, e := range edits {
		what := map[string]string{"insert": "added", "update": "changed", "delete": "deleted"}[e.Action]
		if what == "" {
			what = e.Action
		}
		if e.Action == "update" && len(e.Fields) > 0 {
			what = strings.Join(e.Fields, ", ") + " changed"
		}
		parts = append(parts, fmt.Sprintf("%s #%d (%s)", labels(e.Table), e.Row, what))
	}
	return strings.Join(parts, "; ")
}

func (s *Site) publishConfirm(w http.ResponseWriter, r *http.Request) {
	u, app, ok := s.allowed(w, r, platform.ActPublish)
	if !ok {
		return
	}
	if !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	version, err := strconv.Atoi(r.PostFormValue("version"))
	if err != nil || version < 1 {
		notFound(w, err)
		return
	}
	// Only tables whose seed rows would go live now can be left out.
	starting := s.platform.StartingRows(app, version)
	var skip []string
	for _, t := range r.PostForm["skip_seed"] {
		if starting[t] > 0 && !slices.Contains(skip, t) {
			skip = append(skip, t)
		}
	}
	res, err := s.platform.PublishWithoutSeed(app, version, skip)
	if err != nil {
		render(w, http.StatusConflict, "error", map[string]any{"Signed": true, "Message": "Could not publish: " + err.Error()})
		return
	}
	note := fmt.Sprintf("%s published version %d", u.Label(), version)
	if len(skip) > 0 {
		sort.Strings(skip)
		note += " without the starting rows of " + strings.Join(skip, ", ")
	}
	s.platform.Note(app, note)
	s.platform.RecordActivity(app, callerOf(u), u.Label(), "web", "publish", fmt.Sprintf("version %d", version))
	if !s.isOwnerOf(u, app) {
		s.editorPublished(r, app, u, version)
	}
	// Just published: the owner now looks at live data, not the preview's.
	http.SetCookie(w, &http.Cookie{Name: previewDataCookie, Path: "/apps/" + app, MaxAge: -1, HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode})
	msg := fmt.Sprintf("Version %d is live at %s.", res.LiveVersion, res.LiveURL)
	for _, n := range res.Notes {
		msg += " Renoxium " + n + "."
	}
	render(w, http.StatusOK, "notice", map[string]any{"Signed": true, "Title": "Published", "Message": msg,
		"Link": res.LiveURL, "LinkText": "Open the live site", "Back": "/apps/" + app})
}

// adminPreview sends the owner to their app's private preview with a
// short-lived link that unlocks it in this browser. /apps/<app>/preview/<page>
// opens that page of the preview, as assistants link to pages they changed.
func (s *Site) adminPreview(w http.ResponseWriter, r *http.Request) {
	if _, app, ok := s.member(w, r); ok {
		next := "/" + r.PathValue("page")
		if r.URL.RawQuery != "" {
			next += "?" + r.URL.RawQuery
		}
		w.Header().Set("Referrer-Policy", "no-referrer")
		http.Redirect(w, r, s.platform.PreviewLinkTo(app, next), http.StatusSeeOther)
	}
}

// pickPage shows a pick to the owner or staff of its app. A missing pick and
// somebody else's pick answer the same, so a code tells nothing about which
// picks exist.
func (s *Site) pickPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	u, signedIn := s.currentUser(r)
	if !signedIn {
		http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusSeeOther)
		return
	}
	pk, err := s.platform.GetPick(strings.TrimSuffix(r.PathValue("code"), "/"))
	if errors.Is(err, platform.ErrPickExpired) {
		render(w, http.StatusGone, "error", map[string]any{"Signed": true, "Message": "This pick is older than 1 hour and was deleted. Pick the element again on the preview."})
		return
	}
	// Owner and editors build the app, so their assistants can read the pick.
	isOwner := err == nil && s.platform.Can(callerOf(u), pk.App, platform.ActRead) == nil
	if err != nil || !(isOwner || s.platform.Can(callerOf(u), pk.App, platform.ActData) == nil) {
		render(w, http.StatusNotFound, "error", map[string]any{"Signed": true, "Message": "This pick does not exist or is not yours."})
		return
	}
	data := map[string]any{"Shell": s.shell(r, u, pk.App, "Pick", "/pick/"+pk.Code, false), "Pick": pk, "IsOwner": isOwner}
	// A redacted address has ":token" where a secret was, so it cannot be opened.
	if !pk.Redacted {
		data["Open"] = "/apps/" + pk.App + "/preview" + pk.URL
	}
	render(w, http.StatusOK, "pick", data)
}

// previewDataCookie marks, for one app's pages, that the admin panel shows
// and edits the preview's data instead of live data.
const previewDataCookie = "rx_data"

// adminDataStage switches the data pages of an app between live data and
// the preview's test data. Preview data lets the owner add photos and rows
// before the first publish; it is replaced each time the app is changed.
// It only changes what this browser shows, like a filter, so it is a link.
func (s *Site) adminDataStage(w http.ResponseWriter, r *http.Request) {
	_, app, ok := s.member(w, r)
	if !ok {
		return
	}
	c := &http.Cookie{Name: previewDataCookie, Value: "preview", Path: "/apps/" + app, HttpOnly: true, Secure: s.secure,
		SameSite: http.SameSiteLaxMode, MaxAge: 12 * 3600}
	if r.URL.Query().Get("stage") != "preview" || s.platform.IsDemo(app) {
		c.Value, c.MaxAge = "", -1
	}
	http.SetCookie(w, c)
	back := r.URL.Query().Get("back")
	if !strings.HasPrefix(back, "/apps/"+app) || strings.HasPrefix(back, "//") {
		back = "/apps/" + app
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

// owner returns the signed-in user if they own the app in the path. It has
// already answered the request when ok is false.
func (s *Site) owner(w http.ResponseWriter, r *http.Request) (u accounts.User, app string, ok bool) {
	return s.allowed(w, r, platform.ActManage)
}

// member returns the signed-in user if they own the app in the path, edit
// it, or are on its staff with a confirmed email (staff are matched by
// email, so an unconfirmed address must not get access). It has already
// answered the request when ok is false.
func (s *Site) member(w http.ResponseWriter, r *http.Request) (u accounts.User, app string, ok bool) {
	return s.allowed(w, r, platform.ActData)
}

// allowed returns the signed-in user if they may do a on the app in the
// path (platform.Can). Staff, and people with no role, get the same "no
// such app" page as before roles existed; an editor asking for an
// owner-only page is told why. It has already answered the request when ok
// is false.
func (s *Site) allowed(w http.ResponseWriter, r *http.Request, a platform.Action) (u accounts.User, app string, ok bool) {
	app = r.PathValue("app")
	u, signedIn := s.currentUser(r)
	if !signedIn {
		http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusSeeOther)
		return u, app, false
	}
	c := callerOf(u)
	err := s.platform.Can(c, app, a)
	if err == nil {
		return u, app, true
	}
	if role, _ := s.platform.RoleOf(c, app); errors.Is(err, platform.ErrForbidden) && role == platform.RoleEditor {
		render(w, http.StatusForbidden, "error", map[string]any{"Signed": true, "Message": "You are an editor of " + app + ": " + err.Error() + "."})
		return u, app, false
	}
	render(w, http.StatusNotFound, "error", map[string]any{"Message": "There is no app called " + app + " in your account."})
	return u, app, false
}

func (s *Site) isOwnerOf(u accounts.User, app string) bool {
	return s.platform.CheckOwner(u.ID, app) == nil
}

type field struct {
	Name, Label, Help, Type, Input, Value, Error string
	Options                                      []string
	Required, Checked                            bool
	Choices                                      []platform.RefChoice // ref columns: the other table's rows
	FileName                                     string               // file columns: the stored file's name, "" if it is gone
	OwnerOnly                                    bool                 // file columns seen by staff: no link, no delete
	Mask                                         string               // number boxes: "int" or "dec" (see uikit.go)
	Date, Time                                   string               // datetime columns: dd-Mmm-yyyy and hh:mm
	DateOnly                                     bool                 // datetime columns with input date: no time box
	RangeStart, RangeEnd                         string               // a start/end pair of datetime columns: the other box's id
	Phone                                        phoneField           // phone columns: country list and number
	Unit, Min, Max, Step                         string               // number fields (adminfields.go)
	MaxLen                                       int
	Dir                                          string // text boxes: auto, or rtl for an Arabic column
	Stars                                        []int
	Hours, Minutes                               string          // duration
	Picked                                       map[string]bool // chips and tags
	Pair                                         *field          // location: the longitude beside the latitude
}

func (s *Site) adminForm(w http.ResponseWriter, r *http.Request) {
	_, app, demo, ok := s.viewer(w, r)
	if !ok {
		return
	}
	table := r.PathValue("table")
	t, err := s.table(r.Context(), app, table)
	if err != nil {
		notFound(w, err)
		return
	}
	var row map[string]any
	var id int64
	if raw := r.PathValue("id"); raw != "" {
		if id, err = strconv.ParseInt(raw, 10, 64); err != nil {
			notFound(w, err)
			return
		}
		if row, err = s.platform.AdminGet(r.Context(), app, table, id); err != nil {
			notFound(w, err)
			return
		}
	}
	if demo && row == nil {
		http.Redirect(w, r, "/apps/"+app+"/t/"+table, http.StatusSeeOther) // no new rows in a read-only demo
		return
	}
	values := map[string]string{}
	for _, c := range t.Columns {
		values[c.Name] = formValue(row[c.Name], c.Type)
		if row == nil && c.Type == "boolean" && onByDefault(c.Name) {
			values[c.Name] = "1"
		}
	}
	s.renderForm(w, r, http.StatusOK, app, t, id, row, values, nil, r.URL.Query().Get("saved") == "1")
}

func (s *Site) renderForm(w http.ResponseWriter, r *http.Request, status int, app string, t appdef.Table, id int64, row map[string]any,
	values map[string]string, errs platform.FieldErrors, saved bool) {
	u, _ := s.currentUser(r)
	isOwner := s.isOwnerOf(u, app)
	var fields []field
	hasImage := false
	for _, c := range t.Columns {
		f := field{Name: c.Name, Label: columnLabel(c), Help: c.Help, Type: c.Type, Value: values[c.Name], Required: c.Required, Error: errs[c.Name]}
		f.Input = widgetFor(t, c)
		switch f.Input {
		case "skip":
			continue
		case "select":
			f.Options = c.Options
			if f.Value != "" && !slices.Contains(c.Options, f.Value) {
				f.Options = append([]string{f.Value}, c.Options...)
			}
		case "checkbox":
			f.Checked = f.Value == "1"
		case "refselect":
			if choices, err := s.platform.RefChoices(r.Context(), app, c); err == nil {
				f.Choices = choices
			} else {
				f.Input = "number"
			}
		case "image", "signature":
			hasImage = true
		case "file":
			f.OwnerOnly = !isOwner
			if pf, err := s.platform.PrivateFileInfo(app, s.platform.AdminStageFor(r.Context(), app), f.Value); err == nil {
				f.FileName = pf.Name
				if !isOwner {
					f.FileName = "Document"
				}
			}
		case "phone":
			f.Phone = s.phoneFieldFor("f-"+c.Name, c.Name, r.PostFormValue(c.Name+"__country"), f.Value, false)
			f.Phone.Required = c.Required
		case "text":
			if len(f.Value) > 80 || strings.ContainsAny(f.Value, "\n") {
				f.Input = "textarea"
			}
		}
		s.fillWidget(r, t, c, &f, values)
		fields = append(fields, f)
	}
	var other string
	for k, v := range errs {
		if !hasColumn(t, k) {
			other = label(k) + ": " + v
		}
	}
	liveURL := ""
	if info, err := s.platform.Info(app); err == nil {
		liveURL = info.LiveURL
	}
	created, name := "", ""
	if row != nil {
		created = display(row["created_at"], "datetime")
		name = rowName(t, row)
	}
	render(w, status, "admin_form", map[string]any{
		"App": app, "Table": t.Name, "Label": tableLabel(t), "ID": id, "Name": name, "Fields": fields, "Created": created,
		"CSRF": s.csrfToken(w, r), "Saved": saved, "Error": other, "HasErrors": len(errs) > 0,
		"HasImage": hasImage, "LiveURL": liveURL, "Back": calendarBack(r, app, t.Name), "Notice": s.hookNotice(r, app),
		"Demo": s.platform.IsDemo(app), "Shell": s.shell(r, u, app, tableLabel(t), "/apps/"+app+"/t/"+t.Name, s.platform.IsDemo(app)),
	})
}

// hookNotice is the notice about a failed on_admin_change run after this
// person's last change, shown once on the next admin page.
func (s *Site) hookNotice(r *http.Request, app string) string {
	u, ok := s.currentUser(r)
	if !ok {
		return ""
	}
	return s.platform.AdminNotice(app, u.Label())
}

func (s *Site) adminSave(w http.ResponseWriter, r *http.Request) {
	u, app, ok := s.member(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, files.MaxUpload+1<<20) // one camera photo, shrunk on the way in
	if ct := r.Header.Get("Content-Type"); strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				render(w, http.StatusRequestEntityTooLarge, "error", map[string]any{"Message": files.ErrPhotoTooLarge.Error() + ". Go back and choose a smaller image, or save the photos one at a time."})
				return
			}
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		defer r.MultipartForm.RemoveAll()
	}
	if !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	table := r.PathValue("table")
	t, err := s.table(r.Context(), app, table)
	if err != nil {
		notFound(w, err)
		return
	}
	var id int64
	if raw := r.PathValue("id"); raw != "" {
		if id, err = strconv.ParseInt(raw, 10, 64); err != nil {
			notFound(w, err)
			return
		}
	}
	values := map[string]string{}
	uploadErrs := platform.FieldErrors{}
	var dropFiles []string // visitor files the owner chose to delete, once the row is saved
	isOwner := s.isOwnerOf(u, app)
	var stored map[string]any // the row as saved, for file columns staff may not change
	if !isOwner && id != 0 {
		stored, _ = s.platform.AdminGet(r.Context(), app, table, id)
	}
	for _, c := range t.Columns {
		values[c.Name] = r.PostFormValue(c.Name)
		if v, msg := readWidget(r, t, c, values[c.Name]); msg != "" {
			values[c.Name] = v
			uploadErrs[c.Name] = msg
			continue
		} else {
			values[c.Name] = v
		}
		switch {
		case c.Type == "datetime" && (r.PostForm.Has(c.Name+"__date") || r.PostForm.Has(c.Name+"__time")):
			v, msg := joinDateTime(r.PostFormValue(c.Name+"__date"), r.PostFormValue(c.Name+"__time"))
			values[c.Name] = v
			if msg != "" {
				uploadErrs[c.Name] = msg
			}
		case c.Type == "integer" || c.Type == "real":
			values[c.Name] = strings.ReplaceAll(strings.TrimSpace(values[c.Name]), ",", "") // 1,250 is 1250
		case c.Type == "text" && r.PostForm.Has(c.Name+"__country"):
			values[c.Name] = joinPhone(r.PostFormValue(c.Name+"__country"), values[c.Name])
		}
		if c.Type == "file" && !isOwner {
			// Staff can neither remove a visitor's document nor point the
			// row at another one: the stored value stays.
			values[c.Name] = formValue(stored[c.Name], c.Type)
			continue
		}
		if c.Type == "file" && r.PostFormValue(c.Name+"__delete") == "1" {
			dropFiles = append(dropFiles, values[c.Name])
			values[c.Name] = ""
		}
		if c.Type != "image" {
			continue
		}
		if r.PostFormValue(c.Name+"__remove") == "1" {
			values[c.Name] = ""
		}
		if file, _, err := r.FormFile(c.Name + "__upload"); err == nil {
			info, err := s.platform.AddFile(app, file)
			file.Close()
			if err != nil {
				uploadErrs[c.Name] = err.Error()
				continue
			}
			values[c.Name] = info.URL
		}
	}
	var newID int64
	if len(uploadErrs) > 0 {
		err = uploadErrs
	} else {
		newID, err = s.platform.AdminSave(r.Context(), app, table, id, values, u.Label())
	}
	var ferr platform.FieldErrors
	switch {
	case errors.As(err, &ferr):
		var row map[string]any
		if id != 0 {
			row, _ = s.platform.AdminGet(r.Context(), app, table, id)
		}
		s.renderForm(w, r, http.StatusUnprocessableEntity, app, t, id, row, values, ferr, false)
	case errors.Is(err, platform.ErrNotFound):
		notFound(w, err)
	case err != nil:
		serverError(w, err)
	default:
		for _, id := range dropFiles {
			if s.platform.DeletePrivateFile(app, s.platform.AdminStageFor(r.Context(), app), id) == nil {
				s.platform.Note(app, fmt.Sprintf("%s deleted uploaded file %s", u.Label(), id))
			}
		}
		next := fmt.Sprintf("/apps/%s/t/%s/%d?saved=1", app, table, newID)
		if back := calendarBack(r, app, table); back != "" {
			next += "&back=" + url.QueryEscape(back)
		}
		http.Redirect(w, r, next, http.StatusSeeOther)
	}
}

// adminPrivateFile streams a visitor's private upload of the live app to
// its owner or staff, signed in to the Renoxium site; the app host only
// ever shows a file to the visitor who uploaded it.
//
// Owner only: these are visitors' personal documents (passports, licences),
// and staff are matched by an email address the owner typed. Staff get 404,
// as if the file did not exist.
func (s *Site) adminPrivateFile(w http.ResponseWriter, r *http.Request) {
	_, app, ok := s.allowed(w, r, platform.ActRead)
	if !ok {
		return
	}
	f, fh, err := s.platform.OpenPrivateFile(app, s.platform.AdminStageFor(r.Context(), app), r.PathValue("id"))
	if err != nil {
		notFound(w, err)
		return
	}
	defer fh.Close()
	platform.ServePrivateFile(w, r, f, fh)
}

// privateFileName is what the table list shows for a file column.
func (s *Site) privateFileName(ctx context.Context, app string, v any) string {
	id, _ := v.(string)
	if id == "" {
		return ""
	}
	if f, err := s.platform.PrivateFileInfo(app, s.platform.AdminStageFor(ctx, app), id); err == nil {
		return f.Name
	}
	return "(file deleted)"
}

func (s *Site) adminDelete(w http.ResponseWriter, r *http.Request) {
	u, app, ok := s.member(w, r)
	if !ok {
		return
	}
	if !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	table := r.PathValue("table")
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		notFound(w, err)
		return
	}
	if err := s.platform.AdminDelete(r.Context(), app, table, id, u.Label()); err != nil {
		if errors.Is(err, platform.ErrNotFound) {
			notFound(w, err)
			return
		}
		render(w, http.StatusConflict, "error", map[string]any{"Message": "Could not delete: " + err.Error()})
		return
	}
	next := "/apps/" + app + "/t/" + table
	if back := calendarBack(r, app, table); back != "" {
		next = back
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func (s *Site) adminDeleteVisitor(w http.ResponseWriter, r *http.Request) {
	u, app, ok := s.owner(w, r)
	if !ok {
		return
	}
	if !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		notFound(w, err)
		return
	}
	if err := s.platform.DeleteVisitor(r.Context(), app, id, u.Label()); err != nil {
		notFound(w, err)
		return
	}
	http.Redirect(w, r, "/apps/"+app+"/visitors", http.StatusSeeOther)
}

func (s *Site) table(ctx context.Context, app, name string) (appdef.Table, error) {
	tables, err := s.platform.TablesFor(ctx, app)
	if err != nil {
		return appdef.Table{}, err
	}
	for _, t := range tables {
		if t.Name == name {
			return t, nil
		}
	}
	return appdef.Table{}, platform.ErrNotFound
}

func hasColumn(t appdef.Table, name string) bool {
	for _, c := range t.Columns {
		if c.Name == name {
			return true
		}
	}
	return false
}

func notFound(w http.ResponseWriter, err error) {
	render(w, http.StatusNotFound, "error", map[string]any{"Message": "Not found."})
}

func serverError(w http.ResponseWriter, err error) {
	render(w, http.StatusInternalServerError, "error", map[string]any{"Message": "Something went wrong. Try again in a moment."})
}

// label turns price_aed into "Price aed".
func tableLabel(t appdef.Table) string {
	if t.Label != "" {
		return t.Label
	}
	return label(t.Name)
}

func columnLabel(c appdef.Column) string {
	if c.Label != "" {
		return c.Label
	}
	return label(c.Name)
}

func label(name string) string {
	s := strings.ReplaceAll(name, "_", " ")
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func longText(name string) bool {
	for _, w := range []string{"description", "notes", "note", "address", "body", "content", "message", "details"} {
		if strings.Contains(name, w) {
			return true
		}
	}
	return false
}

// display formats a stored value for reading.
func display(v any, typ string) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		if typ == "image" && x != "" {
			return "Image"
		}
		return x
	case int64:
		if typ == "boolean" {
			if x != 0 {
				return "Yes"
			}
			return "No"
		}
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

// formValue formats a stored value for an input field.
func formValue(v any, typ string) string {
	switch typ {
	case "image", "file":
		s, _ := v.(string)
		return s
	case "boolean":
		if x, ok := v.(int64); ok && x != 0 {
			return "1"
		}
		return ""
	case "datetime":
		s, _ := v.(string)
		if len(s) >= 16 {
			return strings.Replace(s[:16], " ", "T", 1)
		}
		return s
	}
	return display(v, typ)
}

// rowName is what a row is called on its own page and in "Delete …?": the
// first name-like column that has a value (name, title, code…), shortened,
// or "" when there is none and the page falls back to the row's number.
func rowName(t appdef.Table, row map[string]any) string {
	for _, c := range t.Columns {
		if !nameLike(c.Name) || strings.HasSuffix(c.Name, "_ar") || strings.HasSuffix(c.Name, "_id") {
			continue
		}
		if v, ok := row[c.Name].(string); ok && strings.TrimSpace(v) != "" {
			return short(v)
		}
	}
	return ""
}

func short(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 60 {
		return string(r[:60]) + "…"
	}
	return s
}

// startingRowsText is "orders 63, route_visits 40" for the publish page.
func startingRowsText(rows map[string]int) string {
	var parts []string
	for _, k := range sortedKeys(rows) {
		parts = append(parts, fmt.Sprintf("%s %d", k, rows[k]))
	}
	return strings.Join(parts, ", ")
}

// sortedKeys lists a map's keys in order.
func sortedKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// onByDefault reports whether a boolean column is ticked on a new row's
// form: a product or service the owner adds is meant to show, and an
// unticked "active" box left new rows hidden (waha-distribution).
func onByDefault(name string) bool {
	switch strings.TrimPrefix(strings.ToLower(name), "is_") {
	case "active", "enabled", "available", "visible", "published", "in_stock":
		return true
	}
	return false
}

// adminTableCSV downloads one table as CSV, for Excel or Google Sheets.
// Only the owner downloads: staff see rows one page at a time.
func (s *Site) adminTableCSV(w http.ResponseWriter, r *http.Request) {
	_, app, ok := s.owner(w, r)
	if !ok {
		return
	}
	table := r.PathValue("table")
	if _, err := s.table(r.Context(), app, table); err != nil {
		notFound(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-%s-%s.csv"`, app, table, time.Now().UTC().Format("2006-01-02")))
	if err := s.platform.TableCSV(r.Context(), app, table, w); err != nil {
		slog.Error("table csv", "app", app, "table", table, "err", err)
	}
}
