package platform

import (
	"archive/zip"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/arif-rachim/renoxium/internal/appdef"
)

// csvChunk is how many rows are read from the database at a time.
const csvChunk = 1000

// TableCSV writes a table of the admin panel's stage as CSV, oldest row
// first: id, the table's columns in order, created_at. It starts with a
// byte order mark so Excel reads Arabic and other non-Latin text right.
func (p *Platform) TableCSV(ctx context.Context, app, table string, w io.Writer) error {
	st, t, err := p.liveTable(ctx, app, table)
	if err != nil {
		return err
	}
	return writeTableCSV(ctx, st, t, w)
}

func writeTableCSV(ctx context.Context, st *stage, t appdef.Table, w io.Writer) error {
	if _, err := io.WriteString(w, "\ufeff"); err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	head := []string{"id"}
	for _, c := range t.Columns {
		head = append(head, c.Name)
	}
	head = append(head, "created_at")
	if err := cw.Write(head); err != nil {
		return err
	}
	var last int64
	for {
		rows, err := st.db.Query(ctx, "SELECT * FROM "+quote(t.Name)+" WHERE id > ? ORDER BY id LIMIT ?", []any{last, csvChunk})
		if err != nil {
			return err
		}
		for _, r := range rows {
			rec := make([]string, 0, len(head))
			for _, name := range head {
				rec = append(rec, csvCell(r[name]))
			}
			if err := cw.Write(rec); err != nil {
				return err
			}
			if id, ok := r["id"].(int64); ok {
				last = id
			}
		}
		cw.Flush()
		if err := cw.Error(); err != nil {
			return err
		}
		if len(rows) < csvChunk {
			return nil
		}
	}
}

// csvCell is how one value reads in a spreadsheet.
func csvCell(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		if x {
			return "1"
		}
		return "0"
	case time.Time:
		return x.UTC().Format("2006-01-02 15:04:05")
	}
	return fmt.Sprint(v)
}

// exportCSV adds a CSV file of each of the app's live tables to an export,
// under csv/, so the owner can open the data in Excel or Google Sheets.
func (p *Platform) exportCSV(ctx context.Context, app string, zw *zip.Writer) error {
	st, err := p.loadStage(app, Live)
	if err != nil || st == nil {
		return err
	}
	for _, t := range st.def.Tables {
		w, err := zw.Create(app + "/csv/" + t.Name + ".csv")
		if err != nil {
			return err
		}
		if err := writeTableCSV(ctx, st, t, w); err != nil {
			return err
		}
	}
	return nil
}
