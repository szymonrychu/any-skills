package store

import (
	"testing"
)

// refuses runs q in its own transaction and fails the test unless the database
// refuses it.
func refuses(t *testing.T, s *Store, why, q string, args ...any) {
	t.Helper()
	err := s.Tx(t.Context(), func(tx *Tx) error {
		_, err := tx.exec(t.Context(), q, args...)
		return err
	})
	if err == nil {
		t.Errorf("%s: the database accepted %s", why, q)
	}
}

func accepts(t *testing.T, s *Store, q string, args ...any) {
	t.Helper()
	if err := s.Tx(t.Context(), func(tx *Tx) error {
		_, err := tx.exec(t.Context(), q, args...)
		return err
	}); err != nil {
		t.Errorf("%s: %v", q, err)
	}
}

func count(t *testing.T, s *Store, q string, args ...any) (n int) {
	t.Helper()
	if err := s.Read(t.Context(), func(tx *Tx) error { return tx.row(t.Context(), q, args...).Scan(&n) }); err != nil {
		t.Fatal(err)
	}
	return n
}

// fill (store_internal_test.go) makes: tenant a with categories 1 (git) and 2
// (ops), skills 1 (release), 2 (tdd) and 4 (gone, deleted), cards 1 (below card
// 2) and 2 of skill 1 and card 3 of skill 4, blob aa11; tenant b with category 3,
// skill 3 and its own blob aa11.

func TestForeignKeysCarryTenant(t *testing.T) {
	eachDialect(t, func(t *testing.T, s *Store) {
		fill(t, s)
		for _, b := range []struct{ tenant, sha string }{{"b", "bb22"}, {"a", "cc33"}} {
			accepts(t, s, "INSERT INTO blobs (tenant_id, sha256, size, content) VALUES (?, ?, 1, ?)", b.tenant, b.sha, []byte{0})
		}
		// Skill 3 and blob bb22 belong to tenant b; skill 2 and blob cc33 to tenant a.
		refuses(t, s, "skill in the category of another tenant",
			"INSERT INTO skills (tenant_id, category_id, name, created_by) VALUES ('a', 3, 'x', 'u')")
		refuses(t, s, "card of tenant a on a skill of tenant b",
			"INSERT INTO cards (tenant_id, skill_id, position, title) VALUES ('a', 3, 0, 'x')")
		refuses(t, s, "card below a card of another skill",
			"INSERT INTO cards (tenant_id, skill_id, parent_id, position, title) VALUES ('a', 2, 1, 0, 'x')")
		refuses(t, s, "card below a card of another tenant",
			"INSERT INTO cards (tenant_id, skill_id, parent_id, position, title) VALUES ('b', 3, 1, 0, 'x')")
		refuses(t, s, "draft mention of a skill of tenant b",
			"INSERT INTO draft_mentions (tenant_id, skill_id, card_id, target_id) VALUES ('a', 1, 1, 3)")
		refuses(t, s, "draft mention of a card of tenant b",
			"INSERT INTO draft_mentions (tenant_id, skill_id, card_id, target_id) VALUES ('b', 3, 1, 3)")
		refuses(t, s, "draft mention whose card is on another skill",
			"INSERT INTO draft_mentions (tenant_id, skill_id, card_id, target_id) VALUES ('a', 2, 1, 2)")
		refuses(t, s, "published mention of a skill of tenant b",
			"INSERT INTO published_mentions (tenant_id, skill_id, target_id) VALUES ('a', 2, 3)")
		refuses(t, s, "published mention from a skill of tenant b",
			"INSERT INTO published_mentions (tenant_id, skill_id, target_id) VALUES ('a', 3, 2)")
		refuses(t, s, "draft file on a skill of tenant b",
			"INSERT INTO draft_files (tenant_id, skill_id, path, sha256) VALUES ('a', 3, 'f', 'aa11')")
		refuses(t, s, "draft file with a blob of tenant b",
			"INSERT INTO draft_files (tenant_id, skill_id, path, sha256) VALUES ('a', 2, 'f', 'bb22')")
		refuses(t, s, "version of a skill of tenant b",
			"INSERT INTO skill_versions (tenant_id, skill_id, version, name, category, description, actor) VALUES ('a', 3, 1, 'x', 'c', 'd', 'u')")
		refuses(t, s, "version file of a version of another tenant",
			"INSERT INTO version_files (tenant_id, skill_id, version, path, sha256) VALUES ('b', 1, 1, 'f', 'aa11')")
		refuses(t, s, "version file with a blob of tenant b",
			"INSERT INTO version_files (tenant_id, skill_id, version, path, sha256) VALUES ('a', 2, 1, 'f', 'bb22')")
		refuses(t, s, "event about a skill of tenant b",
			"INSERT INTO events (tenant_id, skill_id, action, actor) VALUES ('a', 3, 'x', 'u')")
		// The same rows inside one tenant are fine.
		accepts(t, s, "INSERT INTO cards (tenant_id, skill_id, parent_id, position, title) VALUES ('a', 1, 1, 0, 'x')")
		accepts(t, s, "INSERT INTO draft_mentions (tenant_id, skill_id, card_id, target_id) VALUES ('a', 1, 1, 2)")
		accepts(t, s, "INSERT INTO draft_files (tenant_id, skill_id, path, sha256) VALUES ('a', 2, 'f', 'cc33')")
		accepts(t, s, "INSERT INTO version_files (tenant_id, skill_id, version, path, sha256) VALUES ('a', 2, 1, 'f', 'cc33')")
		accepts(t, s, "INSERT INTO events (tenant_id, skill_id, action, actor) VALUES ('a', 2, 'x', 'u')")
	})
}

func TestLiveNameIsUnique(t *testing.T) {
	eachDialect(t, func(t *testing.T, s *Store) {
		mustExec(t, s, "INSERT INTO categories (tenant_id, name) VALUES ('a', 'git'), ('b', 'git')",
			"INSERT INTO skills (tenant_id, category_id, name, created_by) VALUES ('a', 1, 'release', 'u')")
		refuses(t, s, "two live skills of one name", "INSERT INTO skills (tenant_id, category_id, name, created_by) VALUES ('a', 1, 'release', 'u')")
		accepts(t, s, "INSERT INTO skills (tenant_id, category_id, name, created_by) VALUES ('b', 2, 'release', 'u')") // another tenant
		mustExec(t, s, "UPDATE skills SET deleted_at = {now}, category_id = NULL WHERE id = 1")
		accepts(t, s, "INSERT INTO skills (tenant_id, category_id, name, created_by) VALUES ('a', 1, 'release', 'u')")
		// Two deleted skills of one name coexist; a live one is still unique.
		mustExec(t, s, "UPDATE skills SET deleted_at = {now}, category_id = NULL WHERE tenant_id = 'a' AND name = 'release' AND deleted_at IS NULL")
		accepts(t, s, "INSERT INTO skills (tenant_id, category_id, name, created_by) VALUES ('a', 1, 'release', 'u')")
		refuses(t, s, "a live skill again", "INSERT INTO skills (tenant_id, category_id, name, created_by) VALUES ('a', 1, 'release', 'u')")
		// A deleted skill cannot be brought back over a live one.
		refuses(t, s, "undelete over a live name", "UPDATE skills SET deleted_at = NULL, category_id = 1 WHERE id = 1")
	})
}

func TestLiveSourceIsUnique(t *testing.T) {
	const ins = "INSERT INTO skills (tenant_id, category_id, name, created_by, source_repo, source_path, source_digest) VALUES ('a', 1, ?, 'u', ?, ?, 'd')"
	eachDialect(t, func(t *testing.T, s *Store) {
		mustExec(t, s, "INSERT INTO categories (tenant_id, name) VALUES ('a', 'git')")
		accepts(t, s, ins, "one", "owner/repo", "skills/x")
		refuses(t, s, "two live skills of one source", ins, "two", "owner/repo", "skills/x")
		accepts(t, s, ins, "three", "owner/repo", "skills/y") // another path
		accepts(t, s, ins, "four", "owner/other", "skills/x") // another repository
		// Skills without a source never collide.
		accepts(t, s, "INSERT INTO skills (tenant_id, category_id, name, created_by) VALUES ('a', 1, 'plain1', 'u')")
		accepts(t, s, "INSERT INTO skills (tenant_id, category_id, name, created_by) VALUES ('a', 1, 'plain2', 'u')")
		mustExec(t, s, "UPDATE skills SET deleted_at = {now}, category_id = NULL WHERE name = 'one'")
		accepts(t, s, ins, "two", "owner/repo", "skills/x") // a deleted import frees its source
		refuses(t, s, "undelete over a live source", "UPDATE skills SET deleted_at = NULL, category_id = 1, name = 'one-back' WHERE name = 'one'")
	})
}

func TestSkillChecks(t *testing.T) {
	eachDialect(t, func(t *testing.T, s *Store) {
		mustExec(t, s, "INSERT INTO categories (tenant_id, name) VALUES ('a', 'git')")
		refuses(t, s, "a live skill without a category", "INSERT INTO skills (tenant_id, name, created_by) VALUES ('a', 'x', 'u')")
		accepts(t, s, "INSERT INTO skills (tenant_id, name, created_by, deleted_at) VALUES ('a', 'x', 'u', {now})")
		refuses(t, s, "a source without a digest", "INSERT INTO skills (tenant_id, category_id, name, created_by, source_repo) VALUES ('a', 1, 'y', 'u', 'o/r')")
		refuses(t, s, "a digest without a source", "INSERT INTO skills (tenant_id, category_id, name, created_by, source_digest) VALUES ('a', 1, 'y', 'u', 'd')")
		refuses(t, s, "a source without a path", "INSERT INTO skills (tenant_id, category_id, name, created_by, source_repo, source_digest) VALUES ('a', 1, 'y', 'u', 'o/r', 'd')")
		refuses(t, s, "a path without a source", "INSERT INTO skills (tenant_id, category_id, name, created_by, source_path) VALUES ('a', 1, 'y', 'u', 'p')")
		accepts(t, s, "INSERT INTO skills (tenant_id, category_id, name, created_by, source_repo, source_path, source_digest) VALUES ('a', 1, 'y', 'u', 'o/r', 'p', 'd')")
	})
}

// TestDeletedSkillKeepsItsRows is the soft delete: the skill row is marked, its
// mention rows go, and everything else stays without any constraint firing.
func TestDeletedSkillKeepsItsRows(t *testing.T) {
	eachDialect(t, func(t *testing.T, s *Store) {
		fill(t, s)
		before := map[string]int{}
		tables := []string{"cards", "draft_files", "skill_versions", "version_files", "blobs", "events"}
		for _, tb := range tables {
			before[tb] = count(t, s, "SELECT COUNT(*) FROM "+tb+" WHERE tenant_id = 'a'")
		}
		if count(t, s, "SELECT COUNT(*) FROM draft_mentions WHERE skill_id = 1")+count(t, s, "SELECT COUNT(*) FROM published_mentions WHERE skill_id = 1") != 2 {
			t.Fatal("fill left no mention rows")
		}
		// What SoftDeleteSkill does, in one transaction.
		mustExec(t, s,
			"DELETE FROM draft_mentions WHERE skill_id = 1 OR target_id = 1",
			"DELETE FROM published_mentions WHERE skill_id = 1 OR target_id = 1",
			"UPDATE skills SET deleted_at = {now}, category_id = NULL WHERE id = 1",
		)
		for _, tb := range tables {
			if got := count(t, s, "SELECT COUNT(*) FROM "+tb+" WHERE tenant_id = 'a'"); got != before[tb] {
				t.Errorf("%s: %d rows after the delete, were %d", tb, got, before[tb])
			}
		}
		if n := count(t, s, "SELECT COUNT(*) FROM cards WHERE skill_id = 1"); n != 2 {
			t.Errorf("cards of the deleted skill: %d, want 2", n)
		}
		// The cards of a deleted skill may stay while their mention rows are gone, and
		// the skill's own category row is free to go.
		mustExec(t, s, "DELETE FROM categories WHERE id = 1")
		// And it comes back as it was.
		accepts(t, s, "UPDATE skills SET deleted_at = NULL, category_id = 2, rev = rev + 1 WHERE id = 1")
		if n := count(t, s, "SELECT COUNT(*) FROM cards WHERE skill_id = 1 AND parent_id IS NOT NULL"); n != 1 {
			t.Errorf("card tree after the undelete: %d children, want 1", n)
		}
	})
}

// TestOnDeleteOnlyWhereThePlanSays: a draft mention goes with its card; nothing
// else cascades.
func TestOnDeleteOnlyWhereThePlanSays(t *testing.T) {
	eachDialect(t, func(t *testing.T, s *Store) {
		fill(t, s)
		refuses(t, s, "a skill with cards", "DELETE FROM skills WHERE id = 1")
		refuses(t, s, "a category with skills", "DELETE FROM categories WHERE id = 2")
		refuses(t, s, "a blob a file uses", "DELETE FROM blobs WHERE tenant_id = 'a' AND sha256 = 'aa11'")
		refuses(t, s, "a version with files", "DELETE FROM skill_versions WHERE skill_id = 1")
		refuses(t, s, "a skill with a version", "DELETE FROM skills WHERE id = 2")
		refuses(t, s, "a card with a child", "DELETE FROM cards WHERE id = 2")
		if n := count(t, s, "SELECT COUNT(*) FROM draft_mentions"); n != 1 {
			t.Fatalf("draft mentions: %d, want 1", n)
		}
		mustExec(t, s, "DELETE FROM cards WHERE id = 1") // the child; the mention sits on its parent, card 2
		if n := count(t, s, "SELECT COUNT(*) FROM draft_mentions"); n != 1 {
			t.Fatalf("a mention of another card went with card 1: %d", n)
		}
		mustExec(t, s, "DELETE FROM cards WHERE id = 2")
		if n := count(t, s, "SELECT COUNT(*) FROM draft_mentions"); n != 0 {
			t.Fatalf("the mention outlived its card: %d", n)
		}
	})
}

// TestForeignKeyColumnsAreIndexed: the lookups the engine does by these columns
// have an index.
func TestForeignKeyColumnsAreIndexed(t *testing.T) {
	want := []string{"skills_category", "cards_parent", "events_skill_seq", "draft_mentions_skill", "draft_files_blob", "version_files_blob", "draft_mentions_target", "published_mentions_target", "events_tenant_seq"}
	eachDialect(t, func(t *testing.T, s *Store) {
		for _, name := range want {
			q := "SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = ?"
			if s.pg {
				q = "SELECT COUNT(*) FROM pg_indexes WHERE schemaname = 'public' AND indexname = ?"
			}
			if count(t, s, q, name) != 1 {
				t.Errorf("no index %s", name)
			}
		}
	})
}
