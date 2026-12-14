package migrations_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/szymonrychu/any-skills/internal/migrations"
	_ "modernc.org/sqlite"
)

var tables = []string{
	"specs", "plan_docs", "research_docs", "impl_plan_docs", "retro_docs",
	"approvals", "tasks", "cards", "edges", "events", "rag_cursor",
}

func openSQLite(t *testing.T) *sql.DB {
	t.Helper()
	dsn := migrations.SQLiteDSN(filepath.Join(t.TempDir(), "a.db"),
		"_pragma=busy_timeout(5000)", "_pragma=foreign_keys(1)")
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// openPostgres returns a database from ANY_SKILLS_TEST_POSTGRES_URL, emptied first.
// CI provides it; without it the Postgres run is skipped.
func openPostgres(t *testing.T) *sql.DB {
	t.Helper()
	url := os.Getenv("ANY_SKILLS_TEST_POSTGRES_URL")
	if url == "" {
		t.Skip("ANY_SKILLS_TEST_POSTGRES_URL not set; Postgres migrations are proven in CI")
	}
	db, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec("DROP SCHEMA public CASCADE; CREATE SCHEMA public"); err != nil {
		t.Fatal(err)
	}
	return db
}

// eachDriver runs fn as a subtest against a fresh empty database per driver.
func eachDriver(t *testing.T, fn func(t *testing.T, db *sql.DB, driver migrations.Driver)) {
	t.Helper()
	opens := []struct {
		driver migrations.Driver
		open   func(*testing.T) *sql.DB
	}{{migrations.SQLite, openSQLite}, {migrations.Postgres, openPostgres}}
	for _, o := range opens {
		t.Run(string(o.driver), func(t *testing.T) { fn(t, o.open(t), o.driver) })
	}
}

func exists(t *testing.T, db *sql.DB, driver migrations.Driver, table string) bool {
	t.Helper()
	q := "SELECT count(*) FROM sqlite_master WHERE name = ?"
	if driver == migrations.Postgres {
		q = "SELECT count(*) FROM information_schema.tables WHERE table_name = $1"
	}
	var n int
	if err := db.QueryRow(q, table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n > 0
}

func TestRunCreatesSchemaAtLatest(t *testing.T) {
	eachDriver(t, func(t *testing.T, db *sql.DB, driver migrations.Driver) {
		got, err := migrations.Run(context.Background(), db, driver)
		if err != nil {
			t.Fatal(err)
		}
		want, err := migrations.Latest(driver)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("version = %d, want latest %d", got, want)
		}
		for _, tbl := range tables {
			if !exists(t, db, driver, tbl) {
				t.Errorf("table %s missing", tbl)
			}
		}
	})
}

func TestRunIsIdempotent(t *testing.T) {
	eachDriver(t, func(t *testing.T, db *sql.DB, driver migrations.Driver) {
		first, err := migrations.Run(context.Background(), db, driver)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec("INSERT INTO specs (tenant_id, name, title, created_by) VALUES ('t', 's', 'S', 'u')"); err != nil {
			t.Fatal(err)
		}
		again, err := migrations.Run(context.Background(), db, driver)
		if err != nil {
			t.Fatal(err)
		}
		if first != again {
			t.Errorf("versions differ: %d vs %d", first, again)
		}
		var n int
		if err := db.QueryRow("SELECT count(*) FROM specs").Scan(&n); err != nil || n != 1 {
			t.Errorf("specs after second run = %d (%v), want 1", n, err)
		}
	})
}

func TestConcurrentSQLiteStartsMigrateOnce(t *testing.T) {
	// Two handles stand in for two processes; neither DSN sets busy_timeout, so
	// waiting for the other migrator must come from Run itself.
	path := filepath.Join(t.TempDir(), "shared.db")
	const n = 4
	dbs := make([]*sql.DB, n)
	for i := range dbs {
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		dbs[i] = db
	}
	want, err := migrations.Latest(migrations.SQLite)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for _, db := range dbs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, err := migrations.Run(context.Background(), db, migrations.SQLite)
			if err != nil || v != want {
				t.Errorf("Run = %d, %v; want %d", v, err, want)
			}
		}()
	}
	wg.Wait()
	var applied int
	if err := dbs[0].QueryRow("SELECT count(*) FROM goose_db_version WHERE version_id > 0").Scan(&applied); err != nil {
		t.Fatal(err)
	}
	if applied != int(want) {
		t.Errorf("applied migrations = %d, want %d", applied, want)
	}
}

func TestRunRejectsUnknownDriver(t *testing.T) {
	if _, err := migrations.Run(context.Background(), openSQLite(t), migrations.Driver("mysql")); err == nil {
		t.Fatal("want error")
	}
}

func TestTenantForeignKeyRejectsCrossTenantDoc(t *testing.T) {
	eachDriver(t, func(t *testing.T, db *sql.DB, driver migrations.Driver) {
		if _, err := migrations.Run(context.Background(), db, driver); err != nil {
			t.Fatal(err)
		}
		ph := func(n int) string {
			if driver == migrations.Postgres {
				return "$" + strconv.Itoa(n)
			}
			return "?"
		}
		var specID int64
		if err := db.QueryRow("INSERT INTO specs (tenant_id, name, title, created_by) VALUES ('a', 's', 'S', 'u') RETURNING id").Scan(&specID); err != nil {
			t.Fatal(err)
		}
		doc := "INSERT INTO plan_docs (tenant_id, spec_id, version, body, created_by) VALUES (" +
			ph(1) + ", " + ph(2) + ", 1, 'b', 'u')"
		if _, err := db.Exec(doc, "a", specID); err != nil {
			t.Fatalf("same-tenant doc: %v", err)
		}
		if _, err := db.Exec(doc, "b", specID); err == nil {
			t.Error("doc naming another tenant's spec must be rejected")
		}
		task := "INSERT INTO tasks (tenant_id, spec_id, title, created_by) VALUES (" + ph(1) + ", " + ph(2) + ", 't', 'u')"
		if _, err := db.Exec(task, "b", specID); err == nil {
			t.Error("task naming another tenant's spec must be rejected")
		}
	})
}

func TestSchemaRejectsInvalidStatus(t *testing.T) {
	eachDriver(t, func(t *testing.T, db *sql.DB, driver migrations.Driver) {
		if _, err := migrations.Run(context.Background(), db, driver); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec("INSERT INTO specs (tenant_id, name, title, status, created_by) VALUES ('a', 's', 'S', 'bogus', 'u')"); err == nil {
			t.Error("unknown spec status must be rejected")
		}
	})
}
