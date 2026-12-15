// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.
package vaultunseal

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/derailed/k9s/internal/dao"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

const vaultPort = 8200

type streamDial func(context.Context, *Plan, *Node) (net.Conn, error)

func New(cfg *rest.Config) (*Runner, error) {
	if cfg == nil || !rest.IsConfigTransportTLS(*cfg) || cfg.Insecure {
		return nil, errors.New("use a verified HTTPS Kubernetes connection")
	}
	cl, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, errors.New("Kubernetes client unavailable")
	}
	name := os.Getenv("VAULT_TLS_SERVER_NAME")
	if name != "" && len(validation.IsDNS1123Subdomain(name)) > 0 {
		return nil, errors.New("invalid VAULT_TLS_SERVER_NAME")
	}
	var roots *x509.CertPool
	if path := os.Getenv("VAULT_CACERT"); path != "" {
		pem, readErr := os.ReadFile(path)
		roots = x509.NewCertPool()
		if readErr != nil || !roots.AppendCertsFromPEM(pem) {
			return nil, errors.New("cannot load VAULT_CACERT")
		}
	}
	r := &Runner{client: cl, serverName: name}
	r.call = transport(func(ctx context.Context, p *Plan, n *Node) (net.Conn, error) {
		stream, dialErr := dao.OpenPodStream(ctx, cfg, cl, p.Namespace, n.Name, vaultPort)
		if dialErr != nil {
			return nil, dialErr
		}
		// Recheck the UID after Kubernetes has bound the name to a stream.
		if checkErr := r.verifyPod(ctx, p, n); checkErr != nil {
			_ = stream.Close()
			return nil, checkErr
		}
		return stream, nil
	}, roots)
	return r, nil
}

// Each request gets its own direct, bounded stream. RoundTrip does not
// follow redirects. Never use a proxy, ambient Vault token, or HTTP tracing.
func transport(dial streamDial, roots *x509.CertPool) exchange {
	return func(parent context.Context, p *Plan, n *Node, share []byte) (status, error) {
		ctx, cancel := context.WithTimeout(parent, 12*time.Second)
		defer cancel()
		identity := Node{Name: n.Name, UID: n.UID}
		tr := &http.Transport{
			DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 16 << 10,
			DialContext:     func(context.Context, string, string) (net.Conn, error) { return dial(ctx, p, &identity) },
			TLSClientConfig: &tls.Config{ServerName: p.ServerName, RootCAs: roots, MinVersion: tls.VersionTLS12},
		}
		defer tr.CloseIdleConnections()
		return request(ctx, tr, p, share)
	}
}

func request(ctx context.Context, tr http.RoundTripper, p *Plan, share []byte) (status, error) {
	scheme, method, path := "https://", http.MethodGet, "/v1/sys/seal-status"
	if p.Plain {
		scheme = "http://"
	}
	var body io.Reader
	var size int64
	if len(share) > 0 {
		method, path = http.MethodPut, "/v1/sys/unseal"
		payload := make([]byte, 0, 80)
		payload = append(payload, `{"key":"`...)
		payload = hex.AppendEncode(payload, share)
		payload = append(payload, '"', '}')
		b := &shareBody{data: payload, current: p.stillCurrent, ctx: ctx}
		size = int64(len(payload))
		defer b.Close()
		body = b
	}
	req, err := http.NewRequestWithContext(ctx, method, scheme+p.ServerName+":8200"+path, body)
	if err != nil {
		return status{}, errStatus
	}
	req.ContentLength = size
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Vault-Request", "true")
	resp, err := tr.RoundTrip(req)
	if err != nil {
		return status{}, safeFailure(err, len(share) > 0)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if len(share) > 0 {
			return status{}, errors.New("Vault declined request, recheck status")
		}
		return status{}, errStatus
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16385))
	defer clear(data)
	var s status
	if err != nil || len(data) > 16384 || json.Unmarshal(data, &s) != nil || s.Sealed == nil {
		if len(share) > 0 {
			return status{}, errResult
		}
		return status{}, errStatus
	}
	return s, nil
}

// net/http may return before the transport is done reading. Serialize
// cleanup with reads, including early errors and cancellation.
type shareBody struct {
	mu      sync.Mutex
	data    []byte
	offset  int
	current func() bool
	ctx     context.Context
}

func (b *shareBody) Read(dst []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.offset >= len(b.data) {
		return 0, io.EOF
	}
	if b.ctx.Err() != nil || b.current == nil || !b.current() {
		return 0, errDestination
	}
	n := copy(dst, b.data[b.offset:])
	b.offset += n
	return n, nil
}

func (b *shareBody) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	clear(b.data)
	b.data = nil
	return nil
}

// Transport errors may include server-controlled bytes. Return fixed text.
func safeFailure(err error, submitted bool) error {
	var cert *tls.CertificateVerificationError
	switch {
	case errors.Is(err, errIdentity):
		return errIdentity
	case errors.Is(err, dao.ErrForwardEndpointDenied):
		return errors.New("pods/portforward denied")
	case errors.As(err, &cert):
		return errors.New("check Vault CA and TLS name")
	case submitted:
		return errResult
	default:
		return errors.New("check port 8200 and TLS mode")
	}
}
