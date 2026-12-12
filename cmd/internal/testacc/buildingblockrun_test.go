package testacc

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func followOfAFinishedRunWritesItsLogsAndEnds(c *cli, buildingBlock string) func(*testing.T) {
	return func(t *testing.T) {
		runs, err := c.run("", "buildingblockrun", "list", "--building-block", buildingBlock, "--limit", "20", "-o", "ndjson")
		require.NoErrorf(t, err, "the runs could not be listed:\n%s", runs)
		runUuid, status := firstFinishedRun(runs)
		require.NotEmptyf(t, runUuid, "building block %s has no finished run to follow:\n%s", buildingBlock, runs)

		logs, err := c.run("", "buildingblockrun", "logs", runUuid, "-o", "ndjson")
		require.NoErrorf(t, err, "the logs could not be read:\n%s", logs)
		followed, err := c.run("", "buildingblockrun", "logs", runUuid, "--follow")

		switch status {
		case "SUCCEEDED":
			require.NoErrorf(t, err, "following a succeeded run failed:\n%s", followed)
		default:
			require.Errorf(t, err, "following a %s run ended in exit status 0:\n%s", status, followed)
			assert.Contains(t, err.Error(), runUuid)
		}
		for _, step := range stepsOf(t, logs) {
			assert.Contains(t, followed, step.DisplayName+": "+step.Status+"\n")
		}
	}
}

func firstFinishedRun(ndjson string) (runUuid, status string) {
	for _, run := range ndjsonObjects[struct {
		Metadata struct {
			Uuid string `json:"uuid"`
		} `json:"metadata"`
		Status string `json:"status"`
	}](ndjson) {
		if run.Metadata.Uuid != "" && slices.Contains([]string{"SUCCEEDED", "FAILED"}, run.Status) {
			return run.Metadata.Uuid, run.Status
		}
	}
	return "", ""
}

type stepLog struct {
	DisplayName string `json:"displayName"`
	Status      string `json:"status"`
}

func stepsOf(t *testing.T, ndjson string) []stepLog {
	t.Helper()
	logs := ndjsonObjects[struct {
		Steps []stepLog `json:"steps"`
	}](ndjson)
	require.NotEmptyf(t, logs, "the logs command wrote no JSON:\n%s", ndjson)
	return logs[0].Steps
}
