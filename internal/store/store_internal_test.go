package store

import (
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/szymonrychu/any-skills/internal/config"
	"github.com/szymonrychu/any-skills/internal/skills"
)

func openStore(t *testing.T, d config.Database) *Store {
	t.Helper()
	s, err := Open(t.Context(), d)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func sqliteStore(t *testing.T) *Store {
	return openStore(t, config.Database{Driver: "sqlite", URL: "file:" + filepath.Join(t.TempDir(), "a.db")})
}

// postgresStore is an emptied database from ANY_SKILLS_TEST_POSTGRES_URL, or a skip.
func postgresStore(t *testing.T) *Store {
	t.Helper()
	url := os.Getenv("ANY_SKILLS_TEST_POSTGRES_URL")
	if url == "" {
		t.Skip("ANY_SKILLS_TEST_POSTGRES_URL not set; the Postgres run is in CI")
	}
	db, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec("DROP SCHEMA public CASCADE; CREATE SCHEMA public"); err != nil {
		t.Fatal(err)
	}
	return openStore(t, config.Database{Driver: "postgres", URL: url})
}

// eachDialect runs fn on a fresh store per dialect.
func eachDialect(t *testing.T, fn func(t *testing.T, s *Store)) {
	t.Helper()
	for _, d := range []struct {
		name string
		open func(*testing.T) *Store
	}{{"sqlite", sqliteStore}, {"postgres", postgresStore}} {
		t.Run(d.name, func(t *testing.T) { fn(t, d.open(t)) })
	}
}

// mustExec runs statements in one transaction.
func mustExec(t *testing.T, s *Store, stmts ...string) {
	t.Helper()
	if err := s.Tx(t.Context(), func(tx *Tx) error {
		for _, q := range stmts {
			if _, err := tx.exec(t.Context(), q); err != nil {
				return fmt.Errorf("%s: %w", q, err)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// fill writes a row of every table, in tenants a and b, with NULLs and values
// in every nullable column, binary and CRLF content, and a card whose parent has
// a higher id than the card itself (a moved card).
func fill(t *testing.T, s *Store) {
	t.Helper()
	const sha = "aa11"
	mustExec(t, s,
		"INSERT INTO categories (tenant_id, name) VALUES ('a', 'git'), ('a', 'ops'), ('b', 'git')",
		`INSERT INTO skills (tenant_id, category_id, name, description, header, created_by, published_version, changed, source_repo, source_path, source_version, source_sha, source_digest)
			VALUES ('a', 1, 'release', 'Cuts a release', '---\r\nname: release\r\n---\r\n', 'alice', 1, false, 'owner/repo', 'skills/release', 'v1', 'abc', 'dig')`,
		"INSERT INTO skills (tenant_id, category_id, name, created_by, manual_only) VALUES ('a', 2, 'tdd', 'alice', true)",
		"INSERT INTO skills (tenant_id, category_id, name, created_by) VALUES ('b', 3, 'release', 'bob')",
		"INSERT INTO skills (tenant_id, name, created_by, deleted_at) VALUES ('a', 'gone', 'alice', {now})",
		"INSERT INTO cards (tenant_id, skill_id, position, title, body, no_heading) VALUES ('a', 1, 0, 'Release', 'text', true)",
		"INSERT INTO cards (tenant_id, skill_id, position, title, body, heading, lead, tail) VALUES ('a', 1, 0, 'Steps', 'a\r\nb', '## Steps  ', '\r\n\r\n', '\r\n')",
		"UPDATE cards SET parent_id = 2 WHERE id = 1", // a child below its higher-id parent
		"INSERT INTO cards (tenant_id, skill_id, parent_id, position, title) VALUES ('a', 4, NULL, 0, 'Deleted skill card')",
		"INSERT INTO draft_mentions (tenant_id, skill_id, card_id, target_id) VALUES ('a', 1, 2, 2)",
		"INSERT INTO published_mentions (tenant_id, skill_id, target_id) VALUES ('a', 1, 2)",
		"INSERT INTO tools (server, name, description, gone_at) VALUES ('any-agents', 'session_search', 'Search', NULL), ('any-agents', 'old', '', {now})",
		"INSERT INTO draft_tool_refs (tenant_id, skill_id, tool_id) VALUES ('a', 1, 1)",
		"INSERT INTO published_tool_refs (tenant_id, skill_id, tool_id) VALUES ('a', 1, 1), ('a', 1, 2)",
		"INSERT INTO skill_versions (tenant_id, skill_id, version, name, category, description, body, actor, override, source_repo, source_digest, source_modified) VALUES ('a', 1, 1, 'release', 'git', 'd', 'body', 'alice', true, 'owner/repo', 'dig', true)",
		"INSERT INTO skill_versions (tenant_id, skill_id, version, name, category, description, actor, agent) VALUES ('a', 2, 1, 'tdd', 'ops', 'd', 'agent-1', 'implementor')",
	)
	if err := s.Tx(t.Context(), func(tx *Tx) error {
		for _, b := range []struct {
			tenant  string
			content []byte
		}{{"a", []byte{0, 1, 2, 0xff, '\r', '\n'}}, {"b", []byte("x")}} {
			if _, err := tx.exec(t.Context(), "INSERT INTO blobs (tenant_id, sha256, size, content) VALUES (?, ?, ?, ?)", b.tenant, sha, len(b.content), b.content); err != nil {
				return err
			}
		}
		for _, q := range []string{
			"INSERT INTO draft_files (tenant_id, skill_id, path, sha256, executable) VALUES ('a', 1, 'scripts/run.sh', 'aa11', true)",
			"INSERT INTO version_files (tenant_id, skill_id, version, path, sha256, executable) VALUES ('a', 1, 1, 'scripts/run.sh', 'aa11', false)",
			"INSERT INTO events (tenant_id, skill_id, action, actor, data) VALUES ('a', 1, 'skill_created', 'alice', '{\"name\":\"release\"}')",
			"INSERT INTO events (tenant_id, skill_id, action, actor, actor_name, agent) VALUES ('a', NULL, 'category_created', 'agent-1', 'agents', 'implementor')",
			"INSERT INTO events (tenant_id, skill_id, action, actor) VALUES ('b', 3, 'skill_created', 'bob')",
		} {
			if _, err := tx.exec(t.Context(), q); err != nil {
				return fmt.Errorf("%s: %w", q, err)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

type row struct {
	table string
	vals  map[string]any
}

func dump(t *testing.T, s *Store) []row {
	t.Helper()
	var out []row
	if err := s.ExportBackup(t.Context(), func(table string, r map[string]any) error {
		out = append(out, row{table, r})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func load(t *testing.T, s *Store, rows []row, replace bool) error {
	t.Helper()
	i := 0
	return s.ImportBackup(t.Context(), replace, func() (string, map[string]any, error) {
		if i == len(rows) {
			return "", nil, io.EOF
		}
		i++
		return rows[i-1].table, rows[i-1].vals, nil
	})
}

func equal(t *testing.T, got, want []row) {
	t.Helper()
	if !slices.EqualFunc(got, want, func(a, b row) bool {
		if a.table != b.table || len(a.vals) != len(b.vals) {
			return false
		}
		for k, v := range a.vals {
			if w, ok := b.vals[k]; !ok || w != v {
				return false
			}
		}
		return true
	}) {
		t.Fatalf("dumps differ:\n got  %v\n want %v", got, want)
	}
}

func find(rows []row, table string, match func(map[string]any) bool) map[string]any {
	for _, r := range rows {
		if r.table == table && match(r.vals) {
			return r.vals
		}
	}
	return nil
}

func TestBackupRoundTrip(t *testing.T) {
	eachDialect(t, func(t *testing.T, s *Store) {
		fill(t, s)
		want := dump(t, s)
		counts := map[string]int{}
		for _, r := range want {
			counts[r.table]++
		}
		for _, name := range BackupTableNames() {
			if counts[name] == 0 {
				t.Errorf("fill left table %s empty", name)
			}
		}
		rel := find(want, "skills", func(v map[string]any) bool { return v["name"] == "release" && v["tenant_id"] == "a" })
		gone := find(want, "skills", func(v map[string]any) bool { return v["name"] == "gone" })
		tdd := find(want, "skills", func(v map[string]any) bool { return v["name"] == "tdd" })
		if rel["source_repo"] != "owner/repo" || tdd["source_repo"] != nil || tdd["category_id"] != int64(2) || tdd["manual_only"] != true || rel["manual_only"] != false ||
			gone["category_id"] != nil || gone["deleted_at"] == nil || rel["deleted_at"] != nil || rel["published_version"] != int64(1) || tdd["published_version"] != nil {
			t.Fatalf("fill produced %v / %v / %v", rel, tdd, gone)
		}
		blob := find(want, "blobs", func(v map[string]any) bool { return v["tenant_id"] == "a" })
		if blob["content"] != base64.StdEncoding.EncodeToString([]byte{0, 1, 2, 0xff, '\r', '\n'}) || blob["size"] != int64(6) {
			t.Fatalf("blob %v", blob)
		}
		if err := load(t, s, want, true); err != nil {
			t.Fatal(err)
		}
		equal(t, dump(t, s), want)
		// The identity counters restart after the imported ids.
		var cat, seq int64
		if err := s.Tx(t.Context(), func(tx *Tx) error {
			if _, err := tx.exec(t.Context(), "INSERT INTO categories (tenant_id, name) VALUES (?, ?)", "a", "after"); err != nil {
				return err
			}
			if _, err := tx.exec(t.Context(), "INSERT INTO events (tenant_id, action, actor) VALUES (?, ?, ?)", "a", "x", "y"); err != nil {
				return err
			}
			if err := tx.row(t.Context(), "SELECT id FROM categories WHERE name = ?", "after").Scan(&cat); err != nil {
				return err
			}
			return tx.row(t.Context(), "SELECT MAX(seq) FROM events").Scan(&seq)
		}); err != nil || cat != 4 || seq != 4 {
			t.Fatalf("new ids %d, %d (%v), want 4, 4", cat, seq, err)
		}
	})
}

func TestBackupNeedsReplace(t *testing.T) {
	eachDialect(t, func(t *testing.T, s *Store) {
		fill(t, s)
		want := dump(t, s)
		if err := load(t, s, want[:1], false); !errors.Is(err, skills.ErrExists) {
			t.Fatalf("import into a non-empty store: %v", err)
		}
		equal(t, dump(t, s), want)
	})
}

func TestBackupRejectsBadRows(t *testing.T) {
	src := sqliteStore(t)
	fill(t, src)
	good := dump(t, src)
	cat := find(good, "categories", func(map[string]any) bool { return true })
	bad := func(table, col string, v any) []row {
		vals := map[string]any{}
		for k, x := range find(good, table, func(map[string]any) bool { return true }) {
			vals[k] = x
		}
		vals[col] = v
		return []row{{table, vals}}
	}
	cases := map[string][]row{
		"unknown table":       {{"nope", map[string]any{}}},
		"missing column":      {{"categories", map[string]any{"id": int64(1), "tenant_id": "a", "name": "x", "rev": int64(1)}}},
		"wrong type":          bad("categories", "id", "1"),
		"null not allowed":    bad("categories", "name", nil),
		"bytes not base64":    bad("blobs", "content", "***"),
		"bool as number":      bad("skills", "changed", int64(1)),
		"nullable wrong type": bad("skills", "category_id", "x"),
		"tables out of order": {{"categories", cat}, {"skills", find(good, "skills", func(map[string]any) bool { return true })}, {"categories", cat}},
	}
	eachDialect(t, func(t *testing.T, s *Store) {
		for name, rows := range cases {
			if err := load(t, s, rows, false); !errors.Is(err, skills.ErrInvalid) {
				t.Fatalf("%s: %v", name, err)
			}
		}
		if got := dump(t, s); len(got) != 0 {
			t.Fatalf("a refused import left rows: %v", got)
		}
	})
}

// TestBackupMovesBetweenDialects copies SQLite to Postgres and back: every row
// survives both hops unchanged (SQLite timestamps carry milliseconds, which
// Postgres keeps exactly).
func TestBackupMovesBetweenDialects(t *testing.T) {
	src := sqliteStore(t)
	fill(t, src)
	want := dump(t, src)

	pg := postgresStore(t)
	if err := load(t, pg, want, false); err != nil {
		t.Fatal(err)
	}
	equal(t, dump(t, pg), want)

	dst := sqliteStore(t)
	if err := load(t, dst, dump(t, pg), false); err != nil {
		t.Fatal(err)
	}
	equal(t, dump(t, dst), want)
}

// TestBackupRestoresACardBelowAHigherParent shows the deferred parent key: the
// child has the lower id, so it is restored first.
func TestBackupRestoresACardBelowAHigherParent(t *testing.T) {
	eachDialect(t, func(t *testing.T, s *Store) {
		fill(t, s)
		want := dump(t, s)
		child := find(want, "cards", func(v map[string]any) bool { return v["id"] == int64(1) })
		if child["parent_id"] != int64(2) {
			t.Fatalf("fill: card 1 has parent %v, want 2", child["parent_id"])
		}
		if err := load(t, s, want, true); err != nil {
			t.Fatalf("restore: %v", err)
		}
		equal(t, dump(t, s), want)
		// A card whose parent is missing is still refused, at commit.
		orphan := map[string]any{}
		for k, v := range child {
			orphan[k] = v
		}
		orphan["parent_id"] = int64(99)
		var rows []row
		for _, r := range want {
			if r.table == "cards" && r.vals["id"] == int64(1) {
				r.vals = orphan
			}
			rows = append(rows, r)
		}
		if err := load(t, s, rows, true); err == nil {
			t.Fatal("a card with a missing parent was restored")
		}
		equal(t, dump(t, s), want)
	})
}

func TestBackupOfAnEmptySchemaIsEmpty(t *testing.T) {
	for name, open := range map[string]func(*testing.T) *Store{"sqlite": sqliteStore, "postgres": postgresStore} {
		t.Run(name, func(t *testing.T) {
			s := open(t)
			if got := dump(t, s); len(got) != 0 {
				t.Fatalf("dump of an empty schema: %v", got)
			}
			if err := load(t, s, nil, false); err != nil {
				t.Fatalf("empty import: %v", err)
			}
		})
	}
}

func TestTxRollsBackOnError(t *testing.T) {
	eachDialect(t, func(t *testing.T, s *Store) {
		boom := errors.New("boom")
		err := s.Tx(t.Context(), func(tx *Tx) error {
			if _, err := tx.exec(t.Context(), "INSERT INTO categories (tenant_id, name) VALUES (?, ?)", "a", "x"); err != nil {
				return err
			}
			return boom
		})
		if !errors.Is(err, boom) {
			t.Fatalf("err = %v", err)
		}
		if got := dump(t, s); len(got) != 0 {
			t.Fatalf("a failed transaction left rows: %v", got)
		}
	})
}

func TestReadTxRefusesWrites(t *testing.T) {
	eachDialect(t, func(t *testing.T, s *Store) {
		err := s.Read(t.Context(), func(tx *Tx) error {
			_, err := tx.exec(t.Context(), "INSERT INTO categories (tenant_id, name) VALUES (?, ?)", "a", "x")
			return err
		})
		if err == nil {
			t.Fatal("a read transaction wrote")
		}
	})
}

func TestUniqueViolationIsRecognised(t *testing.T) {
	eachDialect(t, func(t *testing.T, s *Store) {
		fill(t, s)
		err := s.Tx(t.Context(), func(tx *Tx) error {
			_, err := tx.exec(t.Context(), "INSERT INTO categories (tenant_id, name) VALUES (?, ?)", "a", "git")
			return err
		})
		if !isUnique(err) {
			t.Fatalf("duplicate name: isUnique(%v) = false", err)
		}
		if isUnique(errors.New("other")) {
			t.Fatal("isUnique accepted a foreign error")
		}
	})
}

func TestCollectScansEveryRowAndMapsNoRows(t *testing.T) {
	eachDialect(t, func(t *testing.T, s *Store) {
		fill(t, s)
		var names []string
		err := s.Read(t.Context(), func(tx *Tx) error {
			var err error
			names, err = collect(t.Context(), tx, func(r scanner) (string, error) {
				var n string
				return n, r.Scan(&n)
			}, "SELECT name FROM categories WHERE tenant_id = ? ORDER BY name", "a")
			if err != nil {
				return err
			}
			var at time.Time
			if err := tx.row(t.Context(), "SELECT created_at FROM categories WHERE id = ?", 1).Scan(ts{&at}); err != nil || time.Since(at) > time.Minute || at.Location() != time.UTC && at.Location().String() != "UTC" {
				t.Errorf("created_at = %v (%v), want a recent UTC time", at, err)
			}
			err = tx.row(t.Context(), "SELECT name FROM categories WHERE id = ?", 99).Scan(new(string))
			if !errors.Is(notFound(err, skills.ErrNotFound), skills.ErrNotFound) {
				t.Errorf("notFound(%v) did not map to ErrNotFound", err)
			}
			return nil
		})
		if err != nil || !slices.Equal(names, []string{"git", "ops"}) {
			t.Fatalf("names = %v (%v)", names, err)
		}
	})
}

func TestRewriteNumbersPlaceholders(t *testing.T) {
	q := "SELECT 1 WHERE a = ? AND b = ? AND c < {now}"
	if got := (&Tx{pg: true}).rewrite(q); got != "SELECT 1 WHERE a = $1 AND b = $2 AND c < now()" {
		t.Errorf("postgres: %s", got)
	}
	if got := (&Tx{}).rewrite(q); got != "SELECT 1 WHERE a = ? AND b = ? AND c < strftime('%Y-%m-%dT%H:%M:%fZ', 'now')" {
		t.Errorf("sqlite: %s", got)
	}
}
