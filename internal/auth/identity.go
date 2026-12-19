package auth

import "context"

type identityContextKey struct{}

// WithIdentity stores the authenticated identity on the request context
// (the HTTP middleware does this; handlers in other packages read it back
// with IdentityFromContext).
func WithIdentity(ctx context.Context, identity *Identity) context.Context {
	return context.WithValue(ctx, identityContextKey{}, identity)
}

// IdentityFromContext returns the authenticated identity, if any.
func IdentityFromContext(ctx context.Context) (*Identity, bool) {
	id, ok := ctx.Value(identityContextKey{}).(*Identity)
	return id, ok && id != nil
}
