// Copyright © 2027 Christian Fritz <mail@chr-fritz.de>
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package knx

import (
	"bytes"
	"context"
	"errors"
	"log"
	"log/slog"
	"net"
	"testing"
	"time"

	"github.com/chr-fritz/knx-go/knx"
	"github.com/chr-fritz/knx-go/knx/cemi"
	"github.com/chr-fritz/knx-go/knx/knxnet"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const awaitTimeout = 5 * time.Second

// setDefaultLogger also restores the output of the log package, because slog.SetDefault redirects it.
func setDefaultLogger(t *testing.T, logger *slog.Logger) {
	t.Helper()

	previous, output, flags := slog.Default(), log.Writer(), log.Flags()
	t.Cleanup(func() {
		slog.SetDefault(previous)
		log.SetOutput(output)
		log.SetFlags(flags)
	})
	slog.SetDefault(logger)
}

// A gatewayStub is a gateway on the loopback interface that accepts one connection. It answers nothing
// else, so that a Send waits for its acknowledgement until ResponseTimeout.
type gatewayStub struct {
	address  string
	requests chan knxnet.Service
}

// startGateway sends the services of afterConnect as soon as the connection is accepted.
func startGateway(t *testing.T, afterConnect ...knxnet.ServicePackable) *gatewayStub {
	t.Helper()

	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })

	gateway := &gatewayStub{address: conn.LocalAddr().String(), requests: make(chan knxnet.Service, 100)}
	go gateway.serve(conn, afterConnect)
	return gateway
}

func (g *gatewayStub) serve(conn *net.UDPConn, afterConnect []knxnet.ServicePackable) {
	buffer := make([]byte, 1024)
	_, client, err := conn.ReadFromUDP(buffer)
	if err != nil {
		return
	}
	accepted := &knxnet.ConnRes{Channel: 1, Control: knxnet.HostInfo{Protocol: knxnet.UDP4}}
	for _, service := range append([]knxnet.ServicePackable{accepted}, afterConnect...) {
		_, _ = conn.WriteToUDP(knxnet.AllocAndPack(service), client)
	}

	for {
		n, _, err := conn.ReadFromUDP(buffer)
		if err != nil {
			return
		}
		var request knxnet.Service
		if _, err := knxnet.Unpack(buffer[:n], &request); err == nil {
			g.requests <- request
		}
	}
}

// awaitRequest skips requests of other types.
func awaitRequest[T knxnet.Service](t *testing.T, gateway *gatewayStub) {
	t.Helper()

	timeout := time.After(awaitTimeout)
	for {
		select {
		case request := <-gateway.requests:
			if _, ok := request.(T); ok {
				return
			}
		case <-timeout:
			t.Fatalf("the gateway received no %T", *new(T))
		}
	}
}

func TestMetricsExporter_logsLostConnection(t *testing.T) {
	var output bytes.Buffer
	setDefaultLogger(t, slog.New(slog.NewTextHandler(&output, &slog.HandlerOptions{Level: slog.LevelWarn})))

	gateway := startGateway(t, &knxnet.DiscReq{Channel: 1, Control: knxnet.HostInfo{Protocol: knxnet.UDP4}})
	e := &metricsExporter{config: &Config{Connection: Connection{
		Type:         Tunnel,
		Endpoint:     gateway.address,
		TunnelConfig: TunnelConfig{ResponseTimeout: 100 * time.Millisecond},
	}}}
	require.NoError(t, e.createClient())
	defer e.client.Close()

	select {
	case <-e.client.Inbound():
	case <-time.After(awaitTimeout):
		t.Fatal("the connection did not end after the failed reconnect")
	}
	assert.Regexp(t, `level=WARN .*msg="connection lost"`, output.String())
	assert.Regexp(t, `level=ERROR .*msg="reconnect failed"`, output.String())
}

func TestMetricsExporter_disconnectsWhileSendWaits(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	gateway := startGateway(t)
	e := &metricsExporter{
		config: &Config{
			Connection: Connection{
				Type:     Tunnel,
				Endpoint: gateway.address,
				// Longer than the test waits, so that Send cannot end on its own.
				TunnelConfig: TunnelConfig{ResponseTimeout: 10 * awaitTimeout},
			},
			ReadStartupInterval: Duration(time.Millisecond),
			AddressConfigs: GroupAddressConfigSet{
				1: {Name: "a", DPT: "1.001", Export: true, ReadStartup: true},
			},
		},
		metrics:        NewMetricsSnapshotHandler(),
		messageCounter: prometheus.NewCounterVec(prometheus.CounterOpts{}, []string{"direction", "processed"}),
	}
	require.NoError(t, e.Run(ctx))
	awaitRequest[*knxnet.TunnelReq](t, gateway)

	cancel()
	awaitRequest[*knxnet.DiscReq](t, gateway)
}

// pausedClient behaves like a router that waits for the end of a pause which the bus requested.
type pausedClient struct {
	inbound chan knx.GroupEvent
	waiting chan struct{}
	closed  chan struct{}
}

func (c *pausedClient) Send(knx.GroupEvent) error {
	select {
	case c.waiting <- struct{}{}:
	case <-c.closed:
	}
	<-c.closed
	return errors.New("closed")
}

func (c *pausedClient) Inbound() <-chan knx.GroupEvent { return c.inbound }

func (c *pausedClient) Close() { close(c.closed) }

func TestPoller_receivesWhileSendWaits(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	client := &pausedClient{
		inbound: make(chan knx.GroupEvent),
		waiting: make(chan struct{}),
		closed:  make(chan struct{}),
	}
	defer client.Close()

	config := &Config{
		ReadStartupInterval: Duration(time.Millisecond),
		AddressConfigs: GroupAddressConfigSet{
			1: {Name: "a", DPT: "1.001", Export: true, ReadStartup: true},
		},
	}
	counter := prometheus.NewCounterVec(prometheus.CounterOpts{}, []string{"direction", "processed"})
	snapshots := make(chan *Snapshot)
	go NewListener(config, snapshots, counter).Run(ctx, client.Inbound())
	NewPoller(config, NewMetricsSnapshotHandler(), counter).Run(ctx, client, true)

	select {
	case <-client.waiting:
	case <-time.After(awaitTimeout):
		t.Fatal("the poller sent no read request")
	}

	telegram := knx.GroupEvent{Command: knx.GroupWrite, Destination: cemi.GroupAddr(1), Data: []byte{1}}
	for range 3 {
		select {
		case client.inbound <- telegram:
		case <-time.After(awaitTimeout):
			t.Fatal("no telegram was read while the poller waits")
		}
		select {
		case got := <-snapshots:
			assert.Equal(t, 1.0, got.value)
		case <-time.After(awaitTimeout):
			t.Fatal("no telegram was processed while the poller waits")
		}
	}
}
