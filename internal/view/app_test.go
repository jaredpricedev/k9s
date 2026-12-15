// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s
// Modified for k9+; see NOTICE.

package view_test

import (
	"testing"

	"github.com/derailed/k9s/internal/config/mock"
	"github.com/derailed/k9s/internal/view"
	"github.com/derailed/tcell/v2"
	"github.com/stretchr/testify/assert"
)

func TestAppNew(t *testing.T) {
	a := view.NewApp(mock.NewMockConfig(t))
	_ = a.Init("blee", 10)

	assert.Equal(t, 18, a.GetActions().Len())
	finder, ok := a.GetActions().Get(tcell.KeyF8)
	assert.True(t, ok)
	assert.True(t, finder.Opts.Shared)
	assert.Equal(t, "Workflows", finder.Description)
	assert.NotNil(t, finder.Action)
	assertAppDestinationAndRegistry(t, a)
}
