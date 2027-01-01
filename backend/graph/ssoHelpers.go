package graph

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/dockedapp/backend/graph/model"
	"github.com/dockedapp/backend/internal/db"
	"github.com/dockedapp/backend/internal/oauth"
)

// Helpers for the SSO admin resolvers (parity with Node's ssoAdminController).

var ssoSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

func isValidSSOSlug(name string) bool {
	return ssoSlugRe.MatchString(name) && len(name) <= 50
}

// envProvider is the provider set in the environment.
func (r *Resolver) envProvider() db.EnvProvider {
	if r.Cfg == nil || !r.Cfg.OAuth.Enabled {
		return db.EnvProvider{}
	}
	return db.EnvProvider{Name: r.Cfg.OAuth.Provider, IssuerURL: r.Cfg.OAuth.IssuerURL}
}

// providerError marks the question the form has to ask, so it need not read the
// text. name is the one the answer is about: the form may have left it to us.
func providerError(err error, name string) error {
	if errors.Is(err, db.ErrWhichProvider) {
		return &gqlerror.Error{Message: err.Error(), Extensions: map[string]any{"code": "SAME_PROVIDER", "name": name}}
	}
	return err
}

func validSSOProviderType(t string) bool {
	return t == "authentik" || t == "generic_oidc"
}

func ssoProviderToModel(r *db.OAuthProviderRow) *model.SSOProvider {
	return &model.SSOProvider{
		ID:              strconv.FormatInt(r.ID, 10),
		Name:            r.Name,
		DisplayName:     r.DisplayName,
		ProviderType:    r.ProviderType,
		ClientID:        r.ClientID,
		ClientSecret:    maskedSecret,
		HasClientSecret: r.ClientSecret != "",
		IssuerURL:       r.IssuerURL,
		Scopes:          r.Scopes,
		AutoRegister:    r.AutoRegister == 1,
		DefaultRole:     r.DefaultRole,
		Enabled:         r.Enabled == 1,
		CreatedAt:       parseTime(r.CreatedAt),
		UpdatedAt:       parseTime(r.UpdatedAt),
	}
}

type callbackURLKey struct{}

// WithCallbackURL keeps the address a provider would send people back to, so a
// test uses the one a sign-in does.
func WithCallbackURL(ctx context.Context, address string) context.Context {
	return context.WithValue(ctx, callbackURLKey{}, address)
}

// checkSSOProvider tries settings without saving them. The saved ones stand in
// for what is left out. The saved secret only goes with the address and client
// it was saved for.
func (r *Resolver) checkSSOProvider(ctx context.Context, in model.TestSSOProviderInput) (*model.SSOProviderTestResult, error) {
	sent := func(v *string) string {
		if v == nil {
			return ""
		}
		return strings.TrimSpace(*v)
	}
	issuer, client, secret := sent(in.IssuerURL), sent(in.ClientID), sent(in.ClientSecret)
	if in.ID != nil {
		id, err := strconv.ParseInt(*in.ID, 10, 64)
		if err != nil {
			return nil, errors.New("invalid provider ID")
		}
		saved, err := db.GetOAuthProviderByID(ctx, r.DB, id)
		if err != nil {
			return nil, err
		}
		if saved == nil {
			return nil, errors.New("provider not found")
		}
		if in.IssuerURL == nil {
			issuer = saved.IssuerURL
		}
		if in.ClientID == nil {
			client = saved.ClientID
		}
		if secret == "" && issuer == saved.IssuerURL && client == saved.ClientID {
			if secret = saved.ClientSecret; secret == "" {
				no := false
				return &model.SSOProviderTestResult{Works: &no,
					Reason: strPtr("The saved client secret can’t be read any more. Enter it again.")}, nil
			}
		}
	}
	callback, _ := ctx.Value(callbackURLKey{}).(string)
	found := oauth.NewProvider("", "test", "", client, secret, issuer, nil).Check(ctx, callback)
	result := &model.SSOProviderTestResult{Works: found.Works}
	if found.Reason != "" {
		result.Reason = &found.Reason
	}
	return result, nil
}
