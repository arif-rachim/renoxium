package platform

import "time"

// Fair use warnings: once an app's page views this month (traffic_days, UAE
// dates, bots not counted) reach FairUseWarnPercent and then 100% of its fair
// use figure (appplan.go), the monitor emails its owner and the operators.
// Each level is sent once per app and month; nothing is paused or blocked.

// FairUseWarnPercent is the share of the fair use figure that sends the
// first warning.
const FairUseWarnPercent = 80

// FairUse is one app that reached a fair use level this month.
type FairUse struct {
	App     string
	Kind    string // "static", KindShop or KindWork
	Views   int    // page views this month so far
	Limit   int    // the app's fair use figure
	Percent int    // FairUseWarnPercent or 100: the level reached
	Month   string // YYYY-MM, UAE
}

func (p *Platform) ensureFairUseTable() error {
	_, err := p.db.Exec(`CREATE TABLE IF NOT EXISTS fair_use_sent (app TEXT NOT NULL, month TEXT NOT NULL, percent INTEGER NOT NULL,
		sent_at INTEGER NOT NULL, PRIMARY KEY (app, month, percent))`)
	return err
}

// fairUseLimit is the app's fair use figure and its kind; 0 when the app is
// not limited (a granted account, a self-hosted server, the template demos).
func (p *Platform) fairUseLimit(app string) (int, string) {
	if p.cfg.OwnerPlan == nil || p.cfg.SelfHosted || p.ownerOf(app) == DemoOwner {
		return 0, ""
	}
	pl, err := p.AppPlan(app)
	if err != nil || pl.Included {
		return 0, ""
	}
	switch {
	case pl.Static:
		return FairUseStaticViews, "static"
	case pl.Kind == KindWork:
		return FairUseWorkViews, KindWork
	default: // shops, and apps that went live before choosing
		return FairUseShopViews, KindShop
	}
}

// FairUseDue returns the fair use levels apps reached this month that have
// not been reported yet, and records them as reported.
func (p *Platform) FairUseDue(now time.Time) []FairUse {
	day := dubaiDay(now)
	mon := day[:7]
	// The smallest figure's warning level: apps below it cannot be due.
	least := min(FairUseStaticViews, FairUseShopViews, FairUseWorkViews) * FairUseWarnPercent / 100
	rows, err := p.db.Query(`SELECT t.app, sum(t.views) FROM traffic_days t JOIN apps a ON a.name = t.app
		WHERE t.day >= ? AND t.day <= ? GROUP BY t.app HAVING sum(t.views) >= ?`, mon+"-01", mon+"-31", least)
	if err != nil {
		return nil
	}
	type hit struct {
		app   string
		views int
	}
	var hits []hit
	for rows.Next() {
		var h hit
		if rows.Scan(&h.app, &h.views) == nil {
			hits = append(hits, h)
		}
	}
	rows.Close()
	var due []FairUse
	for _, h := range hits {
		limit, kind := p.fairUseLimit(h.app)
		if limit == 0 {
			continue
		}
		// Report only the highest level reached: an app that jumps past
		// 100% in one check gets one email, and its 80% is marked sent.
		level := 0
		for _, pct := range []int{FairUseWarnPercent, 100} {
			if h.views >= limit*pct/100 {
				level = pct
			}
		}
		if level == 0 {
			continue
		}
		fresh := false
		for _, pct := range []int{FairUseWarnPercent, 100} {
			if pct > level {
				break
			}
			res, err := p.db.Exec(`INSERT OR IGNORE INTO fair_use_sent (app, month, percent, sent_at) VALUES (?, ?, ?, ?)`, h.app, mon, pct, now.Unix())
			if err != nil {
				continue
			}
			if n, _ := res.RowsAffected(); n > 0 && pct == level {
				fresh = true
			}
		}
		if fresh {
			due = append(due, FairUse{App: h.app, Kind: kind, Views: h.views, Limit: limit, Percent: level, Month: mon})
		}
	}
	return due
}
