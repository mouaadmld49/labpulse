// Package buffer keeps the minutes that the server has not confirmed yet, on disk,
// so that they survive a network failure and a restart.
package buffer

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"

	"labpulse/internal/protocol"
)

// Capacity is 24 hours of one-minute summaries.
const Capacity = 24 * 60

// Queue is a first-in, first-out queue. When full, the oldest minute is lost.
// Each minute is one line of JSON in an append-only file.
type Queue struct {
	mu       sync.Mutex
	path     string
	capacity int
	items    []protocol.Minute
	lines    int // lines in the file, including confirmed minutes
}

// Open reads the queue left by a previous run. Unreadable lines, such as the last
// one after a power cut, are ignored.
func Open(path string, capacity int) (*Queue, error) {
	q := &Queue{path: path, capacity: capacity}
	data, err := os.ReadFile(path) //nolint:gosec // path chosen by the program.
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("queue: %w", err)
	}
	lines := bufio.NewScanner(bytes.NewReader(data))
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		var m protocol.Minute
		if json.Unmarshal(lines.Bytes(), &m) == nil && !m.Start.IsZero() {
			q.items = append(q.items, m)
		}
	}
	q.trim()
	return q, q.rewrite()
}

// Push adds a minute. The minute is kept in memory even when the disk fails.
func (q *Queue) Push(m protocol.Minute) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.items = append(q.items, m)
	q.trim()
	if q.lines >= 2*q.capacity {
		return q.rewrite()
	}
	line, err := json.Marshal(m)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(q.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(line, '\n'))
	q.lines++
	return errors.Join(err, f.Sync(), f.Close())
}

// Peek returns up to n of the oldest minutes, without removing them.
func (q *Queue) Peek(n int) []protocol.Minute {
	q.mu.Lock()
	defer q.mu.Unlock()
	return append([]protocol.Minute(nil), q.items[:min(n, len(q.items))]...)
}

// Confirm removes minutes returned by Peek. Some may already be gone if the queue
// overflowed in between, so they are matched by their start.
func (q *Queue) Confirm(sent []protocol.Minute) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, m := range sent {
		if len(q.items) > 0 && q.items[0].Start.Equal(m.Start) {
			q.items = q.items[1:]
		}
	}
	// Until the queue is empty, confirmed minutes stay in the file. After a crash
	// they would be sent twice, which the server ignores.
	if len(q.items) == 0 && q.lines > 0 {
		return q.rewrite()
	}
	return nil
}

// Len returns the number of minutes waiting.
func (q *Queue) Len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.items)
}

func (q *Queue) trim() {
	if extra := len(q.items) - q.capacity; extra > 0 {
		q.items = append([]protocol.Minute(nil), q.items[extra:]...)
	}
}

// rewrite replaces the file in one step, so a power cut leaves the old or the new one.
func (q *Queue) rewrite() error {
	var data bytes.Buffer
	enc := json.NewEncoder(&data)
	for _, m := range q.items {
		if err := enc.Encode(m); err != nil {
			return err
		}
	}
	tmp := q.path + ".tmp"
	if err := os.WriteFile(tmp, data.Bytes(), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, q.path); err != nil {
		return err
	}
	q.lines = len(q.items)
	return nil
}
