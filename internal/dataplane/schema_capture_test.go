package dataplane

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
)

func TestSchemaCapture_ParsesSDKRecord(t *testing.T) {
	capture := NewSchemaCapture()

	// Use the capture as the logger's handler so it receives all records.
	logger := slog.New(capture)

	// Simulate the SDK's schema verification log record.
	logger.Info("System database schema version satisfies the required version",
		slog.Int64("current_version", 125),
		slog.Int64("required_version", 123),
	)

	version, seen := capture.Version()
	if !seen {
		t.Fatal("expected schema version to be seen")
	}
	if version != 125 {
		t.Errorf("version = %d, want 125", version)
	}
}

func TestSchemaCapture_IgnoresOtherRecords(t *testing.T) {
	capture := NewSchemaCapture()

	logger := slog.New(capture)

	logger.Info("some other message")

	_, seen := capture.Version()
	if seen {
		t.Fatal("expected schema version not to be seen for unrelated log")
	}
}

func TestSchemaCapture_MultipleVersions(t *testing.T) {
	capture := NewSchemaCapture()

	logger := slog.New(capture)

	// First record
	logger.Info("System database schema version satisfies the required version",
		slog.Int64("current_version", 123),
		slog.Int64("required_version", 123),
	)

	v1, seen1 := capture.Version()
	if !seen1 || v1 != 123 {
		t.Fatalf("first capture: version=%d seen=%v", v1, seen1)
	}

	// Second record (simulates a second client creation)
	logger.Info("System database schema version satisfies the required version",
		slog.Int64("current_version", 124),
		slog.Int64("required_version", 123),
	)

	v2, seen2 := capture.Version()
	if !seen2 || v2 != 124 {
		t.Fatalf("second capture: version=%d seen=%v", v2, seen2)
	}
}

func TestSchemaCapture_Enabled(t *testing.T) {
	capture := NewSchemaCapture()
	if !capture.Enabled(context.Background(), slog.LevelInfo) {
		t.Error("expected capture to be enabled")
	}
}

func TestSchemaCapture_WithAttrs(t *testing.T) {
	capture := NewSchemaCapture()
	attrs := capture.WithAttrs([]slog.Attr{slog.String("key", "val")})
	if attrs != capture {
		t.Error("WithAttrs should return the same capture")
	}
}

func TestSchemaCapture_WithGroup(t *testing.T) {
	capture := NewSchemaCapture()
	grouped := capture.WithGroup("group")
	if grouped != capture {
		t.Error("WithGroup should return the same capture")
	}
}

// TestSchemaCapture_MultiHandlerWithWarnLogger proves that the multiHandler
// forwards Debug records to the capture while gating them from a real
// Warn-level handler. This is the path the SDK takes: schema verification is
// logged at Debug level, and operators often run with Warn or Error.
func TestSchemaCapture_MultiHandlerWithWarnLogger(t *testing.T) {
	capture := NewSchemaCapture()
	var buf bytes.Buffer
	warn := slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})
	logger := slog.New(&multiHandler{first: capture, second: warn})

	// Feed the SDK's Debug-level schema record through the logger so Enabled
	// and Handle are both exercised.
	logger.Debug("System database schema version satisfies the required version",
		slog.Int64("current_version", 125),
		slog.Int64("required_version", 123),
	)

	v, seen := capture.Version()
	if !seen || v != 125 {
		t.Errorf("capture: version=%d seen=%v, want 125 true", v, seen)
	}
	if buf.Len() != 0 {
		t.Errorf("Warn logger received Debug record: %q", buf.String())
	}

	// The same handler must still forward records at or above Warn.
	logger.Warn("warn message")
	if !strings.Contains(buf.String(), "warn message") {
		t.Errorf("Warn logger did not receive Warn record: %q", buf.String())
	}
}

// TestSchemaCapture_MultiHandlerWithInfoLogger proves that Debug schema
// records are captured without reaching an Info-level handler while Info
// records are forwarded normally.
func TestSchemaCapture_MultiHandlerWithInfoLogger(t *testing.T) {
	capture := NewSchemaCapture()
	var buf bytes.Buffer
	info := slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo})
	logger := slog.New(&multiHandler{first: capture, second: info})

	logger.Debug("System database schema version satisfies the required version",
		slog.Int64("current_version", 125),
		slog.Int64("required_version", 123),
	)
	v, seen := capture.Version()
	if !seen || v != 125 {
		t.Errorf("capture: version=%d seen=%v, want 125 true", v, seen)
	}
	if strings.Contains(buf.String(), "System database schema version") {
		t.Errorf("Info logger received Debug schema record: %q", buf.String())
	}

	// Capture ignores non-schema records, and Info is forwarded to the user
	// handler when its level accepts the record.
	logger.Info("some info message")
	if !strings.Contains(buf.String(), "some info message") {
		t.Errorf("Info logger did not receive Info record: %q", buf.String())
	}
}

// TestSchemaCapture_DefaultLoggerHandlerProvesInfoLevel verifies that the
// default logger handler (used when cfg.Logger is nil) is Info-level, so
// Debug records are filtered and Info records are forwarded.
func TestSchemaCapture_DefaultLoggerHandlerProvesInfoLevel(t *testing.T) {
	h := defaultLoggerHandler()

	if h.Enabled(context.Background(), slog.LevelDebug) {
		t.Error("default handler should reject Debug")
	}
	if !h.Enabled(context.Background(), slog.LevelInfo) {
		t.Error("default handler should accept Info")
	}
	if !h.Enabled(context.Background(), slog.LevelWarn) {
		t.Error("default handler should accept Warn")
	}
}
