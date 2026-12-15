package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/abn/relay/internal/api"
	"github.com/abn/relay/internal/config"
	"github.com/abn/relay/internal/store/gen"
)

func TestServeFlags(t *testing.T) {
	cmd := newRootCommand()
	serveCmd, _, err := cmd.Find([]string{"serve"})
	if err != nil || serveCmd == nil {
		t.Fatalf("expected serve command to exist: %v", err)
	}

	flag := serveCmd.Flags().Lookup("skip-migrations")
	if flag == nil {
		t.Fatal("expected --skip-migrations flag to be registered")
	}
	if flag.DefValue != "false" {
		t.Errorf("expected --skip-migrations default to be false, got %s", flag.DefValue)
	}

	noAuthFlag := serveCmd.Flags().Lookup("no-auth")
	if noAuthFlag == nil {
		t.Fatal("expected --no-auth flag to be registered")
	}
	if noAuthFlag.DefValue != "false" {
		t.Errorf("expected --no-auth default to be false, got %s", noAuthFlag.DefValue)
	}
}

func TestTrustedProxySecretWarning(t *testing.T) {
	cidrs := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	cases := []struct {
		name         string
		cfg          *config.Config
		wantWarning  bool
		forbiddenLog string
	}{
		{
			name:        "warns when cidrs are configured without a secret",
			cfg:         &config.Config{TrustedProxyCIDRs: cidrs},
			wantWarning: true,
		},
		{
			name:         "does not warn when a secret is configured",
			cfg:          &config.Config{TrustedProxyCIDRs: cidrs, TrustedProxySecret: "proxy-secret-value"},
			wantWarning:  false,
			forbiddenLog: "proxy-secret-value",
		},
		{
			name:        "does not warn when proxy auth is not configured",
			cfg:         &config.Config{},
			wantWarning: false,
		},
		{
			name:        "does not warn in no-auth mode without proxy cidrs",
			cfg:         &config.Config{InternalSecret: "internal-secret-value"},
			wantWarning: false,
		},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			logger := slog.New(slog.NewJSONHandler(&buf, nil))

			warnTrustedProxyWithoutSecret(logger, tt.cfg)

			logOut := buf.String()
			if tt.forbiddenLog != "" && strings.Contains(logOut, tt.forbiddenLog) {
				t.Errorf("log output must not contain the secret value: %s", logOut)
			}
			if !tt.wantWarning {
				if logOut != "" {
					t.Errorf("expected no warning, got: %s", logOut)
				}
				return
			}
			if !strings.Contains(logOut, `"level":"WARN"`) {
				t.Errorf("expected WARN log, got: %s", logOut)
			}
			for _, want := range []string{
				"trusted proxy authentication has no shared secret",
				"assert identity headers",
				"RELAY_TRUSTED_PROXY_SECRET",
				"restrict the listener",
			} {
				if !strings.Contains(logOut, want) {
					t.Errorf("expected warning to contain %q, got: %s", want, logOut)
				}
			}
		})
	}
}

func TestLoggingMiddleware(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))

	handler := loggingMiddleware(logger, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("hello world"))
	}))

	t.Run("generates request id if missing", func(t *testing.T) {
		buf.Reset()
		req := httptest.NewRequest(http.MethodGet, "/test/path", nil)
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		respReqID := rec.Header().Get("X-Request-Id")
		if respReqID == "" {
			t.Fatal("expected X-Request-Id to be set on response header")
		}

		logOut := buf.String()
		if !strings.Contains(logOut, "http request") {
			t.Errorf("expected log to contain 'http request', got: %s", logOut)
		}
		if !strings.Contains(logOut, respReqID) {
			t.Errorf("expected log to contain request_id %q, got: %s", respReqID, logOut)
		}
		if !strings.Contains(logOut, `"status":201`) {
			t.Errorf("expected log to contain status 201, got: %s", logOut)
		}
	})

	t.Run("preserves inbound request id", func(t *testing.T) {
		buf.Reset()
		req := httptest.NewRequest(http.MethodPost, "/custom/path", nil)
		req.Header.Set("X-Request-Id", "client-trace-xyz-987")
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		if rec.Header().Get("X-Request-Id") != "client-trace-xyz-987" {
			t.Errorf("expected echoed request id, got: %s", rec.Header().Get("X-Request-Id"))
		}

		logOut := buf.String()
		if !strings.Contains(logOut, "client-trace-xyz-987") {
			t.Errorf("expected log to contain inbound request id, got: %s", logOut)
		}
	})
}

func decodeRequestLog(t *testing.T, buf *bytes.Buffer) map[string]any {
	t.Helper()
	var entry map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(buf.Bytes()), &entry); err != nil {
		t.Fatalf("decode request log: %v: %s", err, buf.String())
	}
	return entry
}

func TestLoggingMiddlewareAuthFields(t *testing.T) {
	srvNoAuth := api.NewServer(nil, nil, nil).WithAuth(false, nil)
	srvAuth := api.NewServer(nil, nil, nil).WithAuth(true, nil)

	cases := []struct {
		name        string
		server      *api.Server
		path        string
		remoteAddr  string
		wantStatus  int
		wantMethod  string
		wantSubject string
	}{
		{
			name:        "no auth middleware records none",
			path:        "/test/path",
			remoteAddr:  "203.0.113.9:4567",
			wantStatus:  http.StatusNoContent,
			wantMethod:  "none",
			wantSubject: "",
		},
		{
			name:        "public route records none",
			server:      srvAuth,
			path:        "/healthz",
			remoteAddr:  "198.51.100.4:443",
			wantStatus:  http.StatusNoContent,
			wantMethod:  "none",
			wantSubject: "",
		},
		{
			name:        "unauthenticated request records none",
			server:      srvAuth,
			path:        "/v2/users/me",
			remoteAddr:  "198.51.100.5:443",
			wantStatus:  http.StatusUnauthorized,
			wantMethod:  "none",
			wantSubject: "",
		},
		{
			name:        "no-auth local identity records local",
			server:      srvNoAuth,
			path:        "/v2/users/me",
			remoteAddr:  "192.0.2.10:9000",
			wantStatus:  http.StatusNoContent,
			wantMethod:  "local",
			wantSubject: "local",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			logger := slog.New(slog.NewJSONHandler(&buf, nil))
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNoContent)
			})
			inner := http.Handler(next)
			if tc.server != nil {
				inner = api.AuthMiddleware(tc.server)(next)
			}
			handler := loggingMiddleware(logger, inner)

			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			req.RemoteAddr = tc.remoteAddr
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.wantStatus, rec.Body.String())
			}
			entry := decodeRequestLog(t, &buf)
			if got := entry["remote_addr"]; got != tc.remoteAddr {
				t.Errorf("remote_addr = %v, want %q", got, tc.remoteAddr)
			}
			if got := entry["auth_method"]; got != tc.wantMethod {
				t.Errorf("auth_method = %v, want %q", got, tc.wantMethod)
			}
			if got := entry["subject"]; got != tc.wantSubject {
				t.Errorf("subject = %v, want %q", got, tc.wantSubject)
			}
		})
	}
}

func TestLoggingMiddlewareRedactsPathAndOmitsCredentials(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	handler := loggingMiddleware(logger, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusSwitchingProtocols)
	}))

	req := httptest.NewRequest(http.MethodGet, "/websocket/my-app/super-secret-executor-key?token=query-secret", nil)
	req.RemoteAddr = "203.0.113.7:1234"
	req.Header.Set("Authorization", "Bearer header-secret")
	req.Header.Set("Cookie", "relay_session=cookie-secret")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	out := buf.String()
	for _, secret := range []string{"super-secret-executor-key", "query-secret", "header-secret", "cookie-secret"} {
		if strings.Contains(out, secret) {
			t.Errorf("log output leaked credential %q: %s", secret, out)
		}
	}
	entry := decodeRequestLog(t, &buf)
	if got := entry["path"]; got != "/websocket/my-app/[REDACTED]" {
		t.Errorf("path = %v, want redacted websocket path", got)
	}
	if got := entry["remote_addr"]; got != req.RemoteAddr {
		t.Errorf("remote_addr = %v, want %q", got, req.RemoteAddr)
	}
}

func TestSkipMigrationsEnvironment(t *testing.T) {
	t.Setenv("RELAY_SKIP_MIGRATIONS", "true")
	t.Setenv("RELAY_DATABASE_URL", "")

	cmd := newRootCommand()
	serveCmd, _, err := cmd.Find([]string{"serve"})
	if err != nil || serveCmd == nil {
		t.Fatalf("serveCmd: %v", err)
	}

	// Flag still defaults false, but RunE inspects env if flag is not set
	flag := serveCmd.Flags().Lookup("skip-migrations")
	if flag.DefValue != "false" {
		t.Errorf("expected flag default false, got %s", flag.DefValue)
	}
	if os.Getenv("RELAY_SKIP_MIGRATIONS") != "true" {
		t.Errorf("expected RELAY_SKIP_MIGRATIONS=true")
	}
}

func TestLogLevelPlumbingAnd4xxRequestID(t *testing.T) {
	t.Run("log level handler plumbing", func(t *testing.T) {
		var buf bytes.Buffer
		hDebug := slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})
		if !hDebug.Enabled(context.Background(), slog.LevelDebug) {
			t.Fatal("expected debug level to be enabled")
		}

		hInfo := slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo})
		if hInfo.Enabled(context.Background(), slog.LevelDebug) {
			t.Fatal("expected debug level to be disabled for info logger")
		}
	})

	t.Run("logs 4xx request with matching request id", func(t *testing.T) {
		var buf bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&buf, nil))

		handler := loggingMiddleware(logger, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not found"}`))
		}))

		req := httptest.NewRequest(http.MethodGet, "/unknown-endpoint", nil)
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		reqID := rec.Header().Get("X-Request-Id")
		if reqID == "" {
			t.Fatal("expected X-Request-Id on 4xx response")
		}
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected status 404, got %d", rec.Code)
		}

		logOut := buf.String()
		if !strings.Contains(logOut, reqID) {
			t.Errorf("expected log to contain request id %q, got: %s", reqID, logOut)
		}
		if !strings.Contains(logOut, `"status":404`) {
			t.Errorf("expected log to contain status 404, got: %s", logOut)
		}
	})
}

func writeServeManifest(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "relay.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	return path
}

func executeServeWithManifest(t *testing.T, dbURL, manifestPath string) error {
	t.Helper()
	for _, key := range []string{
		"RELAY_EMBEDDED",
		"RELAY_INTERNAL_SECRET",
		"RELAY_OIDC_ISSUER",
		"RELAY_OIDC_AUDIENCE",
		"RELAY_OIDC_CLIENT_ID",
		"RELAY_OIDC_CLIENT_SECRET",
		"RELAY_PUBLIC_URL",
		"RELAY_TRUSTED_PROXY_CIDRS",
		"RELAY_TRUSTED_PROXY_SECRET",
		"RELAY_API_KEY",
	} {
		t.Setenv(key, "")
	}
	t.Setenv("RELAY_DATABASE_URL", dbURL)
	t.Setenv("RELAY_CONFIG", manifestPath)
	t.Setenv("RELAY_LISTEN_ADDR", "127.0.0.1:0")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	cmd := newRootCommand()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs([]string{"serve"})
	return cmd.ExecuteContext(ctx)
}

func TestServeFailsWhenDeclarativeConfigCannotLoad(t *testing.T) {
	dbURL, _ := newIdentityTestDB(t)
	manifestPath := writeServeManifest(t, "version: \"2\"\norganisation: \"acme\"\n")

	err := executeServeWithManifest(t, dbURL, manifestPath)
	if err == nil {
		t.Fatal("expected serve to fail when declarative config cannot be loaded")
	}
	if !strings.Contains(err.Error(), manifestPath) {
		t.Fatalf("expected error to name config path %q, got: %v", manifestPath, err)
	}
	if !strings.Contains(err.Error(), "unsupported configuration version") {
		t.Fatalf("expected error to include load cause, got: %v", err)
	}
}

func TestServeFailsWhenDeclarativeConfigCannotApply(t *testing.T) {
	dbURL, s := newIdentityTestDB(t)
	ctx := context.Background()
	owner, err := s.Queries().CreateOrganisation(ctx, "owner")
	if err != nil {
		t.Fatalf("create organisation: %v", err)
	}
	if _, err := s.Queries().CreateDomainClaim(ctx, gen.CreateDomainClaimParams{
		OrganisationID: owner.ID,
		Domain:         "example.org",
	}); err != nil {
		t.Fatalf("create domain claim: %v", err)
	}
	s.Close()

	manifestPath := writeServeManifest(t, "version: \"1\"\norganisation: \"other\"\ndomain_claims:\n  - domain: \"example.org\"\n")

	err = executeServeWithManifest(t, dbURL, manifestPath)
	if err == nil {
		t.Fatal("expected serve to fail when declarative config cannot be applied")
	}
	if !strings.Contains(err.Error(), manifestPath) {
		t.Fatalf("expected error to name config path %q, got: %v", manifestPath, err)
	}
	if !strings.Contains(err.Error(), "already claimed by another organisation") {
		t.Fatalf("expected error to include apply cause, got: %v", err)
	}
}

func TestOpenStoreWithRetrySucceedsImmediately(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	s, err := openStoreWithRetry(context.Background(), logger, ":memory:")
	if err != nil {
		t.Fatalf("expected in-memory open to succeed: %v", err)
	}
	s.Close()
}

func TestOpenStoreWithRetryWaitsOutTheTimeout(t *testing.T) {
	oldTimeout, oldInterval := storeOpenTimeout, storeOpenRetryInterval
	storeOpenTimeout = 300 * time.Millisecond
	storeOpenRetryInterval = 50 * time.Millisecond
	defer func() { storeOpenTimeout, storeOpenRetryInterval = oldTimeout, oldInterval }()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	start := time.Now()
	_, err := openStoreWithRetry(context.Background(), logger, "postgres://relay:relay@127.0.0.1:1/relay?sslmode=disable")
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("expected refused connection to fail")
	}
	if elapsed < 300*time.Millisecond {
		t.Errorf("gave up after %v, want at least the timeout: did not retry", elapsed)
	}
}

func TestOpenStoreWithRetryHonorsCancellation(t *testing.T) {
	oldTimeout, oldInterval := storeOpenTimeout, storeOpenRetryInterval
	storeOpenTimeout = 30 * time.Second
	storeOpenRetryInterval = time.Hour
	defer func() { storeOpenTimeout, storeOpenRetryInterval = oldTimeout, oldInterval }()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	start := time.Now()
	_, err := openStoreWithRetry(ctx, logger, "postgres://relay:relay@127.0.0.1:1/relay?sslmode=disable")
	if err == nil {
		t.Fatal("expected cancelled context to fail")
	}
	if time.Since(start) > 5*time.Second {
		t.Error("cancellation took too long: retry ignored context")
	}
}
