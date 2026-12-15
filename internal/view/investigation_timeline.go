// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package view

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/derailed/k9s/internal/inspect"
)

const timelineCommand = "timeline"
const timelineTab = 5

type timelinePoint struct {
	at                          time.Time
	source, description, detail string
	flagged                     bool
}

// Build from the bounded inspection projection. An aggregated event contributes
// one observation at its last reported time, never a fabricated series.
func incidentPoints(i *inspect.Investigation) []timelinePoint {
	points := make([]timelinePoint, 0, len(i.Events)+len(i.Conditions)+len(i.Containers))
	for _, e := range i.Events {
		label := strings.TrimSpace(e.Type + "  " + e.Reason)
		if e.Count > 1 {
			label += fmt.Sprintf("  x%d", e.Count)
		}
		points = append(points, timelinePoint{e.LastObserved, "Event", label, e.Message, strings.EqualFold(e.Type, "Warning")})
	}
	for _, c := range i.Conditions {
		points = append(points, timelinePoint{c.TransitionAt, "Condition", c.Type + "=" + c.Status, c.Reason, c.Adverse})
	}
	for n := range i.Containers {
		c := &i.Containers[n]
		name := c.Name
		if c.Pod != "" && c.Pod != i.Identity.Name {
			name = c.Pod + "/" + name
		}
		for j, term := range []*inspect.ContainerTermination{c.CurrentTermination, c.LastTermination} {
			if term == nil {
				continue
			}
			label := "Exit"
			if j > 0 {
				label = "Prev exit"
			}
			points = append(points, timelinePoint{term.FinishedAt, label, term.Label() + "  " + name, "", term.ExitCode != nil && *term.ExitCode != 0})
		}
	}
	sort.SliceStable(points, func(a, b int) bool { return points[a].at.After(points[b].at) })
	return points
}

func investigationTimeline(i *inspect.Investigation, width int, plain bool) string {
	points := incidentPoints(i)
	var b strings.Builder
	line := func(s string) { fmt.Fprintln(&b, fitInvestigation(s, width)) }
	flagged, gaps := 0, 0
	for _, p := range points {
		if p.flagged {
			flagged++
		}
	}
	for _, source := range i.Coverage {
		if source.State != inspect.ObservationComplete && strings.HasPrefix(source.Source, "events") {
			gaps++
		}
	}
	line(fmt.Sprintf("INCIDENT TIMELINE   %d records   %d flagged", len(points), flagged))
	line("Latest first · event counts grouped · partial history")
	if gaps > 0 {
		line("[?] Event coverage incomplete · 5 Evidence")
	}
	if len(points) == 0 {
		line("[?] No records in this observation")
		return b.String()
	}
	day := ""
	for _, p := range points {
		group, stamp := "TIME UNKNOWN", "--:--:--"
		if !p.at.IsZero() {
			group, stamp = "UTC  "+p.at.UTC().Format("2006-01-02"), p.at.UTC().Format("15:04:05")
		}
		if group != day {
			day = group
			line("")
			line(day)
		}
		marker := "    "
		if p.flagged {
			marker = "[~] "
		}
		joint := "│"
		if plain {
			joint = "|"
		}
		line(fmt.Sprintf("%s%s %s %-9s  %s", marker, stamp, joint, p.source, p.description))
		if p.detail != "" {
			line("             " + joint + " " + strings.Join(strings.Fields(p.detail), " "))
		}
	}
	line("")
	line("3 Events · 2 Containers · 5 Evidence")
	line("Reported times can differ across nodes.")
	return b.String()
}
