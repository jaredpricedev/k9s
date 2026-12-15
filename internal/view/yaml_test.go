// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s
// Modified for k9+; see NOTICE.

package view

import (
	"testing"

	"github.com/derailed/k9s/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestYaml(t *testing.T) {
	uu := []struct {
		s, e string
	}{
		{
			`api: fred
		   version: v1`,
			`[#c3a0ff::b]api[#e8edff::-]: [#e8edff::]fred
		   [#c3a0ff::b]version[#e8edff::-]: [#e8edff::]v1`,
		},
		{
			`api: <<<"search_0">>>fred<<<"">>>
		   version: v1`,
			`[#c3a0ff::b]api[#e8edff::-]: [#e8edff::]["search_0"]fred[""]
		   [#c3a0ff::b]version[#e8edff::-]: [#e8edff::]v1`,
		},
		{
			`api:
			version: v1`,
			`[#c3a0ff::b]api[#e8edff::-]:
			[#c3a0ff::b]version[#e8edff::-]: [#e8edff::]v1`,
		},
		{
			"      fred:blee",
			"[#e8edff::]      fred:blee",
		},
		{
			"fred blee: blee",
			"[#c3a0ff::b]fred blee[#e8edff::-]: [#e8edff::]blee",
		},
		{
			"Node-Selectors:  <none>",
			"[#c3a0ff::b]Node-Selectors[#e8edff::-]: [#e8edff::] <none>",
		},
		{
			"fred.blee:  <none>",
			"[#c3a0ff::b]fred.blee[#e8edff::-]: [#e8edff::] <none>",
		},
		{
			"certmanager.k8s.io/cluster-issuer: nameOfClusterIssuer",
			"[#c3a0ff::b]certmanager.k8s.io/cluster-issuer[#e8edff::-]: [#e8edff::]nameOfClusterIssuer",
		},
		{
			"Message: Pod The node was low on resource: [DiskPressure].",
			"[#c3a0ff::b]Message[#e8edff::-]: [#e8edff::]Pod The node was low on resource: [DiskPressure[].",
		},
		{
			`data: "<<<"`,
			`[#c3a0ff::b]data[#e8edff::-]: [#e8edff::]"<<<"`,
		},
	}

	s := config.NewStyles()
	for _, u := range uu {
		assert.Equal(t, u.e, colorizeYAML(s.Views().Yaml, u.s))
	}
}

func TestYAMLSkinColors(t *testing.T) {
	styles := config.NewStyles()
	for _, skin := range []string{"../../skins/black-and-wtf.yaml", "../../skins/high-contrast.yaml", "../../skins/monochrome.yaml", ""} {
		styles.Reset(false)
		if skin != "" {
			require.NoError(t, styles.Load(skin, false))
		}
		styles.Update()
		style := styles.Views().Yaml
		actual := colorizeYAML(style, "kind: [Pod]")
		assert.Equal(t, "["+style.KeyColor.String()+"::b]kind["+style.ColonColor.String()+"::-]: ["+style.ValueColor.String()+"::][Pod[]", actual, skin)
		if skin != "../../skins/black-and-wtf.yaml" {
			assert.Equal(t, styles.Semantic().Category, style.KeyColor, "semantic category follows the active skin")
			assert.Equal(t, styles.Semantic().Text, style.ValueColor, "values remain neutral and readable")
		}
	}
}
