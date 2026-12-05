package httpapi

import (
	"context"

	"datasentinel/internal/auth"
)

type roleKey struct{}

func withRole(ctx context.Context, role auth.Role) context.Context {
	return context.WithValue(ctx, roleKey{}, role)
}

func roleFrom(ctx context.Context) auth.Role {
	if role, ok := ctx.Value(roleKey{}).(auth.Role); ok {
		return role
	}
	return ""
}
