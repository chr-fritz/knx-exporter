// Copyright © 2026 Christian Fritz <mail@chr-fritz.de>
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
	"log"
	"log/slog"
	"testing"
	"time"

	"github.com/chr-fritz/knx-go/knx"
	"github.com/chr-fritz/knx-go/knx/cemi"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func useLocalZone(t *testing.T, name string) {
	t.Helper()
	zone, err := time.LoadLocation(name)
	require.NoError(t, err)
	previous := time.Local
	t.Cleanup(func() { time.Local = previous })
	time.Local = zone
}

// receiveValues returns the metric values the listener makes of the telegrams.
// Both channels are buffered and inbound is closed up front, so Run returns by
// itself and a missing value needs no timeout to be noticed.
func receiveValues(t *testing.T, dpt string, telegrams ...[]byte) []float64 {
	t.Helper()
	inbound := make(chan knx.GroupEvent, len(telegrams))
	for _, data := range telegrams {
		inbound <- knx.GroupEvent{Destination: cemi.GroupAddr(1), Command: knx.GroupWrite, Data: data}
	}
	close(inbound)
	metricsChan := make(chan *Snapshot, len(telegrams))

	NewListener(
		&Config{
			MetricsPrefix:  "knx_",
			AddressConfigs: map[GroupAddress]*GroupAddressConfig{GroupAddress(1): {Name: "a", DPT: dpt, Export: true}},
		},
		metricsChan,
		prometheus.NewCounterVec(prometheus.CounterOpts{}, []string{"direction", "processed"}),
	).Run(t.Context(), inbound)
	close(metricsChan)

	var values []float64
	for snapshot := range metricsChan {
		values = append(values, snapshot.value)
	}
	return values
}

func Test_listener_Run_timeOfDay(t *testing.T) {
	tests := []struct {
		name string
		zone string
		data []byte
		want float64
	}{
		{"without weekday", "UTC", []byte{0, 18, 30, 15}, 66615},
		{"Wednesday", "UTC", []byte{0, 3<<5 | 18, 30, 15}, 66615},
		{"Sunday", "UTC", []byte{0, 7<<5 | 18, 30, 15}, 66615},
		{"zone does not matter", "Europe/Berlin", []byte{0, 3<<5 | 18, 30, 15}, 66615},
		{"midnight", "Europe/Berlin", []byte{0, 0, 0, 0}, 0},
		{"last second", "Europe/Berlin", []byte{0, 23, 59, 59}, 86399},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			useLocalZone(t, tt.zone)

			assert.Equal(t, []float64{tt.want}, receiveValues(t, "10.001", tt.data))
		})
	}
}

func Test_listener_Run_date(t *testing.T) {
	tests := []struct {
		name string
		zone string
		data []byte
		want float64
	}{
		{"2026-12-30 in Berlin", "Europe/Berlin", []byte{0, 30, 12, 26}, 1798585200},
		{"2026-12-30 in UTC", "UTC", []byte{0, 30, 12, 26}, 1798588800},
		{"2026-07-01 in Berlin", "Europe/Berlin", []byte{0, 1, 7, 26}, 1782856800},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			useLocalZone(t, tt.zone)

			assert.Equal(t, []float64{tt.want}, receiveValues(t, "11.001", tt.data))
		})
	}
}

func Test_listener_Run_dateTime(t *testing.T) {
	tests := []struct {
		name string
		zone string
		data []byte
		want float64
	}{
		{"winter in Berlin", "Europe/Berlin", []byte{0, 126, 12, 30, 114, 30, 15, 64, 128}, 1798651815},
		{"winter in UTC", "UTC", []byte{0, 126, 12, 30, 114, 30, 15, 64, 128}, 1798655415},
		{"without weekday", "Europe/Berlin", []byte{0, 126, 12, 30, 18, 30, 15, 0x04, 0}, 1798651815},
		{"summer in Berlin", "Europe/Berlin", []byte{0, 126, 7, 1, 3<<5 | 12, 0, 0, 0x01, 0}, 1782900000},
		// The zone decides, because not every sender maintains the SummerTime bit.
		{"summer in Berlin without the flag", "Europe/Berlin", []byte{0, 126, 7, 1, 3<<5 | 12, 0, 0, 0, 0}, 1782900000},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			useLocalZone(t, tt.zone)

			assert.Equal(t, []float64{tt.want}, receiveValues(t, "19.001", tt.data))
		})
	}
}

func Test_listener_Run_dateTimeEndOfDay(t *testing.T) {
	tests := []struct {
		name string
		data []byte
		want float64
	}{
		{"next day", []byte{0, 126, 12, 30, 24, 0, 0, 0, 0}, 1798671600},
		{"next year", []byte{0, 126, 12, 31, 24, 0, 0, 0, 0}, 1798758000},
		// This day has 23 hours, so adding 24 hours to its midnight would be wrong.
		{"day of the change to summer time", []byte{0, 126, 3, 29, 24, 0, 0, 0, 0}, 1774821600},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			useLocalZone(t, "Europe/Berlin")

			assert.Equal(t, []float64{tt.want}, receiveValues(t, "19.001", tt.data))
		})
	}
}

func Test_listener_Run_dateTimeWithoutValue(t *testing.T) {
	tests := []struct {
		name  string
		flags byte
	}{
		{"Fault", 0x80},
		{"NoYear", 0x10},
		{"NoDate", 0x08},
		{"NoTime", 0x02},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			useLocalZone(t, "Europe/Berlin")
			var logs bytes.Buffer
			previous, previousOutput, previousFlags := slog.Default(), log.Writer(), log.Flags()
			t.Cleanup(func() {
				slog.SetDefault(previous)
				// SetDefault redirected the log package too, and does not undo that.
				log.SetOutput(previousOutput)
				log.SetFlags(previousFlags)
			})
			slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))

			// The valid telegram behind it proves that the listener still runs, and
			// that the first one is not just dropped because 19.001 is unknown.
			values := receiveValues(t, "19.001",
				[]byte{0, 126, 12, 30, 114, 30, 15, tt.flags, 0},
				[]byte{0, 126, 12, 30, 114, 30, 15, 0, 0},
			)

			assert.Equal(t, []float64{1798651815}, values)
			// Run itself warns when it ends, so the warning has to name a telegram.
			assert.Regexp(t, `level=WARN .*destination=0/0/1`, logs.String())
			assert.NotContains(t, logs.String(), "level=ERROR")
		})
	}
}
