// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package ui

import (
	"context"
	"fmt"
	"testing"

	"github.com/derailed/k9s/internal"
	"github.com/derailed/k9s/internal/client"
	"github.com/derailed/k9s/internal/config"
	"github.com/derailed/k9s/internal/model1"
	"github.com/derailed/k9s/internal/render"
	"github.com/derailed/tcell/v2"
)

// Use the Pod header and names long enough to force suffix preservation.
// Time the prepared table and simulated screen, excluding Kubernetes and terminal I/O.
func BenchmarkExplorerPods(b *testing.B) {
	gvr := client.NewGVR("v1/pods")
	header := render.NewPod().Header("apps")
	events := model1.NewRowEvents(10000)
	for i := range 10000 {
		name := fmt.Sprintf("checkout-payment-reconciliation-5ff96bdb65-%05d", i)
		f := make(model1.Fields, len(header))
		for j, col := range header {
			switch col.Name {
			case "NAMESPACE":
				f[j] = "apps"
			case "NAME":
				f[j] = name
			case "READY":
				f[j] = "1/1"
			case explorerStatus:
				f[j] = render.PhaseRunning
			case "RESTARTS":
				f[j] = "0"
			case "AGE":
				f[j] = "12m"
			case "NODE":
				f[j] = fmt.Sprintf("worker-%03d", i%100)
			case "IP":
				f[j] = fmt.Sprintf("10.0.%d.%d", i/250, i%250+1)
			case "CPU":
				f[j] = "42"
			case "MEM":
				f[j] = "128"
			}
		}
		events.Add(model1.RowEvent{Row: model1.Row{ID: "apps/" + name, Fields: f}})
	}
	data := model1.NewTableDataFull(gvr, "apps", header, events)
	table := NewTable(gvr)
	table.Init(context.WithValue(context.Background(), internal.KeyStyles, config.NewStyles()))
	table.EnableExplorer()
	table.SetLiteralFields(true)
	table.SetColorerFn(render.NewPod().ColorerFunc())
	table.SetRect(0, 0, 160, 40)
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		b.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(160, 40)
	table.Draw(screen)
	cdata := table.Update(data, true)
	table.UpdateUI(cdata, data)
	table.Draw(screen)
	if table.GetRowCount() != 10001 {
		b.Fatal(table.GetRowCount())
	}
	b.Run("Refresh", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			table.UpdateUI(cdata, data)
			table.Draw(screen)
		}
	})
	b.Run("ChangedSnapshot", func(b *testing.B) {
		b.ReportAllocs()
		for i := range b.N {
			snapshot := data.Clone()
			re, _ := snapshot.RowAt(i % 10000)
			idx, _ := header.IndexOf("STATUS", true)
			re.Row.Fields[idx] = render.PhaseCrashLoop
			table.UpdateUI(table.Update(snapshot, true), snapshot)
			table.Draw(screen)
		}
	})
	b.Run("Cursor", func(b *testing.B) {
		b.ReportAllocs()
		for i := range b.N {
			table.Select(i%10000+1, 0)
			table.Draw(screen)
		}
	})
}
