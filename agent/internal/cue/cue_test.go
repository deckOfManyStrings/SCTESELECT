package cue

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/demux"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/ts"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/tstest"
)

var u64 = tstest.U64

func TestDecode(t *testing.T) {
	tests := []struct {
		name    string
		section []byte
		check   func(t *testing.T, c Cue)
		wantErr string
	}{
		{
			name:    "splice_null",
			section: tstest.SpliceInfo{Command: tstest.SpliceNull{}}.Encode(),
			check: func(t *testing.T, c Cue) {
				if c.Command != "splice_null" || c.SpliceTimePTS != nil || c.SpliceInsert != nil {
					t.Errorf("%+v", c)
				}
				if c.Summary() != "Heartbeat (splice_null)" {
					t.Errorf("summary %q", c.Summary())
				}
			},
		},
		{
			name: "splice_insert out with duration and pts_adjustment",
			section: tstest.SpliceInfo{PTSAdjustment: 1000, Command: tstest.SpliceInsert{
				EventID: 42, OutOfNetwork: true, PTS: u64(90000), Duration: u64(30 * 90000), AutoReturn: true,
				UniqueProgramID: 7, AvailNum: 1, AvailsExpected: 2,
			}}.Encode(),
			check: func(t *testing.T, c Cue) {
				si := c.SpliceInsert
				if si == nil || si.EventID != 42 || !si.OutOfNetwork || !si.AutoReturn || si.Immediate ||
					si.UniqueProgramID != 7 || si.AvailNum != 1 || si.AvailsExpected != 2 {
					t.Fatalf("splice_insert = %+v", si)
				}
				if *si.DurationSeconds != 30 || *c.SpliceTimePTS != 91000 || c.PTSAdjustment != 1000 {
					t.Errorf("duration=%v pts=%v adj=%v", *si.DurationSeconds, *c.SpliceTimePTS, c.PTSAdjustment)
				}
				if !c.IsOut() || c.Summary() != "Ad break start, event 42, 30s" {
					t.Errorf("summary %q", c.Summary())
				}
			},
		},
		{
			name: "pts_adjustment wraps at 33 bits",
			section: tstest.SpliceInfo{PTSAdjustment: 1000, Command: tstest.SpliceInsert{
				EventID: 1, OutOfNetwork: true, PTS: u64(ts.PCRClockMax - 500),
			}}.Encode(),
			check: func(t *testing.T, c Cue) {
				if *c.SpliceTimePTS != 500 {
					t.Errorf("pts = %d want 500", *c.SpliceTimePTS)
				}
			},
		},
		{
			name: "splice_insert immediate cue-in",
			section: tstest.SpliceInfo{Command: tstest.SpliceInsert{
				EventID: 42, Immediate: true,
			}}.Encode(),
			check: func(t *testing.T, c Cue) {
				if c.SpliceInsert.OutOfNetwork || !c.SpliceInsert.Immediate || c.SpliceTimePTS != nil || c.IsOut() {
					t.Errorf("%+v", c.SpliceInsert)
				}
				if c.Summary() != "Ad break end, event 42" {
					t.Errorf("summary %q", c.Summary())
				}
			},
		},
		{
			name:    "splice_insert cancel",
			section: tstest.SpliceInfo{Command: tstest.SpliceInsert{EventID: 9, Cancel: true}}.Encode(),
			check: func(t *testing.T, c Cue) {
				if !c.SpliceInsert.Cancel || c.SpliceTimePTS != nil {
					t.Errorf("%+v", c.SpliceInsert)
				}
			},
		},
		{
			name: "time_signal with two segmentation descriptors",
			section: tstest.SpliceInfo{
				Command: tstest.TimeSignal{PTS: u64(180000)},
				Descriptors: []tstest.Segmentation{
					{EventID: 5, TypeID: 0x34, Duration: u64(90000 * 120), UPIDType: 0x09, UPID: []byte("ABC-123"), SegmentNum: 1, SegmentsExpected: 1},
					{EventID: 6, TypeID: 0x01, UPIDType: 0x0C, UPID: []byte{0x00, 0x01, 0xFF}},
				},
			}.Encode(),
			check: func(t *testing.T, c Cue) {
				if len(c.Segmentations) != 2 {
					t.Fatalf("segmentations = %+v", c.Segmentations)
				}
				a, b := c.Segmentations[0], c.Segmentations[1]
				if a.TypeID != 0x34 || a.TypeName != "Provider Placement Opportunity Start" || a.UPID != "ABC-123" || *a.DurationSeconds != 120 {
					t.Errorf("first = %+v", a)
				}
				if b.UPID != "" || b.UPIDHex != "0001ff" || b.DurationPTS != nil {
					t.Errorf("binary UPID should only be hex: %+v", b)
				}
				if !c.IsOut() || !strings.HasPrefix(c.Summary(), "Provider Placement Opportunity Start, event 5, 2m0s; Content Identification, event 6") {
					t.Errorf("summary %q", c.Summary())
				}
			},
		},
		{
			name: "bad CRC still decodes but reports error",
			section: func() []byte {
				s := tstest.SpliceInfo{Command: tstest.SpliceInsert{EventID: 1, OutOfNetwork: true, PTS: u64(1)}}.Encode()
				s[len(s)-1] ^= 0xFF
				return s
			}(),
			wantErr: "CRC32 mismatch",
			check: func(t *testing.T, c Cue) {
				if c.CRCOK || c.SpliceInsert == nil || c.SpliceInsert.EventID != 1 {
					t.Errorf("%+v", c)
				}
			},
		},
		{
			name:    "truncated section",
			section: []byte{0xFC, 0x30, 0x10, 0x00},
			wantErr: "section too short",
		},
		{
			name: "wrong table id",
			section: func() []byte {
				s := tstest.SpliceInfo{Command: tstest.SpliceNull{}}.Encode()
				s[0] = 0x02
				return s
			}(),
			wantErr: "not a splice_info_section",
		},
		{
			name: "garbage after valid header",
			section: func() []byte {
				s := tstest.SpliceInfo{Command: tstest.SpliceInsert{EventID: 1, OutOfNetwork: true, PTS: u64(1)}}.Encode()
				return s[:20] // cut mid command
			}(),
			wantErr: "decode splice_insert",
		},
		{
			name:    "unsupported command is reported, not dropped",
			section: privateCommand(),
			wantErr: "decode private_command",
			check: func(t *testing.T, c Cue) {
				if c.Command != "private_command" || !strings.Contains(c.Summary(), "Unreadable private_command") {
					t.Errorf("%+v / %q", c, c.Summary())
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := Decode(tt.section)
			if tt.wantErr == "" && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("error = %v, want %q", err, tt.wantErr)
			}
			if c.RawHex == "" {
				t.Error("raw hex missing")
			}
			if tt.check != nil {
				tt.check(t, c)
			}
		})
	}
}

// privateCommand builds a valid section with command type 0xFF.
func privateCommand() []byte {
	s := tstest.SpliceInfo{Command: tstest.SpliceNull{}}.Encode()
	s = s[:len(s)-4]
	s[13] = 0xFF
	s = append(s[:14], append([]byte{'A', 'B', 'C', 'D'}, s[14:]...)...)
	s[12] = 4
	n := len(s) - 3 + 4
	s[1], s[2] = 0x30|byte(n>>8), byte(n)
	crc := ts.CRC32(s)
	return append(s, byte(crc>>24), byte(crc>>16), byte(crc>>8), byte(crc))
}

// FuzzDecode makes sure no input can panic the decoder.
func FuzzDecode(f *testing.F) {
	f.Add(tstest.SpliceInfo{Command: tstest.SpliceInsert{EventID: 1, OutOfNetwork: true, PTS: u64(1), Duration: u64(2)}}.Encode())
	f.Add(tstest.SpliceInfo{Command: tstest.TimeSignal{PTS: u64(1)}, Descriptors: []tstest.Segmentation{{EventID: 1, TypeID: 0x34, UPID: []byte("x")}}}.Encode())
	f.Fuzz(func(t *testing.T, b []byte) {
		_, _ = Decode(b)
	})
}

var t0 = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func TestTimeline(t *testing.T) {
	type obs struct {
		pcr     uint64
		after   time.Duration // arrival offset from t0
		flagged bool
		jump    bool
	}
	tests := []struct {
		name  string
		obs   []obs
		pts   uint64
		want  time.Duration // expected wall offset from t0
		jumps uint64
	}{
		{
			name: "simple",
			obs:  []obs{{pcr: 90000, after: 0}},
			pts:  90000 + 45000,
			want: 500 * time.Millisecond,
		},
		{
			name: "pts before pcr",
			obs:  []obs{{pcr: 900000, after: 10 * time.Second}},
			pts:  900000 - 90000,
			want: 9 * time.Second,
		},
		{
			name: "pts after 33-bit wrap",
			obs:  []obs{{pcr: ts.PCRClockMax - 90000, after: 0}, {pcr: ts.PCRClockMax - 45000, after: 500 * time.Millisecond}},
			pts:  90000, // 1.5s after the last PCR, across the wrap
			want: 2 * time.Second,
		},
		{
			name: "pcr itself wraps without counting as a jump",
			obs: []obs{
				{pcr: ts.PCRClockMax - 45000, after: 0},
				{pcr: 45000, after: time.Second},
			},
			pts:  90000,
			want: 1500 * time.Millisecond,
		},
		{
			name: "loop seam: pcr jumps back 10 minutes",
			obs: []obs{
				{pcr: 54_000_000, after: 0},
				{pcr: 1000, after: 40 * time.Millisecond, jump: true},
			},
			pts:   1000 + 90000*5, // a cue in the new loop, 5s ahead
			want:  40*time.Millisecond + 5*time.Second,
			jumps: 1,
		},
		{
			name: "flagged discontinuity counts",
			obs: []obs{
				{pcr: 0, after: 0},
				{pcr: 3600, after: 40 * time.Millisecond, flagged: true, jump: true},
			},
			pts:   3600,
			want:  40 * time.Millisecond,
			jumps: 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var tl Timeline
			if _, ok := tl.ToWall(0); ok {
				t.Fatal("ToWall before any PCR must fail")
			}
			for i, o := range tt.obs {
				if got := tl.Observe(o.pcr, t0.Add(o.after), o.flagged); got != o.jump {
					t.Fatalf("observe %d: jumped=%v want %v", i, got, o.jump)
				}
			}
			w, ok := tl.ToWall(tt.pts)
			if !ok {
				t.Fatal("not ready")
			}
			if got := w.Sub(t0); (got - tt.want).Abs() > time.Microsecond {
				t.Fatalf("wall = t0+%v want t0+%v", got, tt.want)
			}
			if tl.Discontinuities != tt.jumps {
				t.Fatalf("discontinuities = %d want %d", tl.Discontinuities, tt.jumps)
			}
		})
	}
}

// --- pairing ---------------------------------------------------------------

func sOut(id uint32, dur float64, auto bool) *Cue {
	c := &Cue{SpliceInsert: &SpliceInsert{EventID: id, OutOfNetwork: true, AutoReturn: auto}}
	if dur > 0 {
		c.SpliceInsert.DurationSeconds = &dur
	}
	return c
}
func sIn(id uint32) *Cue     { return &Cue{SpliceInsert: &SpliceInsert{EventID: id}} }
func sCancel(id uint32) *Cue { return &Cue{SpliceInsert: &SpliceInsert{EventID: id, Cancel: true}} }
func seg(id uint32, typ uint8, dur float64) *Cue {
	s := Segmentation{EventID: id, TypeID: typ, TypeName: SegmentationTypeName(typ)}
	if dur > 0 {
		s.DurationSeconds = &dur
	}
	return &Cue{Segmentations: []Segmentation{s}}
}
func segCancel(id uint32) *Cue {
	return &Cue{Segmentations: []Segmentation{{EventID: id, Cancel: true}}}
}

func TestTracker(t *testing.T) {
	type step struct {
		at   time.Duration // splice time offset from t0
		cue  *Cue          // nil = Advance(t0+at)
		want []string      // "type:event_id:reason:actual"
	}
	tests := []struct {
		name  string
		steps []step
		open  int
	}{
		{
			name: "cue-out then cue-in",
			steps: []step{
				{0, sOut(101, 60, true), []string{"break_started:101::"}},
				{60 * time.Second, sIn(101), []string{"break_completed:101:cue_in:60"}},
			},
		},
		{
			name: "repeated cue-out is ignored",
			steps: []step{
				{0, sOut(1, 0, false), []string{"break_started:1::"}},
				{0, sOut(1, 0, false), nil},
				{10 * time.Second, sIn(1), []string{"break_completed:1:cue_in:10"}},
			},
		},
		{
			name: "cue-in for a different event is an orphan",
			steps: []step{
				{0, sOut(1, 0, false), []string{"break_started:1::"}},
				{5 * time.Second, sIn(2), []string{"orphan_cue_in:2::"}},
			},
			open: 1,
		},
		{
			name: "interleaved events pair by ID",
			steps: []step{
				{0, sOut(1, 0, false), []string{"break_started:1::"}},
				{1 * time.Second, sOut(2, 0, false), []string{"break_started:2::"}},
				{3 * time.Second, sIn(1), []string{"break_completed:1:cue_in:3"}},
				{4 * time.Second, sIn(2), []string{"break_completed:2:cue_in:3"}},
			},
		},
		{
			name: "auto-return closes at planned end after grace",
			steps: []step{
				{0, sOut(7, 30, true), []string{"break_started:7::"}},
				{31 * time.Second, nil, nil}, // within grace
				{33 * time.Second, nil, []string{"break_completed:7:duration_elapsed:30"}},
				{60 * time.Second, sIn(7), []string{"orphan_cue_in:7::"}},
			},
		},
		{
			name: "no auto-return waits longer, then reports missing cue-in",
			steps: []step{
				{0, sOut(7, 30, false), []string{"break_started:7::"}},
				{40 * time.Second, nil, nil},
				{61 * time.Second, nil, []string{"break_completed:7:missing_cue_in:30"}},
			},
		},
		{
			name: "break without duration stays open",
			steps: []step{
				{0, sOut(7, 0, false), []string{"break_started:7::"}},
				{time.Hour, nil, nil},
			},
			open: 1,
		},
		{
			name: "cancel removes the break",
			steps: []step{
				{0, sOut(3, 60, true), []string{"break_started:3::"}},
				{-2 * time.Second, sCancel(3), []string{"break_cancelled:3:cancelled:-2"}},
				{5 * time.Second, sCancel(3), nil},
			},
		},
		{
			name: "new cue-out for same ID at a different time supersedes",
			steps: []step{
				{0, sOut(3, 0, false), []string{"break_started:3::"}},
				{20 * time.Second, sOut(3, 0, false), []string{"break_completed:3:superseded:20", "break_started:3::"}},
			},
			open: 1,
		},
		{
			name: "segmentation start and end",
			steps: []step{
				{0, seg(10, 0x34, 120), []string{"break_started:10::"}},
				{90 * time.Second, seg(10, 0x35, 0), []string{"break_completed:10:segmentation_end:90"}},
			},
		},
		{
			name: "program end and early termination both close program start",
			steps: []step{
				{0, seg(1, 0x10, 0), []string{"break_started:1::"}},
				{10 * time.Second, seg(1, 0x12, 0), []string{"break_completed:1:segmentation_end:10"}},
			},
		},
		{
			name: "segmentation end with wrong event ID is an orphan",
			steps: []step{
				{0, seg(10, 0x34, 0), []string{"break_started:10::"}},
				{5 * time.Second, seg(11, 0x35, 0), []string{"orphan_cue_in:11::"}},
			},
			open: 1,
		},
		{
			name: "next program start supersedes the previous (test stream loop)",
			steps: []step{
				{0, seg(1, 0x10, 600), []string{"break_started:1::"}},
				{600 * time.Second, seg(1, 0x10, 600), []string{"break_completed:1:superseded:600", "break_started:1::"}},
			},
			open: 1,
		},
		{
			name: "segmentation cancel",
			steps: []step{
				{0, seg(10, 0x34, 0), []string{"break_started:10::"}},
				{time.Second, segCancel(10), []string{"break_cancelled:10:cancelled:1"}},
			},
		},
		{
			name: "content identification is a point event",
			steps: []step{
				{0, seg(10, 0x01, 0), nil},
			},
		},
		{
			name: "splice_insert and segmentation with the same ID are separate",
			steps: []step{
				{0, sOut(5, 0, false), []string{"break_started:5::"}},
				{0, seg(5, 0x34, 0), []string{"break_started:5::"}},
				{10 * time.Second, seg(5, 0x35, 0), []string{"break_completed:5:segmentation_end:10"}},
			},
			open: 1,
		},
		{
			name: "undecodable cue is ignored",
			steps: []step{
				{0, &Cue{Error: "boom"}, nil},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tr := NewTracker()
			for i, s := range tt.steps {
				var ev []BreakEvent
				if s.cue == nil {
					ev = tr.Advance(t0.Add(s.at))
				} else {
					ev = tr.Process(s.cue, t0.Add(s.at))
				}
				got := fmtEvents(ev)
				if strings.Join(got, ",") != strings.Join(s.want, ",") {
					t.Fatalf("step %d: events = %v want %v", i, got, s.want)
				}
			}
			if n := len(tr.Open()); n != tt.open {
				t.Fatalf("open breaks = %d want %d", n, tt.open)
			}
		})
	}
}

func TestTrackerEvictsWhenFull(t *testing.T) {
	tr := NewTracker()
	for i := range maxOpen {
		tr.Process(sOut(uint32(i), 0, false), t0.Add(time.Duration(i)*time.Second))
	}
	ev := tr.Process(sOut(9999, 0, false), t0.Add(time.Hour))
	got := fmtEvents(ev)
	if len(got) != 2 || !strings.HasPrefix(got[0], "break_completed:0:evicted") {
		t.Fatalf("events = %v", got)
	}
	if len(tr.Open()) != maxOpen {
		t.Fatalf("open = %d", len(tr.Open()))
	}
}

func fmtEvents(ev []BreakEvent) []string {
	var out []string
	for _, e := range ev {
		s := e.Type + ":" + itoa(e.Break.EventID) + ":" + e.Break.EndReason + ":"
		if e.Break.ActualSeconds != nil {
			s += strings.TrimSuffix(strings.TrimRight(ftoa(*e.Break.ActualSeconds), "0"), ".")
		}
		out = append(out, s)
	}
	return out
}

func itoa(v uint32) string { b, _ := json.Marshal(v); return string(b) }
func ftoa(v float64) string {
	b, _ := json.Marshal(v)
	if !strings.Contains(string(b), ".") {
		return string(b) + ".0"
	}
	return string(b)
}

// TestMonitorSurvivesBadInput feeds the monitor garbage and checks that it
// logs and carries on (CLAUDE.md rule 4).
func TestMonitorSurvivesBadInput(t *testing.T) {
	var logs bytes.Buffer
	var events []Event
	m := NewMonitor(slog.New(slog.NewJSONHandler(&logs, nil)), func(e Event) { events = append(events, e) })
	m.OnPMT(demux.PMTInfo{CuePIDs: []uint16{0x1F0}}, t0)
	m.OnPCR(0, false, t0)
	m.OnSection(0x1F0, []byte{0xFC, 0xFF}, t0)
	m.OnSection(0x1F0, bytes.Repeat([]byte{0xFF}, 300), t0)
	good := tstest.SpliceInfo{Command: tstest.SpliceInsert{EventID: 1, OutOfNetwork: true, PTS: u64(90000)}}.Encode()
	m.OnSection(0x1F0, good, t0)

	var cues, starts int
	for _, e := range events {
		switch e.Type {
		case EventCue:
			cues++
		case BreakStarted:
			starts++
			if want := t0.Add(time.Second); !e.Break.Start.Equal(want) {
				t.Errorf("break start = %v want %v", e.Break.Start, want)
			}
		}
	}
	if cues != 3 || starts != 1 {
		t.Fatalf("cues=%d starts=%d", cues, starts)
	}
	// Every log line must be valid JSON.
	for _, line := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
		if !json.Valid([]byte(line)) {
			t.Fatalf("invalid JSON log line: %s", line)
		}
	}
	if !strings.Contains(logs.String(), `"event":"break_started"`) {
		t.Fatal("break_started not logged")
	}
}
