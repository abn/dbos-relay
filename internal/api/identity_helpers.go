package api

import (
	"context"
	"errors"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/abn/relay/internal/auth"
	storegen "github.com/abn/relay/internal/store/gen"
)

type organisationByIDGetter interface {
	GetOrganisationByID(ctx context.Context, id pgtype.UUID) (storegen.Organisation, error)
}

type memberIfAbsentInserter interface {
	InsertMemberIfAbsent(ctx context.Context, arg storegen.InsertMemberIfAbsentParams) (int64, error)
}

func emailDomain(raw string) (string, error) {
	email := strings.TrimSpace(raw)
	if email == "" || strings.IndexFunc(email, unicode.IsSpace) >= 0 {
		return "", errors.New("malformed email")
	}
	at := strings.LastIndex(email, "@")
	if at <= 0 || at >= len(email)-1 {
		return "", errors.New("malformed email")
	}
	domain := strings.ToLower(email[at+1:])
	if !strings.Contains(domain, ".") ||
		strings.HasPrefix(domain, ".") ||
		strings.HasSuffix(domain, ".") ||
		strings.Contains(domain, "..") {
		return "", errors.New("malformed email")
	}
	return domain, nil
}

func lookupOrganisationByID(ctx context.Context, store StoreReader, id pgtype.UUID) (storegen.Organisation, error) {
	if getter, ok := store.(organisationByIDGetter); ok {
		return getter.GetOrganisationByID(ctx, id)
	}
	orgs, err := store.ListAllOrganisations(ctx)
	if err != nil {
		return storegen.Organisation{}, err
	}
	for _, org := range orgs {
		if org.ID == id {
			return org, nil
		}
	}
	return storegen.Organisation{}, errors.New("organisation not found")
}

// enrolDomainClaim reconciles domain-claim membership for a verified email.
// It never changes an existing member's role.
func enrolDomainClaim(ctx context.Context, store StoreReader, user storegen.User, claims *auth.Claims) {
	if claims.EmailVerified == nil || !*claims.EmailVerified {
		return
	}
	domain, err := emailDomain(claims.Email)
	if err != nil {
		return
	}
	dc, err := store.GetDomainClaim(ctx, domain)
	if err != nil {
		return
	}
	if inserter, ok := store.(memberIfAbsentInserter); ok {
		_, _ = inserter.InsertMemberIfAbsent(ctx, storegen.InsertMemberIfAbsentParams{
			OrganisationID: dc.OrganisationID,
			UserID:         user.ID,
			RoleName:       auth.RoleViewer,
		})
		return
	}
	_, err = store.GetMember(ctx, storegen.GetMemberParams{
		OrganisationID: dc.OrganisationID,
		Username:       user.Username,
	})
	if err == nil {
		return
	}
	if !errors.Is(err, pgx.ErrNoRows) && !strings.Contains(err.Error(), "not found") {
		return
	}
	_, _ = store.UpsertMemberRole(ctx, storegen.UpsertMemberRoleParams{
		OrganisationID: dc.OrganisationID,
		UserID:         user.ID,
		RoleName:       auth.RoleViewer,
	})
}

// resolvePrimaryOrganisation returns the user's primary organisation. A
// verified email domain claim whose organisation already contains the user
// takes precedence over earlier memberships.
func resolvePrimaryOrganisation(ctx context.Context, store StoreReader, user storegen.User) (storegen.GetUserPrimaryOrganisationRow, error) {
	if domain, err := emailDomain(user.Email); err == nil {
		if dc, err := store.GetDomainClaim(ctx, domain); err == nil {
			if member, err := store.GetMember(ctx, storegen.GetMemberParams{
				OrganisationID: dc.OrganisationID,
				Username:       user.Username,
			}); err == nil && member.UserID == user.ID {
				if org, err := lookupOrganisationByID(ctx, store, dc.OrganisationID); err == nil {
					return storegen.GetUserPrimaryOrganisationRow{
						ID:        org.ID,
						Name:      org.Name,
						CreatedAt: org.CreatedAt,
						RoleName:  member.RoleName,
					}, nil
				}
			}
		}
	}
	return store.GetUserPrimaryOrganisation(ctx, user.ID)
}
