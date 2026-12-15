// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.
package view

import (
	vault "github.com/derailed/k9s/internal/vaultunseal"
	"github.com/derailed/tcell/v2"
)

type vaultLine struct {
	invalid bool
	data    [vault.MaxInput]byte
	n       int
}
type vaultFields struct {
	lines [vault.MaxShares]vaultLine
	index int
}

func (*vaultFields) String() string   { return "[masked]" }
func (*vaultFields) GoString() string { return "[masked]" }

func (v *vaultView) key(e *tcell.EventKey) *tcell.EventKey {
	if v.app.lifecycle.requested.Load() {
		v.erase()
		v.app.Application.Stop()
		return nil
	}
	if !v.active {
		return nil
	}
	if e.Key() == tcell.KeyF2 && v.plan != nil {
		v.details = !v.details
		v.line = 0
		return nil
	}
	if v.details && e.Key() != tcell.KeyCtrlC {
		switch e.Key() {
		case tcell.KeyEscape:
			v.details = false
		case tcell.KeyPgDn, tcell.KeyDown:
			v.line = min(v.line+1, v.lastLine)
		case tcell.KeyPgUp, tcell.KeyUp:
			v.line = max(0, v.line-1)
		}
		return nil
	}
	v.details = false
	if e.Key() == tcell.KeyEscape || e.Key() == tcell.KeyCtrlC {
		switch v.stage {
		case vaultEntry:
			v.erase()
			v.stage, v.note = vaultReview, "Shares cleared. Nothing submitted."
		case vaultWorking:
			v.cancel()
			v.note = "Stopping. Vault may have accepted a share."
		default:
			v.app.PrevCmd(nil)
		}
		return nil
	}
	if !v.current() {
		v.erase()
		v.stage, v.note = vaultDone, vaultStale
		if v.cancel != nil {
			v.cancel()
		}
		return nil
	}
	_, _, w, h := v.GetInnerRect()
	if w < 60 || h < 15 {
		return nil
	}
	if e.Key() == tcell.KeyPgDn && v.plan != nil {
		v.offset = min(max(0, len(v.plan.Nodes)-v.visible), v.offset+v.visible)
	} else if e.Key() == tcell.KeyPgUp {
		v.offset = max(0, v.offset-v.visible)
	} else if v.stage == vaultEntry {
		v.fieldKey(e)
	} else if v.stage == vaultReview || v.stage == vaultDone {
		switch {
		case e.Key() == tcell.KeyEnter && v.stage == vaultReview:
			v.enterShares()
		case e.Key() == tcell.KeyCtrlT:
			v.plain = !v.plain
			v.refreshVault()
		case e.Key() == tcell.KeyCtrlR:
			v.refreshVault()
		}
	}
	return nil
}

func (v *vaultView) fieldKey(e *tcell.EventKey) {
	f := v.fields
	line := &f.lines[f.index]
	last := v.plan.Threshold - 1
	switch e.Key() {
	case tcell.KeyF9:
		v.startRun()
	case tcell.KeyDown, tcell.KeyTab:
		f.index = (f.index + 1) % (last + 1)
	case tcell.KeyUp, tcell.KeyBacktab:
		f.index = (f.index + last) % (last + 1)
	case tcell.KeyEnter, tcell.KeyCtrlJ:
		if line.n > 0 && f.index < last {
			f.index++
		}
	case tcell.KeyCtrlU:
		*line = vaultLine{}
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		if line.n > 0 {
			line.n--
			line.data[line.n] = 0
		}
	case tcell.KeyRune:
		if line.invalid {
			return
		}
		r := e.Rune()
		if line.n >= len(line.data) || !shareCharacter(r) {
			*line = vaultLine{invalid: true}
			v.note = "Invalid or overlong input. Clear this field with Ctrl-U and paste again."
			return
		}
		line.data[line.n] = byte(r)
		line.n++
	}
}
func shareCharacter(r rune) bool {
	return r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r == '+' || r == '/' || r == '='
}
