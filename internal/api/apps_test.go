package api_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/abn/relay/internal/api"
	apigen "github.com/abn/relay/internal/api/gen"
)

func TestRegisterAppNameValidation_Boundaries(t *testing.T) {
	srv := api.NewServer(nil, &fakeQuerier{}, nil)
	ctx := context.Background()

	tests := []struct {
		name          string
		appName       string
		wantStatus    int
		wantDetailSub string
	}{
		{
			name:          "minimum_3_chars",
			appName:       "abc",
			wantStatus:    http.StatusNoContent,
			wantDetailSub: "",
		},
		{
			name:          "exactly_256_chars",
			appName:       makeAppName(256),
			wantStatus:    http.StatusNoContent,
			wantDetailSub: "",
		},
		{
			name:          "too_short_2_chars",
			appName:       "ab",
			wantStatus:    http.StatusUnprocessableEntity,
			wantDetailSub: "3-256",
		},
		{
			name:          "too_long_257_chars",
			appName:       makeAppName(257),
			wantStatus:    http.StatusUnprocessableEntity,
			wantDetailSub: "3-256",
		},
		{
			name:          "uppercase_rejected",
			appName:       "Invalid_App",
			wantStatus:    http.StatusUnprocessableEntity,
			wantDetailSub: "3-256",
		},
		{
			name:          "special_chars_rejected",
			appName:       "app!name",
			wantStatus:    http.StatusUnprocessableEntity,
			wantDetailSub: "3-256",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := srv.RegisterApp(ctx, apigen.RegisterAppRequestObject{
				OrgName: "valid_org",
				AppName: tc.appName,
			})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			switch tc.wantStatus {
			case http.StatusNoContent:
				if _, ok := resp.(apigen.RegisterApp204Response); !ok {
					t.Fatalf("expected 204 response, got %T", resp)
				}
			default:
				prob, ok := resp.(apigen.RegisterAppdefaultApplicationProblemPlusJSONResponse)
				if !ok {
					t.Fatalf("expected problem response, got %T", resp)
				}
				if prob.StatusCode != tc.wantStatus {
					t.Errorf("status = %d, want %d", prob.StatusCode, tc.wantStatus)
				}
				if prob.Body.Detail == nil || *prob.Body.Detail == "" {
					t.Errorf("expected non-empty detail, got %+v", prob.Body)
				}
				if tc.wantDetailSub != "" {
					if prob.Body.Detail == nil || !contains(*prob.Body.Detail, tc.wantDetailSub) {
						t.Errorf("detail %q should contain %q", *prob.Body.Detail, tc.wantDetailSub)
					}
				}
			}
		})
	}
}

func makeAppName(length int) string {
	b := make([]byte, length)
	for i := range b {
		b[i] = 'a'
	}
	return string(b)
}

func contains(s, substr string) bool {
	for i := 0; i+len(substr) <= len(s); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
