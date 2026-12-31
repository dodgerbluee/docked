package db

import (
	"context"
	"database/sql"
	"testing"
)

func TestRegistryVerificationFollowsDeployment(t *testing.T) {
	ctx := context.Background()
	database := testDB(t)
	migrate(t, database)
	execOK(t, database, `INSERT INTO users (id, username, password_hash) VALUES (1, 'owner', 'hash')`)
	execOK(t, database, `INSERT INTO runners(id,user_id,name,url,api_key) VALUES(7,1,'host','http://runner','key')`)
	data := ContainerVersionUpsert{ContainerID: "old", ContainerName: "web", ImageRepo: "library/web", ImageName: "library/web:latest", ImageTag: "latest"}
	upsert := func(current, latest string) {
		t.Helper()
		data.CurrentDigest = &current
		data.RepoDigests = []string{current}
		var version *VersionData
		if latest != "" {
			version = &VersionData{CurrentTag: "latest", LatestDigest: &latest, Provider: "dockerhub"}
		}
		if _, err := UpsertContainerWithVersion(ctx, database, 1, &data, version, 7); err != nil {
			t.Fatal(err)
		}
	}
	rows := func() []ContainerRow {
		t.Helper()
		result, err := GetContainers(ctx, database, 1)
		if err != nil || len(result) != 1 {
			t.Fatalf("get containers: %v (%d rows)", err, len(result))
		}
		return result
	}
	check := func(pending, update bool) {
		t.Helper()
		row := rows()[0]
		if row.RegistryPending != pending || ContainerHasUpdate(row) != update || pending && row.LatestDigest.Valid {
			t.Fatalf("pending=%t update=%t row=%+v", pending, update, row)
		}
	}
	upsert("sha256:a", "sha256:b")
	check(false, true)
	upsert("sha256:a", "")
	check(false, true)
	// Live inventory sees a manual upgrade beyond the last registry result.
	persisted := rows()
	live := rows()
	live[0].ContainerID = "replacement"
	live[0].CurrentDigest = sql.NullString{String: "sha256:c", Valid: true}
	live[0].RepoDigests = sql.NullString{}
	CarryDigestBaselines(persisted, live)
	if !live[0].RegistryPending || ContainerHasUpdate(live[0]) {
		t.Fatal("offered stale digest to a live replacement")
	}
	data.ContainerID = "replacement"
	upsert("sha256:c", "")
	if _, err := ReconcileRunnerSnapshot(ctx, database, 1, 7, []string{"replacement"}); err != nil {
		t.Fatal(err)
	}
	check(true, false)
	upsert("sha256:c", "")
	check(true, false)
	registry, err := GetRegistryData(ctx, database, 1, "library/web", "latest")
	if err != nil || registry.LatestDigest.String != "sha256:b" {
		t.Fatalf("lost last known registry value: %+v %v", registry, err)
	}
	upsert("sha256:c", "sha256:c")
	check(false, false)
	upsert("sha256:c", "sha256:d")
	check(false, true)
	// Old releases could have stamped a stale digest as freshly checked.
	execOK(t, database, "DELETE FROM schema_migrations WHERE version>=19")
	migrate(t, database)
	check(true, false)
	upsert("sha256:c", "sha256:d")
	check(false, true)
}
