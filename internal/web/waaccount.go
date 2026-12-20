package web

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/whatsapp"
)

// WhatsAppAccount reads and changes Renoxium's WhatsApp Business Account
// (numbers, templates, webhook subscription) for the operator's page at
// /operator/whatsapp/account. *whatsapp.CloudAPI implements it with the
// same system user token that sends messages; the token never reaches the
// page.
type WhatsAppAccount interface {
	PhoneNumbers(ctx context.Context) ([]whatsapp.PhoneNumber, error)
	Templates(ctx context.Context) ([]whatsapp.Template, error)
	CreateTemplate(ctx context.Context, t whatsapp.NewTemplate) (whatsapp.CreatedTemplate, error)
	SubscribedApps(ctx context.Context) ([]whatsapp.SubscribedApp, error)
}

// templateLanguages are the languages the operator can create templates in.
var templateLanguages = []struct{ Code, Name string }{{"en", "English"}, {"ar", "Arabic"}}

func (s *Site) registerWhatsAppAccount() {
	s.mux.HandleFunc("GET /operator/whatsapp/account", s.operatorWhatsAppAccount)
	s.mux.HandleFunc("POST /operator/whatsapp/templates", s.operatorWhatsAppCreateTemplate)
	s.mux.HandleFunc("POST /operator/whatsapp/health", s.operatorWhatsAppHealth)
}

// operatorWhatsAppHealth marks a number healthy again after the operator
// solved what Meta warned about. The agent stays off until switched on.
func (s *Site) operatorWhatsAppHealth(w http.ResponseWriter, r *http.Request) {
	op, ok := s.operator(w, r)
	if !ok {
		return
	}
	if !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	number := r.PostFormValue("phone_number_id")
	if err := s.platform.SetWhatsAppAccountHealth(number, platform.HealthOK, ""); err != nil {
		serverError(w, err)
		return
	}
	slog.Info("operator marked whatsapp number ok", "operator", op.Email, "phone_number_id", number)
	http.Redirect(w, r, "/operator/whatsapp/account?flash="+url.QueryEscape("Marked as OK. Switch the agent on again on the account's agent page if it was paused."), http.StatusSeeOther)
}

// waSubscribed is one app in the webhook section.
type waSubscribed struct {
	whatsapp.SubscribedApp
	Ours bool
}

func (s *Site) operatorWhatsAppAccount(w http.ResponseWriter, r *http.Request) {
	op, ok := s.operator(w, r)
	if !ok {
		return
	}
	data := map[string]any{"Tab": "whatsapp-account", "Languages": templateLanguages}
	if accs, err := s.platform.WhatsAppAccounts(""); err == nil {
		data["AgentNumbers"] = accs
	}
	q := r.URL.Query()
	for _, k := range []string{"flash", "error", "created", "name", "language", "body", "examples"} {
		data[strings.ToUpper(k[:1])+k[1:]] = q.Get(k)
	}
	if acc := s.WhatsApp.Account; acc == nil {
		data["Off"] = true
	} else {
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		var (
			wg                    sync.WaitGroup
			numbers               []whatsapp.PhoneNumber
			templates             []whatsapp.Template
			apps                  []whatsapp.SubscribedApp
			numErr, tplErr, apErr error
		)
		wg.Add(3)
		go func() { defer wg.Done(); numbers, numErr = acc.PhoneNumbers(ctx) }()
		go func() { defer wg.Done(); templates, tplErr = acc.Templates(ctx) }()
		go func() { defer wg.Done(); apps, apErr = acc.SubscribedApps(ctx) }()
		wg.Wait()
		if errors.Is(numErr, whatsapp.ErrNoWABA) {
			data["Off"] = true
		}
		subscribed, ours := []waSubscribed{}, false
		for _, a := range apps {
			mine := s.WhatsApp.AppID != "" && a.ID == s.WhatsApp.AppID
			ours = ours || mine
			subscribed = append(subscribed, waSubscribed{a, mine})
		}
		data["Numbers"], data["NumbersError"] = numbers, errText(numErr)
		data["Templates"], data["TemplatesError"] = templates, errText(tplErr)
		data["Apps"], data["AppsError"], data["Ours"], data["AppID"] = subscribed, errText(apErr), ours, s.WhatsApp.AppID
		slog.Info("operator opened whatsapp account page", "operator", op.Email,
			"numbers", len(numbers), "templates", len(templates), "subscribed_apps", len(apps))
	}
	csrf := s.csrfToken(w, r)
	data["CSRF"], data["Shell"] = csrf, s.ownerShell(op, "WhatsApp account", "/operator/whatsapp", csrf)
	render(w, http.StatusOK, "operator", data)
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func (s *Site) operatorWhatsAppCreateTemplate(w http.ResponseWriter, r *http.Request) {
	op, ok := s.operator(w, r)
	if !ok {
		return
	}
	if !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	t := whatsapp.NewTemplate{Name: strings.TrimSpace(r.PostFormValue("name")), Language: r.PostFormValue("language"),
		Category: "UTILITY", Body: strings.TrimSpace(strings.ReplaceAll(r.PostFormValue("body"), "\r\n", "\n"))}
	for _, line := range strings.Split(r.PostFormValue("examples"), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			t.Examples = append(t.Examples, line)
		}
	}
	back := func(v url.Values) {
		http.Redirect(w, r, "/operator/whatsapp/account?"+v.Encode()+"#templates", http.StatusSeeOther)
	}
	// On an error the form comes back filled in.
	failed := func(msg string) {
		back(url.Values{"error": {msg}, "name": {t.Name}, "language": {t.Language}, "body": {t.Body},
			"examples": {strings.Join(t.Examples, "\n")}})
	}
	known := false
	for _, l := range templateLanguages {
		known = known || l.Code == t.Language
	}
	switch {
	case s.WhatsApp.Account == nil:
		failed("WhatsApp is not configured on this server.")
		return
	case !known:
		failed("Choose English or Arabic.")
		return
	}
	if err := t.Check(); err != nil {
		failed("Not sent to Meta: " + err.Error() + ".")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	created, err := s.WhatsApp.Account.CreateTemplate(ctx, t)
	if err != nil {
		slog.Warn("operator whatsapp template refused", "operator", op.Email, "name", t.Name, "language", t.Language, "err", err)
		failed("Meta refused the template: " + err.Error())
		return
	}
	slog.Info("operator created whatsapp template", "operator", op.Email, "name", t.Name, "language", t.Language,
		"id", created.ID, "status", created.Status)
	back(url.Values{"created": {t.Name}, "flash": {"Meta accepted template " + t.Name + " (" + t.Language + "): id " +
		created.ID + ", status " + created.Status + "."}})
}
