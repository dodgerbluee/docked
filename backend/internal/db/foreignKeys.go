package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
)

// Migration 5 renamed users, which rewrote the foreign keys of the tables that
// pointed at it to "users_old", and dropped that table. SQLite refuses every
// insert into such a table once foreign keys are enforced, so they were not.
// Migration 23 repairs the tables. Enforcement starts after the migrations: they
// drop tables, and that deletes the rows that point at them while it is on.

var oldUsersReference = regexp.MustCompile("(?i)(REFERENCES\\s+)[\"'`\\[]?users_old[\"'`\\]]?")

// migrateForeignKeys (0023) points those keys at users again and removes rows
// whose owner is gone.
func migrateForeignKeys(ctx context.Context, tx *sql.Tx) error {
	tables, err := txStrings(ctx, tx, `SELECT DISTINCT m.name FROM sqlite_master m, pragma_foreign_key_list(m.name) f
		WHERE m.type = 'table' AND lower(f."table") = 'users_old' ORDER BY m.name`)
	if err != nil {
		return fmt.Errorf("find broken foreign keys: %w", err)
	}
	if len(tables) > 0 {
		var on int
		if err := tx.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&on); err != nil {
			return err
		}
		if on != 0 {
			return errors.New("foreign keys must not be enforced while tables are rebuilt")
		}
	}
	for _, table := range tables {
		if err := rebuildWithUsers(ctx, tx, table); err != nil {
			return fmt.Errorf("rebuild %s: %w", table, err)
		}
	}
	return removeOrphans(ctx, tx)
}

// rebuildWithUsers makes a copy of a table that differs in its foreign key only,
// and puts it in the table's place.
func rebuildWithUsers(ctx context.Context, tx *sql.Tx, table string) error {
	var create string
	if err := tx.QueryRowContext(ctx, "SELECT sql FROM sqlite_master WHERE type = 'table' AND name = ?", table).Scan(&create); err != nil {
		return err
	}
	// Indexes and triggers go with the table. One without sql belongs to a UNIQUE
	// in the table itself.
	extras, err := txStrings(ctx, tx, "SELECT sql FROM sqlite_master WHERE tbl_name = ? AND type IN ('index', 'trigger') AND sql IS NOT NULL", table)
	if err != nil {
		return err
	}
	columns, err := txStrings(ctx, tx, `SELECT '"' || name || '"' FROM pragma_table_info(?) ORDER BY cid`, table)
	if err != nil {
		return err
	}
	list := ""
	for i, c := range columns {
		if i > 0 {
			list += ", "
		}
		list += c
	}

	name := regexp.MustCompile("(?i)^CREATE\\s+TABLE\\s+[\"'`\\[]?" + regexp.QuoteMeta(table) + "[\"'`\\]]?")
	if !name.MatchString(create) {
		return errors.New("its definition is not understood")
	}
	temporary := table + "_v23"
	create = name.ReplaceAllString(create, `CREATE TABLE "`+temporary+`"`)
	create = oldUsersReference.ReplaceAllString(create, "${1}users")
	for _, stmt := range []string{
		create,
		fmt.Sprintf(`INSERT INTO "%s" (%s) SELECT %s FROM "%s"`, temporary, list, list, table),
	} {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	var before, after int64
	if err := tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT (SELECT COUNT(*) FROM "%s"), (SELECT COUNT(*) FROM "%s")`, table, temporary)).Scan(&before, &after); err != nil {
		return err
	}
	if before != after {
		return fmt.Errorf("%d of %d rows were copied", after, before)
	}
	// An id that was used before must not be given out again.
	var last sql.NullInt64
	if err := tx.QueryRowContext(ctx, "SELECT MAX(seq) FROM sqlite_sequence WHERE name = ?", table).Scan(&last); err != nil {
		return err
	}
	for _, stmt := range []string{
		fmt.Sprintf(`DROP TABLE "%s"`, table),
		fmt.Sprintf(`ALTER TABLE "%s" RENAME TO "%s"`, temporary, table),
	} {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	if last.Valid {
		if _, err := tx.ExecContext(ctx, "DELETE FROM sqlite_sequence WHERE name = ?", table); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO sqlite_sequence (name, seq) VALUES (?, ?)", table, last.Int64); err != nil {
			return err
		}
	}
	for _, stmt := range extras {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}

// removeOrphans does what each foreign key would have done when the row it
// points at was deleted. A key to a table that is missing altogether says
// nothing about the row, so those rows stay, and ForeignKeysSound reports them.
func removeOrphans(ctx context.Context, tx *sql.Tx) error {
	type orphan struct {
		table, column, action string
		row                   int64
	}
	// Removing a row can leave others without theirs, so look again until
	// nothing is left. Each round removes or clears at least one.
	for {
		rows, err := tx.QueryContext(ctx, `SELECT c."table", c.rowid, f."from", f.on_delete
			FROM pragma_foreign_key_check c JOIN pragma_foreign_key_list(c."table") f ON f.id = c.fkid
			WHERE lower(c.parent) IN (SELECT lower(name) FROM sqlite_master WHERE type = 'table')`)
		if err != nil {
			return fmt.Errorf("look for rows without an owner: %w", err)
		}
		var found []orphan
		for rows.Next() {
			var o orphan
			if err := rows.Scan(&o.table, &o.row, &o.column, &o.action); err != nil {
				rows.Close()
				return fmt.Errorf("look for rows without an owner: %w", err)
			}
			found = append(found, o)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return fmt.Errorf("look for rows without an owner: %w", err)
		}
		if len(found) == 0 {
			return nil
		}
		removed := map[string]int{}
		for _, o := range found {
			stmt := fmt.Sprintf(`DELETE FROM "%s" WHERE rowid = ?`, o.table)
			if o.action == "SET NULL" {
				stmt = fmt.Sprintf(`UPDATE "%s" SET "%s" = NULL WHERE rowid = ?`, o.table, o.column)
			}
			if _, err := tx.ExecContext(ctx, stmt, o.row); err != nil {
				return fmt.Errorf("repair %s: %w", o.table, err)
			}
			removed[o.table]++
		}
		for table, n := range removed {
			slog.Info("migrate: repaired rows that pointed at something deleted", "table", table, "rows", n)
		}
	}
}

// ForeignKeysSound reports whether every foreign key points at a table that
// exists and every row at one that does. Otherwise enforcing them would refuse
// writes that work today.
func ForeignKeysSound(ctx context.Context, database *sql.DB) (bool, error) {
	var missing, orphans int
	if err := database.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master m, pragma_foreign_key_list(m.name) f
		WHERE m.type = 'table' AND lower(f."table") NOT IN (SELECT lower(name) FROM sqlite_master WHERE type = 'table')`).Scan(&missing); err != nil {
		return false, fmt.Errorf("check foreign keys: %w", err)
	}
	if missing > 0 {
		return false, nil
	}
	if err := database.QueryRowContext(ctx, "SELECT COUNT(*) FROM pragma_foreign_key_check").Scan(&orphans); err != nil {
		return false, fmt.Errorf("check foreign keys: %w", err)
	}
	return orphans == 0, nil
}

func txStrings(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]string, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
