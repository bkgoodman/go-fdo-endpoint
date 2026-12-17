package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestRVCache(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rv-cache")
	var cachedCalls, normalCalls []string
	cachedOK := true
	cached := func(addr string) error {
		cachedCalls = append(cachedCalls, addr)
		if !cachedOK {
			return errors.New("TO2 failed")
		}
		return nil
	}
	normal := func() error {
		normalCalls = append(normalCalls, "rv")
		lastTO2URL = "https://onb-b.example:8443"
		return nil
	}

	// No cache: TO1 path, then the working URL is saved.
	if err := runWithRVCache(path, cached, normal); err != nil || len(normalCalls) != 1 || len(cachedCalls) != 0 {
		t.Fatalf("first run: %v %v %v", err, normalCalls, cachedCalls)
	}
	if readRVCache(path) != "https://onb-b.example:8443" {
		t.Fatalf("cache not written: %q", readRVCache(path))
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode())
	}
	// Cache present: TO1 skipped.
	if err := runWithRVCache(path, cached, normal); err != nil || len(cachedCalls) != 1 || len(normalCalls) != 1 || cachedCalls[0] != "https://onb-b.example:8443" {
		t.Fatalf("cached run: %v %v %v", err, normalCalls, cachedCalls)
	}
	// Cached TO2 fails: cache removed, TO1 runs, new working URL saved.
	cachedOK = false
	if err := runWithRVCache(path, cached, normal); err != nil || len(normalCalls) != 2 {
		t.Fatalf("fallback: %v %v", err, normalCalls)
	}
	// TO1 path fails: nothing is cached.
	_ = os.Remove(path)
	fail := func() error { lastTO2URL = ""; return errors.New("all TO2 attempts failed") }
	if err := runWithRVCache(path, cached, fail); err == nil || readRVCache(path) != "" {
		t.Fatal("failed onboarding must not write the cache")
	}
	// Garbage in the file is ignored.
	_ = os.WriteFile(path, []byte("not a url"), 0o600)
	if readRVCache(path) != "" {
		t.Fatal("invalid cache content must be ignored")
	}
}
