package main

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// Rendezvous cache (-rv-cache FILE / operation.rv_cache): after a successful TO2 the endpoint
// saves the onboarding service URL that worked; later runs skip TO1 and go straight to that
// URL (as with -to2). If TO2 there fails, the cache is deleted and the endpoint falls back to
// TO1. Point it at tmpfs (e.g. /run/fdo/rv-cache) to forget it on reboot. This keeps all the
// phases of one installation (installer, reports, first boot) on one onboarding service.

// lastTO2URL is the onboarding service URL of the last successful TO2 attempt.
var lastTO2URL string

// readRVCache returns the cached TO2 URL, or "" if there is none.
func readRVCache(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	u := strings.TrimSpace(string(b))
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		slog.Warn("rv-cache: ignoring invalid content", "file", path)
		return ""
	}
	return u
}

// writeRVCache saves url atomically (0600).
func writeRVCache(path, url string) error {
	if path == "" || url == "" {
		return nil
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".rv-cache-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.WriteString(url + "\n"); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// runWithRVCache runs the client using the cache: cached URL first (TO1 skipped); on failure the
// cache is removed and the normal path (TO1 + TO2) runs; after a successful TO1/TO2 the working
// URL is saved.
func runWithRVCache(path string, cached func(addr string) error, normal func() error) error {
	if u := readRVCache(path); u != "" {
		fmt.Printf("rv-cache: skipping rendezvous, TO2 at %s\n", u)
		err := cached(u)
		if err == nil {
			return nil
		}
		slog.Warn("rv-cache: TO2 at cached onboarding service failed; removing cache and running TO1", "url", u, "error", err)
		_ = os.Remove(path)
	}
	lastTO2URL = ""
	if err := normal(); err != nil {
		return err
	}
	if err := writeRVCache(path, lastTO2URL); err != nil {
		slog.Warn("rv-cache: could not save", "file", path, "error", err)
	}
	return nil
}
