// Package storetest is the store conformance suite, run on every dialect.
package storetest

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

const (
	tenantA skills.TenantID = "a"
	tenantB skills.TenantID = "b"
)

// Run runs every case against a fresh store from open. postgres adds the cases
// that need two real writers.
func Run(t *testing.T, open func(t *testing.T) *store.Store, postgres bool) {
	cases := map[string]func(*testing.T, *store.Store){
		"RoundTrip":                    roundTrip,
		"TenantIsolation":              tenantIsolation,
		"RenameCategoryStaleChangesNo": renameCategoryStale,
		"DropUnusedBlobs":              dropUnusedBlobs,
		"VersionNumberRepeats":         versionNumberRepeats,
		"SoftDeleteKeepsContent":       softDeleteKeepsContent,
		"UndeleteSkillRow":             undeleteSkillRow,
		"PurgeTenant":                  purgeTenant,
		"CardsKeepTreeOrder":           cardsKeepTreeOrder,
		"SaveCardsAddsUnderNew":        saveCardsAddsUnderNew,
		"MentionRows":                  mentionRows,
		"SearchSkills":                 searchSkills,
		"EventsFilters":                eventsFilters,
		"ErrorTextsStayClean":          errorTextsStayClean,
		"CardsOfOtherSkillsAreRefused": cardsOfOtherSkillsAreRefused,
		"CardCycleIsRefused":           cardCycleIsRefused,
		"DeleteCategoryIsTenantScoped": deleteCategoryIsTenantScoped,
		"SameContentInTwoTenants":      sameContentInTwoTenants,
		"GraphRowsFilters":             graphRowsFilters,
		"SearchCaseAndEscapes":         searchCaseAndEscapes,
		"PublishedOnlyFilters":         publishedOnlyFilters,
		"DeletedSkillsAreInert":        deletedSkillsAreInert,
		"PublishedMentionsReplace":     publishedMentionsReplace,
		"DraftFileReplaces":            draftFileReplaces,
		"VersionFilesByVersion":        versionFilesByVersion,
		"EmptyEventDataIsAnObject":     emptyEventDataIsAnObject,
		"MentionsInChunks":             mentionsInChunks,
		"DeletedAndBackAgain":          deletedAndBackAgain,
		"OrdersAndCounts":              ordersAndCounts,
		"SaveCardsUnderPastTheEnd":     saveCardsUnderPastTheEnd,
		"RefusedMentionCall":           refusedMentionCallChangesNothing,
		"RefusedSetKeepsOldMentions":   refusedSetKeepsOldMentions,
		"ManyTiedCardsKeepIDOrder":     manyTiedCardsKeepIDOrder,
		"ReplaceCardsForeignParent":    replaceCardsForeignParent,
		"SoftDeleteClearsTargetSide":   softDeleteClearsTargetSide,
		"MentionsOfFiltersAndOrder":    mentionsOfFiltersAndOrder,
		"ListDeletedUsesDeleteEvent":   listDeletedUsesDeleteEvent,
		"DeletedSkillFilesAreInert":    deletedSkillFilesAreInert,
		"CategoryOfDeletedSkill":       categoryOfDeletedSkill,
		"SearchOrder":                  searchOrder,
	}
	if postgres {
		cases["ConcurrentVersionConflicts"] = concurrentVersionConflicts
		cases["ConcurrentLockSkillSerializes"] = concurrentLockSkillSerializes
		cases["DeleteWaitsForMentionWriter"] = deleteWaitsForMentionWriter
		cases["MentionWriterSeesCommittedDelete"] = mentionWriterSeesCommittedDelete
		cases["NoKeyLockDoesNotBlockMentions"] = noKeyLockDoesNotBlockMentions
		cases["ConcurrentPurgeAndWrite"] = concurrentPurgeAndWrite
	}
	for name, fn := range cases {
		t.Run(name, func(t *testing.T) { fn(t, open(t)) })
	}
}

// write runs fn in a write transaction and fails the test on error.
func write(t *testing.T, s *store.Store, fn func(ctx context.Context, tx *store.Tx) error) {
	t.Helper()
	if err := s.Tx(t.Context(), func(tx *store.Tx) error { return fn(t.Context(), tx) }); err != nil {
		t.Fatal(err)
	}
}

// read runs fn in a read transaction and fails the test on error.
func read(t *testing.T, s *store.Store, fn func(ctx context.Context, tx *store.Tx) error) {
	t.Helper()
	if err := s.Read(t.Context(), func(tx *store.Tx) error { return fn(t.Context(), tx) }); err != nil {
		t.Fatal(err)
	}
}

// mkCategory adds a category and returns its id.
func mkCategory(t *testing.T, s *store.Store, tenant skills.TenantID, name string) int64 {
	t.Helper()
	var id int64
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		c, err := tx.InsertCategory(ctx, tenant, name)
		id = c.ID
		return err
	})
	return id
}

// mkSkill adds a live skill in a new category of the same name.
func mkSkill(t *testing.T, s *store.Store, tenant skills.TenantID, name string) store.Skill {
	t.Helper()
	cat := mkCategory(t, s, tenant, "cat-"+name)
	var sk store.Skill
	write(t, s, func(ctx context.Context, tx *store.Tx) (err error) {
		sk, err = tx.InsertSkill(ctx, tenant, store.Skill{Name: name, CategoryID: cat, Description: "d " + name, CreatedBy: "alice"})
		return err
	})
	return sk
}

// mkCards stores a root card with one child below it for the skill.
func mkCards(t *testing.T, s *store.Store, tenant skills.TenantID, skill skills.SkillID) []skills.CardID {
	t.Helper()
	var ids []skills.CardID
	write(t, s, func(ctx context.Context, tx *store.Tx) (err error) {
		ids, err = tx.ReplaceCards(ctx, tenant, skill, []store.CardWrite{
			{Card: store.Card{Title: "Root", Body: "r"}},
			{Card: store.Card{Title: "Child", Body: "c"}, Under: 1},
		})
		return err
	})
	return ids
}

func isErr(err, want error) bool { return errors.Is(err, want) }

// waitForLockWaiter polls, on a separate connection, until the n-th backend
// waits on a lock, so a test commits only once its rival is really blocked.
func waitForLockWaiter(ctx context.Context) error {
	db, err := sql.Open("pgx", os.Getenv("ANY_SKILLS_TEST_POSTGRES_URL"))
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var n int
		if err := db.QueryRowContext(ctx, "SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()").Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	return errors.New("no backend waited on a lock within 10s")
}

// twoWriters runs first, which signals entered once it holds its locks, and
// then second; first keeps its transaction open (finish returns its result)
// until release is called. It returns second's error and first's.
type pair struct {
	entered chan struct{}
	release chan struct{}
	done    chan error
	once    sync.Once
}

func startFirst(s *store.Store, ctx context.Context, fn func(ctx context.Context, tx *store.Tx) error) *pair {
	p := &pair{entered: make(chan struct{}), release: make(chan struct{}), done: make(chan error, 1)}
	go func() {
		defer p.once.Do(func() { close(p.entered) })
		p.done <- s.Tx(ctx, func(tx *store.Tx) error {
			if err := fn(ctx, tx); err != nil {
				return err
			}
			p.once.Do(func() { close(p.entered) })
			<-p.release
			return nil
		})
	}()
	<-p.entered
	return p
}

// commitWhenBlocked waits until a rival is blocked on a lock, lets first commit
// and returns its result.
func (p *pair) commitWhenBlocked(t *testing.T) error {
	t.Helper()
	if err := waitForLockWaiter(t.Context()); err != nil {
		close(p.release)
		if err := <-p.done; err != nil {
			t.Log(err)
		}
		t.Fatal(err)
	}
	close(p.release)
	return <-p.done
}
