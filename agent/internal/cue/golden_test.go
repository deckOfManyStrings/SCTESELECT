package cue

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/demux"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/pipeline"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/ts"
)

var update = flag.Bool("update", false, "rewrite golden files")

// goldenEpoch is the wall-clock time assigned to the first PCR of a file.
var goldenEpoch = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// fileSource plays a .ts file as if it arrived in real time: each packet's
// arrival time is goldenEpoch plus the stream time elapsed since the first
// PCR (unwrapped). This makes wall-clock output deterministic.
type fileSource struct {
	r       *bufio.Reader
	have    bool
	last    uint64
	elapsed int64 // 90 kHz ticks
}

func (s *fileSource) Next() (pipeline.Packet, error) {
	var p pipeline.Packet
	if _, err := io.ReadFull(s.r, p.TS[:]); err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) {
			err = io.EOF
		}
		return p, err
	}
	if v, ok := p.TS.PCR(); ok {
		if s.have {
			s.elapsed += ts.PTSDiff(v, s.last)
		}
		s.have, s.last = true, v
	}
	p.Arrival = goldenEpoch.Add(ticksToDuration(s.elapsed))
	return p, nil
}

func runFile(t *testing.T, path string) []Event {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var events []Event
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := NewMonitor(log, func(e Event) { events = append(events, e) })
	n := 0
	m.SetIDGenerator(func() string { n++; return fmt.Sprintf("golden-break-%04d", n) })
	if err := demux.New(log, m).Run(context.Background(), &fileSource{r: bufio.NewReader(f)}); err != nil {
		t.Fatalf("demux: %v", err)
	}
	return events
}

func TestGoldenTestStreamLoop(t *testing.T) {
	const clip = "../../../testdata/scte-loop-skeleton.ts"
	golden := "../../../testdata/scte-loop-skeleton.golden.json"
	events := runFile(t, clip)

	// The golden file pins every field. Independently of it, check the
	// facts from dev/README.md's cue schedule so a bad -update is caught.
	var cues []*Cue
	var completed []*Break
	for _, e := range events {
		switch {
		case e.Type == EventCue:
			cues = append(cues, e.Cue)
		case e.Type == BreakCompleted:
			completed = append(completed, e.Break)
		case e.Type == OrphanEnd || e.Type == BreakCancelled:
			t.Errorf("unexpected %s: %+v", e.Type, e.Break)
		}
	}
	if len(cues) != 7 {
		t.Fatalf("got %d cues, want 7", len(cues))
	}
	// Splice times in seconds from the start of the loop (README schedule).
	wantAt := []float64{5, 60, 120, 240, 300, 420, 480}
	first := *cues[0].SpliceTimePTS
	for i, c := range cues {
		if !c.CRCOK || c.Error != "" {
			t.Errorf("cue %d: crc_ok=%v error=%q", i, c.CRCOK, c.Error)
		}
		got := 5 + float64(ts.PTSDiff(*c.SpliceTimePTS, first))/90000
		if d := got - wantAt[i]; d > 0.001 || d < -0.001 {
			t.Errorf("cue %d splice time = %.3fs into loop, want %.0fs", i, got, wantAt[i])
		}
		// Pre-roll is 3.5s in video PTS terms; measured from arrival it also
		// includes the mux delay (PTS leads PCR by ~0.7s), so 3.5-5s.
		if lead := c.SpliceTime.Sub(c.ReceivedAt); lead < 3500*time.Millisecond || lead > 5*time.Second {
			t.Errorf("cue %d lead time = %v, want 3.5-5s", i, lead)
		}
	}
	if s := cues[0].Segmentations; cues[0].Command != "time_signal" || len(s) != 1 ||
		s[0].TypeID != 0x10 || s[0].UPID != "SCTESELECT-TEST-PROGRAM" || *s[0].DurationSeconds != 600 {
		t.Errorf("program start cue wrong: %+v", cues[0])
	}
	if len(completed) != 3 {
		t.Fatalf("got %d completed breaks, want 3", len(completed))
	}
	for i, b := range completed {
		if b.Kind != KindSpliceInsert || b.EventID != uint32(101+i) || b.EndReason != EndCueIn {
			t.Errorf("break %d = %+v", i, b)
		}
		if d := *b.ActualSeconds - 60; d > 0.001 || d < -0.001 {
			t.Errorf("break %d lasted %.3fs, want 60s", i, *b.ActualSeconds)
		}
	}

	got, err := json.MarshalIndent(events, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	if *update {
		if err := os.WriteFile(golden, got, 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("updated %s", filepath.Base(golden))
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (run with -update to create it)", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("output differs from %s; run `go test ./internal/cue -update` if the change is intended", golden)
	}
}
