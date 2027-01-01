package graph

import (
	"context"
	"errors"
	"log/slog"

	"github.com/99designs/gqlgen/graphql"

	"github.com/dockedapp/backend/internal/auth"
	"github.com/dockedapp/backend/internal/limit"
)

// accountChanges are the operations that decide who can sign in and as what.
// Sign-ins themselves are logged where the password is checked.
var accountChanges = map[string]bool{
	"register": true, "updatePassword": true, "updateUsername": true, "updateProfile": true,
	"deleteAccount": true, "disconnectSSO": true, "disconnectUserSSO": true,
	"createUser": true, "updateUser": true, "setUserPassword": true, "setUserRole": true, "deleteUser": true,
	"createSSOProvider": true, "updateSSOProvider": true, "deleteSSOProvider": true, "setSSOSettings": true,
	"setAllowRegistration": true, "setDebugEndpointsEnabled": true,
}

// LogAccountChanges records who changed or tried to change an account, and
// everything refused for want of admin rights. It names accounts by their id and
// never logs what was entered.
func LogAccountChanges(ctx context.Context, next graphql.Resolver) (any, error) {
	res, err := next(ctx)
	field := graphql.GetFieldContext(ctx)
	if field == nil || (field.Object != "Mutation" && field.Object != "Query" && field.Object != "Subscription") {
		return res, err
	}
	name := field.Field.Name
	if !accountChanges[name] && !errors.Is(err, errNotAdmin) {
		return res, err
	}
	about := []any{"action", name, "by", auth.UserIDFromContext(ctx), "address", limit.ClientFrom(ctx).Address}
	for _, arg := range []string{"userId", "id"} {
		if target, ok := field.Args[arg].(string); ok {
			about = append(about, "target", target)
		}
	}
	switch {
	case err == nil:
		slog.Info("account change", about...)
	case isInternal(err):
		slog.Error("account change failed", about...)
	default:
		slog.Warn("account change refused", append(about, "reason", err.Error())...)
	}
	return res, err
}
