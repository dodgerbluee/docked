package handlers

import "testing"

func TestIsReadOnlySQL(t *testing.T) {
	for sqlText, want := range map[string]bool{
		"SELECT 1":                             true,
		" select 1; ":                          true,
		"WITH a AS (SELECT 1) SELECT * FROM a": true,
		"":                                     false,
		";":                                    false,
		"DELETE FROM users":                    false,
		"SELECT 1; DELETE FROM users":          false,
		"SELECT 1; ATTACH 'file:x.db?mode=rwc' AS x; CREATE TABLE x.t (a)": false,
	} {
		if got := isReadOnlySQL(sqlText); got != want {
			t.Errorf("isReadOnlySQL(%q) = %v, want %v", sqlText, got, want)
		}
	}
}
