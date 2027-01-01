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
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"regexp"
	"strings"

	"github.com/chr-fritz/knx-exporter/pkg/knx/export"
	"github.com/chr-fritz/knx-exporter/pkg/utils"
	"github.com/ghodss/yaml"
)

func ConvertGroupAddresses(src string, target string) error {
	addressExport, err := parseExport(src)
	if err != nil {
		return err
	}

	groupAddresses := collectGroupAddresses(addressExport.GroupRange)

	addressConfigs := convertAddresses(groupAddresses)
	cfg := Config{
		AddressConfigs: addressConfigs,
		MetricsPrefix:  "knx_",
	}

	return writeConfig(cfg, target)
}

func writeConfig(cfg Config, target string) error {
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("can not marshal config: %s", err)
	}
	targetFile, err := os.Create(target)
	if err != nil {
		return fmt.Errorf("can not create file %s: %s", target, err)
	}

	err = writeAndClose(targetFile, data)
	if err != nil {
		return fmt.Errorf("can not write config into %s: %w", target, err)
	}
	return nil
}

func writeAndClose(target io.WriteCloser, data []byte) error {
	_, err := target.Write(data)
	return errors.Join(err, target.Close())
}

func parseExport(src string) (export.GroupAddressExport, error) {
	source, err := os.Open(src)
	if err != nil {
		return export.GroupAddressExport{}, fmt.Errorf("can not open source file '%s': %s", src, err)
	}
	defer utils.Close(source)

	decoder := xml.NewDecoder(source)
	addressExport := export.GroupAddressExport{}
	err = decoder.Decode(&addressExport)
	if err != nil {
		return export.GroupAddressExport{}, fmt.Errorf("can not parse group address export: %s", err)
	}
	return addressExport, nil
}

func collectGroupAddresses(groupRange []export.GroupRange) []export.GroupAddress {
	var addresses []export.GroupAddress

	for _, gr := range groupRange {
		addresses = append(addresses, gr.GroupAddress...)
		addresses = append(addresses, collectGroupAddresses(gr.GroupRange)...)
	}

	return addresses
}

func convertAddresses(groupAddresses []export.GroupAddress) map[GroupAddress]*GroupAddressConfig {
	addressConfigs := make(map[GroupAddress]*GroupAddressConfig)
	for _, ga := range groupAddresses {
		logger := slog.With("address", ga.Address)
		address, err := NewGroupAddress(ga.Address)
		if err != nil {
			logger.Warn("Can not convert address: " + err.Error())
			continue
		}

		name, err := normalizeMetricName(ga.Name)
		if err != nil {
			logger.Info("Can not normalize group address name: " + err.Error())
		}
		dpt, err := normalizeDPTs(ga.DPTs)
		if err != nil {
			logger.Info("Can not normalize data type: " + err.Error())
		}
		cfg := &GroupAddressConfig{
			Name:       name,
			Comment:    ga.Name + "\n" + ga.Description,
			DPT:        dpt,
			MetricType: "",
			Export:     false,
			ReadActive: false,
			MaxAge:     0,
		}
		addressConfigs[address] = cfg
	}
	return addressConfigs
}

var validMetricRegex = regexp.MustCompile("^[a-zA-Z_:][a-zA-Z0-9_:]*$")
var replaceMetricRegex = regexp.MustCompile("[^a-zA-Z0-9_:]")
var latin1Replacer = strings.NewReplacer("Ä", "Ae", "Ü", "Ue", "Ö", "Oe", "ä", "ae", "ü", "ue", "ö", "oe", "ß", "ss")

func normalizeMetricName(name string) (string, error) {
	if validMetricRegex.MatchString(name) {
		return name, nil
	}

	normalized := latin1Replacer.Replace(name)
	if validMetricRegex.MatchString(normalized) {
		return normalized, nil
	}
	normalized = replaceMetricRegex.ReplaceAllLiteralString(normalized, "_")
	if !validMetricRegex.MatchString(normalized) {
		return "", fmt.Errorf("the group address name \"%s\" don't matchs the following regex: [a-zA-Z_:][a-zA-Z0-9_:]*", name)
	}
	return normalized, nil
}

// KNX 03_07_02 defines both numbers as 16 bit, and the KNX XML schema allows a space-separated list of types.
// Not the POSIX variant: its anchors match at every line break, so a malformed value could pass.
var dptRegex = regexp.MustCompile("^(DPT|DPST)-([0-9]{1,5})(-([0-9]{1,5}))?( |$)")

func normalizeDPTs(dpt string) (string, error) {
	matches := dptRegex.FindStringSubmatch(dpt)
	if matches == nil {
		return "", fmt.Errorf("data type \"%s\" is not a valid knx type", dpt)
	}
	if matches[4] == "" {
		return fmt.Sprintf("%s.*", matches[2]), nil
	}
	return fmt.Sprintf("%s.%03s", matches[2], matches[4]), nil
}
