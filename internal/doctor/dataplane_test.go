package doctor

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/abn/relay/internal/dataplane"
	"github.com/abn/relay/internal/protocol"
)

func TestAddSchemaCheckWindow(t *testing.T) {
	testCases := []struct {
		version      int64
		want         Status
		wantDetail   []string
		wantRemedy   []string
		rejectRemedy []string
	}{
		{
			version:      141,
			want:         StatusFail,
			wantDetail:   []string{"141", "below the supported schema generation 142"},
			wantRemedy:   []string{"never migrates", "schema 142", "system schema migration command", "Attached mode"},
			rejectRemedy: []string{"dbos migrate"},
		},
		{
			version:    142,
			want:       StatusPass,
			wantDetail: []string{"142", "supported schema generation"},
		},
		{
			version:      143,
			want:         StatusWarn,
			wantDetail:   []string{"143", "newer than the supported schema generation 142"},
			wantRemedy:   []string{"reads", "refuses Direct mutations", "Relay release"},
			rejectRemedy: []string{"Validate reads and mutations in staging"},
		},
	}
	for _, tc := range testCases {
		t.Run(strconv.FormatInt(tc.version, 10), func(t *testing.T) {
			report := &Report{}
			addSchemaCheck(report, resolvedApp{Name: "orders"}, tc.version, true)
			check := findCheck(t, report, "direct.schema[orders]")
			if check.Status != tc.want {
				t.Errorf("version %d status = %s, want %s (detail: %s)", tc.version, check.Status, tc.want, check.Detail)
			}
			for _, want := range tc.wantDetail {
				if !strings.Contains(check.Detail, want) {
					t.Errorf("version %d detail = %q, want it to contain %q", tc.version, check.Detail, want)
				}
			}
			for _, want := range tc.wantRemedy {
				if !strings.Contains(check.Remedy, want) {
					t.Errorf("version %d remedy = %q, want it to contain %q", tc.version, check.Remedy, want)
				}
			}
			for _, reject := range tc.rejectRemedy {
				if strings.Contains(check.Remedy, reject) {
					t.Errorf("version %d remedy = %q, must not contain %q", tc.version, check.Remedy, reject)
				}
			}
		})
	}
}

func TestAddSchemaConnectFailureBelowFloor(t *testing.T) {
	report := &Report{}
	err := errors.New("failed to create dbos client: system database orders is at schema version 141, but this version of DBOS requires 142")
	if !addSchemaConnectFailure(report, resolvedApp{Name: "orders"}, err) {
		t.Fatal("expected the schema error to be recognised")
	}
	check := findCheck(t, report, "direct.schema[orders]")
	if check.Status != StatusFail {
		t.Errorf("status = %s, want FAIL", check.Status)
	}
	for _, want := range []string{"141", "142", "below"} {
		if !strings.Contains(check.Detail, want) {
			t.Errorf("detail = %q, want it to contain %q", check.Detail, want)
		}
	}
	for _, want := range []string{"never migrates", "schema 142", "system schema migration command"} {
		if !strings.Contains(check.Remedy, want) {
			t.Errorf("remedy = %q, want it to contain %q", check.Remedy, want)
		}
	}
	if strings.Contains(check.Remedy, "dbos migrate") {
		t.Errorf("remedy = %q names a command that is not universal across supported SDKs", check.Remedy)
	}
	if read := findCheck(t, report, "data-plane.read[orders]"); read.Status != StatusSkip {
		t.Errorf("read status = %s, want SKIP after a connect failure", read.Status)
	}
}

func TestAddSchemaConnectFailureUnparseable(t *testing.T) {
	report := &Report{}
	if addSchemaConnectFailure(report, resolvedApp{Name: "orders"}, errors.New("connection refused")) {
		t.Fatal("expected a non-schema error not to be recognised")
	}
	if len(report.Checks) != 0 {
		t.Fatalf("unexpected checks for a non-schema error: %+v", report.Checks)
	}
}

func TestAddShardingConnectFailure(t *testing.T) {
	report := &Report{}
	// The SDK does not export the sharded-schema sentinel, so its message is
	// the only public signal. This is the v1.11.0 wording.
	err := errors.New("failed to create dbos client: sharded system schema: the DBOS system schema dbos is sharded. Enable sharding to use it: set Sharding in dbos.Config or dbos.ClientConfig")
	if !addShardingConnectFailure(report, resolvedApp{Name: "orders"}, err) {
		t.Fatal("expected the sharded schema error to be recognised")
	}
	check := findCheck(t, report, "data-plane.sharding[orders]")
	if check.Status != StatusFail {
		t.Errorf("status = %s, want FAIL", check.Status)
	}
	for _, want := range []string{"sharded", "not supported"} {
		if !strings.Contains(check.Detail, want) {
			t.Errorf("detail = %q, want it to contain %q", check.Detail, want)
		}
	}
	if !strings.Contains(check.Detail, "PostgreSQL") {
		t.Errorf("detail = %q, want it to name the PostgreSQL path", check.Detail)
	}
	for _, want := range []string{"unsharded", "Attached"} {
		if !strings.Contains(check.Remedy, want) {
			t.Errorf("remedy = %q, want it to contain %q", check.Remedy, want)
		}
	}

	if addShardingConnectFailure(report, resolvedApp{Name: "orders"}, errors.New("connection refused")) {
		t.Fatal("expected a non-sharding error not to be recognised")
	}
}

// shardedResultClient stands in for a connected client whose next public
// result carries a shard key. It never contacts a database.
type shardedResultClient struct {
	err error
}

func (c *shardedResultClient) Dispatch(context.Context, protocol.Message) (protocol.Message, error) {
	return nil, c.err
}

func (c *shardedResultClient) GetEvent(context.Context, string, string) (dataplane.WorkflowEvent, error) {
	return dataplane.WorkflowEvent{}, c.err
}

func (c *shardedResultClient) Enqueue(context.Context, dataplane.EnqueueWorkflowInput) (dataplane.EnqueueWorkflowResult, error) {
	return dataplane.EnqueueWorkflowResult{}, c.err
}

func (c *shardedResultClient) Send(context.Context, dataplane.SendWorkflowMessageInput) error {
	return c.err
}

func (c *shardedResultClient) SetWorkflowAttributes(context.Context, dataplane.SetWorkflowAttributesInput) error {
	return c.err
}

func (c *shardedResultClient) RewindWorkflows(context.Context, dataplane.RewindWorkflowsInput) error {
	return c.err
}

func (c *shardedResultClient) Recover(context.Context, []string, string) ([]string, error) {
	return nil, c.err
}

func (c *shardedResultClient) HasPendingWorkflows(context.Context, string, string) (bool, error) {
	return false, c.err
}

func (c *shardedResultClient) Close() error { return nil }

// TestShardedResultMapping proves a sharded result returned after connecting
// is reported as a sharding failure, not as a database permission problem.
func TestShardedResultMapping(t *testing.T) {
	client := &shardedResultClient{err: dataplane.ErrUnsupportedSharding}

	t.Run("read", func(t *testing.T) {
		report := &Report{}
		addReadCheck(context.Background(), report, resolvedApp{Name: "orders"}, client)
		findCheck(t, report, "data-plane.sharding[orders]")
		read := findCheck(t, report, "data-plane.read[orders]")
		if read.Status != StatusSkip {
			t.Errorf("read status = %s, want SKIP", read.Status)
		}
		if strings.Contains(read.Remedy, "Grant the database role") {
			t.Errorf("read remedy = %q, must not suggest a permission fix", read.Remedy)
		}
	})

	t.Run("schedule", func(t *testing.T) {
		report := &Report{}
		addScheduleCheck(context.Background(), report, resolvedApp{Name: "orders"}, client)
		findCheck(t, report, "data-plane.sharding[orders]")
		schedules := findCheck(t, report, "schedules[orders]")
		if schedules.Status != StatusSkip {
			t.Errorf("schedule status = %s, want SKIP", schedules.Status)
		}
		if strings.Contains(schedules.Remedy, "Grant the database role") {
			t.Errorf("schedule remedy = %q, must not suggest a permission fix", schedules.Remedy)
		}
	})

	t.Run("one sharding check for read and schedule", func(t *testing.T) {
		report := &Report{}
		addReadCheck(context.Background(), report, resolvedApp{Name: "orders"}, client)
		addScheduleCheck(context.Background(), report, resolvedApp{Name: "orders"}, client)
		count := 0
		for _, check := range report.Checks {
			if check.ID == "data-plane.sharding[orders]" {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("sharding checks = %d, want 1: %+v", count, report.Checks)
		}
	})
}

func TestAddArchiveExternalCheck(t *testing.T) {
	t.Run("default refusal", func(t *testing.T) {
		report := &Report{}
		addArchiveExternalCheck(report, resolvedApp{Name: "orders"})
		check := findCheck(t, report, "data-plane.archive-external[orders]")
		if check.Status != StatusSkip {
			t.Errorf("status = %s, want SKIP", check.Status)
		}
		if !strings.Contains(check.Detail, "refused by default") {
			t.Errorf("detail = %q, want the default refusal", check.Detail)
		}
		if !strings.Contains(check.Remedy, "application's tooling") {
			t.Errorf("remedy = %q, want external cleanup with app tooling", check.Remedy)
		}
		if strings.Contains(check.Remedy, "garbage collection") {
			t.Errorf("remedy = %q, must not claim the SDK garbage-collects external objects", check.Remedy)
		}
	})

	t.Run("opt-in is a warning", func(t *testing.T) {
		report := &Report{}
		addArchiveExternalCheck(report, resolvedApp{Name: "orders", AllowUnverifiedDelete: true})
		check := findCheck(t, report, "data-plane.archive-external[orders]")
		if check.Status != StatusWarn {
			t.Errorf("status = %s, want WARN", check.Status)
		}
		if !strings.Contains(check.Detail, "allow_unverified_delete is enabled") {
			t.Errorf("detail = %q, want the opt-in warning", check.Detail)
		}
	})
}

func TestAddSchemaCheckUnknownVersionWarns(t *testing.T) {
	report := &Report{}
	// The version remains unobserved.
	addSchemaCheck(report, resolvedApp{Name: "orders"}, 0, false)
	check := findCheck(t, report, "direct.schema[orders]")
	if check.Status != StatusWarn {
		t.Fatalf("status = %s, want WARN", check.Status)
	}
	if !strings.Contains(check.Detail, "did not report the exact version") {
		t.Errorf("detail = %q, want an honest version gap", check.Detail)
	}
}

func TestScheduleFindings(t *testing.T) {
	t.Run("clean", func(t *testing.T) {
		app := "orders"
		dup, foreign, unowned := scheduleFindings(app, []protocol.ScheduleOutput{
			{ScheduleName: "nightly", ApplicationName: &app},
		})
		if len(dup) != 0 || len(foreign) != 0 || unowned != 0 {
			t.Fatalf("unexpected findings: dup=%v foreign=%v unowned=%d", dup, foreign, unowned)
		}
	})

	t.Run("duplicates and ownership", func(t *testing.T) {
		orders := "orders"
		other := "billing"
		dup, foreign, unowned := scheduleFindings(orders, []protocol.ScheduleOutput{
			{ScheduleName: "nightly", ApplicationName: &orders},
			{ScheduleName: "nightly", ApplicationName: &orders},
			{ScheduleName: "monthly", ApplicationName: &other},
			{ScheduleName: "legacy"},
		})
		if len(dup) != 1 || dup[0] != "nightly" {
			t.Errorf("duplicates = %v, want [nightly]", dup)
		}
		if len(foreign) != 1 || foreign[0] != "monthly" {
			t.Errorf("foreign = %v, want [monthly]", foreign)
		}
		if unowned != 1 {
			t.Errorf("unowned = %d, want 1", unowned)
		}
	})
}

func TestParseSchemaError(t *testing.T) {
	err := errors.New("failed to create dbos client: system database orders is at schema version 141, but this version of DBOS requires 142")
	current, required, ok := parseSchemaError(err)
	if !ok || current != 141 || required != 142 {
		t.Fatalf("parseSchemaError = (%d, %d, %t), want (141, 142, true)", current, required, ok)
	}
	if _, _, ok := parseSchemaError(errors.New("connection refused")); ok {
		t.Fatal("expected a non-schema error not to parse")
	}
}

func TestSanitizeError(t *testing.T) {
	err := errors.New(`failed to connect to postgres://relay:super-secret-password@db.internal:5432/orders?password=also-secret: connection refused`)
	got := SanitizeError(err)
	if strings.Contains(got, "super-secret-password") || strings.Contains(got, "also-secret") {
		t.Fatalf("sanitized error still contains a secret: %s", got)
	}
	if !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("sanitized error = %q, want a redaction marker", got)
	}
}
