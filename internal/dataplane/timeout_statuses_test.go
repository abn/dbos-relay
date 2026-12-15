package dataplane

import (
	"testing"

	"github.com/dbos-inc/dbos-transact-golang/dbos"
)

// TestActiveTimeoutStatusesContainsRequiredStatuses asserts that
// activeTimeoutStatuses() includes PENDING, ENQUEUED, DELAYED, and
// SUSPENDED. Removing any one of these from the slice must cause this test
// to fail.
func TestActiveTimeoutStatusesContainsRequiredStatuses(t *testing.T) {
	statuses := activeTimeoutStatuses()
	needed := []dbos.WorkflowStatusType{
		dbos.WorkflowStatusPending,
		dbos.WorkflowStatusEnqueued,
		dbos.WorkflowStatusDelayed,
		dbos.WorkflowStatusType("SUSPENDED"),
	}
	for _, want := range needed {
		found := false
		for _, s := range statuses {
			if s == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("activeTimeoutStatuses() missing %q", want)
		}
	}
}
