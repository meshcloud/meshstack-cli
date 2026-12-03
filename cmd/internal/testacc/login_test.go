package testacc

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"html"
	"io"
	"maps"
	gohttp "net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/meshcloud/meshstack-cli/internal/json"
	"github.com/meshcloud/meshstack-cli/pkg/setting"
)

// envTestUsers carries auth.openid.users out of ../meshfed-release, whose logins its
// DevLocalUserBootstrapService reconciles into keycloak on every startup.
const envTestUsers = "MESHSTACK_CLI_TEST_USERS"

type devLogin struct {
	Username   string            `json:"username"`
	Password   string            `json:"password"`
	Workspaces map[string]string `json:"workspaces"`
}

func devLogins(t *testing.T) []devLogin {
	t.Helper()
	var logins []devLogin
	require.NoErrorf(t, json.Unmarshal([]byte(requireEnv(t, envTestUsers)), &logins), "%s does not decode", envTestUsers)
	require.NotEmptyf(t, logins, "%s carries no login, so there is nobody to log in as", envTestUsers)
	return logins
}

// TestAccBrowserLogin drives the authorization code flow with no browser and no terminal, which is
// the shape CI has: the CLI prints the URL of its access level page to stderr and waits on a loopback
// listener, so anything that can read stderr and speak HTTP can finish the login.
func TestAccBrowserLogin(t *testing.T) {
	endpoint := requireLocalStack(t)
	issuer := meshInfo(t, endpoint).Issuer.String()
	logins := devLogins(t)

	t.Run("a wrong password logs nobody in", func(t *testing.T) {
		c := newCLI(t, endpoint)
		login := startLogin(t, c, "1")

		_, page := keycloakLogin(t, login.awaitStartURL(t), "full", logins[0].Username, "not-the-password")
		assert.Truef(t, strings.HasPrefix(page.url.String(), issuer), "the access level page redirected to %s, not to %s", page.url, issuer)
		stillAsksForALogin := strings.Contains(page.body, "kc-form-login")
		assert.Truef(t, stillAsksForALogin, "keycloak took a wrong password and answered %s", page.url)
		assert.Equal(t, "Invalid username or password.", keycloakFeedback(page.body))

		login.abort()
		assert.NoFileExists(t, c.credentialsJson())
	})

	for _, login := range logins {
		t.Run(login.Username+" logs in, unless it has no workspace", func(t *testing.T) {
			c := newCLI(t, endpoint)
			run := startLogin(t, c, "1")

			completeKeycloakLogin(t, run.awaitStartURL(t), "full", login.Username, login.Password)

			if len(login.Workspaces) == 0 {
				require.Errorf(t, run.wait(), "the login stored a credential it cannot use:\n%s", run.output.String())
				assert.NoFileExists(t, c.credentialsJson())
				assert.NoFileExists(t, c.credentialsCacheJson("oidcLogin"), "the failed login left its tokens behind")
				return
			}
			require.NoErrorf(t, run.wait(), "the browser login did not finish:\n%s", run.output.String())
			assert.Contains(t, run.output.String(), "| meshStack | ", "the login shows the status, with the meshStack it reached")
			requireStoredLogin(t, c, run.output.String())
			requireAuthStatus(t, c, "Browser login")
		})
	}

	withWorkspace := firstLoginWithAWorkspace(t, logins)
	t.Run("a changed access level asks for consent again", func(t *testing.T) {
		c := newCLI(t, endpoint)
		loginWith := func(level string) (askedForConsent bool) {
			run := startLogin(t, c, "1")
			startURL := run.awaitStartURL(t)
			askedForConsent = completeKeycloakLogin(t, startURL, level, withWorkspace.Username, withWorkspace.Password)
			require.NoErrorf(t, run.wait(), "the browser login did not finish:\n%s", run.output.String())
			assert.Equal(t, level, storedAccessLevel(t, c), "the credential keeps the chosen access level")
			return
		}

		loginWith("read")
		assert.True(t, loginWith("write"), "a changed access level must ask for consent again")
		assert.False(t, loginWith("write"), "the same access level must reuse the consent keycloak remembers")
	})

	t.Run("a second login in the same browser raises the access level", func(t *testing.T) {
		c := newCLI(t, endpoint)
		browser := panelLogin(t, issuer, withWorkspace.Username, withWorkspace.Password)
		loginWith := func(level string) {
			run := startLogin(t, c, "1")
			continueKeycloakLogin(t, browser, run.awaitStartURL(t), level, withWorkspace.Username)
			require.NoErrorf(t, run.wait(), "the browser login did not finish:\n%s", run.output.String())
		}

		loginWith("read")
		loginWith("full")
		assert.Equal(t, "full", storedAccessLevel(t, c))
		assert.Equal(t, "full", tokenAccessLevel(t, c), "the token keeps the access level of the earlier login")
	})

	t.Run("a profile that keycloak grants the access level of another profile's login gets its own on the next login", func(t *testing.T) {
		browser := panelLogin(t, issuer, withWorkspace.Username, withWorkspace.Password)
		loginWith := func(c *cli, level string) error {
			run := startLogin(t, c, "1")
			continueKeycloakLogin(t, browser, run.awaitStartURL(t), level, withWorkspace.Username)
			err := run.wait()
			t.Logf("`meshstack login` with %s access said:\n%s", level, run.output.String())
			return err
		}
		safe := newCLI(t, endpoint)
		require.NoError(t, loginWith(safe, "write"))
		safeRefreshToken := cachedRefreshToken(t, safe)
		full := newCLI(t, endpoint)

		err := loginWith(full, "full")
		if err == nil {
			t.Fatalf("the login with full access passed, storing the level %q while its token grants %q",
				storedAccessLevel(t, full), tokenAccessLevel(t, full))
		}
		require.ErrorContains(t, err, `granted the access level "Safe access" instead of "Full access"`)
		assert.NoFileExists(t, full.credentialsJson())
		assert.Equal(t, gohttp.StatusBadRequest, refreshStatus(t, issuer, safeRefreshToken),
			"ending the login with safe access must end the session the other profile shares")

		require.NoError(t, loginWith(full, "full"))
		assert.Equal(t, "full", storedAccessLevel(t, full))
		assert.Equal(t, "full", tokenAccessLevel(t, full), "keycloak still grants the access level of the ended login")
	})

	t.Run("a logout ends the session of the browser login", func(t *testing.T) {
		c := newCLI(t, endpoint)
		run := startLogin(t, c, "1")
		completeKeycloakLogin(t, run.awaitStartURL(t), "read", withWorkspace.Username, withWorkspace.Password)
		require.NoErrorf(t, run.wait(), "the browser login did not finish:\n%s", run.output.String())
		refreshToken := cachedRefreshToken(t, c)

		output, err := c.run("", "auth", "logout")
		require.NoErrorf(t, err, "the logout failed:\n%s", output)

		assert.Equal(t, gohttp.StatusBadRequest, refreshStatus(t, issuer, refreshToken), "keycloak still refreshes the token of the logged out login")
	})

	t.Run("a login holds the profiles until the browser comes back", browserLoginHoldsTheProfiles(endpoint, withWorkspace))
	if without := slices.IndexFunc(logins, func(login devLogin) bool { return len(login.Workspaces) == 0 }); without != -1 {
		t.Run("a failed login keeps the earlier login of the profile", failedLoginKeepsTheEarlierLogin(endpoint, withWorkspace, logins[without]))
	}

	admin := organizationAdmin(t, logins)
	c := newCLI(t, endpoint)
	c.setEnv(envWorkspace, admin.workspace)
	t.Run("an organization admin logs in with read access", func(t *testing.T) {
		run := startLogin(t, c, "")
		completeKeycloakLogin(t, run.awaitStartURL(t), "read", admin.Username, admin.Password)
		require.NoErrorf(t, run.wait(), "the browser login did not finish:\n%s", run.output.String())
	})
	t.Run("every GET operation answers the organization admin", everyGetOperationAnswers(c))
	t.Run("--apitoken logs in with the token auth token prints", apiTokenLogsIn(c))
}

func failedLoginKeepsTheEarlierLogin(endpoint string, withWorkspace, withoutWorkspace devLogin) func(*testing.T) {
	return func(t *testing.T) {
		c := newCLI(t, endpoint)
		run := startLogin(t, c, "1")
		completeKeycloakLogin(t, run.awaitStartURL(t), "full", withWorkspace.Username, withWorkspace.Password)
		require.NoErrorf(t, run.wait(), "the browser login did not finish:\n%s", run.output.String())

		run = startLogin(t, c, "1")
		completeKeycloakLogin(t, run.awaitStartURL(t), "full", withoutWorkspace.Username, withoutWorkspace.Password)
		require.Errorf(t, run.wait(), "the login stored a credential it cannot use:\n%s", run.output.String())

		output, err := c.run("", "workspace", "list", "-o", "ndjson")
		require.NoErrorf(t, err, "the earlier login no longer works:\n%s", output)
	}
}

func firstLoginWithAWorkspace(t *testing.T, logins []devLogin) devLogin {
	t.Helper()
	found := slices.IndexFunc(logins, func(login devLogin) bool { return len(login.Workspaces) > 0 })
	require.NotEqualf(t, -1, found, "%s carries no login with a workspace", envTestUsers)
	return logins[found]
}

func refreshStatus(t *testing.T, issuer, refreshToken string) int {
	t.Helper()
	refresh := url.Values{"client_id": {"meshstack-cli"}, "grant_type": {"refresh_token"}, "refresh_token": {refreshToken}}
	req, err := gohttp.NewRequestWithContext(t.Context(), gohttp.MethodPost, issuer+"/protocol/openid-connect/token", strings.NewReader(refresh.Encode()))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	refreshed, err := gohttp.DefaultClient.Do(req)
	require.NoError(t, err)
	_ = refreshed.Body.Close()
	return refreshed.StatusCode
}

func storedAccessLevel(t *testing.T, c *cli) string {
	t.Helper()
	content, err := os.ReadFile(c.credentialsJson())
	require.NoError(t, err)
	var credentials struct {
		OidcLogin struct {
			AccessLevel string `json:"accessLevel"`
		} `json:"oidcLogin"`
	}
	require.NoError(t, json.Unmarshal(content, &credentials))
	return credentials.OidcLogin.AccessLevel
}

func cachedRefreshToken(t *testing.T, c *cli) string {
	t.Helper()
	content, err := os.ReadFile(c.credentialsCacheJson("oidcLogin"))
	require.NoError(t, err)
	var cached struct {
		Cache struct {
			RefreshToken string `json:"refreshToken"`
		} `json:"cache"`
	}
	require.NoError(t, json.Unmarshal(content, &cached))
	require.NotEmpty(t, cached.Cache.RefreshToken)
	return cached.Cache.RefreshToken
}

func tokenAccessLevel(t *testing.T, c *cli) string {
	t.Helper()
	output, err := c.run("", "auth", "status", "-o", "json")
	require.NoErrorf(t, err, "meshstack auth status failed:\n%s", output)
	var status struct {
		Token struct {
			AccessLevel string `json:"accessLevel"`
		} `json:"token"`
	}
	require.NoError(t, json.Unmarshal([]byte(output), &status), output)
	return status.Token.AccessLevel
}

// TestAccApiKeyLogin logs in with the API key the Terraform provider's acceptance suite uses, whose
// ADM_ rights reach every workspace, and runs the commands that need no person with it.
func TestAccApiKeyLogin(t *testing.T) {
	endpoint := requireLocalStack(t)
	c := newCLI(t, endpoint).withApiKey()

	t.Run("a bare --apikey logs in with the key of the environment", func(t *testing.T) {
		output, err := c.run("1\n", "login", "--apikey")
		require.NoErrorf(t, err, "the API key login did not finish:\n%s", output)
		assert.Contains(t, output, "| meshStack | ", "the login shows the status, with the meshStack it reached")
		requireStoredLogin(t, c, output)
		requireAuthStatus(t, c, "API key")
	})

	t.Run("--apitoken logs in with the token auth token prints", apiTokenLogsIn(c))
	t.Run("a listing keeps to the profile's default workspace", listingKeepsToTheDefaultWorkspace(c))
	if workspace := c.workspaceHoldingABuildingBlock(t); workspace != "" {
		c.setEnv(envWorkspace, workspace)
	}
	t.Run("every list command answers", everyListCommandAnswers(c))
	t.Run("every GET operation answers the API key", everyGetOperationAnswers(c))
	t.Run("a meshObject endpoint refuses JSON, and api sends --request-json in its media type", apiAsksForJson(c))
	t.Run("a meshObject endpoint takes a DELETE without a media type", apiDeletesWithNoMediaType(c))
	t.Run("api picks the profile for the self link of a list answer by its URL alone, with no endpoint in the environment", apiFollowsASelfLink(c))
	t.Run("a wait ends once the run has ended", waitEndsTheRun(c))
	t.Run("trigger-run names the run it started", triggerRunNamesTheRunItStarted(c))
	t.Run("the run list of every building block is newest first", runListIsNewestFirst(c))
	t.Run("following a finished run writes its logs and ends", followOfAFinishedRunWritesItsLogsAndEnds(c))
}

// withApiKey gives c the API key of this suite, for a login with --apikey.
func (c *cli) withApiKey() *cli {
	c.t.Helper()
	c.setEnv(setting.ApiKeyClientId.EnvKey(), requireEnv(c.t, setting.ApiKeyClientId.EnvKey()))
	c.setEnv(setting.ApiKeyClientSecret.EnvKey(), requireEnv(c.t, setting.ApiKeyClientSecret.EnvKey()))
	return c
}

// apiTokenLogsIn sends the token of c's login as an API token, as someone does who pastes it into
// the API docs.
func apiTokenLogsIn(c *cli) func(*testing.T) {
	return func(t *testing.T) {
		token := c.authToken(t)
		withToken := newCLI(t, c.endpoint)
		withToken.setEnv(setting.ApiToken.EnvKey(), token)

		output, err := withToken.run("", "login", "--apitoken")
		require.NoErrorf(t, err, "the API token login did not finish:\n%s", output)
		assert.Contains(t, output, "| meshStack | ", "the login shows the status, with the meshStack it reached")
		require.FileExists(t, withToken.credentialsJson())
		requireAuthStatus(t, withToken, "API token")
		output, err = withToken.run("", "workspace", "list", "-o", "ndjson")
		require.NoErrorf(t, err, "the API refused the token:\n%s", output)
		assert.Equal(t, token, withToken.authToken(t), "an API token is printed as it was given")
	}
}

func (c *cli) authToken(t *testing.T) string {
	t.Helper()
	run := c.start("", "auth", "token")
	require.NoErrorf(t, run.wait(), "meshstack auth token failed:\n%s", run.output.String())
	token, oneLine := strings.CutSuffix(run.stdout.String(), "\n")
	require.Truef(t, oneLine && !strings.Contains(token, "\n"), "a script reads stdout as the token, but it holds:\n%s", run.stdout.String())
	return token
}

func requireAuthStatus(t *testing.T, c *cli, wantCredential string) {
	t.Helper()
	status, err := c.run("", "auth", "status")
	require.NoErrorf(t, err, "meshstack auth status failed:\n%s", status)
	assert.Contains(t, status, "| Credential | "+wantCredential)
}

func requireStoredLogin(t *testing.T, c *cli, output string) {
	t.Helper()
	require.FileExists(t, c.profilesJson())
	require.FileExists(t, c.credentialsJson())

	profiles, err := os.ReadFile(c.profilesJson())
	require.NoError(t, err)
	assert.Contains(t, string(profiles), `"default_workspace"`, "the login stored the workspace it resolved")
	// The identifier is read out of the list the login printed, which only appears where more than
	// one workspace is reachable, so this holds for any seed.
	if offered := regexp.MustCompile(`\[ *1\] .*\((\S+)\)`).FindStringSubmatch(output); offered != nil {
		assert.Contains(t, string(profiles), offered[1], "the selected workspace is the profile's default")
	}
}

func startLogin(t *testing.T, c *cli, workspaceAnswer string) *cliRun {
	t.Helper()
	return c.start(workspaceAnswer+"\n", "login")
}

// awaitStartURL reads the output while the login runs, since a browser login writes the URL of its
// access level page and then blocks on the redirect.
func (r *cliRun) awaitStartURL(t *testing.T) string {
	t.Helper()
	printed := regexp.MustCompile(`http://127\.0\.0\.1:\d+\S*`)
	timeout := time.After(time.Minute)
	poll := time.NewTicker(20 * time.Millisecond)
	defer poll.Stop()
	for {
		if found := printed.FindString(r.output.String()); found != "" {
			return found
		}
		select {
		case <-r.finished:
			t.Fatalf("`meshstack login` ended without printing the URL of its login page. It said:\n%s", r.output.String())
		case <-timeout:
			t.Fatalf("no login page URL appeared within a minute. `meshstack login` said:\n%s", r.output.String())
		case <-poll.C:
		}
	}
}

// completeKeycloakLogin reports whether keycloak asked for consent, which it does for an access
// level the user has not granted yet, and on prompt=consent.
func completeKeycloakLogin(t *testing.T, startURL, accessLevel, username, password string) (askedForConsent bool) {
	t.Helper()
	browser, page := keycloakLogin(t, startURL, accessLevel, username, password)
	return finishKeycloakLogin(t, browser, page, username)
}

func finishKeycloakLogin(t *testing.T, browser *gohttp.Client, page htmlPage, username string) (askedForConsent bool) {
	t.Helper()
	// Asserted as a bool: a Contains assertion would quote two hundred lines of patternfly.
	stillAsksForALogin := strings.Contains(page.body, "kc-form-login")
	require.Falsef(t, stillAsksForALogin,
		"keycloak is still asking for a login, so it refused %s: %s", username, keycloakFeedback(page.body))

	askedForConsent = strings.Contains(page.body, consentAction)
	if askedForConsent {
		page = submitForm(t, browser, page, `action="[^"]*`+consentAction, url.Values{
			"code":   {firstSubmatch(t, page.body, `name="code" value="([^"]*)"`)},
			"accept": {"Yes"},
		})
	}
	require.Equalf(t, "127.0.0.1", page.url.Hostname(), "the login did not reach the CLI's result page, but %s", page.url)
	require.Equalf(t, gohttp.StatusOK, page.status, "the CLI refused the login redirect:\n%s", page.body)
	return
}

// keycloakLogin is the browser's part up to the consent screen: pick the access level on the CLI's
// own page, which redirects to keycloak, and post the login form there. Keycloak then redirects to
// http://127.0.0.1:<port>/callback, which hands the CLI its authorization code and ends its wait.
func keycloakLogin(t *testing.T, startURL, accessLevel, username, password string) (*gohttp.Client, htmlPage) {
	t.Helper()
	browser := newBrowser(t)
	page := fetch(t, browser, startURL)
	page = submitForm(t, browser, page, `action="/"`, url.Values{"access": {accessLevel}})
	asksForALogin := strings.Contains(page.body, "kc-form-login")
	require.Truef(t, asksForALogin,
		"keycloak served no login form at %s, but %s", page.url, keycloakFeedback(page.body))
	page = submitForm(t, browser, page, `id="kc-form-login"`, url.Values{
		"username": {username},
		"password": {password},
		// Posted empty as keycloak's own form does: leaving it out picks a different authenticator.
		"credentialId": {""},
	})
	return browser, page
}

func newBrowser(t *testing.T) *gohttp.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	require.NoError(t, err)
	// Keycloak carries the authentication session in a cookie, so the jar is not a convenience.
	return &gohttp.Client{Jar: jar, Timeout: 30 * time.Second}
}

// continueKeycloakLogin is a login in a browser that keycloak already knows, which therefore
// shows no login form.
func continueKeycloakLogin(t *testing.T, browser *gohttp.Client, startURL, accessLevel, username string) {
	t.Helper()
	page := submitForm(t, browser, fetch(t, browser, startURL), `action="/"`, url.Values{"access": {accessLevel}})
	finishKeycloakLogin(t, browser, page, username)
}

// consentAction identifies the consent form, which carries no id of its own.
const consentAction = "login-actions/consent"

func keycloakFeedback(body string) string {
	said := regexp.MustCompile(`kc-feedback-text[^>]*>([^<]*)<`).FindStringSubmatch(body)
	if len(said) != 2 {
		return "and said nothing about why"
	}
	return strings.TrimSpace(said[1])
}

type htmlPage struct {
	// url is where the page was finally served from, which a relative form action resolves against.
	url    *url.URL
	status int
	body   string
}

func fetch(t *testing.T, browser *gohttp.Client, target string) htmlPage {
	t.Helper()
	req, err := gohttp.NewRequestWithContext(t.Context(), gohttp.MethodGet, target, nil)
	require.NoError(t, err)
	return read(t, browser, req)
}

// submitForm posts every hidden input the matched form carries as well: keycloak puts a session
// code in the action URL and, on some screens, more in hidden fields.
func submitForm(t *testing.T, browser *gohttp.Client, page htmlPage, formPattern string, values url.Values) htmlPage {
	t.Helper()
	form := formMatching(t, page.body, formPattern)
	action, err := page.url.Parse(html.UnescapeString(firstSubmatch(t, form, `action="([^"]*)"`)))
	require.NoError(t, err)

	posted := url.Values{}
	for _, hidden := range regexp.MustCompile(`<input[^>]*type="hidden"[^>]*>`).FindAllString(form, -1) {
		name := regexp.MustCompile(`name="([^"]*)"`).FindStringSubmatch(hidden)
		value := regexp.MustCompile(`value="([^"]*)"`).FindStringSubmatch(hidden)
		if len(name) == 2 && len(value) == 2 {
			posted.Set(name[1], html.UnescapeString(value[1]))
		}
	}
	maps.Copy(posted, values)

	req, err := gohttp.NewRequestWithContext(t.Context(), gohttp.MethodPost, action.String(), strings.NewReader(posted.Encode()))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return read(t, browser, req)
}

// formMatching cuts out the one <form> whose opening tag matches. A keycloak page carries more than
// one — the locale picker is a form too — so the first one is not the one to post to.
func formMatching(t *testing.T, body, pattern string) string {
	t.Helper()
	opening := regexp.MustCompile(`<form[^>]*` + pattern + `[^>]*>`).FindStringIndex(body)
	require.NotNilf(t, opening, "no <form> matching %s in:\n%s", pattern, body)
	element, _, _ := strings.Cut(body[opening[0]:], "</form>")
	return element
}

func read(t *testing.T, browser *gohttp.Client, req *gohttp.Request) htmlPage {
	t.Helper()
	resp, err := browser.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	// resp.Request is the last request in the redirect chain, so its URL is the page's own.
	return htmlPage{url: resp.Request.URL, status: resp.StatusCode, body: string(body)}
}

func firstSubmatch(t *testing.T, body, pattern string) string {
	t.Helper()
	match := regexp.MustCompile(pattern).FindStringSubmatch(body)
	require.Lenf(t, match, 2, "nothing matched %s in:\n%s", pattern, body)
	return match[1]
}

// panelLogin signs a browser in to meshStack's panel, so that a CLI login after it finds a keycloak
// session it did not create.
func panelLogin(t *testing.T, issuer, username, password string) *gohttp.Client {
	t.Helper()
	const panelRedirect = "http://127.0.0.1:1/panel"
	browser := newBrowser(t)
	browser.CheckRedirect = func(req *gohttp.Request, _ []*gohttp.Request) error {
		if strings.HasPrefix(req.URL.String(), panelRedirect) {
			return gohttp.ErrUseLastResponse
		}
		return nil
	}
	challengeOfUnredeemedCode := sha256.Sum256([]byte(rand.Text()))
	authorize := url.Values{
		"client_id": {"meshfed-oidc"}, "response_type": {"code"}, "scope": {"openid"}, "redirect_uri": {panelRedirect},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(challengeOfUnredeemedCode[:])},
		"code_challenge_method": {"S256"},
	}
	page := fetch(t, browser, issuer+"/protocol/openid-connect/auth?"+authorize.Encode())
	page = submitForm(t, browser, page, `id="kc-form-login"`, url.Values{
		"username": {username}, "password": {password}, "credentialId": {""},
	})
	require.NotContainsf(t, page.body, "kc-form-login", "keycloak refused the panel login of %s: %s", username, keycloakFeedback(page.body))
	browser.CheckRedirect = nil
	return browser
}
