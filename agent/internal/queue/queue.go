// Package queue is a small disk-backed FIFO of JSON records. The agent puts
// every event it wants to report here first; a sender drains it to the
// control plane. Records survive control-plane outages and agent restarts.
//
// Layout in Dir:
//
//	00000000000000000001.jsonl   segments, one record per line, oldest first
//	cursor                       "<segment number> <byte offset>" of the next unsent record
//
// Delivery is at-least-once: after a crash between sending and Ack a few
// records may be sent again. The control plane deduplicates by event uid.
package queue

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Options tune a Queue.
type Options struct {
	// SegmentBytes: start a new segment after this many bytes (default 1 MiB).
	SegmentBytes int64
	// MaxBytes caps the queue on disk (default 256 MiB). When exceeded the
	// oldest segments are deleted and their records counted as dropped.
	MaxBytes int64
}

// Queue is safe for concurrent use by one producer and one consumer (or
// more; all methods lock).
type Queue struct {
	dir  string
	opts Options

	mu       sync.Mutex
	segs     []uint64 // segment numbers, ascending
	sizes    map[uint64]int64
	cur      *os.File // last segment, open for append
	readSeg  uint64
	readOff  int64
	pending  int // records not yet acked (approximate after a restart)
	dropped  uint64
	notify   chan struct{}
	closed   bool
	pendingN map[uint64]int // records per segment still unread (for drop accounting)
}

// Entry is one record returned by Peek.
type Entry struct {
	Data []byte
	seg  uint64
	end  int64 // offset just past this record's newline
}

// Open opens (or creates) a queue in dir.
func Open(dir string, opts Options) (*Queue, error) {
	if opts.SegmentBytes <= 0 {
		opts.SegmentBytes = 1 << 20
	}
	if opts.MaxBytes <= 0 {
		opts.MaxBytes = 256 << 20
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	q := &Queue{dir: dir, opts: opts, sizes: map[uint64]int64{}, pendingN: map[uint64]int{},
		notify: make(chan struct{}, 1)}
	if err := q.load(); err != nil {
		return nil, err
	}
	return q, nil
}

func segName(n uint64) string { return fmt.Sprintf("%020d.jsonl", n) }

func (q *Queue) path(n uint64) string { return filepath.Join(q.dir, segName(n)) }

func (q *Queue) load() error {
	ents, err := os.ReadDir(q.dir)
	if err != nil {
		return err
	}
	for _, e := range ents {
		name := e.Name()
		if !strings.HasSuffix(name, ".jsonl") {
			continue
		}
		n, err := strconv.ParseUint(strings.TrimSuffix(name, ".jsonl"), 10, 64)
		if err != nil {
			continue
		}
		q.segs = append(q.segs, n)
	}
	sort.Slice(q.segs, func(i, j int) bool { return q.segs[i] < q.segs[j] })

	// Cursor.
	if b, err := os.ReadFile(filepath.Join(q.dir, "cursor")); err == nil {
		var s uint64
		var off int64
		if _, err := fmt.Sscanf(string(b), "%d %d", &s, &off); err == nil {
			q.readSeg, q.readOff = s, off
		}
	}
	// Drop segments entirely before the cursor (acked, not yet deleted).
	for len(q.segs) > 0 && q.segs[0] < q.readSeg {
		os.Remove(q.path(q.segs[0]))
		q.segs = q.segs[1:]
	}
	if len(q.segs) == 0 {
		q.segs = []uint64{max(q.readSeg, 1)}
		q.readOff = 0
	}
	if q.readSeg < q.segs[0] {
		q.readSeg, q.readOff = q.segs[0], 0
	}

	for i, n := range q.segs {
		data, err := os.ReadFile(q.path(n))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		// A crash can leave a half-written last line: cut it off.
		if i == len(q.segs)-1 && len(data) > 0 && data[len(data)-1] != '\n' {
			cut := bytes.LastIndexByte(data, '\n') + 1
			if err := os.Truncate(q.path(n), int64(cut)); err != nil {
				return err
			}
			data = data[:cut]
		}
		q.sizes[n] = int64(len(data))
		start := int64(0)
		if n == q.readSeg {
			start = min(q.readOff, int64(len(data)))
		}
		cnt := bytes.Count(data[start:], []byte{'\n'})
		q.pendingN[n] = cnt
		q.pending += cnt
	}
	last := q.segs[len(q.segs)-1]
	f, err := os.OpenFile(q.path(last), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	q.cur = f
	return nil
}

// Push appends one record. data must be a single line of JSON (no '\n').
func (q *Queue) Push(data []byte) error {
	if bytes.IndexByte(data, '\n') >= 0 {
		return errors.New("queue: record contains a newline")
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return errors.New("queue: closed")
	}
	last := q.segs[len(q.segs)-1]
	if q.sizes[last] >= q.opts.SegmentBytes {
		if err := q.rotate(); err != nil {
			return err
		}
		last = q.segs[len(q.segs)-1]
	}
	line := append(append(make([]byte, 0, len(data)+1), data...), '\n')
	if _, err := q.cur.Write(line); err != nil {
		return err
	}
	q.sizes[last] += int64(len(line))
	q.pendingN[last]++
	q.pending++
	q.enforceCap()
	select {
	case q.notify <- struct{}{}:
	default:
	}
	return nil
}

func (q *Queue) rotate() error {
	if err := q.cur.Close(); err != nil {
		return err
	}
	next := q.segs[len(q.segs)-1] + 1
	f, err := os.OpenFile(q.path(next), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	q.cur = f
	q.segs = append(q.segs, next)
	q.sizes[next] = 0
	return nil
}

// enforceCap deletes the oldest segments (never the one being written)
// while the queue is over MaxBytes.
func (q *Queue) enforceCap() {
	for q.totalBytes() > q.opts.MaxBytes && len(q.segs) > 1 {
		old := q.segs[0]
		q.dropped += uint64(q.pendingN[old])
		q.pending -= q.pendingN[old]
		os.Remove(q.path(old))
		delete(q.sizes, old)
		delete(q.pendingN, old)
		q.segs = q.segs[1:]
		if q.readSeg <= old {
			q.readSeg, q.readOff = q.segs[0], 0
			q.saveCursor()
		}
	}
}

func (q *Queue) totalBytes() int64 {
	var t int64
	for _, n := range q.segs {
		t += q.sizes[n]
	}
	return t
}

// Peek returns up to n of the oldest unacked records without removing them.
// Records come from a single segment, so a batch may be shorter than n.
func (q *Queue) Peek(n int) ([]Entry, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for {
		if q.readOff >= q.sizes[q.readSeg] {
			// Finished this segment; move on if a newer one exists.
			if q.readSeg == q.segs[len(q.segs)-1] {
				return nil, nil
			}
			q.advanceSegment()
			continue
		}
		f, err := os.Open(q.path(q.readSeg))
		if err != nil {
			return nil, err
		}
		defer f.Close()
		if _, err := f.Seek(q.readOff, io.SeekStart); err != nil {
			return nil, err
		}
		r := bufio.NewReaderSize(f, 64<<10)
		var out []Entry
		off := q.readOff
		limit := q.sizes[q.readSeg]
		for len(out) < n && off < limit {
			line, err := r.ReadBytes('\n')
			if err != nil {
				break // partial line still being written
			}
			off += int64(len(line))
			out = append(out, Entry{Data: line[:len(line)-1], seg: q.readSeg, end: off})
		}
		return out, nil
	}
}

func (q *Queue) advanceSegment() {
	old := q.readSeg
	q.segs = q.segs[1:]
	os.Remove(q.path(old))
	delete(q.sizes, old)
	delete(q.pendingN, old)
	q.readSeg, q.readOff = q.segs[0], 0
	q.saveCursor()
}

// Ack removes the records returned by Peek up to and including e.
func (q *Queue) Ack(entries []Entry) error {
	if len(entries) == 0 {
		return nil
	}
	last := entries[len(entries)-1]
	q.mu.Lock()
	defer q.mu.Unlock()
	if last.seg != q.readSeg || last.end <= q.readOff {
		return nil // already acked, or its segment was dropped by the cap
	}
	q.readOff = last.end
	q.pending -= len(entries)
	q.pendingN[q.readSeg] -= len(entries)
	if q.readOff >= q.sizes[q.readSeg] && q.readSeg != q.segs[len(q.segs)-1] {
		q.advanceSegment()
		return nil
	}
	return q.saveCursor()
}

func (q *Queue) saveCursor() error {
	tmp := filepath.Join(q.dir, "cursor.tmp")
	if err := os.WriteFile(tmp, []byte(fmt.Sprintf("%d %d\n", q.readSeg, q.readOff)), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(q.dir, "cursor"))
}

// Len returns the number of records not yet acked.
func (q *Queue) Len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.pending
}

// Dropped returns how many records were discarded because of MaxBytes.
func (q *Queue) Dropped() uint64 {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.dropped
}

// Notify returns a channel that receives a value after Push (coalesced).
func (q *Queue) Notify() <-chan struct{} { return q.notify }

// Close closes the queue. Unsent records stay on disk for next time.
func (q *Queue) Close() error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return nil
	}
	q.closed = true
	return q.cur.Close()
}
