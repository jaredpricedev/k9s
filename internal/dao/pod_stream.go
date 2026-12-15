// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package dao

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/derailed/k9s/internal/client"
	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/httpstream"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/portforward"
)

// OpenPodStream creates one connection inside a Kubernetes port-forward.
// No local TCP port is allocated. The caller must verify the Pod UID before
// using the stream, since Kubernetes addresses the subresource by name.
func OpenPodStream(ctx context.Context, cfg *rest.Config, cl kubernetes.Interface, ns, name string, port uint16) (net.Conn, error) {
	if cfg == nil || !rest.IsConfigTransportTLS(*cfg) || cfg.Insecure || ns == "" || name == "" || port == 0 {
		return nil, ErrForwardEndpointDenied
	}
	get, _ := forwardEndpointAllowed(ctx, cl, ns, name, "portforward", client.GetVerb)
	create, _ := forwardEndpointAllowed(ctx, cl, ns, name, "portforward", client.CreateVerb)
	if !get && !create {
		return nil, ErrForwardEndpointDenied
	}
	endpoint := cl.CoreV1().RESTClient().Post().Namespace(ns).Resource("pods").Name(name).SubResource("portforward").URL()
	if endpoint.Scheme != "https" {
		return nil, ErrForwardEndpointDenied
	}
	lifetime, cancel := context.WithCancel(ctx)
	dialer, err := newCapturedForwardDialer(ctx, lifetime, cfg, endpoint, get, create)
	if err != nil {
		cancel()
		return nil, err
	}
	conn, protocol, err := dialer.Dial(portforward.PortForwardProtocolV1Name)
	if err != nil {
		cancel()
		return nil, err
	}
	if protocol != portforward.PortForwardProtocolV1Name {
		cancel()
		_ = conn.Close()
		return nil, errors.New("unexpected port-forward protocol")
	}
	stream, err := openForwardPair(conn, port)
	if err != nil {
		cancel()
		_ = conn.Close()
		return nil, err
	}
	return &podStream{Stream: stream, cancel: cancel, conn: conn}, nil
}

func openForwardPair(conn httpstream.Connection, port uint16) (httpstream.Stream, error) {
	h := make(http.Header)
	h.Set(v1.StreamType, v1.StreamTypeError)
	h.Set(v1.PortHeader, strconv.Itoa(int(port)))
	h.Set(v1.PortForwardRequestIDHeader, "0")
	errs, err := conn.CreateStream(h)
	if err != nil {
		return nil, err
	}
	_ = errs.Close()
	// A forwarding error is not trustworthy display text. Discard it and
	// interrupt the stream instead of allowing an incomplete exchange to hang.
	go func() {
		n, _ := io.CopyN(io.Discard, errs, 1)
		if n > 0 {
			_ = conn.Close()
		}
	}()
	h.Set(v1.StreamType, v1.StreamTypeData)
	return conn.CreateStream(h)
}

type podStream struct {
	httpstream.Stream
	cancel context.CancelFunc
	conn   httpstream.Connection
	once   sync.Once
}

func (s *podStream) Close() error {
	s.once.Do(func() { s.cancel(); _ = s.conn.Close() })
	return nil
}
func (*podStream) LocalAddr() net.Addr  { return &net.TCPAddr{} }
func (*podStream) RemoteAddr() net.Addr { return &net.TCPAddr{} }

// The dialer's lifetime context owns the actual socket deadline.
func (*podStream) SetDeadline(time.Time) error      { return errors.ErrUnsupported }
func (*podStream) SetReadDeadline(time.Time) error  { return errors.ErrUnsupported }
func (*podStream) SetWriteDeadline(time.Time) error { return errors.ErrUnsupported }
