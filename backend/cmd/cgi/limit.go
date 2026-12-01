//go:build linux || darwin

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

type fileLimiter struct{ dir string }

type window struct {
	Count int
	Until time.Time
}

func (l *fileLimiter) allow(key string, limit int, now time.Time) bool {
	lock, err := os.OpenFile(filepath.Join(l.dir, "rate.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return false
	}
	defer lock.Close()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX) != nil {
		return false
	}

	path := filepath.Join(l.dir, "rate.json")
	windows := make(map[string]window)
	data, err := os.Open(path)
	if err == nil {
		err = json.NewDecoder(io.LimitReader(data, 2<<20)).Decode(&windows)
		_ = data.Close()
		if err != nil || windows == nil {
			return false
		}
	} else if !os.IsNotExist(err) {
		return false
	}
	for key, item := range windows {
		if !now.Before(item.Until) {
			delete(windows, key)
		}
	}

	sum := sha256.Sum256([]byte(key))
	key = hex.EncodeToString(sum[:])
	item, found := windows[key]
	if !found {
		if len(windows) >= 10000 {
			return false
		}
		item.Until = now.Add(time.Minute)
	}
	if item.Count >= limit {
		return false
	}
	item.Count++
	windows[key] = item

	out, err := os.CreateTemp(l.dir, "rate-*.tmp")
	if err != nil {
		return false
	}
	defer os.Remove(out.Name())
	err = json.NewEncoder(out).Encode(windows)
	closeErr := out.Close()
	return err == nil && closeErr == nil && os.Rename(out.Name(), path) == nil
}
