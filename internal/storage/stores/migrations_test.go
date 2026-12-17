package stores

import "testing"

// TestMigrationsAreOrdered keeps the append-only contract honest:
// versions are 1..N in order, unique, named, and have an apply func.
func TestMigrationsAreOrdered(t *testing.T) {
	for i, m := range migrations {
		if m.version != i+1 {
			t.Fatalf("migration at position %d has version %d; want %d (versions must be 1..N in order)", i, m.version, i+1)
		}
		if m.name == "" {
			t.Errorf("migration %d has no name", m.version)
		}
		if m.apply == nil {
			t.Errorf("migration %d has no apply func", m.version)
		}
	}
}

func TestBaselineStatementsCoverEveryStore(t *testing.T) {
	for _, driver := range []string{"pgx", "mysql"} {
		joined := ""
		for _, stmt := range baselineStatements(driver) {
			joined += stmt + "\n"
		}
		for _, table := range []string{
			"clusters", "users", "api_tokens", "hm_sessions", "quartermasters",
			"jobs", "job_groups", "domains", "baremetal_hosts",
		} {
			if !containsTableDDL(joined, table) {
				t.Errorf("%s baseline misses table %s", driver, table)
			}
		}
		if driver == "mysql" && !containsTableDDL(joined, "`groups`") {
			t.Errorf("mysql baseline misses backticked groups table")
		}
		if driver == "pgx" && !containsTableDDL(joined, "groups") {
			t.Errorf("pgx baseline misses groups table")
		}
	}
}

func containsTableDDL(statements, table string) bool {
	needle := "CREATE TABLE IF NOT EXISTS " + table + " ("
	if table == "`groups`" {
		needle = "CREATE TABLE IF NOT EXISTS `groups` ("
	}
	for i := 0; i+len(needle) <= len(statements); i++ {
		if statements[i:i+len(needle)] == needle {
			return true
		}
	}
	return false
}
