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

// startVanishingGateway starts a gateway on the loopback interface that accepts one connection, ends
// it at once and never answers again.
func startVanishingGateway(t *testing.T) string {
	t.Helper()

	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })

	go func() {
		_, client, err := conn.ReadFromUDP(make([]byte, 1024))
		if err != nil {
			return
		}
		control := knxnet.HostInfo{Protocol: knxnet.UDP4}
		_, _ = conn.WriteToUDP(knxnet.AllocAndPack(&knxnet.ConnRes{Channel: 1, Control: control}), client)
		_, _ = conn.WriteToUDP(knxnet.AllocAndPack(&knxnet.DiscReq{Channel: 1, Control: control}), client)
	}()
	return conn.LocalAddr().String()
}

func TestMetricsExporter_logsLostConnection(t *testing.T) {
	var output bytes.Buffer
	setDefaultLogger(t, slog.New(slog.NewTextHandler(&output, &slog.HandlerOptions{Level: slog.LevelWarn})))

	e := &metricsExporter{config: &Config{Connection: Connection{
		Type:         Tunnel,
		Endpoint:     startVanishingGateway(t),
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

	for range 3 {
		client.inbound <- knx.GroupEvent{Command: knx.GroupWrite, Destination: cemi.GroupAddr(1), Data: []byte{1}}
		select {
		case got := <-snapshots:
			assert.Equal(t, 1.0, got.value)
		case <-time.After(awaitTimeout):
			t.Fatal("no telegram was processed while the poller waits")
		}
	}
}
