// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package view

import (
	"testing"

	"github.com/derailed/k9s/internal/config/mock"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestQuickLookLimitsContainerFacts(t *testing.T) {
	terminated := map[string]any{"terminated": map[string]any{"exitCode": int64(137), "reason": "OOMKilled", "message": "private termination message"}}
	obj := &unstructured.Unstructured{Object: map[string]any{
		"spec": map[string]any{"env": "private info"},
		"status": map[string]any{"containerStatuses": []any{
			map[string]any{"name": "web", "lastState": terminated},
			map[string]any{"name": "cache", "state": terminated, "lastState": terminated},
			map[string]any{"name": "other", "state": terminated},
		}},
	}}
	require.Equal(t, []string{"web   Last exit 137   OOMKilled", "cache   Last exit 137   OOMKilled"}, containerFacts(obj))
}

func TestResourceTabsDoNotFollowContextChanges(t *testing.T) {
	a := NewApp(mock.NewMockConfig(t))
	a.resourceTabs = resourceTabSet{context: "different-cluster", slots: make([]resourceTab, 3), active: 2}
	current := a.currentTabs()
	require.Len(t, current.slots, 1)
	require.Zero(t, current.active)
	a.resourceTabs.context = a.Config.ActiveContextName()
	require.Len(t, a.currentTabs().slots, 3)
	a.clearHistory()
	require.Empty(t, a.resourceTabs.slots)
}
