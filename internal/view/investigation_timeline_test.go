// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package view

import (
	"strings"
	"testing"
	"time"

	"github.com/derailed/k9s/internal/inspect"
	"github.com/stretchr/testify/require"
)

func TestIncidentTimelineKeepsAggregatesUnknownTimesAndCoverage(t *testing.T) {
	at := time.Date(2026, 4, 5, 1, 2, 3, 0, time.UTC)
	code := int64(137)
	snapshot := &inspect.Investigation{
		Events:     []inspect.InvestigationEvent{{Type: "Warning", Reason: "BackOff", Count: 3, LastObserved: at, Message: "Retrying\n container"}},
		Conditions: []inspect.InvestigationCondition{{Type: "Ready", Status: "False", Adverse: true, TransitionAt: at.Add(-24 * time.Hour)}, {Type: "UnknownTime"}},
		Containers: []inspect.InvestigationContainer{{Pod: "web", Name: "api", LastTermination: &inspect.ContainerTermination{Reason: "OOMKilled", ExitCode: &code, FinishedAt: at.Add(-time.Minute)}}},
		Coverage:   []inspect.InvestigationCoverage{{Source: "events", State: "denied"}},
	}
	text := investigationTimeline(snapshot, 100, true)
	require.Contains(t, text, "4 records   3 flagged")
	require.Contains(t, text, "coverage incomplete")
	require.Contains(t, text, "Retrying container")
	require.Equal(t, 1, strings.Count(text, "BackOff"))
	index := 0
	for _, part := range []string{"UTC  2026-04-05", "BackOff  x3", "OOMKilled", "web/api", "UTC  2026-04-04", "Ready=False", "TIME UNKNOWN", "UnknownTime"} {
		next := strings.Index(text, part)
		require.Greater(t, next, index, part)
		index = next
	}
	require.Contains(t, investigationTimeline(&inspect.Investigation{}, 60, false), "No records")
}
