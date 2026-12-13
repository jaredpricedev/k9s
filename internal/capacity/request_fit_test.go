// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package capacity

import (
	"strings"
	"testing"
	"time"

	"github.com/derailed/k9s/internal/client"
	"github.com/derailed/k9s/internal/inspect"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
)

func TestRequestFitSeparatesMissingFromMeasuredZero(t *testing.T) {
	now := time.Now()
	pod := func(name, cpu string) Pod {
		return Pod{Identity: inspect.ResourceIdentity{Namespace: "apps", Name: name},
			Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("200m")},
			Usage: Usage{Complete: true, Sample: client.MetricSample{ObservedAt: now, State: client.MetricsAvailable},
				Values: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse(cpu), corev1.ResourceMemory: resource.MustParse("128Mi")}}}
	}
	s := Snapshot{Pods: []Pod{pod("idle", "0"), pod("hot", "300m"), pod("partial", "1"), pod("old", "2"), pod("done", "3")}}
	s.Pods[2].Usage.Complete = false
	s.Pods[3].Usage.Sample.ObservedAt = now.Add(-time.Hour)
	s.Pods[4].Terminal = true
	var b strings.Builder
	s.requestFit(&b, now)
	result := b.String()
	require.Contains(t, result, "2 of 4")
	require.Contains(t, result, "150.0%")
	require.Contains(t, result, "0.0%   0 / 200m")
	require.Contains(t, result, "128Mi used / no positive request")
	require.Contains(t, result, "[~] apps/hot")
	require.Less(t, strings.Index(result, "apps/hot"), strings.Index(result, "apps/idle"))
	require.Equal(t, 2, strings.Count(result, "No fresh complete sample"))
	require.NotContains(t, result, "apps/done")
	b.Reset()
	s.requestFit(&b, now.Add(time.Hour))
	require.NotContains(t, b.String(), "%")
}
