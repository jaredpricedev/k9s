// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package view

import (
	"testing"
	"time"

	"github.com/derailed/k9s/internal/observability"
	"github.com/stretchr/testify/require"
)

func TestHistoryGraphPreservesTimeGapsAndZero(t *testing.T) {
	start := time.Now()
	r := observability.Request{Start: start, End: start.Add(24 * time.Minute)}
	samples := []observability.Sample{
		{Timestamp: start.Add(-time.Minute), Value: 100},
		{Timestamp: start, Value: 0},
		{Timestamp: start.Add(time.Minute), Value: 8},
		{Timestamp: start.Add(90 * time.Second), Value: 2},
		{Timestamp: r.End, Value: 1},
	}
	require.Equal(t, "\n  |.@                     :| peak 8", historyGraph(&r, samples, true))
	require.Contains(t, historyGraph(&r, samples, false), ".█ ")
	require.Empty(t, historyGraph(&r, nil, true))
	require.Empty(t, historyGraph(&observability.Request{}, samples, true))
}
