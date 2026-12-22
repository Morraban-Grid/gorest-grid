package httpapi

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/Morraban-Grid/gorest-grid/internal/auth"
)

// Authenticator resolves an API key to its owner.
type Authenticator interface {
	Authenticate(key string) (auth.Principal, bool)
}

type principalKey struct{}

// authenticate rejects requests without a valid bearer key (FR-15).
func authenticate(keys Authenticator, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scheme, key, found := strings.Cut(r.Header.Get("Authorization"), " ")
		if !found || !strings.EqualFold(scheme, "Bearer") {
			writeProblem(w, r, codeUnauthorized, "send Authorization: Bearer <API key>")
			return
		}
		principal, ok := keys.Authenticate(key)
		if !ok {
			writeProblem(w, r, codeUnauthorized, "unknown API key")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey{}, principal)))
	})
}

// principal returns the authenticated caller.
func principal(ctx context.Context) auth.Principal {
	p, _ := ctx.Value(principalKey{}).(auth.Principal)
	return p
}

// requireRole allows only the listed roles. It runs after authenticate.
func requireRole(next http.HandlerFunc, roles ...auth.Role) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !slices.Contains(roles, principal(r.Context()).Role) {
			writeProblem(w, r, codeForbidden, "your role cannot use this operation")
			return
		}
		next(w, r)
	}
}
