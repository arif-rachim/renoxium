package platform_test

import (
	"context"
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/applog"
	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/sandbox"
)

// On a server that sends no WhatsApp (the owner's Notifications page says
// so), the preview's "not sent" line says live will not send it either;
// on a server that sends WhatsApp it does not.
func TestPreviewSaysWhenTheServerSendsNoWhatsApp(t *testing.T) {
	logged := func(cfg platform.Config) string {
		t.Helper()
		cfg.DataDir, cfg.AppsDomain, cfg.PublicScheme = t.TempDir(), "renoxium.test", "https"
		p, err := platform.New(cfg, sandbox.NewGoja())
		if err != nil {
			t.Fatal(err)
		}
		defer p.Close()
		ctx := context.Background()
		p.CreateApp("usr_test", "queue")
		res, err := p.ApplyChange(ctx, "queue", &appdef.App{
			Scripts:   map[string]string{"tell": `function handle(req) { return {text: 'sent ' + whatsapp.send({to: "+971501234567", text: "You are next"}).sent} }`},
			Templates: map[string]string{"t": "queue"},
			Routes:    []appdef.Route{{Method: "GET", Path: "/", Template: "t"}, {Method: "POST", Path: "/tell", Script: "tell"}}})
		if err != nil || !res.OK {
			t.Fatal(err, res)
		}
		out, err := p.TestRequest(ctx, "queue", platform.TestRequestInput{Method: "POST", Path: "/tell"})
		if err != nil || out.Body != "sent false" {
			t.Fatalf("preview send: %v %+v", err, out)
		}
		events, _ := p.Logs("queue", applog.Filter{Limit: 50})
		for _, e := range events {
			if strings.HasPrefix(e.Message, "not sent from preview: WhatsApp to +971501234567") {
				return e.Message
			}
		}
		t.Fatalf("no preview WhatsApp line: %+v", events)
		return ""
	}
	if msg := logged(platform.Config{}); !strings.Contains(msg, "This Renoxium server does not send WhatsApp messages at all, on live either") ||
		!strings.Contains(msg, "whatsapp.send throws an error on the live app") {
		t.Fatalf("server without WhatsApp: %q", msg)
	}
	if msg := logged(platform.Config{WhatsAppNotices: &noticeBox{}}); strings.Contains(msg, "does not send WhatsApp") {
		t.Fatalf("server with WhatsApp: %q", msg)
	}
}
