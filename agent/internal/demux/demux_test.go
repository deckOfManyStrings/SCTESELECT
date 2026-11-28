package demux

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/pipeline"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/ts"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/tstest"
)

type recorder struct {
	pmts     []PMTInfo
	pcrs     []uint64
	sections []string // "pid:len:firstbyte"
}

func (r *recorder) OnPMT(info PMTInfo, _ time.Time) { r.pmts = append(r.pmts, info) }
func (r *recorder) OnPCR(pcr uint64, _ bool, _ time.Time) {
	r.pcrs = append(r.pcrs, pcr)
}
func (r *recorder) OnSection(pid uint16, sec []byte, _ time.Time) {
	r.sections = append(r.sections, fmt.Sprintf("%#x:%d:%#x", pid, len(sec), sec[0]))
}

type sliceSource struct {
	pkts []ts.Packet
	i    int
}

func (s *sliceSource) Next() (pipeline.Packet, error) {
	if s.i >= len(s.pkts) {
		return pipeline.Packet{}, io.EOF
	}
	s.i++
	return pipeline.Packet{TS: s.pkts[s.i-1]}, nil
}

func cue(eventID uint32) []byte {
	return tstest.SpliceInfo{Command: tstest.SpliceInsert{
		EventID: eventID, OutOfNetwork: true, PTS: tstest.U64(900000),
	}}.Encode()
}

func TestDemuxer(t *testing.T) {
	pat := &tstest.Packetizer{PID: 0}
	pmt := &tstest.Packetizer{PID: 0x1000}
	c0 := &tstest.Packetizer{PID: 0x1F0}
	c1 := &tstest.Packetizer{PID: 0x1F1}

	video := tstest.ES{PID: 0x100, StreamType: 0x1B}
	var s []ts.Packet
	add := func(p ...ts.Packet) { s = append(s, p...) }

	// Cue before the PMT is known: ignored.
	add(c0.Packets(cue(1))...)
	add(pat.Packets(tstest.PAT(1, 0x1000))...)
	add(pmt.Packets(tstest.PMT(1, 0x100, 0, video, tstest.ES{PID: 0x1F0, StreamType: 0x86}))...)
	add(tstest.PCRPacket(0x100, 1000, false, 0))
	add(c0.Packets(cue(2))...)
	// Repeated identical PMT: no new OnPMT.
	add(pmt.Packets(tstest.PMT(1, 0x100, 0, video, tstest.ES{PID: 0x1F0, StreamType: 0x86}))...)
	// Garbage packet with a bogus adaptation field length must not stop the demuxer.
	var bad ts.Packet
	bad[0], bad[1], bad[2], bad[3], bad[4] = 0x47, 0x00, 0x00, 0x30, 0xFF
	add(bad)
	add(pat.Packets(tstest.PAT(1, 0x1000))...)
	// PMT change: cue PID moves to 0x1F1.
	add(pmt.Packets(tstest.PMT(1, 0x100, 1, video, tstest.ES{PID: 0x1F1, StreamType: 0x86}))...)
	add(c0.Packets(cue(3))...) // old PID: ignored now
	add(c1.Packets(cue(4))...)
	add(tstest.PCRPacket(0x100, 2000, false, 1))
	// Trailing PAT so astits flushes the last PMT; then EOF.
	add(pat.Packets(tstest.PAT(1, 0x1000))...)

	rec := &recorder{}
	d := New(slog.New(slog.NewTextHandler(io.Discard, nil)), rec)
	if err := d.Run(context.Background(), &sliceSource{pkts: s}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if d.Malformed() != 1 {
		t.Fatalf("malformed = %d want 1", d.Malformed())
	}
	if len(rec.pmts) != 2 {
		t.Fatalf("got %d PMT callbacks, want 2: %+v", len(rec.pmts), rec.pmts)
	}
	if !slices.Equal(rec.pmts[0].CuePIDs, []uint16{0x1F0}) || !slices.Equal(rec.pmts[1].CuePIDs, []uint16{0x1F1}) {
		t.Fatalf("cue PIDs = %v then %v", rec.pmts[0].CuePIDs, rec.pmts[1].CuePIDs)
	}
	if rec.pmts[0].PCRPID != 0x100 || rec.pmts[0].PMTPID != 0x1000 {
		t.Fatalf("pmt info = %+v", rec.pmts[0])
	}
	wantSecs := []string{
		fmt.Sprintf("0x1f0:%d:0xfc", len(cue(2))),
		fmt.Sprintf("0x1f1:%d:0xfc", len(cue(4))),
	}
	if !slices.Equal(rec.sections, wantSecs) {
		t.Fatalf("sections = %v want %v", rec.sections, wantSecs)
	}
	if !slices.Equal(rec.pcrs, []uint64{1000, 2000}) {
		t.Fatalf("pcrs = %v", rec.pcrs)
	}
}

func TestDemuxerStopsOnContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	src := &blockingSource{ctx: ctx}
	d := New(slog.New(slog.NewTextHandler(io.Discard, nil)), &recorder{})
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx, src) }()
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
}

type blockingSource struct{ ctx context.Context }

func (b *blockingSource) Next() (pipeline.Packet, error) {
	<-b.ctx.Done()
	return pipeline.Packet{}, b.ctx.Err()
}
