package main

import (
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"
)

func TestSendArgs(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(a, []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := sendArgs([]string{"--hidden"}); got != nil {
		t.Fatalf("no --send: %v", got)
	}
	got := sendArgs([]string{"/usr/bin/portide", sendFlag, a, filepath.Join(dir, "missing"), a, dir})
	if !slices.Equal(got, []string{a, dir}) {
		t.Fatalf("sendArgs = %v", got)
	}
}

// 界面准备好之前送来的路径由 take 取走；之后的合并成一次事件。
func TestSendQueue(t *testing.T) {
	var mu sync.Mutex
	var emitted [][]string
	q := &sendQueue{wait: 20 * time.Millisecond, emit: func(p []string) {
		mu.Lock()
		emitted = append(emitted, p)
		mu.Unlock()
	}}
	q.add("a", "b")
	q.add("a")
	if got := q.take(); !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("take = %v", got)
	}
	q.add("c")
	q.add("d")
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(emitted) != 1 || !slices.Equal(emitted[0], []string{"c", "d"}) {
		t.Fatalf("emitted = %v", emitted)
	}
	if got := q.take(); got != nil {
		t.Fatalf("second take = %v", got)
	}
}
