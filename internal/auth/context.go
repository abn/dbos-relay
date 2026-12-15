package auth

import (
	"context"

	"github.com/jackc/pgx/v5/pgtype"
)

type identityKey struct{}

// UserIdentity represents the resolved caller of an authenticated request.
type UserIdentity struct {
	Subject          string
	Username         string
	Email            string
	IsAdmin          bool
	OrgName          string
	Role             string
	Token            string
	IsAPIKey         bool
	OrgID            pgtype.UUID
	ApplicationNames []string
	Permissions      []string
}

// WithIdentity stores the UserIdentity in ctx.
func WithIdentity(ctx context.Context, id *UserIdentity) context.Context {
	return context.WithValue(ctx, identityKey{}, id)
}

// IdentityFromContext extracts the UserIdentity from ctx.
func IdentityFromContext(ctx context.Context) (*UserIdentity, bool) {
	id, ok := ctx.Value(identityKey{}).(*UserIdentity)
	return id, ok && id != nil
}

// AuthMethod classifies how a request's identity was resolved for access
// logging.
type AuthMethod string

const (
	AuthMethodBearer  AuthMethod = "bearer"
	AuthMethodAPIKey  AuthMethod = "api_key"
	AuthMethodProxy   AuthMethod = "proxy"
	AuthMethodSession AuthMethod = "session"
	AuthMethodLocal   AuthMethod = "local"
	AuthMethodNone    AuthMethod = "none"
)

// RequestAuth records the authentication outcome for one HTTP request. The
// outer logging middleware creates the recorder and the inner auth middleware
// fills it after resolving the caller.
type RequestAuth struct {
	Method  AuthMethod
	Subject string
}

type requestAuthKey struct{}

// WithRequestAuth attaches a request auth recorder to ctx and returns it.
func WithRequestAuth(ctx context.Context) (context.Context, *RequestAuth) {
	rec := &RequestAuth{Method: AuthMethodNone}
	return context.WithValue(ctx, requestAuthKey{}, rec), rec
}

// RequestAuthFromContext returns the request auth recorder stored in ctx.
func RequestAuthFromContext(ctx context.Context) *RequestAuth {
	rec, _ := ctx.Value(requestAuthKey{}).(*RequestAuth)
	return rec
}

// RecordRequestAuth sets the authentication method and subject on the
// request auth recorder in ctx when one is present.
func RecordRequestAuth(ctx context.Context, method AuthMethod, subject string) {
	if rec := RequestAuthFromContext(ctx); rec != nil {
		rec.Method = method
		rec.Subject = subject
	}
}
