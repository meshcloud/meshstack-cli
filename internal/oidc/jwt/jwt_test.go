package jwt

import (
	_ "embed"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/meshcloud/meshstack-cli/internal/json"
	"github.com/meshcloud/meshstack-cli/internal/meshstack"
	"github.com/meshcloud/meshstack-cli/internal/oidc/scope"
	"github.com/meshcloud/meshstack-cli/internal/testutil/jsontest"
)

var (
	//go:embed testdata/jwt_unscoped.json
	unscopedToken []byte
	//go:embed testdata/jwt_unscoped_no_exp.json
	unscopedTokenNoExp []byte
	//go:embed testdata/jwt_scoped.json
	scopedToken []byte
	//go:embed testdata/jwt_identity.json
	identityToken []byte
	//go:embed testdata/jwt_cli_access_without_level_scope.json
	cliAccessWithoutLevelScopeToken []byte
	//go:embed testdata/jwt_cli_access_and_other_level_scope.json
	cliAccessAndOtherLevelScopeToken []byte
	//go:embed testdata/jwt_opaque.json
	opaqueToken []byte
	//go:embed testdata/jwt_not_base64.json
	notBase64Token []byte
	//go:embed testdata/jwt_not_json.json
	notJsonToken []byte
)

func TestJWTClaims(t *testing.T) {
	t.Run("an unscoped token", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			token := jsontest.MustUnmarshal[JWT](t, unscopedToken)
			expiry := ExpiryClaim.getFrom(token)
			assert.Equal(t, Expiry{time.Unix(1767225600, 0)}, expiry)
			assert.False(t, expiry.Expired(0))
			assert.True(t, expiry.Expired(time.Until(expiry.Time)))
			synctest.Sleep(1000000 * time.Hour)
			assert.True(t, expiry.Expired(30*time.Second))
		})
	})
	t.Run("an unscoped token without exp", func(t *testing.T) {
		token := jsontest.MustUnmarshal[JWT](t, unscopedTokenNoExp)
		expiry := ExpiryClaim.getFrom(token)
		assert.Equal(t, Expiry{}, expiry)
		assert.True(t, expiry.Expired(0))
	})
	t.Run("a token scoped to a workspace", func(t *testing.T) {
		token := jsontest.MustUnmarshal[JWT](t, scopedToken)
		// Verified against a live keycloak: the claim carries the identifier, not the c: scope the
		// token was asked for.
		assert.Equal(t, meshstack.Workspace("demo-partner"), WorkspaceClaim.getFrom(token))
	})
	t.Run("a token names who it is for and the scopes it was granted", func(t *testing.T) {
		token := jsontest.MustUnmarshal[JWT](t, identityToken)
		assert.Equal(t, "jane", PreferredUsernameClaim.getFrom(token))
		assert.Equal(t, "jane@example.com", EmailClaim.getFrom(token))
		assert.Equal(t, "11111111-45bf-42ba-a965-2097b9d0d181", ClientIdClaim.getFrom(token))
		assert.Equal(t, scope.Scopes{"openid", "cli-access-write", "offline_access"}, ScopeClaim.getFrom(token))
	})
	t.Run("the access level comes from MC_CLI_ACCESS, then from the scope claim", func(t *testing.T) {
		for name, test := range map[string]struct {
			token []byte
			want  meshstack.AccessLevel
		}{
			"MC_CLI_ACCESS read, scope claim without a level": {cliAccessWithoutLevelScopeToken, meshstack.AccessRead},
			"MC_CLI_ACCESS read, scope claim full":            {cliAccessAndOtherLevelScopeToken, meshstack.AccessRead},
			"no MC_CLI_ACCESS, scope claim write":             {identityToken, meshstack.AccessWrite},
		} {
			level, ok := jsontest.MustUnmarshal[JWT](t, test.token).AccessLevel()
			assert.True(t, ok, name)
			assert.Equal(t, test.want, level, name)
		}
	})
	t.Run("an unscoped token names no workspace", func(t *testing.T) {
		token := jsontest.MustUnmarshal[JWT](t, unscopedToken)
		assert.Equal(t, meshstack.NoWorkspace, WorkspaceClaim.getFrom(token))
	})
}

func TestJWTRejectsATokenItCannotRead(t *testing.T) {
	for _, test := range []struct {
		name    string
		payload []byte
		wantErr assert.ErrorAssertionFunc
	}{
		{"an opaque token", opaqueToken, func(t assert.TestingT, err error, args ...any) bool {
			return assert.ErrorContains(t, err, "not a JWT", args...)
		}},
		{"a payload that is not base64", notBase64Token, func(t assert.TestingT, err error, args ...any) bool {
			return assert.ErrorContains(t, err, "cannot parse JWT payload as JSON", args...)
		}},
		{"a payload that is not JSON", notJsonToken, func(t assert.TestingT, err error, args ...any) bool {
			return assert.ErrorContains(t, err, "cannot parse JWT payload as JSON", args...)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var token JWT
			test.wantErr(t, json.Unmarshal(test.payload, &token))
		})
	}
}
