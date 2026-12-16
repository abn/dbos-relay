package dataplane

import (
	"context"
	"log/slog"
	"sync"
)

// DirectSchemaFloor is the oldest schema version the Direct client accepts.
const DirectSchemaFloor = 123

// DirectSchemaCeiling is the newest schema version Relay has tested for
// Direct mutations. Schemas above this generation are tolerated for reads
// but fail closed for writes until the window is expanded.
const DirectSchemaCeiling = 125

// SchemaCapture records the system database schema version the SDK client logs
// after verifying an application system database. It is a shared handler so
// both the dataplane client and the doctor can read the same values without
// duplicating the slog.Handler logic.
//
// Provenance: dbos-inc/dbos-transact-golang v1.7.0,
// dbos/internal/sysdb/system_database.go:725 and
// dbos/internal/sysdb/sqlite_migrations.go:288. The client has no exported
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
