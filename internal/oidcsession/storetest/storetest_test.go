package storetest_test

import (
	"testing"

	"github.com/szymonrychu/any-skills/internal/oidcsession"
	"github.com/szymonrychu/any-skills/internal/oidcsession/storetest"
)

func TestMemoryKeepsTheContract(t *testing.T) {
	storetest.Run(t, func(*testing.T) oidcsession.Store { return storetest.NewMemory() })
}
