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
	"testing"

	"github.com/chr-fritz/knx-go/knx"
	"github.com/stretchr/testify/assert"
)

func Test_exportedValueOfDatapointType(t *testing.T) {
	tests := []struct {
		name string
		dpt  string
		data []byte
		want float64
	}{
		{"steps of 10 ms in seconds", "7.003", []byte{0, 0x04, 0xD2}, 12.34},
		{"steps of 100 ms in seconds", "7.004", []byte{0, 0x04, 0xD2}, 123.4},
		{"minutes", "7.006", []byte{0, 0x04, 0xD2}, 1234},
		{"signed steps of 10 ms in seconds", "8.003", []byte{0, 0xFB, 0x2E}, -12.34},
		{"signed steps of 100 ms in seconds", "8.004", []byte{0, 0xFB, 0x2E}, -123.4},
		{"kelvin per percent", "9.023", []byte{0, 0x02, 0x26}, 5.5},
		{"dimming step up", "3.007", []byte{0x0B}, 3},
		{"dimming step down", "3.007", []byte{0x03}, -3},
		{"counter pulses", "5.010", []byte{0, 200}, 200},
		{"signed percent", "6.001", []byte{0, 0xFF}, -1},
		{"operating hours", "12.102", []byte{0, 0, 0, 0x04, 0xD2}, 1234},
		{"litres", "13.1200", []byte{0, 0xFF, 0xFF, 0xFF, 0xFF}, -1},
		{"enumeration", "20.001", []byte{0, 2}, 2},
		{"active energy", "29.010", []byte{0, 0, 0, 0, 0, 0, 0, 0x04, 0xD2}, 1234},
	}
	for _, tt := range tests {
		t.Run(tt.dpt+" "+tt.name, func(t *testing.T) {
			value, err := unpackEvent(knx.GroupEvent{Data: tt.data}, &GroupAddressConfig{DPT: tt.dpt})
			if !assert.NoError(t, err) {
				return
			}

			got, err := extractAsFloat64(value)
			assert.NoError(t, err)
			// The library decodes fractions as float32.
			assert.InDelta(t, tt.want, got, 1e-4)
		})
	}
}
