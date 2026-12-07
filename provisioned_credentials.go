// SPDX-FileCopyrightText: (C) 2026 Dell Technologies
// SPDX-License-Identifier: Apache 2.0

package main

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ProvisionedCredentialSink says where a Provisioned Credential (fdo.credentials, owner → device:
// password or secret) with a given credential id is stored on the device. The credential id is
// the contract between owner and device (e.g. "dap-agent-config" for a management agent's
// settings); ids without a sink are ignored.
type ProvisionedCredentialSink struct {
	Path     string `yaml:"path"`     // absolute file path, written atomically
	Mode     string `yaml:"mode"`     // octal file mode, default 0600
	Encoding string `yaml:"encoding"` // "" = raw bytes, "base64" = decode before writing
}

// CredentialsConfig configures how fdo.credentials data from the owner is applied.
type CredentialsConfig struct {
	Provisioned map[string]ProvisionedCredentialSink `yaml:"provisioned"`
}

// storeProvisionedCredential writes credential id to its configured sink. It reports whether a
// sink exists for the id.
func storeProvisionedCredential(sinks map[string]ProvisionedCredentialSink, id string, data []byte) (bool, error) {
	sink, ok := sinks[id]
	if !ok {
		return false, nil
	}
	if !filepath.IsAbs(sink.Path) || filepath.Clean(sink.Path) != sink.Path {
		return true, fmt.Errorf("credential %q: sink path %q must be absolute and clean", id, sink.Path)
	}
	mode := os.FileMode(0o600)
	if sink.Mode != "" {
		m, err := strconv.ParseUint(sink.Mode, 8, 32)
		if err != nil || m > 0o777 {
			return true, fmt.Errorf("credential %q: bad mode %q", id, sink.Mode)
		}
		mode = os.FileMode(m)
	}
	switch sink.Encoding {
	case "":
	case "base64":
		dec, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
		if err != nil {
			return true, fmt.Errorf("credential %q: not base64: %w", id, err)
		}
		data = dec
	default:
		return true, fmt.Errorf("credential %q: unknown encoding %q", id, sink.Encoding)
	}
	if err := os.MkdirAll(filepath.Dir(sink.Path), 0o755); err != nil {
		return true, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(sink.Path), "."+filepath.Base(sink.Path)+".*")
	if err != nil {
		return true, err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return true, err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return true, err
	}
	if err := tmp.Close(); err != nil {
		return true, err
	}
	return true, os.Rename(tmp.Name(), sink.Path)
}
