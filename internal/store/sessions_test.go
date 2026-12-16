package store_test

import (
	"testing"

	"github.com/szymonrychu/any-skills/internal/oidcsession"
	"github.com/szymonrychu/any-skills/internal/oidcsession/storetest"
	"github.com/szymonrychu/any-skills/internal/store"
)

func sessionsOf(open func(*testing.T) *store.Store) func(*testing.T) oidcsession.Store {
	return func(t *testing.T) oidcsession.Store { return open(t).Sessions() }
}

func TestSessionsSQLiteKeepTheContract(t *testing.T)   { storetest.Run(t, sessionsOf(openSQLite)) }
func TestSessionsPostgresKeepTheContract(t *testing.T) { storetest.Run(t, sessionsOf(openPostgres)) }

func TestSessionsAreOutsideBackupsAndTenantPurge(t *testing.T) {
	for _, tb := range store.BackupTableNames() {
		if tb == "ui_sessions" {
			t.Fatal("ui_sessions is in the backup tables")
		}
	}
}
