// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.
package vaultunseal

import (
	"context"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"k8s.io/client-go/rest"
)

func TestVaultTLSAndRequestBoundaries(t *testing.T) {
	const canary = "must-not-leave-the-server"
	var calls atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.RawQuery != "" || r.Header.Get("Authorization") != "" || r.Header.Get("X-Vault-Token") != "" || r.Header.Get("Cookie") != "" {
			t.Error("unexpected credentials or query")
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/sys/seal-status":
			_, _ = io.WriteString(w, `{"type":"shamir","initialized":true,"sealed":true,"t":3,"n":5}`)
		case "PUT /v1/sys/unseal":
			var body map[string]string
			if json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 1 || body["key"] != hex.EncodeToString(testKey(1)) {
				t.Error("unexpected unseal body")
			}
			w.Header().Set("Location", srvURLForTest(r))
			w.WriteHeader(http.StatusTemporaryRedirect)
			_, _ = io.WriteString(w, canary)
		default:
			t.Error("unexpected endpoint")
		}
	}))
	defer srv.Close()
	t.Setenv("VAULT_TOKEN", canary)
	p := &Plan{ServerName: "example.com", stillCurrent: func() bool { return true }}
	dial := func(ctx context.Context, _ *Plan, _ *Node) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", srv.Listener.Addr().String())
	}
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	call := transport(dial, roots)
	s, err := call(t.Context(), p, &Node{}, nil)
	require.NoError(t, err)
	require.NoError(t, s.validate())
	_, err = call(t.Context(), p, &Node{}, testKey(1))
	require.Error(t, err)
	require.NotContains(t, err.Error(), canary)
	require.Equal(t, int32(2), calls.Load(), "must never follow redirects")
	p.ServerName = "incorrect.invalid"
	_, err = call(t.Context(), p, &Node{}, testKey(1))
	require.ErrorContains(t, err, "TLS name")
	require.Equal(t, int32(2), calls.Load())
}
func srvURLForTest(r *http.Request) string { return "https://" + r.Host + "/unsafe" }

func TestVaultRejectsInsecureKubernetes(t *testing.T) {
	for _, cfg := range []*rest.Config{nil, {Host: "http://localhost"}, {Host: "https://localhost", TLSClientConfig: rest.TLSClientConfig{Insecure: true}}} {
		_, err := New(cfg)
		require.Error(t, err)
	}
}

func TestVaultLateReadAndCancellation(t *testing.T) {
	data := []byte(strings.Repeat("fixture", 10))
	body := &shareBody{data: data, current: func() bool { return false }, ctx: t.Context()}
	_, err := body.Read(make([]byte, 4))
	require.ErrorIs(t, err, errDestination)
	require.NoError(t, body.Close())
	require.Equal(t, make([]byte, len(data)), data)
	_, err = body.Read(make([]byte, 4))
	require.ErrorIs(t, err, io.EOF)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	call := transport(func(ctx context.Context, _ *Plan, _ *Node) (net.Conn, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}, nil)
	_, err = call(ctx, &Plan{ServerName: "example.com"}, &Node{}, testKey(1))
	require.ErrorIs(t, err, errResult)
}
