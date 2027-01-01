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
	"errors"
	"os"
	"syscall"
	"testing"

	"github.com/ghodss/yaml"
	"github.com/stretchr/testify/assert"
)

func TestConvertGroupAddresses(t *testing.T) {
	tests := []struct {
		name       string
		src        string
		wantTarget string
		wantErr    bool
	}{
		{"full", "fixtures/ga-export.xml", "fixtures/ga-config.yaml", false},
		{"source do not exists", "fixtures/invalid.xml", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpFile, err := os.CreateTemp("", "")
			assert.NoError(t, err)
			defer func() {
				_ = os.Remove(tmpFile.Name())
			}()

			if err := ConvertGroupAddresses(tt.src, tmpFile.Name()); (err != nil) != tt.wantErr {
				t.Errorf("ConvertGroupAddresses() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if tt.wantErr {
				return
			}

			assert.FileExists(t, tmpFile.Name())

			expected, err := os.ReadFile(tt.wantTarget)
			assert.NoError(t, err)
			expected, err = yaml.YAMLToJSON(expected)
			assert.NoError(t, err)
			actual, err := os.ReadFile(tmpFile.Name())
			assert.NoError(t, err)
			actual, err = yaml.YAMLToJSON(actual)
			assert.NoError(t, err)

			assert.JSONEq(t, string(expected), string(actual))
		})
	}
}

type fakeWriteCloser struct {
	writeErr error
	closeErr error

	written    []byte
	closeCalls int
}

func (f *fakeWriteCloser) Write(p []byte) (int, error) {
	if f.writeErr != nil {
		return 0, f.writeErr
	}
	f.written = append(f.written, p...)
	return len(p), nil
}

func (f *fakeWriteCloser) Close() error {
	f.closeCalls++
	return f.closeErr
}

func Test_writeAndClose(t *testing.T) {
	errWrite := errors.New("write failed")
	errClose := errors.New("close failed")

	tests := []struct {
		name        string
		writeErr    error
		closeErr    error
		wantWritten string
		wantErr     error
	}{
		{"write_and_close_succeed", nil, nil, "config", nil},
		{"close_fails", nil, errClose, "config", errClose},
		{"write_fails", errWrite, nil, "", errWrite},
		{"write_and_close_fail", errWrite, errClose, "", errWrite},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			target := &fakeWriteCloser{writeErr: tt.writeErr, closeErr: tt.closeErr}

			err := writeAndClose(target, []byte("config"))

			assert.ErrorIs(t, err, tt.wantErr)
			assert.Equal(t, tt.wantWritten, string(target.written))
			assert.Equal(t, 1, target.closeCalls)
		})
	}
}

func Test_writeConfig_returnsWriteError(t *testing.T) {
	const fullDevice = "/dev/full"
	if _, err := os.Stat(fullDevice); err != nil {
		t.Skip("needs a device that fails every write: " + err.Error())
	}

	err := writeConfig(Config{}, fullDevice)

	assert.ErrorIs(t, err, syscall.ENOSPC)
}

func Test_normalizeMetricName(t *testing.T) {
	tests := []struct {
		name    string
		want    string
		wantErr bool
	}{
		{"is_valid_regex", "is_valid_regex", false},
		{"Is_1_valid_regex", "Is_1_valid_regex", false},
		{"eine gültige ga", "eine_gueltige_ga", false},
		{"ÄÜÖäüöß", "AeUeOeaeueoess", false},
		{"6_asdf", "", true},

		{"Licht Kueche\nEG", "Licht_Kueche_EG", false},
		{"Licht Kueche\r\nEG", "Licht_Kueche__EG", false},
		{"Licht\nEG", "Licht_EG", false},
		{"Licht Küche\n1 OG", "Licht_Kueche_1_OG", false},
		{"Küche\n1 OG", "Kueche_1_OG", false},
		{"Licht\n", "Licht_", false},
		{"1\nfoo", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := normalizeMetricName(tt.name)
			if (err != nil) != tt.wantErr {
				t.Errorf("normalizeMetricName() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

func Test_normalizeDPTs(t *testing.T) {
	tests := []struct {
		name    string
		dpt     string
		want    string
		wantErr bool
	}{
		{"DPST-1-1", "DPST-1-1", "1.001", false},
		{"DPST-1-5", "DPST-1-5", "1.005", false},
		{"DPST-1-7", "DPST-1-7", "1.007", false},
		{"DPST-1-8", "DPST-1-8", "1.008", false},
		{"DPST-20-102", "DPST-20-102", "20.102", false},
		{"DPST-3-7", "DPST-3-7", "3.007", false},
		{"DPST-5-1", "DPST-5-1", "5.001", false},
		{"DPST-7-7", "DPST-7-7", "7.007", false},
		{"DPST-9-1", "DPST-9-1", "9.001", false},
		{"DPT-1", "DPT-1", "1.*", false},
		{"DPT-13", "DPT-13", "13.*", false},
		{"DPT-5", "DPT-5", "5.*", false},
		{"DPT-7", "DPT-7", "7.*", false},
		{"DPT-9", "DPT-9", "9.*", false},
		{"invalid", "DPT9", "", true},

		{"main_type_with_three_digits", "DPST-232-600", "232.600", false},
		{"main_type_with_three_digits_without_subtype", "DPT-232", "232.*", false},
		{"main_type_251_with_subtype", "DPST-251-600", "251.600", false},
		{"main_type_with_five_digits", "DPT-65535", "65535.*", false},

		{"subtype_with_four_digits", "DPST-14-1200", "14.1200", false},
		{"subtype_with_five_digits", "DPST-14-65535", "14.65535", false},
		{"subtype_with_two_digits_is_padded", "DPST-14-19", "14.019", false},

		{"first_of_several_types_with_three_digit_main_type", "DPST-232-600 DPST-1-1", "232.600", false},
		{"first_of_several_types_with_subtype", "DPST-1-1 DPT-1", "1.001", false},
		{"first_of_several_types_without_subtype", "DPT-1 DPST-1-1", "1.*", false},

		{"malformed_trailing_characters", "DPST-1-1abc", "", true},
		{"malformed_leading_characters", "xDPST-1-1", "", true},
		{"malformed_main_type_with_six_digits", "DPT-123456", "", true},
		{"malformed_subtype_with_six_digits", "DPST-1-123456", "", true},
		{"malformed_first_type_before_valid_type", "DPST-1-1abc DPST-1-1", "", true},
		{"malformed_line_before_valid_type", "garbage\nDPST-1-1", "", true},
		{"malformed_line_after_valid_type", "DPST-1-1\nabc", "", true},
		{"malformed_empty_string", "", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := normalizeDPTs(tt.dpt)
			if (err != nil) != tt.wantErr {
				t.Errorf("normalizeDPTs() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			assert.Equal(t, tt.want, got)
		})
	}
}
