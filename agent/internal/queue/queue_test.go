package queue

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func rec(i int) []byte { return []byte(fmt.Sprintf(`{"i":%d,"pad":"%s"}`, i, strings.Repeat("x", 40))) }

func drain(t *testing.T, q *Queue, batch int) []string {
	t.Helper()
	var out []string
	for {
		es, err := q.Peek(batch)
		if err != nil {
			t.Fatal(err)
		}
		if len(es) == 0 {
			return out
		}
		for _, e := range es {
			out = append(out, string(e.Data))
		}
		if err := q.Ack(es); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFIFOAcrossSegments(t *testing.T) {
	q, err := Open(t.TempDir(), Options{SegmentBytes: 300})
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	for i := range 50 {
		if err := q.Push(rec(i)); err != nil {
			t.Fatal(err)
		}
	}
	if q.Len() != 50 {
		t.Fatalf("Len = %d", q.Len())
	}
	got := drain(t, q, 7)
	if len(got) != 50 {
		t.Fatalf("drained %d records", len(got))
	}
	for i, g := range got {
		if g != string(rec(i)) {
			t.Fatalf("record %d out of order: %s", i, g)
		}
	}
	if q.Len() != 0 {
		t.Fatalf("Len after drain = %d", q.Len())
	}
	ents, _ := os.ReadDir(q.dir)
	segs := 0
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".jsonl") {
			segs++
		}
	}
	if segs != 1 {
		t.Fatalf("%d segments left on disk, want only the current one", segs)
	}
}

func TestPeekWithoutAckRedelivers(t *testing.T) {
	q, _ := Open(t.TempDir(), Options{})
	defer q.Close()
	q.Push(rec(1))
	q.Push(rec(2))
	a, _ := q.Peek(10)
	b, _ := q.Peek(10) // e.g. the send failed: nothing acked
	if len(a) != 2 || len(b) != 2 || string(b[0].Data) != string(rec(1)) {
		t.Fatalf("redelivery: %d %d", len(a), len(b))
	}
	q.Ack(b[:1])
	c, _ := q.Peek(10)
	if len(c) != 1 || string(c[0].Data) != string(rec(2)) {
		t.Fatalf("after partial ack: %v", c)
	}
	// Acking an old batch again is harmless.
	q.Ack(a[:1])
	if q.Len() != 1 {
		t.Fatalf("Len = %d", q.Len())
	}
}

func TestSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	q, _ := Open(dir, Options{SegmentBytes: 200})
	for i := range 20 {
		q.Push(rec(i))
	}
	// Peek stays within one segment, so this may return fewer than 5.
	es, _ := q.Peek(5)
	q.Ack(es)
	acked := len(es)
	q.Close()

	q2, err := Open(dir, Options{SegmentBytes: 200})
	if err != nil {
		t.Fatal(err)
	}
	defer q2.Close()
	if acked == 0 || q2.Len() != 20-acked {
		t.Fatalf("Len after restart = %d want %d", q2.Len(), 20-acked)
	}
	q2.Push(rec(20))
	got := drain(t, q2, 100)
	if len(got) != 21-acked || got[0] != string(rec(acked)) || got[len(got)-1] != string(rec(20)) {
		t.Fatalf("after restart got %d records, first %s", len(got), got[0])
	}
}

func TestTornLastLineIsDropped(t *testing.T) {
	dir := t.TempDir()
	q, _ := Open(dir, Options{})
	q.Push(rec(1))
	q.Close()
	// Simulate a crash mid-write.
	f, _ := os.OpenFile(filepath.Join(dir, segName(1)), os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(`{"i":2,"pa`)
	f.Close()

	q2, err := Open(dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer q2.Close()
	q2.Push(rec(3))
	got := drain(t, q2, 10)
	if len(got) != 2 || got[0] != string(rec(1)) || got[1] != string(rec(3)) {
		t.Fatalf("got %v", got)
	}
}

func TestCapDropsOldest(t *testing.T) {
	q, _ := Open(t.TempDir(), Options{SegmentBytes: 500, MaxBytes: 2000})
	defer q.Close()
	for i := range 100 {
		q.Push(rec(i))
	}
	if q.Dropped() == 0 {
		t.Fatal("nothing dropped")
	}
	got := drain(t, q, 1000)
	if uint64(len(got))+q.Dropped() != 100 {
		t.Fatalf("kept %d + dropped %d != 100", len(got), q.Dropped())
	}
	if got[len(got)-1] != string(rec(99)) {
		t.Fatal("newest record lost")
	}
	if q.totalBytes() > 2000+500 {
		t.Fatalf("queue too big: %d", q.totalBytes())
	}
}

func TestRejectsNewline(t *testing.T) {
	q, _ := Open(t.TempDir(), Options{})
	defer q.Close()
	if err := q.Push([]byte("a\nb")); err == nil {
		t.Fatal("expected error")
	}
}

func TestConcurrentProducerConsumer(t *testing.T) {
	q, _ := Open(t.TempDir(), Options{SegmentBytes: 1000})
	defer q.Close()
	const n = 2000
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := range n {
			q.Push(rec(i))
		}
	}()
	var got []string
	for len(got) < n {
		es, err := q.Peek(50)
		if err != nil {
			t.Fatal(err)
		}
		if len(es) == 0 {
			<-q.Notify()
			continue
		}
		for _, e := range es {
			got = append(got, string(e.Data))
		}
		q.Ack(es)
	}
	wg.Wait()
	for i, g := range got {
		if g != string(rec(i)) {
			t.Fatalf("record %d out of order", i)
		}
	}
}
