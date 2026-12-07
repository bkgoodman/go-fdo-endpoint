// SPDX-FileCopyrightText: (C) 2026 Dell Technologies
// SPDX-License-Identifier: Apache 2.0

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStoreProvisionedCredential(t *testing.T) {
	dir := t.TempDir()
	sinks := map[string]ProvisionedCredentialSink{
		"dap-agent-config": {Path: filepath.Join(dir, "etc", "agent.env"), Encoding: "base64"},
		"raw":              {Path: filepath.Join(dir, "raw.txt"), Mode: "0644"},
		"relative":         {Path: "agent.env"},
		"dotdot":           {Path: dir + "/x/../y"},
		"badmode":          {Path: filepath.Join(dir, "m"), Mode: "9"},
		"badenc":           {Path: filepath.Join(dir, "e"), Encoding: "hex"},
	}
	if ok, err := storeProvisionedCredential(sinks, "dap-agent-config", []byte("TUFDSElORV9JRD1TVkNUQUctMQo=\n")); !ok || err != nil {
		t.Fatalf("base64 sink: ok=%v err=%v", ok, err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "etc", "agent.env"))
	st, _ := os.Stat(filepath.Join(dir, "etc", "agent.env"))
	if string(got) != "MACHINE_ID=SVCTAG-1\n" || st.Mode().Perm() != 0o600 {
		t.Fatalf("got %q mode %v", got, st.Mode().Perm())
	}
	if ok, err := storeProvisionedCredential(sinks, "raw", []byte("secret")); !ok || err != nil {
		t.Fatalf("raw sink: %v", err)
	}
	if st, _ := os.Stat(filepath.Join(dir, "raw.txt")); st.Mode().Perm() != 0o644 {
		t.Fatalf("raw mode %v", st.Mode().Perm())
	}
	if ok, err := storeProvisionedCredential(sinks, "unknown", []byte("x")); ok || err != nil {
		t.Fatalf("unknown id must be ignored: ok=%v err=%v", ok, err)
	}
	for _, id := range []string{"relative", "dotdot", "badmode", "badenc"} {
		if ok, err := storeProvisionedCredential(sinks, id, []byte("eA==")); !ok || err == nil {
			t.Errorf("%s: want error, got ok=%v err=%v", id, ok, err)
		}
	}
	if _, err := storeProvisionedCredential(sinks, "dap-agent-config", []byte("not base64!")); err == nil {
		t.Error("invalid base64 must be refused")
	}
	left, _ := filepath.Glob(filepath.Join(dir, "etc", ".agent.env.*"))
	if len(left) != 0 {
		t.Errorf("temp files left behind: %v", left)
	}
}

func TestAcceptsPayloads(t *testing.T) {
	if acceptsPayloads(PayloadHandlerConfig{DefaultAction: "reject"}) {
		t.Error("no MIME types + reject must not advertise fdo.payload")
	}
	if acceptsPayloads(PayloadHandlerConfig{MimeTypes: map[string]PayloadMimeTypeHandler{"a/b": {Enabled: false}}}) {
		t.Error("only disabled handlers must not advertise fdo.payload")
	}
	if !acceptsPayloads(PayloadHandlerConfig{MimeTypes: map[string]PayloadMimeTypeHandler{"a/b": {Enabled: true}}}) ||
		!acceptsPayloads(PayloadHandlerConfig{DefaultAction: "accept"}) {
		t.Error("enabled handler or default accept must advertise fdo.payload")
	}
}
