package auth_test

import (
	"testing"

	"github.com/abn/relay/internal/auth"
)

func TestAuthMethodSetAllows(t *testing.T) {
	var empty auth.AuthMethodSet
	if !empty.Allows(auth.AuthMethodBearer) || !empty.Allows(auth.AuthMethodLocal) {
		t.Fatal("empty AuthMethodSet should allow every method")
	}

	set := auth.AuthMethodSet{auth.AuthMethodBearer, auth.AuthMethodSession}
	if !set.Allows(auth.AuthMethodBearer) || !set.Allows(auth.AuthMethodSession) {
		t.Fatal("AuthMethodSet should allow configured methods")
	}
	if set.Allows(auth.AuthMethodAPIKey) || set.Allows(auth.AuthMethodProxy) {
		t.Fatal("AuthMethodSet should reject unconfigured methods")
	}
}
