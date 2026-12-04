package tenantdb

import (
	"fmt"
	"sort"
	"strings"

	"github.com/arif-rachim/renoxium/internal/appdef"
)

// CarryPlan is what a change does to a database whose rows it keeps: the
// tables and columns the new definition no longer has are dropped, the
// schema is migrated (new tables get their seed rows), and the seed rows
// the change added, changed or removed are applied to the rows already
// there.
type CarryPlan struct {
	Tables      []appdef.Table
	Seed        map[string][]map[string]any
	DropTables  []string
	DropColumns map[string][]string
	SeedRows    []SeedRow
}

// SeedRow is one seed row a change added, changed or removed.
type SeedRow struct {
	Table    string
	ID       int64          // the id the seed gives the row: its own id, else by its position
	Explicit bool           // the seed row names its id
	Set      map[string]any // a changed seed row: the columns whose seed value changed
	Insert   map[string]any // an added seed row: all its values
	Merge    bool           // an added seed row whose id a row of the same table has: update that row
	Delete   bool           // a seed row the change removed
}

// CarryResult says what Carry did.
type CarryResult struct {
	Migrations     []string
	Before         map[string]int // rows per table before
	After          map[string]int // rows per table after
	Created        map[string]bool
	DroppedTables  map[string]int // rows each dropped table had
	DroppedColumns map[string][]string
	Updated        map[string][]int64 // rows that took new seed values
	Inserted       map[string][]int64 // seed rows added
	Deleted        map[string][]int64 // seed rows removed
	Problems       map[string][]string
}

// Carry applies plan to the database at path in one transaction: if the
// migration fails, nothing changes.
func Carry(path string, plan CarryPlan) (CarryResult, error) {
	res := CarryResult{Before: map[string]int{}, After: map[string]int{}, Created: map[string]bool{}, DroppedTables: map[string]int{},
		DroppedColumns: map[string][]string{}, Updated: map[string][]int64{}, Inserted: map[string][]int64{}, Deleted: map[string][]int64{},
		Problems: map[string][]string{}}
	db, err := openAdmin(path)
	if err != nil {
		return res, err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return res, err
	}
	defer tx.Rollback()

	existed := map[string]bool{}
	names := append([]string{}, plan.DropTables...)
	for _, t := range plan.Tables {
		names = append(names, t.Name)
	}
	for _, n := range names {
		var count int
		if tx.QueryRow("SELECT count(*) FROM "+quote(n)).Scan(&count) == nil {
			existed[n] = true
			res.Before[n] = count
		}
	}
	for _, n := range plan.DropTables {
		if !existed[n] {
			continue
		}
		if _, err := tx.Exec("DROP TABLE " + quote(n)); err != nil {
			res.Problems[n] = append(res.Problems[n], "the table could not be removed: "+err.Error())
			continue
		}
		res.DroppedTables[n] = res.Before[n]
	}
	for _, t := range sortedTables(plan.DropColumns) {
		if !existed[t] {
			continue
		}
		cols, err := columnsOf(tx, t)
		if err != nil {
			return res, err
		}
		for _, c := range plan.DropColumns[t] {
			if !cols[c] {
				continue
			}
			if _, err := tx.Exec("ALTER TABLE " + quote(t) + " DROP COLUMN " + quote(c)); err != nil {
				res.Problems[t] = append(res.Problems[t], fmt.Sprintf("column %s is no longer in the definition but stays in the preview data (%v)", c, err))
				continue
			}
			res.DroppedColumns[t] = append(res.DroppedColumns[t], c)
		}
	}
	if res.Migrations, err = migrateTx(tx, plan.Tables, plan.Seed); err != nil {
		return res, err
	}
	for _, t := range plan.Tables {
		if !existed[t.Name] {
			res.Created[t.Name] = true
		}
	}
	for _, r := range plan.SeedRows {
		if !existed[r.Table] || res.Created[r.Table] {
			continue // a new table has its seed rows already
		}
		cols, err := columnsOf(tx, r.Table)
		if err != nil {
			return res, err
		}
		problem := func(err error) {
			res.Problems[r.Table] = append(res.Problems[r.Table], fmt.Sprintf("seed row #%d: %v", r.ID, err))
		}
		var there int
		tx.QueryRow("SELECT count(*) FROM "+quote(r.Table)+" WHERE id = ?", r.ID).Scan(&there)
		switch {
		case r.Delete:
			if there == 0 {
				continue
			}
			if _, err := tx.Exec("DELETE FROM "+quote(r.Table)+" WHERE id = ?", r.ID); err != nil {
				problem(err)
				continue
			}
			res.Deleted[r.Table] = append(res.Deleted[r.Table], r.ID)
		case r.Insert != nil && (there == 0 || !r.Merge):
			row := knownColumns(r.Insert, cols)
			delete(row, "id")
			if there == 0 {
				row["id"] = r.ID
			} else if r.Explicit {
				problem(fmt.Errorf("its id %d is taken by another preview row, so it was not added", r.ID))
				continue
			}
			if err := insertRow(tx, r.Table, row); err != nil {
				problem(err)
				continue
			}
			var id int64
			tx.QueryRow("SELECT last_insert_rowid()").Scan(&id)
			res.Inserted[r.Table] = append(res.Inserted[r.Table], id)
		default:
			set := r.Set
			if r.Insert != nil {
				set = r.Insert
			}
			set = knownColumns(set, cols)
			delete(set, "id")
			if there == 0 || len(set) == 0 {
				continue
			}
			keys := make([]string, 0, len(set))
			for k := range set {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			parts := make([]string, len(keys))
			args := make([]any, 0, len(keys)+1)
			for i, k := range keys {
				parts[i] = quote(k) + " = ?"
				args = append(args, set[k])
			}
			if _, err := tx.Exec("UPDATE "+quote(r.Table)+" SET "+strings.Join(parts, ", ")+" WHERE id = ?", append(args, r.ID)...); err != nil {
				problem(err)
				continue
			}
			res.Updated[r.Table] = append(res.Updated[r.Table], r.ID)
		}
	}
	for _, t := range plan.Tables {
		var count int
		if tx.QueryRow("SELECT count(*) FROM "+quote(t.Name)).Scan(&count) == nil {
			res.After[t.Name] = count
		}
	}
	return res, tx.Commit()
}

// CountRows counts the rows of each table of the database at path.
func CountRows(path string, tables []string) map[string]int {
	out := map[string]int{}
	db, err := openAdmin(path)
	if err != nil {
		return out
	}
	defer db.Close()
	for _, t := range tables {
		var n int
		if db.QueryRow("SELECT count(*) FROM "+quote(t)).Scan(&n) == nil {
			out[t] = n
		}
	}
	return out
}

func knownColumns(row map[string]any, cols map[string]bool) map[string]any {
	out := map[string]any{}
	for k, v := range row {
		if cols[k] {
			out[k] = v
		}
	}
	return out
}

func sortedTables(m map[string][]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
