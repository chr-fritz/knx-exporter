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
	"errors"
	"time"

	"github.com/chr-fritz/knx-go/knx/dpt"
)

func secondsSinceMidnight(t *dpt.DPT_10001) float64 {
	return float64(int(t.Hour)*3600 + int(t.Minutes)*60 + int(t.Seconds))
}

func unixTimeOfDate(d *dpt.DPT_11001) float64 {
	return unixTime(d.Year, d.Month, d.Day, 0, 0, 0)
}

func unixTimeOfDateTime(d *dpt.DPT_19001) (float64, error) {
	if d.Fault || d.NoYear || d.NoDate || d.NoTime {
		return 0, errors.New("date and time are incomplete or the sender reports a fault")
	}
	return unixTime(d.Year, d.Month, d.Day, d.Hour, d.Minutes, d.Seconds), nil
}

// unixTime uses the local zone because KNX transmits local time without a zone.
// Hour 24 results in 00:00 of the following day.
func unixTime(year uint16, month, day, hour, minutes, seconds uint8) float64 {
	return float64(time.Date(int(year), time.Month(month), int(day),
		int(hour), int(minutes), int(seconds), 0, time.Local).Unix())
}
