//go:build linux || darwin

package main

import (
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestFileLimiterSharesWindow(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	var accepted atomic.Int32
	var workers sync.WaitGroup
	for range 30 {
		workers.Go(func() {
			if (&fileLimiter{dir: dir}).allow("auth:203.0.113.1", 20, now) {
				accepted.Add(1)
			}
		})
	}
	workers.Wait()
	if got := accepted.Load(); got != 20 {
		t.Fatalf("accepted %d, want 20", got)
	}
	l := &fileLimiter{dir: dir}
	if !l.allow("203.0.113.1", 300, now) || !l.allow("auth:203.0.113.2", 20, now) {
		t.Fatal("independent limits were affected by the auth limit")
	}
	if !l.allow("auth:203.0.113.1", 20, now.Add(time.Minute)) {
		t.Fatal("expired window did not reset")
	}
	if (&fileLimiter{dir: filepath.Join(dir, "missing")}).allow("auth:203.0.113.1", 20, now) {
		t.Fatal("missing state directory should fail closed")
	}
}
