package domain

import "context"

type tenantContextKey struct{}

// WithTenantID attaches the active AZ3D tenant ID to a context for tenant-scoped store operations.
func WithTenantID(ctx context.Context, tenantID uint) context.Context {
	return context.WithValue(ctx, tenantContextKey{}, tenantID)
}

// TenantIDFromContext retrieves the active AZ3D tenant ID from context (0 if absent).
func TenantIDFromContext(ctx context.Context) uint {
	if ctx == nil {
		return 0
	}
	if v, ok := ctx.Value(tenantContextKey{}).(uint); ok {
		return v
	}
	return 0
}
