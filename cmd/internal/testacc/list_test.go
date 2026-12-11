package testacc

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/meshcloud/meshstack-cli/internal/json"
)

// listingKeepsToTheDefaultWorkspace needs a login that stored a default workspace, as a login that
// selects one does.
func listingKeepsToTheDefaultWorkspace(c *cli) func(*testing.T) {
	return func(t *testing.T) {
		profiles, err := os.ReadFile(c.profilesJson())
		require.NoError(t, err)
		var stored struct {
			Profiles map[string]struct {
				DefaultWorkspace string `json:"default_workspace"`
			} `json:"profiles"`
		}
		require.NoError(t, json.Unmarshal(profiles, &stored))
		defaultWorkspace := stored.Profiles[defaultProfile].DefaultWorkspace
		require.NotEmptyf(t, defaultWorkspace, "the login stored no default workspace:\n%s", profiles)

		output, err := c.run("", "buildingblock", "list", "--limit", "unlimited", "-o", "ndjson")
		require.NoErrorf(t, err, "the building block list failed:\n%s", output)
		for _, block := range ndjsonObjects[struct {
			Metadata struct {
				OwnedByWorkspace string `json:"ownedByWorkspace"`
			} `json:"metadata"`
		}](output) {
			assert.Equal(t, defaultWorkspace, block.Metadata.OwnedByWorkspace, "the list holds a building block of another workspace")
		}
	}
}

// everyListCommandAnswers covers what everyGetOperationAnswers does not: a list command sends query
// parameters of its own on top of those the API docs describe, such as the sort that keeps its pages
// stable.
func everyListCommandAnswers(c *cli) func(*testing.T) {
	return func(t *testing.T) {
		list := func(args ...string) string {
			t.Helper()
			output, err := c.run("", append(args, "--limit", "1", "-o", "ndjson")...)
			assert.NoErrorf(t, err, "meshstack %s failed:\n%s", strings.Join(args, " "), output)
			return output
		}
		list("workspace", "list")
		list("buildingblock", "list")
		runs := list("buildingblockrun", "list")
		list("eventlog", "list")
		list("buildingblockdefinition", "list", "--include-all-published=false")
		list("buildingblockdefinition", "marketplace")

		runsOfTheWorkspace := ndjsonObjects[struct {
			Spec struct {
				BuildingBlockDefinition struct {
					Uuid string `json:"uuid"`
				} `json:"buildingBlockDefinition"`
			} `json:"spec"`
		}](runs)
		require.NotEmptyf(t, runsOfTheWorkspace, "the run list of the workspace listed no run:\n%s", runs)
		list("buildingblockdefinitionversion", "list", "--definition", runsOfTheWorkspace[0].Spec.BuildingBlockDefinition.Uuid)
	}
}
