// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.
package view

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/derailed/k9s/internal/config"
	"github.com/derailed/k9s/internal/inspect"
	"github.com/derailed/k9s/internal/review"
	"github.com/derailed/k9s/internal/ui"
)

const (
	releaseTimeUTC = "15:04:05Z"
	releaseSearch  = "/ search"
	releaseRefresh = "r refresh"
)

func rolloutTabText(snapshot *review.RolloutSnapshot, tab, width int, selectedUID, recoveryUID string) string {
	switch tab {
	case 1:
		return rolloutRevisions(snapshot, width, selectedUID)
	case 2:
		return rolloutPods(snapshot, width)
	case rolloutRecoveryTab:
		return rolloutRecovery(snapshot, recoveryUID, width)
	case rolloutEvidenceTab:
		return rolloutEvidence(snapshot)
	default:
		return rolloutOverview(snapshot, width)
	}
}

// A meter compares one independent status count with its target. A surge
// can exceed the target and neither a missing count nor zero has a ratio.
func releaseMeter(label string, count, target *int64, width int) string {
	ratio := rolloutCount(count) + " / " + rolloutCount(target)
	prefix := fmt.Sprintf("%-10s ", label)
	if count == nil || target == nil || *target <= 0 || *count < 0 {
		return prefix + ratio
	}
	cells := min(36, width-len(prefix)-max(len(ratio), 10)-12)
	if cells < 6 {
		return prefix + ratio
	}
	filled, percent := cells, "100%"
	switch {
	case *count > *target:
		percent = ">100%"
	case *count < *target:
		filled = min(cells-1, int(float64(*count)*float64(cells)/float64(*target)))
		percent = fmt.Sprintf("%d%%", min(99, int(float64(*count)*100/float64(*target))))
	}
	return fmt.Sprintf("%s|%s%s|  %5s   %s", prefix, strings.Repeat("#", filled),
		strings.Repeat(".", cells-filled), percent, ratio)
}

func rolloutMeters(s *review.RolloutSnapshot, width int) string {
	return fmt.Sprintf("REPLICA COUNTS   DESIRED %s   TOTAL %s\n%s\n%s\n%s\n",
		rolloutCount(s.Desired), rolloutCount(s.Replicas),
		releaseMeter("UPDATED", s.Updated, s.Desired, width),
		releaseMeter("READY", s.Ready, s.Desired, width),
		releaseMeter("AVAILABLE", s.Available, s.Desired, width))
}

func rolloutOverview(snapshot *review.RolloutSnapshot, width int) string {
	var b strings.Builder
	state, reason := snapshot.Progress()
	fmt.Fprintf(&b, "ROLLOUT OBSERVATION   Generation %s · observed %s\n",
		rolloutCount(snapshot.Generation), rolloutCount(snapshot.ObservedGeneration))
	fmt.Fprintf(&b, "%s %s · %s\n\n", rolloutMarker(state), strings.ToUpper(state), reason)
	b.WriteString(rolloutMeters(snapshot, width))
	if snapshot.Misscheduled != nil {
		fmt.Fprintf(&b, "Misscheduled %d\n", *snapshot.Misscheduled)
	}
	if snapshot.Strategy != "" {
		fmt.Fprintf(&b, "Strategy %s", snapshot.Strategy)
		if snapshot.Partition != nil {
			fmt.Fprintf(&b, " · partition %d", *snapshot.Partition)
			if snapshot.StartOrdinal != nil {
				fmt.Fprintf(&b, " · first ordinal %d", *snapshot.StartOrdinal)
			}
		}
		b.WriteByte('\n')
	}
	if snapshot.CurrentRevision != "" || snapshot.UpdateRevision != "" {
		fmt.Fprintln(&b, fitInvestigation("Current "+rolloutKnown(snapshot.CurrentRevision)+" · update "+rolloutKnown(snapshot.UpdateRevision), width))
	}
	if snapshot.TemplateSHA256 != "" {
		fmt.Fprintf(&b, "Template SHA256 %s · %d declared config references/checksums\n",
			snapshot.TemplateSHA256[:min(12, len(snapshot.TemplateSHA256))], len(snapshot.Configuration))
	}
	b.WriteString("\nCONTROLLER CONDITIONS\n")
	if len(snapshot.Conditions) == 0 {
		b.WriteString("[?] No conditions retained; absence does not establish health.\n")
	}
	for _, condition := range snapshot.Conditions[:min(3, len(snapshot.Conditions))] {
		fmt.Fprintln(&b, fitInvestigation(condition.Type+"="+condition.Status+" · "+condition.Reason, width))
		if condition.Type == "Progressing" && !condition.UpdatedAt.IsZero() {
			fmt.Fprintln(&b, fitInvestigation("Last condition update: "+relativeAt(condition.UpdatedAt, snapshot.CapturedAt)+"; not rollout start", width))
		}
	}
	b.WriteString("\nRETAINED WORKLOAD EVIDENCE\n")
	fmt.Fprintf(&b, "%d UID-owned %s · %d UID-owned Pods\n", len(snapshot.Revisions), rolloutRevisionSource(rolloutSnapshotKind(snapshot)), len(snapshot.Pods))
	b.WriteString("2 Revisions · compare templates    3 Pods · check runtime image IDs\n")
	b.WriteString("4 Recovery · review the chosen template    5 Evidence · source details\n")
	b.WriteString("\nVISIBILITY\n")
	for _, coverage := range snapshot.Coverage {
		fmt.Fprintln(&b, fitInvestigation(coverage.Source+": "+coverage.State+" · "+coverage.Detail, width))
	}
	b.WriteString("\nController status is an observation, not proof of an accepted write's outcome.\n")
	return b.String()
}

func rolloutRevisions(snapshot *review.RolloutSnapshot, width int, selectedUID string) string {
	var b strings.Builder
	heading, revisionKind := "REPLICA SET REVISIONS", "REPLICA SET"
	if rolloutSnapshotKind(snapshot) != rolloutDeployKind {
		heading, revisionKind = "CONTROLLER REVISIONS", "CONTROLLER REV"
	}
	b.WriteString(heading + " · UID-owned\nRetained subset; full identity in 5 Evidence\n\n")
	nameWidth := max(8, width-42)
	columns := []int{1, 5, nameWidth, 6, 6, 13}
	labels := []string{"", "REV", revisionKind, "TOTAL", "READY", "TEMPLATE"}
	if width < 70 || rolloutSnapshotKind(snapshot) != rolloutDeployKind {
		columns = []int{1, 5, max(8, width-22), 13}
		labels = []string{"", "REV", revisionKind, "TEMPLATE"}
	}
	fmt.Fprintln(&b, tableRow(labels, columns))
	for index := range snapshot.Revisions {
		r := &snapshot.Revisions[index]
		marker := " "
		if r.Identity.UID == selectedUID {
			marker = ">"
		}
		match := "differs spec"
		if !r.CurrentKnown {
			match = inspect.ObservationUnknown
		} else if r.Current {
			match = "matches spec"
		}
		values := []string{marker, rolloutKnown(r.Revision), r.Identity.Name, rolloutCount(r.Replicas), rolloutCount(r.Ready), match}
		if width < 70 || rolloutSnapshotKind(snapshot) != rolloutDeployKind {
			values = []string{marker, rolloutKnown(r.Revision), r.Identity.Name, match}
		}
		fmt.Fprintln(&b, tableRow(values, columns))
	}
	if len(snapshot.Revisions) == 0 {
		b.WriteString("[?] No UID-owned revision obtained; inspect collection coverage.\n")
	}
	b.WriteString("\nj/k selects a retained revision; Enter compares its exact template.\n" +
		"Matching the current template does not prove the controller's chosen revision.\n" +
		"Revision number and creation age do not choose a recovery target.\n" +
		"Retained revisions can be pruned by revisionHistoryLimit.\n")
	return b.String()
}

func rolloutPods(snapshot *review.RolloutSnapshot, width int) string {
	var b strings.Builder
	b.WriteString("POD IMAGE EVIDENCE\n")
	if rolloutSnapshotKind(snapshot) == rolloutDeployKind {
		b.WriteString("Deployment → controlling ReplicaSet UID → controlling Pod UID\n\n")
	} else {
		b.WriteString(rolloutSnapshotKind(snapshot) + " UID → directly controlling Pod UID\n\n")
	}
	if len(snapshot.Pods) == 0 {
		b.WriteString("[?] No owned Pod image records obtained; absence is not health.\n")
	}
	for index := range snapshot.Pods {
		pod := &snapshot.Pods[index]
		fmt.Fprintln(&b, fitInvestigation(pod.Identity.Name+" · "+rolloutKnown(pod.Phase), width))
		for _, image := range pod.Images {
			ready := "?"
			if image.Ready != nil {
				ready = "no"
				if *image.Ready {
					ready = "yes"
				}
			}
			fmt.Fprintln(&b, fitInvestigation("  "+image.Name+" ("+image.Role+") · "+rolloutKnown(image.State)+" · ready "+ready, width))
			fmt.Fprintln(&b, fitInvestigation("  declared: "+rolloutKnown(image.Declared), width))
			fmt.Fprintln(&b, fitInvestigation("  observed imageID: "+rolloutKnown(image.ImageID), width))
			if image.Reason != "" {
				fmt.Fprintln(&b, fitInvestigation("  reason: "+image.Reason, width))
			}
		}
		b.WriteByte('\n')
	}
	b.WriteString("Tags, controller revisions and runtime imageID are separate sources.\n" +
		"An imageID is reported by Pod status; the review does not resolve tags.\n" +
		"5 evidence retains full image identifiers, source identities and gaps.\n")
	return b.String()
}

func rolloutRecovery(snapshot *review.RolloutSnapshot, revisionUID string, width int) string {
	var b strings.Builder
	b.WriteString("RECOVERY CANDIDATE · NOT EXECUTED\n")
	preview := review.RolloutRecoveryPreview(snapshot, revisionUID)
	if preview.RevisionIdentity.UID == "" {
		fmt.Fprintln(&b, "[?] "+preview.Reason)
		b.WriteString("2 revisions · j/k choose revision · Enter reviews its template.\n")
	} else {
		label := "Preview RS "
		if rolloutSnapshotKind(snapshot) != rolloutDeployKind {
			label = "Preview revision "
		}
		fmt.Fprintln(&b, fitInvestigation(label+preview.RevisionIdentity.Name+" · revision "+rolloutKnown(preview.Revision), width))
		fmt.Fprintln(&b, fitInvestigation("UID "+preview.RevisionIdentity.UID+" · context "+preview.RevisionIdentity.Context, width))
		fmt.Fprintf(&b, "A: current %s template · B: selected retained revision template\n", rolloutSnapshotKind(snapshot))
		if preview.Comparison.Comparable {
			fmt.Fprintf(&b, "\n%d changed retained template fields\n", len(preview.Comparison.Changes))
			if len(preview.Comparison.Changes) == 0 {
				b.WriteString("No differences in reviewable retained fields; excluded fields remain unknown.\n")
			}
			for _, change := range preview.Comparison.Changes {
				fmt.Fprintln(&b, fitInvestigation(strings.ToUpper(change.Kind)+" "+change.Path, width))
				before, after := comparisonValues(change.Before, change.After)
				fmt.Fprintln(&b, fitInvestigation("  A "+before, width))
				fmt.Fprintln(&b, fitInvestigation("  B "+after, width))
			}
			if preview.Comparison.Truncated {
				b.WriteString("[~] Template comparison truncated; changes are incomplete.\n")
			}
		} else {
			fmt.Fprintln(&b, "[?] "+preview.Reason)
		}
	}
	b.WriteString("\nPREVIEW LIMITS\n")
	for _, limit := range preview.Limits {
		fmt.Fprintln(&b, limit)
	}
	b.WriteString("External ConfigMap/Secret contents are not historical template data.\n" +
		"Nothing was submitted; this is not a rollback or server dry-run plan.\n")
	return b.String()
}

func rolloutEvidence(snapshot *review.RolloutSnapshot) string {
	encoded, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return "[?] Retained rollout evidence unavailable: " + err.Error()
	}
	text := "ROLLOUT SOURCE EVIDENCE\nKubernetes API · retained typed facts and sanitized templates\n" +
		"Each template retains its context, UID, observation time and exclusions.\n" +
		"Sensitive fields are redacted heuristically; excluded fields remain unreviewed.\n\n" + string(encoded)
	if len(text) > inspect.MaxComparisonText {
		text = text[:inspect.MaxComparisonText] + "\n[~] Evidence display capped at 256 KiB; source projection is incomplete here.\n"
	}
	return text
}

func rolloutCoverageLine(coverage []review.RolloutCoverage, width int) string {
	parts := make([]string, 0, len(coverage))
	// Put collection gaps before successful sources so narrow views retain them.
	for _, complete := range []bool{false, true} {
		for _, c := range coverage {
			if (c.State == inspect.ObservationComplete) == complete {
				parts = append(parts, c.Source+": "+c.State)
			}
		}
	}
	return fitInvestigation("Read coverage · "+strings.Join(parts, " · "), width)
}

func rolloutCount(value *int64) string {
	if value == nil {
		return "?"
	}
	return fmt.Sprint(*value)
}

func rolloutKnown(value string) string {
	if value == "" {
		return inspect.ObservationUnknown
	}
	return value
}

func releaseHeading(line string) bool {
	switch line {
	case "CONTROLLER CONDITIONS", "RETAINED WORKLOAD EVIDENCE", "VISIBILITY", "OUTCOME FOLLOW-UP",
		"OUTCOME FOLLOW-UP EVIDENCE", "POD IMAGE EVIDENCE", "RECOVERY CANDIDATE · NOT EXECUTED",
		"PREVIEW LIMITS", "ROLLOUT SOURCE EVIDENCE", "JOB OUTCOMES · RETAINED", "RETAINED JOB SOURCE EVIDENCE",
		"SCHEDULE PREVIEW · CALCULATED, NOT EXECUTED", "ASSUMPTIONS AND HISTORY LIMITS", "SELECTED JOB":
		return true
	}
	for _, prefix := range []string{"REPLICA COUNTS", "ROLLOUT OBSERVATION", "RETAINED CONTROLLER OBSERVATION",
		"REPLICA SET REVISIONS", "CONTROLLER REVISIONS", "LAST FOLLOW-UP SAMPLE", "RETAINED RUNS", "JOB  ", "POD  "} {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}

// TextView wraps by byte length. Single-byte bars keep each count and its
// label on the same line with every terminal and icon setting.
func releaseMeterMarkup(p *config.SemanticPalette, line string) string {
	parts := strings.SplitN(line, "|", 3)
	filled := strings.TrimRight(parts[1], ".")
	remaining := parts[1][len(filled):]
	return detailStyled(ui.ReadableTag(p.Text, p.Canvas), "b", parts[0]) +
		detailStyled(ui.ReadableTag(p.Muted, p.Canvas), "", "|") +
		detailStyled(ui.ReadableTag(p.Progress, p.Canvas), "b", filled) +
		detailStyled(ui.ReadableTag(p.Muted, p.Canvas), "", remaining+"|") +
		detailStyled(ui.ReadableTag(p.Text, p.Canvas), "b", parts[2])
}

func rolloutMarkup(app *App, text string) string {
	p := app.Styles.Semantic()
	lines := strings.Split(text, "\n")
	for index, line := range lines {
		switch {
		case strings.HasPrefix(line, "[!] "):
			lines[index] = detailStyled(ui.ReadableTag(p.Failure, p.Canvas), "b", line)
		case strings.HasPrefix(line, "[+] "):
			lines[index] = detailStyled(ui.ReadableTag(p.Healthy, p.Canvas), "b", line)
		case strings.HasPrefix(line, "[~] "):
			lines[index] = detailStyled(ui.ReadableTag(p.Warning, p.Canvas), "", line)
		case strings.HasPrefix(line, "[?] "):
			lines[index] = detailStyled(ui.ReadableTag(p.Unknown, p.Canvas), "", line)
		case strings.HasPrefix(line, ">"):
			lines[index] = detailStyled(ui.ReadableTag(p.Focus, p.Canvas), "b", line)
		case strings.HasPrefix(line, jobHistoryLabel) && !strings.Contains(line, "["):
			lines[index] = jobHistoryMarkup(&p, line)
		case releaseHeading(line):
			lines[index] = detailStyled(ui.ReadableTag(p.Focus, p.Canvas), "b", line)
		case len(line) > 11 && line[11] == '|' && strings.Count(line, "|") == 2 &&
			(strings.HasPrefix(line, "UPDATED ") || strings.HasPrefix(line, "READY ") ||
				strings.HasPrefix(line, "AVAILABLE ") || strings.HasPrefix(line, "SUCCEEDED ")):
			lines[index] = releaseMeterMarkup(&p, line)
		default:
			lines[index] = wbText(line)
		}
	}
	return strings.Join(lines, "\n")
}

func rolloutSnapshotKind(snapshot *review.RolloutSnapshot) string {
	if snapshot.Kind == "" {
		return rolloutDeployKind
	}
	return snapshot.Kind
}
