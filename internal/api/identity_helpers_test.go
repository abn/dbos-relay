package api

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/abn/relay/internal/auth"
	storegen "github.com/abn/relay/internal/store/gen"
)

type fallbackEnrollmentStore struct {
	StoreReader
	domainClaim storegen.DomainClaim
	memberErr   error
	upsertCalls int
	upsertArg   storegen.UpsertMemberRoleParams
}

func (s *fallbackEnrollmentStore) GetDomainClaim(_ context.Context, _ string) (storegen.DomainClaim, error) {
	return s.domainClaim, nil
}

func (s *fallbackEnrollmentStore) GetMember(_ context.Context, _ storegen.GetMemberParams) (storegen.GetMemberRow, error) {
	return storegen.GetMemberRow{}, s.memberErr
}

func (s *fallbackEnrollmentStore) UpsertMemberRole(_ context.Context, arg storegen.UpsertMemberRoleParams) (storegen.OrganisationMember, error) {
	s.upsertCalls++
	s.upsertArg = arg
	return storegen.OrganisationMember{}, nil
}

func TestEnrolDomainClaimFallbackOnlyInsertsOnNotFound(t *testing.T) {
	orgID := pgtype.UUID{Bytes: [16]byte{1}, Valid: true}
	userID := pgtype.UUID{Bytes: [16]byte{2}, Valid: true}
	verified := true
	claims := &auth.Claims{Email: "alice@example.org", EmailVerified: &verified}
	user := storegen.User{ID: userID, Username: "alice", Email: "alice@example.org"}

	cases := []struct {
		name       string
		memberErr  error
		wantUpsert int
	}{
		{name: "existing member", memberErr: nil, wantUpsert: 0},
		{name: "not found ErrNoRows", memberErr: pgx.ErrNoRows, wantUpsert: 1},
		{name: "not found error convention", memberErr: errors.New("member not found: alice"), wantUpsert: 1},
		{name: "transient error", memberErr: errors.New("database connection reset"), wantUpsert: 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := &fallbackEnrollmentStore{
				domainClaim: storegen.DomainClaim{OrganisationID: orgID, Domain: "example.org"},
				memberErr:   tc.memberErr,
			}
			enrolDomainClaim(context.Background(), store, user, claims)
			if store.upsertCalls != tc.wantUpsert {
				t.Fatalf("UpsertMemberRole calls = %d, want %d", store.upsertCalls, tc.wantUpsert)
			}
			if tc.wantUpsert == 1 {
				if store.upsertArg.OrganisationID != orgID || store.upsertArg.UserID != userID || store.upsertArg.RoleName != auth.RoleViewer {
					t.Errorf("UpsertMemberRole arg = %+v, want org %v user %v role viewer", store.upsertArg, orgID, userID)
				}
			}
		})
	}
}
