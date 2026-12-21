package platform

import (
	"fmt"
)

// RestoreReport is what CheckRestore found in a data directory.
type RestoreReport struct {
	Apps     int      // apps with a live version
	Rows     int64    // rows in their live tables
	Problems []string // apps whose live data could not be read
}

// CheckRestore opens every live app of the data directory the platform runs
// on, as a request would, and counts its rows. Run on a restored copy of a
// backup (renoxium restore-check), it shows the backup can serve the apps.
// It starts nothing: no jobs, no messages, no network.
func (p *Platform) CheckRestore() (RestoreReport, error) {
	var r RestoreReport
	rows, err := p.db.Query(`SELECT name FROM apps WHERE live_version > 0 ORDER BY name`)
	if err != nil {
		return r, err
	}
	var apps []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return r, err
		}
		apps = append(apps, name)
	}
	rows.Close()
	for _, app := range apps {
		st, err := p.loadStage(app, Live)
		if err != nil || st == nil {
			r.Problems = append(r.Problems, fmt.Sprintf("%s: live stage does not open: %v", app, err))
			continue
		}
		var check string
		if err := st.admin.QueryRow(`PRAGMA quick_check`).Scan(&check); err != nil || check != "ok" {
			r.Problems = append(r.Problems, fmt.Sprintf("%s: database check: %s %v", app, check, err))
			continue
		}
		bad := false
		for _, t := range st.def.Tables {
			var n int64
			if err := st.admin.QueryRow(`SELECT count(*) FROM "` + t.Name + `"`).Scan(&n); err != nil {
				r.Problems = append(r.Problems, fmt.Sprintf("%s: table %s: %v", app, t.Name, err))
				bad = true
				break
			}
			r.Rows += n
		}
		if !bad {
			r.Apps++
		}
		p.dropStage(app, Live)
	}
	return r, nil
}
