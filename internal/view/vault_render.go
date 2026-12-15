// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.
package view

import (
	"fmt"
	"strings"

	"github.com/derailed/k9s/internal/config"
	"github.com/derailed/k9s/internal/ui"
	vault "github.com/derailed/k9s/internal/vaultunseal"
	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
	"github.com/mattn/go-runewidth"
)

type vaultCanvas struct {
	sc         tcell.Screen
	colors     *config.SemanticPalette
	x, y, w, h int
}

func (c *vaultCanvas) line(row, col, width int, fg, bg config.Color, strong bool, value string) {
	width = min(width, c.w-col)
	if width <= 0 || row < 0 || row >= c.h {
		return
	}
	fill := tcell.StyleDefault.Background(bg.Color())
	for i := range width {
		c.sc.SetContent(c.x+col+i, c.y+row, ' ', nil, fill)
	}
	text := tview.Escape(fitInvestigation(value, width))
	if strong {
		text = "[::b]" + text
	}
	tview.Print(c.sc, text, c.x+col, c.y+row, width, tview.AlignLeft, config.ReadableForeground(fg.Color(), bg.Color()))
}

func (v *vaultView) Draw(sc tcell.Screen) {
	x, y, w, h := v.GetInnerRect()
	p := v.app.Styles.Semantic()
	c := vaultCanvas{sc, &p, x, y, w, h}
	v.SetBackgroundColor(p.Canvas.Color())
	v.Box.DrawForSubclass(sc, v)
	if w < 60 || h < 15 {
		c.line(0, 0, w, p.Warning, p.Panel, true, " Vault needs 60 x 15 cells. Esc to cancel.")
		return
	}
	if v.details && v.plan != nil {
		v.drawVaultDetails(&c)
		return
	}
	v.drawVaultHeader(&c)
	if v.plan != nil {
		side := w >= 112
		area, rows := w, h-9
		if side {
			area = w - 37
		}
		if !side && v.stage == vaultEntry {
			rows -= min(5, v.plan.Threshold+1)
		}
		v.drawVaultPods(&c, area, rows)
		if side {
			v.drawVaultGuide(&c, area+1)
		}
		if !side && v.stage == vaultEntry {
			v.drawVaultFields(&c, 6+rows, 1, w-2, min(4, v.plan.Threshold))
		}
	}
	v.drawVaultFooter(&c)
}

func (v *vaultView) drawVaultHeader(c *vaultCanvas) {
	p, w := c.colors, c.w
	stage := []string{"01  CHECKING", "01  REVIEW", "02  SHARES", "03  RUNNING", "04  RESULTS"}[v.stage]
	c.line(0, 0, 10, p.Canvas, p.Category, true, "  VAULT")
	c.line(0, 10, w-10, p.Text, p.Panel, true, "  Unseal runbook")
	if w < 86 {
		c.line(0, w-19, 19, p.Canvas, p.Focus, true, "  "+stage)
	} else {
		active := max(0, int(v.stage)-1)
		for i, name := range []string{"01  REVIEW", "02  SHARES", "03  RUNNING", "04  RESULTS"} {
			fg, bg := p.Muted, p.Panel
			if active == i {
				fg, bg = p.Canvas, p.Focus
				name = stage
			}
			c.line(0, w-60+i*15, 14, fg, bg, active == i, "  "+name)
		}
	}
	identity := v.selection.Namespace + "/" + v.selection.Name
	if v.plan != nil {
		identity = v.plan.Namespace + "/" + v.plan.Name
	}
	c.line(1, 0, w, p.Text, p.Canvas, true, " "+v.context+"   /   "+identity)
	if v.plan == nil {
		return
	}
	mode, color := "TLS   "+v.plan.ServerName+":8200", p.Healthy
	if v.plain {
		mode, color = "HTTP   No Vault TLS. Trust the cluster and Pod network.", p.Warning
	}
	c.line(2, 0, w, color, p.Canvas, false, " "+mode)
	open, blocked := 0, 0
	for i := range v.plan.Nodes {
		switch v.plan.Nodes[i].State {
		case vault.StateOpen, vault.StateSkip:
			open++
		case vault.StateBlocked, vault.StateHalt:
			blocked++
		}
	}
	count := fmt.Sprintf(" %d Pods   %d open   %d sealed   %d blocked", len(v.plan.Nodes), open, v.plan.Pending(), blocked)
	if v.plan.Threshold > 0 {
		count += fmt.Sprintf("   %d of %d shares", v.plan.Threshold, v.plan.Total)
	}
	c.line(3, 0, w, p.Text, p.Selected, true, count)
	if w < 112 {
		c.line(4, 0, w, p.Muted, p.Canvas, false, " Server   "+v.plan.Image)
	}
}

func (v *vaultView) drawVaultPods(c *vaultCanvas, area, rows int) {
	p := c.colors
	total := len(v.plan.Nodes)
	if area >= 70 && rows >= 9 && total <= rows/3 {
		v.visible, v.offset = total, 0
		v.drawPodCards(c, area)
		return
	}
	v.visible = max(1, rows)
	v.offset = min(v.offset, max(0, total-v.visible))
	col := min(area-38, max(14, runewidth.StringWidth(v.plan.Name)+6))
	c.line(5, 0, col, p.Muted, p.Canvas, true, " POD")
	c.line(5, col, 13, p.Muted, p.Canvas, true, "STATUS")
	c.line(5, col+13, area-col-13, p.Muted, p.Canvas, true, "KEYS   DETAIL")
	for i := v.offset; i < min(total, v.offset+v.visible); i++ {
		n := &v.plan.Nodes[i]
		row := 6 + i - v.offset
		color, back := p.Text, p.Canvas
		detail := n.Note
		progress := "  -"
		switch n.State {
		case vault.StateSealed:
			color = p.Warning
			progress = fmt.Sprintf("0/%d", v.plan.Threshold)
		case vault.StateOpen, vault.StateSkip:
			color = p.Healthy
		case vault.StateBusy:
			color, back = p.Focus, p.Selected
		case vault.StateHalt, vault.StateBlocked:
			color = p.Failure
		}
		if n.Progress > 0 {
			progress = fmt.Sprintf("%d/%d", n.Progress, v.plan.Threshold)
		}
		c.line(row, 0, col, p.Text, back, false, " "+runewidth.TruncatePrefix(n.Name, col-2, "…"))
		c.line(row, col, 13, color, back, true, n.State)
		c.line(row, col+13, 7, color, back, false, progress)
		c.line(row, col+20, area-col-20, p.Text, back, false, detail)
	}
}

func (v *vaultView) drawVaultGuide(c *vaultCanvas, col int) {
	p, w := c.colors, c.w-col
	for i := 5; i < c.h-3; i++ {
		c.line(i, col, w, p.Text, p.Panel, false, "")
	}
	if v.stage == vaultEntry {
		v.drawVaultFields(c, 5, col+1, w-2, min(c.h-10, v.plan.Threshold))
		return
	}
	row := 5
	if c.h >= 24 && !v.app.Config.K9s.UI.NoIcons {
		open := 0
		for i := range v.plan.Nodes {
			state := v.plan.Nodes[i].State
			if state == vault.StateOpen || state == vault.StateSkip {
				open++
			}
		}
		ui.Gauge(c.sc, c.x+col+1, c.y+5, open, len(v.plan.Nodes), p.Healthy, p.Selected, p.Panel, p.Text)
		c.line(6, col+17, w-17, p.Muted, p.Panel, true, "UNSEALED")
		c.line(7, col+17, w-17, p.Healthy, p.Panel, true, fmt.Sprintf("%d of %d Pods", open, len(v.plan.Nodes)))
		c.line(9, col+17, w-17, p.Muted, p.Panel, true, "THRESHOLD")
		text := "Unavailable"
		if v.plan.Threshold > 0 {
			text = fmt.Sprintf("%d of %d shares", v.plan.Threshold, v.plan.Total)
		}
		c.line(10, col+17, w-17, p.Text, p.Panel, true, text)
		row = 13
	}
	c.line(row, col, w, p.Category, p.Panel, true, "  TARGET")
	c.line(row+1, col, w, p.Text, p.Panel, false, "  "+v.plan.Image)
	if row+6 < c.h-3 {
		c.line(row+3, col, w, p.Category, p.Panel, true, "  UNSEAL POLICY")
		c.line(row+4, col, w, p.Text, p.Panel, false, "  One Pod at a time")
		c.line(row+5, col, w, p.Text, p.Panel, false, "  Verify before continuing")
		c.line(row+6, col, w, p.Text, p.Panel, false, "  Stop on the first error")
	}
	if row+9 < c.h-3 {
		c.line(row+8, col, w, p.Muted, p.Panel, false, "  No shell or saved keys")
		c.line(row+9, col, w, p.Muted, p.Panel, false, "  No resets or automatic retries")
	}
}

func (v *vaultView) drawVaultFields(c *vaultCanvas, row, col, w, limit int) {
	p, f := c.colors, v.fields
	if f == nil {
		return
	}
	count := v.plan.Threshold
	start := max(0, f.index-limit+1)
	c.line(row, col, w, p.Category, p.Panel, true, fmt.Sprintf(" %d SHARES   /   %d SEALED PODS", count, v.plan.Pending()))
	for i := start; i < min(count, start+limit); i++ {
		prefix, color, back := "  ", p.Text, p.Panel
		if i == f.index {
			prefix, color, back = "> ", p.Focus, p.Selected
		}
		mask := "Paste share"
		if f.lines[i].invalid {
			mask = "Ctrl-U to clear"
		} else if f.lines[i].n > 0 {
			mask = strings.Repeat("*", 12)
		}
		c.line(row+1+i-start, col, w, color, back, i == f.index, fmt.Sprintf("%sShare %2d    %s", prefix, i+1, mask))
	}
	if col > 1 && row+limit+4 < c.h-3 {
		c.line(row+limit+3, col, w, p.Muted, p.Panel, false, " Clear after 3 minutes")
		c.line(row+limit+4, col, w, p.Muted, p.Panel, false, " Base64 or hex, one per field")
	}
}

func (v *vaultView) drawVaultFooter(c *vaultCanvas) {
	p, w, h := c.colors, c.w, c.h
	note, keys := v.note, "Esc  Back"
	hint := ""
	switch v.stage {
	case vaultReview, vaultDone:
		keys = "^R Recheck   ^T TLS/HTTP   Esc Back"
		if v.stage == vaultReview && v.plan != nil && v.plan.Pending() > 0 {
			keys = "Enter Add shares   " + keys
		}
	case vaultEntry:
		keys = fmt.Sprintf("F9 Unseal %d   Tab Next   ^U Clear   Esc Cancel", v.plan.Pending())
		hint = "Use only if your custody policy allows combining these shares."
	case vaultWorking:
		keys = "Esc Stop   Accepted shares cannot be undone"
	}
	if v.plan != nil && v.visible < len(v.plan.Nodes) {
		hint = fmt.Sprintf("PgUp/PgDn   Pods %d-%d of %d", v.offset+1, v.offset+v.visible, len(v.plan.Nodes))
	}
	c.line(h-3, 0, w, p.Muted, p.Canvas, false, " "+hint)
	c.line(h-2, 0, w, p.Warning, p.Canvas, false, " "+note)
	c.line(h-1, 0, w, p.Text, p.Panel, true, " "+keys)
	if first, _, ok := strings.Cut(keys, "   "); ok {
		fg := p.Focus
		if v.stage == vaultEntry {
			fg = p.Warning
		}
		c.line(h-1, 0, len(first)+2, p.Canvas, fg, true, " "+first)
	}
}

func (v *vaultView) drawVaultDetails(c *vaultCanvas) {
	p := c.colors
	mode := "Verified TLS  " + v.plan.ServerName + ":8200"
	if v.plan.Plain {
		mode = "HTTP to port 8200. No Vault server identity verification."
	}
	lines := []string{"Context  " + v.context, "Namespace  " + v.plan.Namespace,
		"StatefulSet  " + v.plan.Name, "Controller UID  " + string(v.plan.UID), "Image  " + v.plan.Image, "Transport  " + mode, ""}
	for i := range v.plan.Nodes {
		n := &v.plan.Nodes[i]
		lines = append(lines, n.Name+"   "+n.State+"   "+n.Note, "UID  "+string(n.UID))
	}
	var visible []string
	for _, line := range lines {
		visible = append(visible, strings.Split(runewidth.Wrap(line, c.w-4), "\n")...)
	}
	v.lastLine = max(0, len(visible)-c.h+2)
	v.line = min(v.line, v.lastLine)
	c.line(0, 0, c.w, p.Focus, p.Panel, true, " VAULT   /   Full target")
	for i := v.line; i < min(len(visible), v.line+c.h-2); i++ {
		c.line(1+i-v.line, 2, c.w-4, p.Text, p.Canvas, false, visible[i])
	}
	c.line(c.h-1, 0, c.w, p.Focus, p.Panel, true, " Up/Down scroll   F2 or Esc return")
}

// Give small replica sets one lane per Pod. Long lists and short terminals
// keep the compact, paged table above, including while entering shares.
func (v *vaultView) drawPodCards(c *vaultCanvas, area int) {
	p := c.colors
	col := min(area-44, max(19, runewidth.StringWidth(v.plan.Name)+7))
	c.line(5, 0, col, p.Muted, p.Canvas, true, "   POD")
	c.line(5, col, 14, p.Muted, p.Canvas, true, "STATUS")
	c.line(5, col+14, area-col-14, p.Muted, p.Canvas, true, "SHARES       DETAIL")
	for i := range v.plan.Nodes {
		n := &v.plan.Nodes[i]
		row := 6 + 3*i
		color, bg := p.Warning, p.Panel
		switch n.State {
		case vault.StateOpen, vault.StateSkip:
			color = p.Healthy
		case vault.StateHalt, vault.StateBlocked:
			color = p.Failure
		case vault.StateBusy:
			color, bg = p.Focus, p.Selected
		}
		c.line(row, 0, area, p.Text, bg, false, "")
		c.line(row+1, 0, area, p.Text, bg, false, "")
		rail := "┃"
		if v.app.Config.K9s.UI.NoIcons {
			rail = "|"
		}
		for j := range 2 {
			c.line(row+j, 0, 1, color, bg, true, rail)
		}
		c.line(row, 3, col-3, p.Text, bg, true, runewidth.TruncatePrefix(n.Name, col-4, "…"))
		c.line(row, col, 14, color, bg, true, n.State)
		progress := "-"
		if n.State == vault.StateSealed || n.State == vault.StateBusy || n.Progress > 0 {
			progress = fmt.Sprintf("%d/%d", n.Progress, v.plan.Threshold)
		}
		c.line(row, col+14, 12, color, bg, true, progress)
		note := runewidth.Wrap(n.Note, area-col-28)
		for j, part := range strings.Split(note, "\n") {
			if j >= 2 {
				break
			}
			c.line(row+j, col+27, area-col-28, p.Text, bg, false, part)
		}
		if progress != "-" && v.plan.Threshold > 0 {
			for k := range min(v.plan.Threshold, 10) {
				ink := p.Muted
				marker := "-"
				if k < n.Progress {
					ink = color
					marker = "="
				}
				if !v.app.Config.K9s.UI.NoIcons {
					marker = "─"
					if k < n.Progress {
						marker = "━"
					}
				}
				c.line(row+1, col+14+k, 1, ink, bg, false, marker)
			}
		}
	}
}
