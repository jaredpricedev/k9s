// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.
package view

import (
	"context"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/derailed/k9s/internal/client"
	"github.com/derailed/k9s/internal/config/mock"
	"github.com/derailed/k9s/internal/fleet"
	"github.com/derailed/k9s/internal/model"
	"github.com/derailed/k9s/internal/ui"
	"github.com/derailed/k9s/internal/watch"
	"github.com/derailed/tcell/v2"
	"github.com/stretchr/testify/require"
	"k8s.io/cli-runtime/pkg/genericclioptions"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/tools/clientcmd/api"
)

const (
	fleetActorPrimaryContext = "primary"
	fleetActorPeerContext    = "peer"
	fleetAvailableField      = "availableReplicas"
	fleetReadyField          = "readyReplicas"
)

func fleetViewFixture(t *testing.T) *fleetWorkspace {
	t.Helper()
	app := NewApp(mock.NewMockConfig(t))
	target := SelectedResourceTarget{Context: app.Config.ActiveContextName(), GVR: client.DpGVR, Namespace: "apps", Name: "api", UID: "primary-uid"}
	scope := fleet.Scope{Contexts: [2]string{target.Context, fleetActorPeerContext}, GVR: target.GVR.GVR(), Namespace: target.Namespace, Name: target.Name, PrimaryUID: target.UID}
	v := &fleetWorkspace{Details: NewDetails(app, "Fleet facts", target.Path(), contentInspection, true), target: target, scope: scope, destinationRevision: app.Config.DestinationRevision()}
	require.NoError(t, v.Init(t.Context()))
	t.Cleanup(v.Stop)
	now := time.Now()
	snapshot := &fleet.Snapshot{Scope: scope, CapturedAt: now}
	for i, name := range scope.Contexts {
		snapshot.Observations[i] = fleet.Observation{Context: name, Namespace: "apps", Name: "api", UID: "uid", ResourceVersion: "7", CapturedAt: now, State: "captured facts", Authority: "https://api.test", Facts: []fleet.Fact{{Category: "declared image (template)", Name: "api", Value: "api:v2"}}}
	}
	v.accept(snapshot, nil)
	return v
}
func TestFleetNativeFramesAndInput(t *testing.T) {
	v := fleetViewFixture(t)
	for _, size := range [][2]int{{120, 34}, {80, 24}, {60, 24}, {40, 12}, {40, 8}, {80, 24}} {
		frame := drawnText(t, v, size[0], size[1])
		if size[1] < ui.MinTaskHeight {
			require.Contains(t, frame, "View too small")
			continue
		}
		require.Contains(t, frame, "Fleet facts / apps/api")
		require.Contains(t, frame, "r refresh")
		require.Contains(t, frame, "Esc back")
		require.Contains(t, frame, "captured facts")
	}
	calls := 0
	v.loader = func(context.Context, fleet.Scope) (*fleet.Snapshot, error) { calls++; return nil, nil }
	v.cmdBuff.SetActive(true)
	action, _ := v.actions.Get(ui.KeyR)
	event := tcell.NewEventKey(tcell.KeyRune, 'r', tcell.ModNone)
	require.Equal(t, event, action.Action(event))
	require.Zero(t, calls)
}
func TestFleetRetainsIndependentFailedRefreshAndSearchScroll(t *testing.T) {
	v := fleetViewFixture(t)
	prior := v.snapshot
	v.BufferCompleted("api", "")
	v.text.ScrollTo(2, 0)
	v.accept(nil, errors.New("unavailable"))
	require.Same(t, prior, v.snapshot)
	require.Equal(t, "api", v.inspectionQuery)
	fresh := *prior
	fresh.Observations[1] = fleet.Observation{Context: fleetActorPeerContext, State: "denied"}
	v.accept(&fresh, nil)
	require.Contains(t, v.snapshot.Observations[1].State, "Retained; refresh denied")
	require.NotEmpty(t, v.snapshot.Observations[0].Facts)
	require.NotEmpty(t, v.snapshot.Observations[1].Facts)
}

func TestFleetRefreshRetainsOnlyTransientFailures(t *testing.T) {
	v := fleetViewFixture(t)
	priorSnapshot := v.snapshot
	priorPrimary := priorSnapshot.Observations[0]
	fresh := *priorSnapshot
	fresh.Observations[0] = fleet.Observation{Context: fleetActorPrimaryContext, State: "primary replaced; reopen selection", UID: "replacement-uid"}
	v.accept(&fresh, nil)
	require.Equal(t, "replacement-uid", string(v.snapshot.Observations[0].UID))
	require.Empty(t, v.snapshot.Observations[0].Facts)
	require.Equal(t, "primary-uid", string(v.scope.PrimaryUID))
	require.Equal(t, "primary-uid", string(v.target.UID))

	for _, state := range []string{"named object absent", "unexpected object identity"} {
		fresh = *priorSnapshot
		fresh.Observations[0] = fleet.Observation{Context: fleetActorPrimaryContext, State: state}
		v.accept(&fresh, nil)
		require.Empty(t, v.snapshot.Observations[0].Facts, state)
		require.Equal(t, state, v.snapshot.Observations[0].State)
	}

	v.snapshot = priorSnapshot
	for _, state := range []string{"denied", "authentication unavailable", "timeout", "canceled", "actor unavailable", "read/setup unavailable (unexpected API or transport response)"} {
		v.snapshot = priorSnapshot
		fresh = *priorSnapshot
		fresh.Observations[0] = fleet.Observation{Context: fleetActorPrimaryContext, State: state}
		v.accept(&fresh, nil)
		require.Equal(t, priorPrimary.Facts, v.snapshot.Observations[0].Facts, state)
		require.Equal(t, priorPrimary.UID, v.snapshot.Observations[0].UID, state)
	}
}
func TestFleetDisconnectedRetentionAndStopCancel(t *testing.T) {
	v := fleetViewFixture(t)
	require.True(t, retainedDisconnectedWorkspace(v))
	ctx, cancel := context.WithCancel(t.Context())
	v.cancel = cancel
	generation := v.generation
	v.Stop()
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	require.Greater(t, v.generation, generation)
	require.False(t, v.active)
}

func TestFleetRealDisconnectedPollerRetainsWorkspace(t *testing.T) {
	v := fleetViewFixture(t)
	a := v.app
	conn := &disconnectedWorkspaceConnection{Connection: mock.NewMockConnection()}
	a.Config.SetConnection(conn)
	a.factory = watch.NewFactory(conn)
	a.clusterModel = model.NewClusterInfo(a.factory, "test", a.Config.K9s)
	a.Config.K9s.MaxConnRetry = 1
	a.Content.Push(v)
	prior := v.snapshot
	for range 3 {
		require.NoError(t, a.refreshCluster(t.Context()))
		require.Same(t, v, a.Content.Top())
		require.Same(t, prior, v.snapshot)
	}
	require.Greater(t, atomic.LoadInt32(&a.conRetry), a.Config.K9s.MaxConnRetry)
}

func TestFleetStaleDestinationAndGenerationGuards(t *testing.T) {
	v := fleetViewFixture(t)
	v.app.Content.Push(v)
	v.active = true
	v.generation = 3
	require.True(t, v.accepts(3))
	require.False(t, v.accepts(2))
	calls := 0
	v.loader = func(context.Context, fleet.Scope) (*fleet.Snapshot, error) { calls++; return nil, nil }
	v.destinationRevision++
	require.False(t, v.accepts(3))
	prior := v.snapshot
	v.refresh()
	require.Zero(t, calls)
	require.Same(t, prior, v.snapshot)
	require.Contains(t, v.failure, "Destination changed")
	v.destinationRevision--
	v.active = false
	require.False(t, v.accepts(3))
}

func TestFleetActorSnapshotsNeverSwitchGlobalContext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	raw := api.NewConfig()
	raw.CurrentContext = fleetActorPrimaryContext
	raw.Clusters["first"] = &api.Cluster{Server: "https://primary.test"}
	raw.Clusters["second"] = &api.Cluster{Server: "https://peer.test"}
	raw.Contexts[fleetActorPrimaryContext] = &api.Context{Cluster: "first"}
	raw.Contexts[fleetActorPeerContext] = &api.Context{Cluster: "second"}
	require.NoError(t, clientcmd.WriteToFile(*raw, path))
	flags := genericclioptions.NewConfigFlags(false)
	*flags.KubeConfig = path
	*flags.Context = fleetActorPrimaryContext
	cfg := client.NewConfig(flags)
	scope := &fleet.Scope{Contexts: [2]string{fleetActorPrimaryContext, fleetActorPeerContext}}
	factory := fleetActorFactory(cfg, scope)
	for i, name := range scope.Contexts {
		actor, err := factory(t.Context(), name)
		require.NoError(t, err)
		require.NotNil(t, actor.Reader)
		require.Equal(t, []string{"https://primary.test", "https://peer.test"}[i], actor.Authority)
	}
	require.Equal(t, fleetActorPrimaryContext, *cfg.Flags().Context)
	reloaded, err := clientcmd.LoadFromFile(path)
	require.NoError(t, err)
	require.Equal(t, fleetActorPrimaryContext, reloaded.CurrentContext)
}

func TestFleetComparisonMatchesFactsByKeyAndFiltersLocally(t *testing.T) {
	v := fleetViewFixture(t)
	fresh := *v.snapshot
	fresh.Observations[0].Context = fleetActorPrimaryContext
	fresh.Scope.Contexts[0] = fleetActorPrimaryContext
	v.scope.Contexts[0] = fleetActorPrimaryContext
	image := fresh.Observations[0].Facts[0]
	ready := fleet.Fact{Category: "reported status", Name: fleetReadyField, Value: "3"}
	extra := fleet.Fact{Category: "reported status", Name: fleetAvailableField, Value: "3"}
	fresh.Observations[0].Facts = []fleet.Fact{image, ready, extra}
	image.Value = "api:v3"
	fresh.Observations[1].Facts = []fleet.Fact{ready, image}
	v.accept(&fresh, nil)
	frame := drawnText(t, v, 120, 30)
	saveResponsiveFrame(t, "fleet-facts-120x30", frame)
	for _, want := range []string{"1 different", "1 equal", "1 unknown", "api:v2", "api:v3", "Not observed", fleetReadyField, fleetAvailableField} {
		require.Contains(t, frame, want)
	}
	v.loader = func(context.Context, fleet.Scope) (*fleet.Snapshot, error) { panic("view toggle must not collect") }
	action, ok := v.actions.Get(ui.KeyD)
	require.True(t, ok)
	key := tcell.NewEventKey(tcell.KeyRune, 'd', tcell.ModNone)
	v.cmdBuff.SetActive(true)
	require.Same(t, key, action.Action(key))
	require.False(t, v.differencesOnly)
	v.cmdBuff.SetActive(false)
	v.BufferCompleted("api", "")
	require.Nil(t, action.Action(key))
	require.Equal(t, "api", v.inspectionQuery)
	frame = drawnText(t, v, 80, 24)
	saveResponsiveFrame(t, "fleet-diff-80x24", frame)
	require.Regexp(t, `api:v2 +\| api:v3`, frame)
	require.Contains(t, frame, fleetAvailableField)
	require.NotContains(t, frame, fleetReadyField)
	require.Contains(t, frame, "d all fields")
	require.Nil(t, action.Action(key))
	require.Contains(t, drawnText(t, v, 120, 30), fleetReadyField)
}

func TestFleetComparisonPreservesLongValuesAndAmbiguousFields(t *testing.T) {
	v := fleetViewFixture(t)
	snapshot := *v.snapshot
	image := snapshot.Observations[0].Facts[0]
	image.Value = "registry.example.test/app@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	snapshot.Observations[0].Facts = []fleet.Fact{image, image}
	snapshot.Observations[1].NamespaceUID = "alias"
	snapshot.Observations[0].NamespaceUID = "alias"
	v.accept(&snapshot, nil)
	require.Equal(t, 1, v.comparison.unknown)
	require.Zero(t, v.comparison.differ)
	require.Contains(t, drawnText(t, v, 120, 30), "alias one cluster")
	require.Contains(t, v.text.GetText(true), image.Value)
}
