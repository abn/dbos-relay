package doctor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/abn/relay/internal/dataplane"
	"github.com/abn/relay/internal/declarative"
	"github.com/abn/relay/internal/protocol"
	"github.com/abn/relay/internal/store"
)

type resolvedApp struct {
	Name                  string
	URL                   string
	Mode                  dataplane.Mode
	Integration           dataplane.Integration
	StatementTimeout      time.Duration
	MaxConnections        int
	AllowUnverifiedDelete bool
}

func runManifestChecks(ctx context.Context, report *Report, manifest *declarative.Config, loadErr error, s *store.Store) []resolvedApp {
	if loadErr != nil {
		report.Add(
			"manifest.load",
			StatusFail,
			"could not load the declarative manifest: "+SanitizeError(loadErr),
			"Fix the manifest path or YAML, then rerun doctor.",
		)
		return nil
	}
	if manifest == nil {
		report.Add(
			"manifest.load",
			StatusSkip,
			"no declarative manifest supplied.",
			"Set --file or RELAY_CONFIG to check data-plane and probe configuration.",
		)
		report.Add("data-plane.config", StatusSkip, "no manifest supplied.", "")
		return nil
	}

	report.Add(
		"manifest.load",
		StatusPass,
		fmt.Sprintf("loaded a manifest with %d application(s) and %d data-plane entry(s).", len(manifest.Applications), len(manifest.DataPlanes)),
		"",
	)

	declared := make(map[string]bool, len(manifest.Applications))
	for _, app := range manifest.Applications {
		declared[app.Name] = true
	}

	inControlPlane, queryErr := controlPlaneApplicationNames(ctx, s)
	canVerifyRegistration := queryErr == nil
	if queryErr != nil {
		report.Add(
			"manifest.registration",
			StatusWarn,
			"could not verify application registration in the control plane: "+SanitizeError(queryErr),
			"Fix the control-plane connection, then rerun doctor.",
		)
	}

	if len(manifest.DataPlanes) == 0 {
		report.Add("data-plane.config", StatusSkip, "the manifest has no data_plane entries.", "")
		return nil
	}

	var resolved []resolvedApp
	for _, name := range sortedKeys(manifest.DataPlanes) {
		dp := manifest.DataPlanes[name]
		integration := dataplane.Integration(dp.Integration)
		if integration == "" {
			integration = dataplane.IntegrationHybrid
		}
		mode := dataplane.Mode(dp.Mode)
		if mode == "" {
			mode = dataplane.ModeRead
		}

		addRegistrationCheck(report, name, declared[name], inControlPlane[name], canVerifyRegistration)

		checkID := "data-plane.manifest[" + name + "]"
		if integration == dataplane.IntegrationAttached {
			if dp.ConnectionURL != "" || dp.ConnectionStringFrom != nil {
				report.Add(
					checkID,
					StatusWarn,
					fmt.Sprintf("application %q uses Attached mode, so the configured database connection is ignored.", name),
					"Remove the data_plane connection or switch integration to hybrid or direct.",
				)
			} else {
				report.Add(checkID, StatusPass, fmt.Sprintf("application %q uses Attached mode and needs no database connection.", name), "")
			}
			continue
		}

		url, err := dp.ResolveConnectionURL()
		if err != nil {
			report.Add(
				checkID,
				StatusFail,
				"could not resolve the application database connection: "+SanitizeError(err),
				"Set the configured environment variable or secret file, then rerun doctor.",
			)
			continue
		}
		if strings.TrimSpace(url) == "" {
			report.Add(checkID, StatusFail, "the application database connection resolved to an empty value.", "Set a non-empty database URL.")
			continue
		}
		report.Add(
			checkID,
			StatusPass,
			fmt.Sprintf("application %q resolves a database connection (integration=%s, mode=%s).", name, integration, mode),
			"",
		)
		resolved = append(resolved, resolvedApp{
			Name:                  name,
			URL:                   url,
			Mode:                  mode,
			Integration:           integration,
			StatementTimeout:      time.Duration(dp.StatementTimeoutSecs) * time.Second,
			MaxConnections:        dp.MaxConnections,
			AllowUnverifiedDelete: dp.AllowUnverifiedDelete,
		})
	}
	return resolved
}

func addRegistrationCheck(report *Report, appName string, declared, inControlPlane, canVerify bool) {
	checkID := "data-plane.registration[" + appName + "]"
	if !canVerify {
		report.Add(checkID, StatusSkip, "control-plane registration could not be verified.", "")
		return
	}
	switch {
	case declared && inControlPlane:
		report.Add(checkID, StatusPass, fmt.Sprintf("application %q is declared and present in the control plane.", appName), "")
	case declared:
		report.Add(
			checkID,
			StatusWarn,
			fmt.Sprintf("application %q is declared in the manifest but not yet in the control plane.", appName),
			"Run 'relay apply -f <manifest>' before starting Relay.",
		)
	case inControlPlane:
		report.Add(checkID, StatusPass, fmt.Sprintf("application %q exists in the control plane and is not managed by the manifest.", appName), "")
	default:
		report.Add(
			checkID,
			StatusFail,
			fmt.Sprintf("application %q is neither declared in the manifest nor present in the control plane.", appName),
			"Add the application to the manifest and run 'relay apply', or correct the data_plane key.",
		)
	}
}

func controlPlaneApplicationNames(ctx context.Context, s *store.Store) (map[string]bool, error) {
	names := make(map[string]bool)
	if s == nil {
		return names, fmt.Errorf("control-plane database is not available")
	}
	apps, err := s.Queries().ListAllApplications(ctx)
	if err != nil {
		return names, err
	}
	for _, app := range apps {
		names[app.Name] = true
	}
	return names, nil
}

func runDataPlaneChecks(ctx context.Context, report *Report, apps []resolvedApp, opts Options) {
	if len(apps) == 0 {
		report.Add("data-plane.connectivity", StatusSkip, "no non-Attached data-plane entries to check.", "")
		return
	}
	for _, app := range apps {
		checkDataPlane(ctx, report, app, opts)
		if app.Integration == dataplane.IntegrationDirect {
			report.Add(
				"rollback.application["+app.Name+"]",
				StatusSkip,
				"Relay cannot verify an application database snapshot or the prior control plane.",
				"Take an application system database snapshot and record the prior control plane before a Direct cutover.",
			)
		}
	}
}

func checkDataPlane(ctx context.Context, report *Report, app resolvedApp, opts Options) {
	statementTimeout := app.StatementTimeout
	if statementTimeout <= 0 {
		statementTimeout = opts.Timeout
	}
	maxConnections := app.MaxConnections
	if maxConnections <= 0 {
		maxConnections = 2
	}

	cfg := dataplane.AppConfig{
		ApplicationName:       app.Name,
		DatabaseURL:           app.URL,
		Mode:                  app.Mode,
		Integration:           app.Integration,
		MaxConnections:        maxConnections,
		StatementTimeout:      statementTimeout,
		AllowUnverifiedDelete: app.AllowUnverifiedDelete,
		Logger:                slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	client, err := dataplane.NewSDKClientWithContext(ctx, cfg)
	if err != nil {
		report.Add(
			"data-plane.connectivity["+app.Name+"]",
			StatusFail,
			"the SDK client rejected the application system database: "+SanitizeError(err),
			"Check the connection URL, network path, database role, and schema generation.",
		)
		if !addSchemaConnectFailure(report, app, err) {
			addShardingConnectFailure(report, app, err)
			report.Add("direct.schema["+app.Name+"]", StatusSkip, "the client could not connect.", "")
			report.Add("data-plane.read["+app.Name+"]", StatusSkip, "the client could not connect.", "")
		}
		report.Add("data-plane.write["+app.Name+"]", StatusSkip, "the client could not connect.", "")
		report.Add("schedules["+app.Name+"]", StatusSkip, "the client could not connect.", "")
		return
	}
	defer func() {
		if err := client.Close(); err != nil {
			report.Add("data-plane.close["+app.Name+"]", StatusWarn, "closing the SDK client failed: "+SanitizeError(err), "")
		}
	}()

	report.Add(
		"data-plane.connectivity["+app.Name+"]",
		StatusPass,
		fmt.Sprintf("connected with integration=%s and mode=%s.", app.Integration, app.Mode),
		"",
	)
	version, seen := clientSchemaVersion(client)
	addSchemaCheck(report, app, version, seen)
	addReadCheck(ctx, report, app, client)
	addDataPlaneWriteCheck(report, app)
	addScheduleCheck(ctx, report, app, client)
	addArchiveExternalCheck(report, app)
}

type schemaVersionReporter interface {
	SchemaVersion() (int64, bool)
}

// clientSchemaVersion reads the schema version the SDK client captured when it
// connected. Clients that do not expose a version report it as unobserved.
func clientSchemaVersion(client dataplane.Client) (int64, bool) {
	reporter, ok := client.(schemaVersionReporter)
	if !ok {
		return 0, false
	}
	return reporter.SchemaVersion()
}

func addSchemaCheck(report *Report, app resolvedApp, version int64, seen bool) {
	if !seen {
		report.Add(
			"direct.schema["+app.Name+"]",
			StatusWarn,
			"the client verified the schema floor but did not report the exact version.",
			fmt.Sprintf("Confirm the application system database is at the supported schema generation %s before production.", dataplane.SchemaWindow()),
		)
		return
	}

	switch {
	case version < dataplane.DirectSchemaFloor:
		report.Add(
			"direct.schema["+app.Name+"]",
			StatusFail,
			fmt.Sprintf("schema version %d is below the supported schema generation %s.", version, dataplane.SchemaWindow()),
			belowSchemaRemedy(),
		)
	case version > dataplane.DirectSchemaCeiling:
		report.Add(
			"direct.schema["+app.Name+"]",
			StatusWarn,
			fmt.Sprintf("schema version %d is newer than the supported schema generation %s.", version, dataplane.SchemaWindow()),
			newerSchemaRemedy(),
		)
	default:
		report.Add(
			"direct.schema["+app.Name+"]",
			StatusPass,
			fmt.Sprintf("schema version %d is the supported schema generation %s.", version, dataplane.SchemaWindow()),
			"",
		)
	}
}

// belowSchemaRemedy is the guidance shown when an application database is
// older than the schema this Relay release supports. It never names a
// language-specific command: supported SDKs expose different ones, and Relay
// never migrates the application database itself.
func belowSchemaRemedy() string {
	return fmt.Sprintf(
		"Relay verifies the schema and never migrates it. Migrate the application system database to schema %s with its DBOS SDK's system schema migration command, or use Attached mode where available.",
		dataplane.SchemaWindow(),
	)
}

// newerSchemaRemedy is the guidance shown when the SDK accepted a schema
// newer than this Relay release supports. Reads stay available; Direct
// mutations are refused by the data-plane guard regardless of environment.
func newerSchemaRemedy() string {
	return fmt.Sprintf(
		"The SDK client tolerates newer schemas for reads, but this Relay release refuses Direct mutations on schema generations newer than %s. Mutation support requires a Relay release that supports the newer schema generation.",
		dataplane.SchemaWindow(),
	)
}

// addSchemaConnectFailure records schema diagnostics for a client that could
// not connect, and reports whether the failure carried a parseable schema
// version error.
func addSchemaConnectFailure(report *Report, app resolvedApp, connectErr error) bool {
	current, required, ok := parseSchemaError(connectErr)
	if !ok {
		return false
	}
	report.Add(
		"direct.schema["+app.Name+"]",
		StatusFail,
		fmt.Sprintf("schema version %d is below the %d required by the Direct client.", current, required),
		belowSchemaRemedy(),
	)
	report.Add("data-plane.read["+app.Name+"]", StatusSkip, "the client could not connect.", "")
	return true
}

// shardedSchemaPattern matches the SDK's refusal of a shard-keyed system
// schema when sharding is not enabled. Provenance:
// dbos-inc/dbos-transact-golang v1.11.0, dbos/internal/sysdb/sharding.go:57
// (shardedSchemaError). The sentinel is not exported, so the message is the
// only public signal.
var shardedSchemaPattern = regexp.MustCompile(`(?i)sharded system schema|system schema .* is sharded`)

// addShardingConnectFailure records a sharded-schema diagnostic for a client
// that could not connect, and reports whether the failure was a sharding
// refusal. Relay never enables the SDK's sharding mode, so this is a
// configuration error rather than a transient connection failure.
func addShardingConnectFailure(report *Report, app resolvedApp, connectErr error) bool {
	if connectErr == nil || !shardedSchemaPattern.MatchString(connectErr.Error()) {
		return false
	}
	report.Add(
		"data-plane.sharding["+app.Name+"]",
		StatusFail,
		"the PostgreSQL application system schema is sharded, which is not supported: Relay never enables the SDK's sharding mode.",
		"Point Relay at an unsharded DBOS system database, or use Attached mode with a Conductor-capable SDK.",
	)
	return true
}

// addShardingResultCheck records a sharded result returned after the client
// connected, once per application: the read and schedule checks can both hit
// the poisoned client. Relay never enables sharding, so the row cannot be
// mapped to a tenant.
func addShardingResultCheck(report *Report, app resolvedApp) {
	id := "data-plane.sharding[" + app.Name + "]"
	for _, check := range report.Checks {
		if check.ID == id {
			return
		}
	}
	report.Add(
		id,
		StatusFail,
		"the public client returned a sharded result, which Relay does not support.",
		"Use an unsharded system database or Attached mode; Relay never guesses a shard key.",
	)
}

func addReadCheck(ctx context.Context, report *Report, app resolvedApp, client dataplane.Client) {
	limit := 1
	resp, err := client.Dispatch(ctx, &protocol.ListWorkflowsRequest{
		Envelope: protocol.Envelope{
			Type:      protocol.MessageTypeListWorkflows,
			RequestID: "doctor-read",
		},
		Body: protocol.ListWorkflowsRequestBody{
			ApplicationName: protocol.StringOrList{app.Name},
			Limit:           &limit,
		},
	})
	if err != nil {
		if errors.Is(err, dataplane.ErrUnsupportedSharding) {
			addShardingResultCheck(report, app)
			report.Add("data-plane.read["+app.Name+"]", StatusSkip, "sharded results are not supported.", "")
			return
		}
		report.Add(
			"data-plane.read["+app.Name+"]",
			StatusFail,
			"a read query failed: "+SanitizeError(err),
			"Grant the database role read access to the application system tables.",
		)
		return
	}
	if _, ok := resp.(*protocol.ListWorkflowsResponse); !ok {
		report.Add(
			"data-plane.read["+app.Name+"]",
			StatusFail,
			"the SDK client returned an unexpected response type.",
			"Check the Relay data-plane implementation against the pinned SDK client.",
		)
		return
	}
	report.Add("data-plane.read["+app.Name+"]", StatusPass, "a bounded workflow read succeeded.", "")
}

func addDataPlaneWriteCheck(report *Report, app resolvedApp) {
	switch app.Mode {
	case dataplane.ModeRead:
		report.Add(
			"data-plane.write["+app.Name+"]",
			StatusPass,
			"read-only mode is configured, so write access is not required.",
			"",
		)
	case dataplane.ModeReadWrite:
		report.Add(
			"data-plane.write["+app.Name+"]",
			StatusSkip,
			"Relay has no non-destructive write probe for an application system database.",
			"Verify read-write mode with one safe mutation in staging before production.",
		)
	default:
		report.Add(
			"data-plane.write["+app.Name+"]",
			StatusFail,
			fmt.Sprintf("unknown data-plane mode %q.", app.Mode),
			"Use 'read' or 'read-write' in the manifest.",
		)
	}
}

// addArchiveExternalCheck records the archive/external boundary that the
// public client cannot verify. Relay fails closed: explicit delete and
// row-deleting retention are refused by default and require the
// allow_unverified_delete opt-in. The v1.11 delete does not touch external
// objects or stores, so their cleanup stays with the application's tooling.
func addArchiveExternalCheck(report *Report, app resolvedApp) {
	id := "data-plane.archive-external[" + app.Name + "]"
	remedy := "Verify that the application has no archive_pending rows or external objects, and clean external objects with the application's tooling before deleting history."
	if app.AllowUnverifiedDelete {
		report.Add(
			id,
			StatusWarn,
			"allow_unverified_delete is enabled: archive and external-object state still cannot be inspected through the MIT Go client.",
			remedy,
		)
		return
	}
	report.Add(
		id,
		StatusSkip,
		"archive and external-object state cannot be inspected through the MIT Go client, so Direct delete and row-deleting retention are refused by default.",
		remedy,
	)
}

func addScheduleCheck(ctx context.Context, report *Report, app resolvedApp, client dataplane.Client) {
	loadContext := false
	resp, err := client.Dispatch(ctx, &protocol.ListSchedulesRequest{
		Envelope: protocol.Envelope{
			Type:      protocol.MessageTypeListSchedules,
			RequestID: "doctor-schedules",
		},
		Body: protocol.ListSchedulesRequestBody{
			ApplicationName: protocol.StringOrList{app.Name},
			LoadContext:     &loadContext,
		},
	})
	if err != nil {
		if errors.Is(err, dataplane.ErrUnsupportedSharding) {
			addShardingResultCheck(report, app)
			report.Add("schedules["+app.Name+"]", StatusSkip, "sharded results are not supported.", "")
			return
		}
		report.Add(
			"schedules["+app.Name+"]",
			StatusFail,
			"listing schedules failed: "+SanitizeError(err),
			"Grant the database role read access to the schedule tables.",
		)
		return
	}
	schedules, ok := resp.(*protocol.ListSchedulesResponse)
	if !ok {
		report.Add(
			"schedules["+app.Name+"]",
			StatusFail,
			"the SDK client returned an unexpected schedule response type.",
			"Check the Relay data-plane implementation against the pinned SDK client.",
		)
		return
	}

	duplicates, foreign, unowned := scheduleFindings(app.Name, schedules.Output)
	var details []string
	if len(duplicates) > 0 {
		details = append(details, "duplicate schedule names: "+strings.Join(duplicates, ", "))
	}
	if len(foreign) > 0 {
		details = append(details, "schedules owned by another application: "+strings.Join(foreign, ", "))
	}
	if unowned > 0 {
		details = append(details, fmt.Sprintf("%d schedule row(s) have no recorded application owner", unowned))
	}

	switch {
	case len(duplicates) > 0:
		report.Add(
			"schedules["+app.Name+"]",
			StatusFail,
			"found "+strings.Join(details, "; ")+".",
			"Remove duplicate schedule rows before Direct mode uses this application; schedule names must be unique.",
		)
	case len(details) > 0:
		report.Add(
			"schedules["+app.Name+"]",
			StatusWarn,
			"found "+strings.Join(details, "; ")+".",
			"Confirm the application name matches the DBOS app_name and review legacy schedule ownership.",
		)
	default:
		report.Add(
			"schedules["+app.Name+"]",
			StatusPass,
			fmt.Sprintf("%d schedule(s) have unique names and the expected application owner.", len(schedules.Output)),
			"",
		)
	}
}

// scheduleFindings reports duplicate names, schedules owned by another
// application, and rows with no owner. It is a pure function so the ownership
// rules can be tested without an application database.
func scheduleFindings(appName string, schedules []protocol.ScheduleOutput) (duplicates, foreign []string, unowned int) {
	counts := make(map[string]int)
	for _, schedule := range schedules {
		counts[schedule.ScheduleName]++
		if schedule.ApplicationName == nil || *schedule.ApplicationName == "" {
			unowned++
			continue
		}
		if *schedule.ApplicationName != appName {
			foreign = append(foreign, schedule.ScheduleName)
		}
	}
	for name, count := range counts {
		if count > 1 {
			duplicates = append(duplicates, name)
		}
	}
	sort.Strings(duplicates)
	sort.Strings(foreign)
	return duplicates, foreign, unowned
}

var schemaErrorPattern = regexp.MustCompile(`(?i)is at schema version (\d+), but this version of DBOS requires (\d+)`)

func parseSchemaError(err error) (current, required int64, ok bool) {
	if err == nil {
		return 0, 0, false
	}
	match := schemaErrorPattern.FindStringSubmatch(err.Error())
	if match == nil {
		return 0, 0, false
	}
	current, err1 := strconv.ParseInt(match[1], 10, 64)
	required, err2 := strconv.ParseInt(match[2], 10, 64)
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return current, required, true
}
