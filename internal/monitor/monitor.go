// Package monitor watches the server and tells people when something needs
// attention: the operators about disk space, backups and error spikes, and
// app owners about errors in their live apps.
package monitor

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/arif-rachim/renoxium/internal/email"
	"github.com/arif-rachim/renoxium/internal/platform"
)

// Thresholds; variables so tests can change them.
var (
	DiskLowPercent      = 10.0    // alert operators below this much free space
	DiskLowBytes        = 2 << 30 // or below 2 GB
	DiskCriticalPercent = 3.0     // /healthz fails below this
	BackupMaxAge        = 26 * time.Hour
	// ReplicaMaxAge applies once the continuous backup is set up:
	// deploy/live-backup.sh stamps .last-replica every 5 minutes while
	// Litestream runs and new uploads reach the off-site copy.
	ReplicaMaxAge = 15 * time.Minute
	// RestoreCheckMaxAge applies once a restore drill has passed: past it,
	// the weekly drill (deploy/restore-check.sh) stopped passing.
	RestoreCheckMaxAge = 8 * 24 * time.Hour
	ErrorSpike         = 200 // live server errors across all apps in one check
	// One app causing more than ContentionShare of all worker waits over
	// ContentionWindow, in at least ContentionMinutes separate minutes and
	// with at least ContentionMinWait of waiting in all, is sustained
	// contention. MemKillSpike memory kills of one app in the window alert too.
	ContentionWindow  = 15 // minutes
	ContentionShare   = 0.30
	ContentionMinWait = 10 * time.Second
	ContentionMinutes = 3
	MemKillSpike      = 5
	// WhatsApp agent alerts, over the last WhatsAppWindow.
	WhatsAppWindow            = 15 * time.Minute
	WhatsAppFailedSends       = 5
	WhatsAppLLMMinRuns        = 10
	WhatsAppLLMFallbackShare  = 0.20
	WhatsAppDeadJobs          = 1
	WhatsAppOldestPending     = 5 * time.Minute
	WhatsAppWebhookErrors     = 3
	WhatsAppSignatureFailures = 10
	WhatsAppCostShare         = 0.80
	ownerEvery                = 24 * time.Hour
	operatorEvery             = 6 * time.Hour
)

// Monitor checks the server every Interval.
type Monitor struct {
	Platform  *platform.Platform
	Mailer    email.Sender // nil: alerts only go to the log
	Operators []string     // email addresses for operator alerts
	DataDir   string
	// Backups is true when backup.sh runs on this server: it writes
	// DataDir/.last-backup (and .last-offsite after an off-site copy).
	Backups bool
	// LiveBackups is true when the continuous backup (Litestream and
	// deploy/live-backup.sh) is set up on this server.
	LiveBackups bool
	SiteURL     string
	Interval    time.Duration

	mu         sync.Mutex
	started    time.Time
	status     Status
	sentOp     map[string]time.Time // operator alert kind -> last sent
	sentOwner  map[string]time.Time // app -> last owner email
	ownerQueue map[string]platform.ErrorCount
}

// Status is the latest check, for the operator panel.
type Status struct {
	Checked       time.Time
	DiskFree      uint64
	DiskTotal     uint64
	DiskPercent   float64 // free
	NewestBackup  time.Time
	NewestOffsite time.Time
	NewestReplica time.Time // zero when the continuous backup is not set up
	// NewestRestoreCheck is when deploy/restore-check.sh last passed.
	NewestRestoreCheck time.Time
	Problems           []string
	Alerts             []string // recent alerts, newest first
}

// DiskFreeGB and the others format Status for templates.
func (s Status) DiskFreeGB() string  { return fmt.Sprintf("%.1f", float64(s.DiskFree)/(1<<30)) }
func (s Status) DiskTotalGB() string { return fmt.Sprintf("%.1f", float64(s.DiskTotal)/(1<<30)) }
func (s Status) BackupAge() string   { return age(s.NewestBackup) }
func (s Status) OffsiteAge() string  { return age(s.NewestOffsite) }
func (s Status) ReplicaAge() string  { return age(s.NewestReplica) }

func age(t time.Time) string {
	if t.IsZero() {
		return "never"
	}
	return time.Since(t).Round(time.Minute).String() + " ago"
}

// Run checks until ctx ends.
func (m *Monitor) Run(ctx context.Context) {
	if m.Interval == 0 {
		m.Interval = 5 * time.Minute
	}
	m.mu.Lock()
	m.started = time.Now()
	m.mu.Unlock()
	t := time.NewTicker(m.Interval)
	defer t.Stop()
	for {
		m.Check(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Status returns the latest check.
func (m *Monitor) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.status
	s.Problems = append([]string(nil), s.Problems...)
	s.Alerts = append([]string(nil), s.Alerts...)
	return s
}

// Healthy is false when the server cannot work properly (the disk is almost
// full), so external uptime checks on /healthz raise an alarm too.
func (m *Monitor) Healthy() error {
	s := m.Status()
	if !s.Checked.IsZero() && s.DiskTotal > 0 && s.DiskPercent < DiskCriticalPercent {
		return fmt.Errorf("disk almost full: %.1f%% free", s.DiskPercent)
	}
	return nil
}

// Check runs every check once.
func (m *Monitor) Check(ctx context.Context) {
	m.mu.Lock()
	if m.started.IsZero() {
		m.started = time.Now()
	}
	if m.sentOp == nil {
		m.sentOp, m.sentOwner, m.ownerQueue = map[string]time.Time{}, map[string]time.Time{}, map[string]platform.ErrorCount{}
	}
	started := m.started
	m.mu.Unlock()

	s := Status{Checked: time.Now()}
	var problems []string

	if free, total, err := diskSpace(m.DataDir); err == nil && total > 0 {
		s.DiskFree, s.DiskTotal, s.DiskPercent = free, total, float64(free)*100/float64(total)
		if s.DiskPercent < DiskLowPercent || free < uint64(DiskLowBytes) {
			problems = append(problems, fmt.Sprintf("Disk space low: %s GB free of %s GB (%.1f%%) on %s", s.DiskFreeGB(), s.DiskTotalGB(), s.DiskPercent, m.DataDir))
			m.operatorAlert("disk", problems[len(problems)-1],
				"Delete old files or grow the disk. Renoxium stops working when the disk is full. Old backups are in /var/backups/renoxium.")
		}
	}

	if m.Backups {
		s.NewestBackup = stampTime(filepath.Join(m.DataDir, ".last-backup"))
		s.NewestOffsite = stampTime(filepath.Join(m.DataDir, ".last-offsite"))
		since := s.NewestBackup
		if since.IsZero() {
			since = started
		}
		if time.Since(since) > BackupMaxAge {
			msg := "Last backup: " + s.BackupAge()
			problems = append(problems, msg)
			m.operatorAlert("backup", msg, "Check /etc/cron.d/renoxium-backup and run the backup once by hand to see the error: sudo /opt/renoxium/backup.sh")
		} else if !s.NewestOffsite.IsZero() && time.Since(s.NewestOffsite) > BackupMaxAge {
			msg := "Last off-site backup copy: " + s.OffsiteAge()
			problems = append(problems, msg)
			m.operatorAlert("offsite", msg, "The local backup works but the rclone copy does not. Run sudo /opt/renoxium/backup.sh to see the error.")
		}
		s.NewestRestoreCheck = stampTime(filepath.Join(m.DataDir, ".last-restore-check"))
		if !s.NewestRestoreCheck.IsZero() && time.Since(s.NewestRestoreCheck) > RestoreCheckMaxAge {
			msg := "Last passing restore drill: " + age(s.NewestRestoreCheck)
			problems = append(problems, msg)
			m.operatorAlert("restore", msg, "The newest backup was not proven restorable this week. Run sudo /opt/renoxium/restore-check.sh to see why.")
		}
	}

	if m.LiveBackups {
		s.NewestReplica = stampTime(filepath.Join(m.DataDir, ".last-replica"))
		since := s.NewestReplica
		if since.IsZero() {
			since = started
		}
		if time.Since(since) > ReplicaMaxAge {
			msg := "Continuous backup stopped: last check " + age(s.NewestReplica)
			problems = append(problems, msg)
			m.operatorAlert("replica", msg, "Orders since then are only in the daily backup. See why with: sudo systemctl status renoxium-litestream renoxium-live-backup and sudo journalctl -u renoxium-litestream -n 50")
		}
	}

	errs := m.Platform.TakeErrors()
	total := 0
	var apps []string
	for app, e := range errs {
		total += e.N
		apps = append(apps, app)
	}
	if total >= ErrorSpike {
		sort.Slice(apps, func(i, j int) bool { return errs[apps[i]].N > errs[apps[j]].N })
		var lines []string
		for i, app := range apps {
			if i == 10 {
				break
			}
			lines = append(lines, fmt.Sprintf("%s: %d (latest: %s)", app, errs[app].N, short(errs[app].Last)))
		}
		msg := fmt.Sprintf("%d server errors in live apps in the last %s", total, m.Interval)
		problems = append(problems, msg)
		m.operatorAlert("errors", msg, strings.Join(lines, "\n"))
	}
	m.ownerAlerts(errs)
	problems = append(problems, m.resourceAlerts()...)
	problems = append(problems, m.whatsAppAlerts()...)
	m.fairUseAlerts()

	m.mu.Lock()
	s.Alerts = m.status.Alerts
	s.Problems = problems
	m.status = s
	m.mu.Unlock()
}

// fairUseAlerts emails the owner and the operators once when an app's page
// views this month reach 80%, and once when they reach 100%, of its fair use
// figure (Terms of Service, "Fair use"). Nothing is paused.
func (m *Monitor) fairUseAlerts() {
	kinds := map[string]string{"static": "a free site", platform.KindShop: "a shop", platform.KindWork: "a work app"}
	for _, f := range m.Platform.FairUseDue(time.Now()) {
		what := kinds[f.Kind]
		if f.Percent < 100 {
			m.Platform.MailOwner(f.App, fmt.Sprintf("%d%% of this month's fair use traffic", f.Percent),
				fmt.Sprintf("%s has had %s page views this month, %d%% of the %s a month that %s is expected to stay under (Terms of Service, \"Fair use\": %s/terms).\n\n"+
					"Nothing changes now and your app keeps running. If it goes well past this figure, Renoxium will contact you first about moving to a paid plan or a price for the extra traffic.\n"+
					"See your traffic at %s/apps/%s.", f.App, commas(f.Views), f.Percent, commas(f.Limit), what, m.SiteURL, m.SiteURL, f.App))
		} else {
			m.Platform.MailOwner(f.App, "Past this month's fair use traffic",
				fmt.Sprintf("%s has had %s page views this month, past the %s a month that %s is expected to stay under (Terms of Service, \"Fair use\": %s/terms).\n\n"+
					"Your app keeps running: it is not paused for traffic. Renoxium will review it and contact you about moving to a paid plan or a price for the extra traffic.\n"+
					"See your traffic at %s/apps/%s.", f.App, commas(f.Views), commas(f.Limit), what, m.SiteURL, m.SiteURL, f.App))
		}
		m.operatorAlert(fmt.Sprintf("fairuse:%s:%s:%d", f.App, f.Month, f.Percent),
			fmt.Sprintf("%s (%s) reached %d%% of its fair use traffic: %s of %s page views this month", f.App, what, f.Percent, commas(f.Views), commas(f.Limit)),
			fmt.Sprintf("The owner has been emailed too. Owner: %s\nApp: %s/operator/resources/%s", m.Platform.OwnerOf(f.App), m.SiteURL, f.App))
	}
}

// commas writes n with a comma between thousands: 50000 is "50,000".
func commas(n int) string {
	out := strconv.Itoa(n)
	for i := len(out) - 3; i > 0; i -= 3 {
		out = out[:i] + "," + out[i:]
	}
	return out
}

// whatsAppAlerts tells the operator when the WhatsApp agent's sends, model,
// jobs or webhook start failing, or its spending nears the daily cap.
func (m *Monitor) whatsAppAlerts() []string {
	h := m.Platform.WhatsAppHealth(time.Now().Add(-WhatsAppWindow))
	win := fmt.Sprintf("%d minutes", int(WhatsAppWindow.Minutes()))
	inbox := "\n\nWhatsApp inbox: " + m.SiteURL + "/operator/whatsapp"
	var out []string
	alert := func(kind, subject, text string) {
		out = append(out, subject)
		m.operatorAlert(kind, subject, text+inbox)
	}
	if h.FailedSends >= WhatsAppFailedSends {
		alert("whatsapp_send", fmt.Sprintf("%d WhatsApp messages not delivered in %s", h.FailedSends, win),
			"Meta refused or could not deliver these messages. Look at wa_messages WHERE status = 'failed' for the error, and at the number's quality in WhatsApp Manager.")
	}
	if h.AgentRuns >= WhatsAppLLMMinRuns && float64(h.Fallbacks) > WhatsAppLLMFallbackShare*float64(h.AgentRuns) {
		alert("whatsapp_llm", fmt.Sprintf("The WhatsApp agent fell back on %d of %d replies in %s", h.Fallbacks, h.AgentRuns, win),
			"The model is failing or declining. Check ANTHROPIC_API_KEY, WA_AGENT_MODEL and the errors in wa_agent_runs.")
	}
	if h.DeadJobs >= WhatsAppDeadJobs {
		alert("whatsapp_jobs", fmt.Sprintf("%d WhatsApp jobs gave up in %s", h.DeadJobs, win), "See wa_jobs WHERE status = 'dead' and its last_error.")
	} else if h.OldestPending > WhatsAppOldestPending {
		alert("whatsapp_jobs", fmt.Sprintf("WhatsApp jobs are waiting: the oldest for %s", h.OldestPending.Round(time.Minute)),
			"The job loop may be stuck. Check the server log for whatsapp job lines and restart the service if nothing moves.")
	}
	if h.WebhookErrors >= WhatsAppWebhookErrors || h.SignatureFailures >= WhatsAppSignatureFailures {
		alert("whatsapp_webhook", fmt.Sprintf("WhatsApp webhook trouble in %s: %d storage errors, %d bad signatures, %d unreadable", win, h.WebhookErrors, h.SignatureFailures, h.Unreadable),
			"Storage errors mean messages wait for Meta to retry them. Many bad signatures mean WHATSAPP_APP_SECRET does not match the Meta app, or someone is probing the webhook.")
	}
	if accs, err := m.Platform.WhatsAppAccounts(""); err == nil {
		for _, a := range accs {
			if a.Health == platform.HealthOK || a.Health == "" {
				continue
			}
			number := a.DisplayNumber
			if number == "" {
				number = a.PhoneNumberID
			}
			alert("whatsapp_health:"+a.PhoneNumberID+":"+a.Health+":"+a.HealthReason, fmt.Sprintf("WhatsApp number %s is %s", number, a.Health),
				fmt.Sprintf("Reason: %s (since %s UTC). The agent makes no model calls on this number until it is marked OK on the WhatsApp account page: %s/operator/whatsapp/account",
					a.HealthReason, a.HealthAt.Format("2 Jan 15:04"), m.SiteURL))
		}
	}
	if h.GlobalCap > 0 && float64(h.RunsToday) >= WhatsAppCostShare*float64(h.GlobalCap) {
		alert("whatsapp_cost", fmt.Sprintf("WhatsApp agent: %d of %d replies today", h.RunsToday, h.GlobalCap),
			"At the daily cap over all accounts (WA_AGENT_GLOBAL_DAILY_CAP) customers get the fallback text instead of answers.")
	}
	return out
}

// resourceAlerts names an app that makes the others wait for a script
// worker, or whose scripts keep hitting the memory limit.
func (m *Monitor) resourceAlerts() []string {
	c := m.Platform.RecentContention(ContentionWindow)
	var problems []string
	link := func(app string) string { return m.SiteURL + "/operator/resources/" + app }
	if c.Wait >= ContentionMinWait {
		apps := make([]string, 0, len(c.Caused))
		for app := range c.Caused {
			apps = append(apps, app)
		}
		sort.Strings(apps)
		for _, app := range apps {
			share := float64(c.Caused[app]) / float64(c.Wait.Microseconds())
			if share <= ContentionShare || c.Active[app] < ContentionMinutes {
				continue
			}
			msg := fmt.Sprintf("%s caused %.0f%% of script worker waits in the last %d minutes", app, 100*share, c.Minutes)
			problems = append(problems, msg)
			m.operatorAlert("contention:"+app, msg, fmt.Sprintf(
				"Other apps waited %s in all for a script worker over the last %d minutes; while they waited, %s held workers for %.0f%% of that time, in %d of those minutes.\n\n"+
					"See what it runs and throttle or suspend it if needed: %s",
				c.Wait.Round(time.Millisecond), c.Minutes, app, 100*share, c.Active[app], link(app)))
		}
	}
	kills := make([]string, 0, len(c.MemKills))
	for app := range c.MemKills {
		kills = append(kills, app)
	}
	sort.Strings(kills)
	for _, app := range kills {
		if n := c.MemKills[app]; n >= MemKillSpike {
			msg := fmt.Sprintf("%s: %d scripts stopped at the memory limit in the last %d minutes", app, n, c.Minutes)
			problems = append(problems, msg)
			m.operatorAlert("memkills:"+app, msg, fmt.Sprintf("Each memory kill stops a script and can restart a worker, which other apps wait for.\n\nSee the app's resource page: %s", link(app)))
		}
	}
	return problems
}

// ownerAlerts emails an owner on their app's first error, then at most once
// a day with what happened since.
func (m *Monitor) ownerAlerts(errs map[string]platform.ErrorCount) {
	m.mu.Lock()
	for app, e := range errs {
		q := m.ownerQueue[app]
		q.N += e.N
		q.Last = e.Last
		m.ownerQueue[app] = q
	}
	var due []string
	for app := range m.ownerQueue {
		if time.Since(m.sentOwner[app]) >= ownerEvery {
			due = append(due, app)
		}
	}
	sends := map[string]platform.ErrorCount{}
	for _, app := range due {
		sends[app] = m.ownerQueue[app]
		delete(m.ownerQueue, app)
		m.sentOwner[app] = time.Now()
	}
	m.mu.Unlock()
	for app, e := range sends {
		m.Platform.MailOwner(app, fmt.Sprintf("Your live app had %d error%s", e.N, plural(e.N)),
			fmt.Sprintf("Visitors of %s ran into %d server error%s. The latest was:\n\n%s\n\n"+
				"Ask the agent that built the app (ChatGPT or Claude) to read the logs and fix it, or see the latest errors at %s/apps/%s.\n"+
				"You get at most one of these emails a day per app.", app, e.N, plural(e.N), short(e.Last), m.SiteURL, app))
	}
}

func (m *Monitor) operatorAlert(kind, subject, text string) {
	m.mu.Lock()
	if time.Since(m.sentOp[kind]) < operatorEvery {
		m.mu.Unlock()
		return
	}
	m.sentOp[kind] = time.Now()
	m.status.Alerts = append([]string{time.Now().UTC().Format("2 Jan 15:04") + " UTC: " + subject}, m.status.Alerts...)
	if len(m.status.Alerts) > 20 {
		m.status.Alerts = m.status.Alerts[:20]
	}
	m.mu.Unlock()
	slog.Error("monitor alert", "kind", kind, "subject", subject)
	if m.Mailer == nil {
		return
	}
	for _, to := range m.Operators {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		err := m.Mailer.Send(ctx, email.Message{To: to, Subject: "[Renoxium alert] " + subject, Text: text + "\n\nOperator panel: " + m.SiteURL + "/operator\n",
			Tag: "operator_alert", FromName: "Renoxium monitor"})
		cancel()
		if err != nil {
			slog.Error("monitor alert not emailed", "to", to, "err", err)
		}
	}
}

// stampTime reads a Unix time written by backup.sh.
func stampTime(path string) time.Time {
	raw, err := os.ReadFile(path)
	if err != nil {
		return time.Time{}
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(n, 0)
}

func short(s string) string {
	if r := []rune(s); len(r) > 500 {
		return string(r[:500]) + "…"
	}
	return s
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
