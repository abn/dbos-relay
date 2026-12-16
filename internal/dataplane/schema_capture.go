package dataplane

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"sync"
)

// DirectSchemaVersion is the current DBOS system database schema generation
// Relay supports for Direct access. The pinned Go SDK client verifies this
// version at startup and refuses older databases, so a below-floor database
// never reaches Relay's own mutation guard.
const DirectSchemaVersion = 142

// DirectSchemaFloor is the oldest schema version the Direct client accepts.
const DirectSchemaFloor = DirectSchemaVersion

// DirectSchemaCeiling is the newest schema version Relay has tested for
// Direct mutations. Schemas above this generation are tolerated for reads
// but fail closed for writes until the window is expanded.
const DirectSchemaCeiling = DirectSchemaVersion

// SchemaWindow describes the supported schema range for diagnostics. A single
// supported generation renders as its version ("142"); a range renders as
// "floor-ceiling".
func SchemaWindow() string {
	if DirectSchemaFloor == DirectSchemaCeiling {
		return strconv.FormatInt(DirectSchemaFloor, 10)
	}
	return fmt.Sprintf("%d-%d", DirectSchemaFloor, DirectSchemaCeiling)
}

// SchemaCapture records the system database schema version the SDK client logs
// after verifying an application system database. It is a shared handler so
// both the dataplane client and the doctor can read the same values without
// duplicating the slog.Handler logic.
//
// Provenance: dbos-inc/dbos-transact-golang v1.11.0,
// dbos/internal/sysdb/system_database.go:884 and
// dbos/internal/sysdb/sqlite_migrations.go:372. The client has no exported
// schema version accessor, so this is the only non-SQL path.
type SchemaCapture struct {
	mu       sync.Mutex
	current  int64
	required int64
	seen     bool
}

// Enabled keeps the handler active for all log levels.
func (c *SchemaCapture) Enabled(context.Context, slog.Level) bool { return true }

// Handle extracts the schema version from the SDK's diagnostic record.
func (c *SchemaCapture) Handle(_ context.Context, record slog.Record) error {
	if record.Message != "System database schema version satisfies the required version" {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	record.Attrs(func(attr slog.Attr) bool {
		switch attr.Key {
		case "current_version":
			if attr.Value.Kind() == slog.KindInt64 {
				c.current = attr.Value.Int64()
				c.seen = true
			}
		case "required_version":
			if attr.Value.Kind() == slog.KindInt64 {
				c.required = attr.Value.Int64()
			}
		}
		return true
	})
	return nil
}

// WithAttrs returns the same capture so the logger can attach attributes.
func (c *SchemaCapture) WithAttrs([]slog.Attr) slog.Handler { return c }

// WithGroup returns the same capture for grouped attributes.
func (c *SchemaCapture) WithGroup(string) slog.Handler { return c }

// Version returns the captured schema version and whether it was observed.
func (c *SchemaCapture) Version() (int64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.current, c.seen
}

// NewSchemaCapture creates a capture ready to be passed as a slog.Handler.
func NewSchemaCapture() *SchemaCapture {
	return &SchemaCapture{}
}
