package testacc

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"log/slog"
	gohttp "net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/meshcloud/meshstack-cli/client"
	"github.com/meshcloud/meshstack-cli/client/http"
	"github.com/meshcloud/meshstack-cli/client/openapi"
	"github.com/meshcloud/meshstack-cli/client/types/xurl"
	"github.com/meshcloud/meshstack-cli/cmd/internal"
	"github.com/meshcloud/meshstack-cli/internal/apidocs"
	"github.com/meshcloud/meshstack-cli/internal/json"
	"github.com/meshcloud/meshstack-cli/internal/logs"
	"github.com/meshcloud/meshstack-cli/pkg/auth"
)

// getExceptions adapt the GET of a path template where the API docs do not say enough to send it,
// or skip it.
var getExceptions = map[openapi.PathTemplate]getException{
	"/api/meshobjects/meshbuildingblockdefinitionversions": {
		query: map[string]objectField{"buildingBlockDefinitionUuid": {"meshBuildingBlockDefinition", "uuid"}},
	},
	"/api/meshobjects/meshbuildingblockruns": {
		query: map[string]objectField{"buildingBlockUuid": {"meshBuildingBlock", "uuid"}},
	},
	"/api/meshobjects/meshbuildingblockruns/{buildingBlockRun}/artifact": {
		skip: "answers 403 to a user login; the building block runner's acceptance tests cover it",
	},
	"/api/meshobjects/meshbuildingblockruns/{buildingBlockRun}/plan-artifact": {
		skip: "the API docs say it is in development, and answers 404 in normal operation",
	},
}

type getException struct {
	// query fills a query parameter that the list requires, and the API docs do not mark as required.
	query map[string]objectField
	// skip sends no GET, for the reason it gives.
	skip string
}

// objectField is a field of the metadata of the first object of a kind.
type objectField struct {
	kind, field string
}

func everyGetOperationAnswers(c *cli) func(*testing.T) {
	return func(t *testing.T) {
		spec := c.apiDocsOf(t)
		objects := firstObjects{spec: spec, meshStack: c.client(t)}
		gets, err := spec.Select(openapi.Selector{Method: gohttp.MethodGet})
		require.NoError(t, err)
		require.NotEmpty(t, gets.Operations, "the API docs list no GET operation, so this test would pass without sending one")
		for _, operation := range gets.Operations {
			t.Run(strings.TrimSpace("GET "+string(operation.PathTemplate)+" "+operation.LatestApiVersion().String()), func(t *testing.T) {
				t.Parallel()
				exception := getExceptions[operation.PathTemplate]
				if exception.skip != "" {
					t.Skip(exception.skip)
				}
				send := func() (getRequest, int, string) {
					r, skip, err := objects.fill(t.Context(), operation, exception)
					require.NoError(t, err)
					if skip != "" {
						t.Skip(skip)
					}
					status, body, err := objects.get(t.Context(), r, operation)
					require.NoError(t, err)
					return r, status, body
				}
				r, status, body := send()
				if status == gohttp.StatusNotFound {
					objects.forget()
					r, status, body = send()
				}
				assert.Truef(t, status >= 200 && status < 300, "GET %s answered %d: %s", r, status, body)
			})
		}
	}
}

type organizationAdminLogin struct {
	devLogin

	workspace string
}

func organizationAdmin(t *testing.T, logins []devLogin) organizationAdminLogin {
	t.Helper()
	for _, login := range logins {
		for workspace, role := range login.Workspaces {
			if role == "Organization Admin" {
				return organizationAdminLogin{login, workspace}
			}
		}
	}
	t.Fatalf("%s carries no login with the role Organization Admin", envTestUsers)
	return organizationAdminLogin{}
}

func (c *cli) apiDocsOf(t *testing.T) openapi.Spec {
	t.Helper()
	t.Setenv(envConfigDir, t.TempDir())
	captured := logs.Capture(t)
	spec, err := apidocs.Load(t.Context(), apidocs.Options{
		Sources:  internal.SettingSources(),
		Client:   internal.ResolveClientOptions().HttpClient(),
		Endpoint: xurl.MustParsef("%s", c.endpoint),
		Version:  internal.Version,
	})
	require.NoError(t, err)
	require.Empty(t, captured.Lines(slog.LevelWarn))
	return spec
}

// client resolves the credential the login stored, as any command after it would.
func (c *cli) client(t *testing.T) client.Client {
	t.Helper()
	c.applyEnv()
	meshStack, err := auth.ResolveClient(t.Context(), auth.ResolveClientOptions{
		Version:    "testacc",
		GitHubRepo: "meshcloud/meshstack-cli",
	})
	require.NoError(t, err)
	return meshStack
}

type getRequest struct {
	path  string
	query url.Values
}

func (r getRequest) String() string {
	if len(r.query) == 0 {
		return r.path
	}
	return r.path + "?" + r.query.Encode()
}

// firstObjects lists each kind once, in its latest version, and keeps the first object of the list
// until forget, for GETs that run in parallel. It returns errors rather than fail a test, because
// the test that lists a kind first may not be the one the object is for.
type firstObjects struct {
	spec      openapi.Spec
	meshStack client.Client

	mu     sync.Mutex
	listed map[string]func() listed
}

type listed struct {
	metadata map[string]string
	// none says why there is no metadata.
	none string
}

func (o *firstObjects) get(ctx context.Context, r getRequest, operation openapi.Operation) (int, string, error) {
	options := []http.RequestOption{http.WithUrlQuery(r.query)}
	if mediaType, ok := operation.LatestMediaType(); ok {
		options = append(options, http.WithHeader("Accept", mediaType.Name))
	}
	body, err := http.ReadAllBody(o.meshStack.HttpClient.DoRequest(ctx, gohttp.MethodGet, o.meshStack.Endpoint.JoinPath(r.path), options...))
	if httpErr, ok := errors.AsType[client.HttpError](err); ok {
		return httpErr.StatusCode, string(httpErr.ResponseBody), nil
	}
	return gohttp.StatusOK, string(body), err
}

// fill replaces each path parameter by a field of the first object's metadata. skip says why there
// is no request to send.
func (o *firstObjects) fill(ctx context.Context, operation openapi.Operation, exception getException) (r getRequest, skip string, err error) {
	doc, err := o.spec.Doc(operation)
	if err != nil {
		return r, "", err
	}
	segments := strings.Split(string(operation.PathTemplate), "/")
	for i, segment := range segments {
		parameter, isParameter := strings.CutPrefix(segment, "{")
		if !isParameter {
			continue
		}
		parameter = strings.TrimSuffix(parameter, "}")
		first := o.first(ctx, operation.Kind)
		if first.metadata == nil {
			return r, first.none, nil
		}
		documented := slices.IndexFunc(doc.Parameters, func(p openapi.Parameter) bool { return p.In == "path" && p.Name == parameter })
		if documented < 0 {
			return r, "", fmt.Errorf("the API docs do not document %s", segment)
		}
		value, err := parameterValue(doc.Parameters[documented], first.metadata)
		if err != nil {
			return r, "", fmt.Errorf("%s of %s: %w", segment, operation.Kind, err)
		}
		segments[i] = url.PathEscape(value)
	}
	r.path = strings.Join(segments, "/")
	for parameter, from := range exception.query {
		first := o.first(ctx, from.kind)
		if first.metadata[from.field] == "" {
			return r, cmp.Or(first.none, fmt.Sprintf("the first %s has no metadata.%s", from.kind, from.field)), nil
		}
		if r.query == nil {
			r.query = url.Values{}
		}
		r.query.Set(parameter, first.metadata[from.field])
	}
	return r, "", nil
}

var metadataFieldRe = regexp.MustCompile(`\{metadata\.(\w+)\}`)

func parameterValue(parameter openapi.Parameter, metadata map[string]string) (string, error) {
	template := parameter.PathKey
	if !strings.Contains(template, "{") {
		template = "{" + template + "}"
	}
	var err error
	value := metadataFieldRe.ReplaceAllStringFunc(template, func(field string) string {
		value := metadata[metadataFieldRe.FindStringSubmatch(field)[1]]
		if value == "" {
			err = fmt.Errorf("the metadata has no %s: %v", field, metadata)
		}
		return value
	})
	if value == template {
		return "", fmt.Errorf("x-meshstack-path-key names no metadata field: %q", parameter.PathKey)
	}
	return value, err
}

// first lists a kind outside the lock, because the list of one kind can take its query from the
// first object of another.
func (o *firstObjects) first(ctx context.Context, kind string) listed {
	o.mu.Lock()
	if o.listed == nil {
		o.listed = map[string]func() listed{}
	}
	list, ok := o.listed[kind]
	if !ok {
		list = sync.OnceValue(func() listed { return o.list(ctx, kind) })
		o.listed[kind] = list
	}
	o.mu.Unlock()
	return list()
}

func (o *firstObjects) forget() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.listed = nil
}

func (o *firstObjects) list(ctx context.Context, kind string) listed {
	selected, err := o.spec.Select(openapi.Selector{Kind: kind, Action: "list"})
	if err != nil {
		return listed{none: err.Error()}
	}
	if len(selected.Operations) == 0 {
		return listed{none: "the API docs list no list of " + kind}
	}
	list := selected.Operations[0]
	r, skip, err := o.fill(ctx, list, getExceptions[list.PathTemplate])
	if err != nil || skip != "" {
		return listed{none: cmp.Or(skip, fmt.Sprint(err))}
	}
	status, body, err := o.get(ctx, r, list)
	if err != nil {
		return listed{none: fmt.Sprintf("the list of %s failed: %s", kind, err)}
	}
	if status != gohttp.StatusOK {
		return listed{none: fmt.Sprintf("the list of %s answered %d", kind, status)}
	}
	var page struct {
		Embedded map[string][]struct {
			Metadata map[string]jsontext.Value `json:"metadata"`
		} `json:"_embedded"`
	}
	if err := json.Unmarshal([]byte(body), &page); err != nil {
		return listed{none: fmt.Sprintf("the list of %s does not decode: %s", kind, err)}
	}
	for _, objects := range page.Embedded {
		if len(objects) == 0 {
			continue
		}
		metadata := map[string]string{}
		for name, value := range objects[0].Metadata {
			var text string
			if json.Unmarshal(value, &text) == nil {
				metadata[name] = text
			}
		}
		return listed{metadata: metadata}
	}
	return listed{none: fmt.Sprintf("the list of %s answered no object", kind)}
}
