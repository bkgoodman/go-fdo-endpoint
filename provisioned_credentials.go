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

	"github.com/fido-device-onboard/go-fdo/fsim"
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
	// AuthorizedKeys stores authorized_key credentials (type 6) for the OS to apply.
	AuthorizedKeys AuthorizedKeysSink `yaml:"authorized_keys"`
}

// AuthorizedKeysSink is where authorized_key credentials are recorded: for each credential,
// <dir>/<id>.pub (the public key line) and <dir>/<id>.env (USERNAME, ROLE, CREATE_ACCOUNT, ADMIN_REAUTH,
// shell-quoted). Installing the key for the account (and mapping ROLE to sudo / groups) is
// OS-specific and done by the OS's own script (e.g. an installer's late command). Without a
// dir the device refuses authorized_key credentials (error result to the owner).
type AuthorizedKeysSink struct {
	Dir string `yaml:"dir"`
}

// storeAuthorizedKey validates an authorized_key credential and records it in sink.Dir.
func storeAuthorizedKey(sink AuthorizedKeysSink, id string, data []byte) (fsim.AuthorizedKeyCredential, error) {
	if sink.Dir == "" {
		return fsim.AuthorizedKeyCredential{}, fmt.Errorf("authorized_key credentials are not supported by this device configuration")
	}
	if !filepath.IsAbs(sink.Dir) {
		return fsim.AuthorizedKeyCredential{}, fmt.Errorf("authorized_keys dir %q must be absolute", sink.Dir)
	}
	k, err := fsim.ParseAuthorizedKeyCredential(data)
	if err != nil {
		return k, err
	}
	name := safeCredentialFileName(id)
	b := func(v bool) string {
		if v {
			return "1"
		}
		return "0"
	}
	env := "USERNAME=" + shellQuote(k.Username) + "\nROLE=" + shellQuote(k.Role) + "\nCREATE_ACCOUNT=" + b(k.CreateAccount) +
		"\nADMIN_REAUTH=" + b(k.AdminReauth) + "\nCREDENTIAL_ID=" + shellQuote(id) + "\n"
	pub := filepath.Join(sink.Dir, name+".pub")
	envPath := filepath.Join(sink.Dir, name+".env")
	if _, err := storeProvisionedCredential(map[string]ProvisionedCredentialSink{"k": {Path: pub, Mode: "0644"}}, "k", []byte(strings.TrimSpace(k.PublicKey)+"\n")); err != nil {
		return k, err
	}
	_, err = storeProvisionedCredential(map[string]ProvisionedCredentialSink{"e": {Path: envPath, Mode: "0600"}}, "e", []byte(env))
	return k, err
}

// safeCredentialFileName maps a credential id to a file name (letters, digits, . _ -).
func safeCredentialFileName(id string) string {
	out := strings.Map(func(r rune) rune {
		if r == '.' || r == '_' || r == '-' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			return r
		}
		return '_'
	}, id)
	out = strings.TrimLeft(out, ".")
	if out == "" {
		out = "credential"
	}
	return out
}

// shellQuote single-quotes s for a POSIX shell.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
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
