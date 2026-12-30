// Copyright © 2020-2025 Christian Fritz <mail@chr-fritz.de>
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
	"context"
	"fmt"
	"log/slog"
	"math"
	"reflect"
	"time"

	"github.com/chr-fritz/knx-go/knx"
	"github.com/chr-fritz/knx-go/knx/dpt"
	"github.com/prometheus/client_golang/prometheus"
)

type Listener interface {
	Run(ctx context.Context, inbound <-chan knx.GroupEvent)
	IsActive() bool
}

type listener struct {
	config         *Config
	metricsChan    chan *Snapshot
	messageCounter *prometheus.CounterVec
	active         bool
	logger         *slog.Logger
}

func NewListener(config *Config, metricsChan chan *Snapshot, messageCounter *prometheus.CounterVec) Listener {
	return &listener{
		config:         config,
		metricsChan:    metricsChan,
		messageCounter: messageCounter,
		active:         true,
		logger: slog.With(
			"connectionType", config.Connection.Type,
			"endpoint", config.Connection.Endpoint,
		),
	}
}

func (l *listener) Run(ctx context.Context, inbound <-chan knx.GroupEvent) {
	l.logger.Info("Waiting for incoming knx telegrams...")
	defer func() {
		l.active = false
		l.logger.Warn("Finished listening for incoming knx telegrams")
	}()
loop:
	for {
		select {
		case msg, ok := <-inbound:
			if !ok {
				return
			}
			l.handleEvent(ctx, msg)
		case <-ctx.Done():
			break loop
		}
	}
}

func (l *listener) IsActive() bool {
	return l.active
}

func (l *listener) handleEvent(ctx context.Context, event knx.GroupEvent) {
	l.messageCounter.WithLabelValues("received", "false").Inc()
	destination := GroupAddress(event.Destination)
	logger := l.logger.With(
		"command", event.Command.String(),
		"source", event.Source.String(),
		"destination", event.Destination.String(),
	)

	addr, ok := l.config.AddressConfigs[destination]
	if !ok {
		logger.Debug("Received event but ignore them due to missing configuration")
		return
	}

	if event.Command == knx.GroupRead {
		logger.Debug("Skip group event as it is a GroupRead message.")
		return
	}

	value, err := unpackEvent(event, addr)
	logger = logger.With("dpt", addr.DPT)

	if err != nil {
		logger.Warn(err.Error())
		return
	}

	floatValue, err := extractAsFloat64(value)
	if err != nil {
		logger.Warn(err.Error())
		return
	}
	metricName := l.config.NameFor(addr)
	logger.With(
		"metricName", metricName,
		"value", value,
	).Log(ctx, slog.LevelDebug-2, "Processed received group address value")
	l.metricsChan <- &Snapshot{
		name:        metricName,
		value:       floatValue,
		source:      PhysicalAddress(event.Source),
		timestamp:   time.Now(),
		config:      addr,
		destination: destination,
	}
	l.messageCounter.WithLabelValues("received", "true").Inc()
}

func unpackEvent(event knx.GroupEvent, addr *GroupAddressConfig) (DPT, error) {
	v, found := dpt.Produce(addr.DPT)
	if !found {
		return nil, fmt.Errorf("can not find dpt description for \"%s\" to unpack %s telegram from %s for %s",
			addr.DPT,
			event.Command.String(),
			event.Source.String(),
			event.Destination.String())

	}
	value := v.(DPT)

	if err := value.Unpack(event.Data); err != nil {
		return nil, fmt.Errorf("can not unpack data: %s", err)
	}
	return value, nil
}

func extractAsFloat64(value dpt.DatapointValue) (float64, error) {
	switch v := value.(type) {
	case *dpt.DPT_10001:
		return secondsSinceMidnight(v), nil
	case *dpt.DPT_11001:
		return unixTimeOfDate(v), nil
	case *dpt.DPT_19001:
		return unixTimeOfDateTime(v)
	default:
		return extractScalarAsFloat64(value)
	}
}

func extractScalarAsFloat64(value dpt.DatapointValue) (float64, error) {
	typedValue := reflect.ValueOf(value).Elem()
	kind := typedValue.Kind()
	if kind == reflect.Bool {
		if typedValue.Bool() {
			return 1, nil
		} else {
			return 0, nil
		}
	} else if kind >= reflect.Int && kind <= reflect.Int64 {
		return float64(typedValue.Int()), nil
	} else if kind >= reflect.Uint && kind <= reflect.Uint64 {
		return float64(typedValue.Uint()), nil
	} else if kind >= reflect.Float32 && kind <= reflect.Float64 {
		return typedValue.Float(), nil
	} else {
		return math.NaN(), fmt.Errorf("can not find appropriate type for %s", typedValue.Type().Name())
	}
}
