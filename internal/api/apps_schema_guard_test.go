package api_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/abn/relay/internal/api"
	"github.com/abn/relay/internal/protocol"
	"github.com/abn/relay/internal/router"
	storegen "github.com/abn/relay/internal/store/gen"
)

func TestUpdateAppRetentionSchemaGuardReturnsConflict(t *testing.T) {
	orgID := makeUUID(70)
	appID := makeUUID(71)
	dispatched := false
	settingsUpdated := false
	var auditDetails []byte

	r := &mockRouter{
		dispatchFunc: func(ctx context.Context, orgName, appName string, msg protocol.Message) (protocol.Message, error) {
			if _, ok := msg.(*protocol.RetentionRequest); !ok {
				return nil, fmt.Errorf("unexpected message %T", msg)
			}
			dispatched = true
			return nil, fmt.Errorf("%w: schema version 143 is outside the supported schema window 142; refusing retention", router.ErrUnsupportedSchema)
		},
	}
	store := &mockStoreReader{
		getOrgByNameFunc: func(ctx context.Context, name string) (storegen.Organisation, error) {
			return storegen.Organisation{ID: orgID, Name: name}, nil
		},
		getAppByNameFunc: func(ctx context.Context, arg storegen.GetApplicationByNameParams) (storegen.Application, error) {
			return storegen.Application{
				ID:             appID,
				OrganisationID: orgID,
				Name:           arg.Name,
				Settings:       []byte(`{"gcRowsThreshold":100}`),
			}, nil
		},
		updateAppSettingsFunc: func(ctx context.Context, arg storegen.UpdateApplicationSettingsParams) (storegen.Application, error) {
			settingsUpdated = true
			return storegen.Application{ID: appID, Settings: arg.Settings}, nil
		},
		createAuditLogFunc: func(ctx context.Context, arg storegen.CreateAuditLogParams) (storegen.AuditLog, error) {
			auditDetails = arg.Details
			return storegen.AuditLog{}, nil
		},
	}

	handler := api.NewHandler(nil, api.NewServer(r, store, nil))
	req := httptest.NewRequest(http.MethodPatch, "/v2/orgs/my-org/apps/my-app", strings.NewReader(`{"gcTimeThresholdMs":60000}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409: %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/problem+json") {
		t.Errorf("Content-Type = %q, want application/problem+json", ct)
	}
	if !strings.Contains(rec.Body.String(), "outside the supported schema window") {
		t.Errorf("body should include schema refusal detail: %s", rec.Body.String())
	}
	if !dispatched {
		t.Fatal("expected retention dispatch")
	}
	if settingsUpdated {
		t.Fatal("refused retention update must not persist application settings")
	}
	if !strings.Contains(string(auditDetails), `"status":"failure"`) {
		t.Errorf("expected failure audit entry, got %s", string(auditDetails))
	}
}

func TestSetLatestAppVersionSchemaGuardReturnsConflict(t *testing.T) {
	orgID := makeUUID(72)
	appID := makeUUID(73)
	dispatched := false
	settingsUpdated := false
	var auditDetails []byte

	r := &mockRouter{
		dispatchFunc: func(ctx context.Context, orgName, appName string, msg protocol.Message) (protocol.Message, error) {
			if _, ok := msg.(*protocol.SetLatestApplicationVersionRequest); !ok {
				return nil, fmt.Errorf("unexpected message %T", msg)
			}
			dispatched = true
			return nil, fmt.Errorf("%w: schema version 143 is outside the supported schema window 142; refusing set_latest_application_version", router.ErrUnsupportedSchema)
		},
	}
	store := &mockStoreReader{
		getOrgByNameFunc: func(ctx context.Context, name string) (storegen.Organisation, error) {
			return storegen.Organisation{ID: orgID, Name: name}, nil
		},
		getAppByNameFunc: func(ctx context.Context, arg storegen.GetApplicationByNameParams) (storegen.Application, error) {
			return storegen.Application{
				ID:             appID,
				OrganisationID: orgID,
				Name:           arg.Name,
				Settings:       []byte(`{"latestVersion":"v1.0.0"}`),
			}, nil
		},
		updateAppSettingsFunc: func(ctx context.Context, arg storegen.UpdateApplicationSettingsParams) (storegen.Application, error) {
			settingsUpdated = true
			return storegen.Application{ID: appID, Settings: arg.Settings}, nil
		},
		createAuditLogFunc: func(ctx context.Context, arg storegen.CreateAuditLogParams) (storegen.AuditLog, error) {
			auditDetails = arg.Details
			return storegen.AuditLog{}, nil
		},
	}

	handler := api.NewHandler(nil, api.NewServer(r, store, nil))
	req := httptest.NewRequest(http.MethodPatch, "/v2/orgs/my-org/apps/my-app/versions/latest", strings.NewReader(`{"versionName":"v2.0.0"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409: %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/problem+json") {
		t.Errorf("Content-Type = %q, want application/problem+json", ct)
	}
	if !strings.Contains(rec.Body.String(), "outside the supported schema window") {
		t.Errorf("body should include schema refusal detail: %s", rec.Body.String())
	}
	if !dispatched {
		t.Fatal("expected latest-version dispatch")
	}
	if settingsUpdated {
		t.Fatal("refused latest-version update must not persist application settings")
	}
	if !strings.Contains(string(auditDetails), `"status":"failure"`) {
		t.Errorf("expected failure audit entry, got %s", string(auditDetails))
	}
}
