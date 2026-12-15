package store_test

import (
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/szymonrychu/any-skills/internal/config"
	"github.com/szymonrychu/any-skills/internal/store"
	"github.com/szymonrychu/any-skills/internal/store/storetest"
)

func openSQLite(t *testing.T) *store.Store {
	return open(t, config.Database{Driver: "sqlite", URL: "file:" + filepath.Join(t.TempDir(), "a.db")})
}

// openPostgres is an emptied database from ANY_SKILLS_TEST_POSTGRES_URL, or a skip.
func openPostgres(t *testing.T) *store.Store {
	t.Helper()
	url := os.Getenv("ANY_SKILLS_TEST_POSTGRES_URL")
	if url == "" {
		t.Skip("ANY_SKILLS_TEST_POSTGRES_URL not set; the Postgres suite runs in CI")
	}
	db, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec("DROP SCHEMA public CASCADE; CREATE SCHEMA public"); err != nil {
		t.Fatal(err)
	}
	return open(t, config.Database{Driver: "postgres", URL: url})
}

func TestStoreSQLite(t *testing.T)   { storetest.Run(t, openSQLite, false) }
func TestStorePostgres(t *testing.T) { storetest.Run(t, openPostgres, true) }

// TestBackupBetweenDialects: a filled SQLite database restored into Postgres,
// and back, dumps equal.
func TestBackupBetweenDialects(t *testing.T) {
	a, b := openSQLite(t), openPostgres(t)
	storetest.Fill(t, a, "a")
	storetest.Fill(t, a, "b")
	dumpOf := func(s *store.Store) (out []string) {
		if err := s.ExportBackup(t.Context(), func(table string, row map[string]any) error {
			out = append(out, table+" "+sortedRow(row))
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return out
	}
	copyTo := func(from, to *store.Store) {
		type tr struct {
			table string
			row   map[string]any
		}
		var rows []tr
		if err := from.ExportBackup(t.Context(), func(table string, row map[string]any) error {
			rows = append(rows, tr{table, row})
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		i := 0
		if err := to.ImportBackup(t.Context(), true, func() (string, map[string]any, error) {
			if i == len(rows) {
				return "", nil, io.EOF
			}
			i++
			return rows[i-1].table, rows[i-1].row, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	copyTo(a, b)
	want, got := dumpOf(a), dumpOf(b)
	if len(want) != len(got) {
		t.Fatalf("rows %d vs %d", len(want), len(got))
	}
	for i := range want {
		if want[i] != got[i] {
			t.Fatalf("row %d differs:\n%s\n%s", i, want[i], got[i])
		}
	}
	c := openSQLite(t)
	copyTo(b, c)
	back := dumpOf(c)
	for i := range want {
		if want[i] != back[i] {
			t.Fatalf("back: row %d differs:\n%s\n%s", i, want[i], back[i])
		}
	}
}

func sortedRow(row map[string]any) string {
	keys := make([]string, 0, len(row))
	for k := range row {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := ""
	for _, k := range keys {
		out += fmt.Sprintf("%s=%v;", k, row[k])
	}
	return out
}
