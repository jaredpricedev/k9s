// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.
package view

import (
	"testing"
	"time"

	"github.com/derailed/k9s/internal/workspace"
	"github.com/derailed/tcell/v2"
	"github.com/stretchr/testify/require"
)

func TestDailyInspectorKeepsDistinctFindingsAndUIDBoundaries(t *testing.T) {
	w := dailyWorkspaceFixture()
	w.mode = dailyWorkspaceQueueMode
	ref := workspaceFixtureRef("investigation-api")
	stale := ref
	stale.UID = "retired"
	w.snapshot = workspace.Snapshot{ObservedAt: time.Now(), Findings: []workspace.Finding{
		{Ref: ref, Kind: inspectionPodKind, Severity: "critical", Reason: testWorkspaceCrashLoopReason, Detail: "[red]ready check failed"},
		{Ref: ref, Kind: inspectionPodKind, Severity: "info", Reason: "PreviousOOMKilled", Detail: "Prior termination"},
		{Ref: stale, Kind: inspectionPodKind, Severity: "warning", Reason: "RetiredIdentity"},
	}}
	w.StylesChanged(w.app.Styles)
	frame := drawnText(t, w, 120, 30)
	saveResponsiveFrame(t, "daily-triage-120x30", frame)
	require.Contains(t, frame, "SAME UID IN SNAPSHOT")
	require.Contains(t, frame, "INFO  PreviousOOMKilled")
	require.Contains(t, frame, "[red]ready check failed")
	require.NotContains(t, w.detail.GetText(true), "RetiredIdentity")
	w.table.Select(2, 0)
	key := w.selectedKey()
	require.Contains(t, w.detail.GetText(true), "CRITICAL  CrashLoopBackOff")
	require.Contains(t, drawnText(t, w, 80, 24), "Prior termination")
	require.Equal(t, key, w.selectedKey())
	w.snapshot.Findings[1], w.snapshot.Findings[0] = w.snapshot.Findings[0], w.snapshot.Findings[1]
	require.Contains(t, drawnText(t, w, 136, 30), "Prior termination")
	require.Equal(t, key, w.selectedKey())
	require.Contains(t, w.footer.GetText(true), "1 / 3")
	w.prompting = true
	w.prompt.SetText("name:api")
	require.Contains(t, drawnText(t, w, 80, 24), "name:api")
	require.Equal(t, key, w.selectedKey())
}

func TestDailyInspectorCyclesLocallyAcrossTabShapes(t *testing.T) {
	w, _ := applicationWorkspaceFixture(t)
	drawnText(t, w, 136, 34)
	w.key(tcell.NewEventKey(tcell.KeyBacktab, 0, tcell.ModShift))
	require.Equal(t, dailyWorkspaceHistoryMode, w.mode)
	w.setMode(dailyWorkspaceScopesMode)
	require.Contains(t, w.detail.GetText(true), "NAMESPACES")
	w.setMode(dailyWorkspaceCoverageMode)
	require.Contains(t, w.detail.GetText(true), "COVERAGE")
	w.setMode(dailyWorkspaceQueueMode)
	require.Empty(t, w.rows)
	require.Contains(t, drawnText(t, w, 120, 30), "No findings observed")
	require.Nil(t, w.cancel)
}
