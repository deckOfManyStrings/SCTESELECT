// Package demux watches a transport stream for its program structure and
// SCTE-35 data. It uses go-astits for packet and PAT/PMT parsing, and its
// own section reassembly for the SCTE-35 PID (astits does not hand out raw
// SCTE-35 sections, and we need the exact bytes for CRC checks, raw hex and,
// later, rewriting).
//
// The demuxer is read-only: it observes a copy of the packets and never
// changes what is forwarded.
package demux

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"time"

	"github.com/asticode/go-astits"

	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/pipeline"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/ts"
)

// StreamTypeSCTE35 is the PMT stream_type for SCTE-35 splice info.
const StreamTypeSCTE35 = 0x86

// Stream is one elementary stream listed in the PMT.
type Stream struct {
	PID        uint16 `json:"pid"`
	StreamType uint8  `json:"stream_type"`
}

// PMTInfo describes the program (v1 supports single-program streams only).
type PMTInfo struct {
	ProgramNumber uint16   `json:"program_number"`
	PMTPID        uint16   `json:"pmt_pid"`
	PCRPID        uint16   `json:"pcr_pid"`
	CuePIDs       []uint16 `json:"cue_pids"`
	Streams       []Stream `json:"streams"`
}

func (a PMTInfo) equal(b PMTInfo) bool {
	return a.ProgramNumber == b.ProgramNumber && a.PMTPID == b.PMTPID &&
		a.PCRPID == b.PCRPID && slices.Equal(a.CuePIDs, b.CuePIDs) && slices.Equal(a.Streams, b.Streams)
}

// Handler receives what the demuxer finds. All calls come from the
// goroutine running Demuxer.Run, in stream order.
type Handler interface {
	// OnPMT is called when the program structure is first seen or changes.
	OnPMT(info PMTInfo, arrival time.Time)
	// OnPCR is called for every PCR on the PCR PID.
	OnPCR(pcr uint64, discontinuity bool, arrival time.Time)
	// OnSection is called with each complete section on a SCTE-35 PID.
	// The slice is only valid during the call.
	OnSection(pid uint16, section []byte, arrival time.Time)
}

// Source yields packets in order. It returns io.EOF at the end of a file;
// live sources block until a packet arrives or their context ends.
type Source interface {
	Next() (pipeline.Packet, error)
}

// Demuxer tracks PAT/PMT state and routes SCTE-35 and PCR data to a Handler.
type Demuxer struct {
	log *slog.Logger
	h   Handler

	pmtPID  uint16 // 0 = unknown
	pcrPID  uint16 // ts.PIDNull = unknown
	pmt     PMTInfo
	havePMT bool
	cue     map[uint16]*ts.SectionAssembler

	warnedMPTS bool
	malformed  uint64 // packets skipped as structurally invalid
	r          *sourceReader
}

// New returns a Demuxer that reports to h.
func New(log *slog.Logger, h Handler) *Demuxer {
	return &Demuxer{log: log, h: h, pcrPID: ts.PIDNull, cue: map[uint16]*ts.SectionAssembler{}}
}

// Malformed returns how many packets were skipped as structurally invalid.
func (d *Demuxer) Malformed() uint64 { return d.malformed }

// PMT returns the current program info and whether one has been seen.
func (d *Demuxer) PMT() (PMTInfo, bool) { return d.pmt, d.havePMT }

// Run reads src until it returns an error or ctx ends. It returns nil at
// io.EOF. Parse errors from astits (corrupt packets or tables) are logged
// and the parser is restarted; they never end Run.
func (d *Demuxer) Run(ctx context.Context, src Source) error {
	d.r = &sourceReader{src: src, off: ts.PacketSize}
	restarts := 0
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		dmx := astits.NewDemuxer(ctx, d.r,
			astits.DemuxerOptPacketSize(ts.PacketSize),
			astits.DemuxerOptPacketSkipper(d.skip),
		)
		err := d.loop(dmx)
		switch {
		case err == nil, errors.Is(err, astits.ErrNoMorePackets):
			if d.r.err != nil && !errors.Is(d.r.err, io.EOF) {
				return d.r.err
			}
			return nil
		case d.r.err != nil:
			if errors.Is(d.r.err, io.EOF) {
				return nil
			}
			return d.r.err
		case ctx.Err() != nil:
			return ctx.Err()
		}
		restarts++
		if restarts == 1 || restarts%100 == 0 {
			d.log.Warn("demux parse error; restarting parser",
				"event", "demux_error", "error", err.Error(), "restarts", restarts)
		}
		// Discard the rest of the current packet so the next parser starts
		// on a packet boundary.
		d.r.off = ts.PacketSize
	}
}

func (d *Demuxer) loop(dmx *astits.Demuxer) error {
	for {
		data, err := dmx.NextData()
		if err != nil {
			return err
		}
		switch {
		case data.PAT != nil:
			d.onPAT(data.PAT)
		case data.PMT != nil && data.PID == d.pmtPID:
			d.onPMT(data.PID, data.PMT, d.r.cur.Arrival)
		}
	}
}

// skip is called by astits for every packet after its header and adaptation
// field are parsed. It handles PCR and SCTE-35 packets itself and lets only
// PAT and PMT packets through to astits.
func (d *Demuxer) skip(p *astits.Packet) bool {
	raw := &d.r.cur
	if !raw.TS.WellFormed() {
		d.malformed++
		return true
	}
	pid := p.Header.PID
	if pid == d.pcrPID {
		if pcr, ok := raw.TS.PCR(); ok {
			d.h.OnPCR(pcr, raw.TS.Discontinuity(), raw.Arrival)
		}
	}
	if a, ok := d.cue[pid]; ok {
		a.Push(&raw.TS, func(sec []byte) { d.h.OnSection(pid, sec, raw.Arrival) })
		return true
	}
	return !(pid == ts.PIDPAT || (d.pmtPID != 0 && pid == d.pmtPID))
}

func (d *Demuxer) onPAT(pat *astits.PATData) {
	var progs []*astits.PATProgram
	for _, p := range pat.Programs {
		if p.ProgramNumber != 0 { // 0 is the NIT
			progs = append(progs, p)
		}
	}
	if len(progs) == 0 {
		return
	}
	if len(progs) > 1 && !d.warnedMPTS {
		d.warnedMPTS = true
		d.log.Warn("stream has several programs; only single-program streams are supported, using the first",
			"event", "mpts_detected", "programs", len(progs), "program_number", progs[0].ProgramNumber)
	}
	if pid := progs[0].ProgramMapID; pid != d.pmtPID {
		if d.pmtPID != 0 {
			d.log.Info("PMT PID changed", "event", "pmt_pid_changed", "old", d.pmtPID, "new", pid)
		}
		d.pmtPID = pid
	}
}

func (d *Demuxer) onPMT(pid uint16, pmt *astits.PMTData, arrival time.Time) {
	info := PMTInfo{ProgramNumber: pmt.ProgramNumber, PMTPID: pid, PCRPID: pmt.PCRPID}
	for _, es := range pmt.ElementaryStreams {
		info.Streams = append(info.Streams, Stream{PID: es.ElementaryPID, StreamType: uint8(es.StreamType)})
		if es.StreamType == StreamTypeSCTE35 {
			info.CuePIDs = append(info.CuePIDs, es.ElementaryPID)
		}
	}
	slices.Sort(info.CuePIDs)
	if d.havePMT && info.equal(d.pmt) {
		return
	}
	d.pmt, d.havePMT = info, true
	d.pcrPID = info.PCRPID

	// Keep assemblers for PIDs that stay; drop removed ones; add new ones.
	next := make(map[uint16]*ts.SectionAssembler, len(info.CuePIDs))
	for _, cp := range info.CuePIDs {
		if a, ok := d.cue[cp]; ok {
			next[cp] = a
		} else {
			next[cp] = ts.NewSectionAssembler()
		}
	}
	d.cue = next
	d.h.OnPMT(info, arrival)
}

// sourceReader adapts a Source to the io.Reader astits wants. astits reads
// exactly one packet per call (packet size is fixed at 188), so cur is
// always the packet being parsed when the skipper runs.
type sourceReader struct {
	src Source
	cur pipeline.Packet
	off int
	err error
}

func (r *sourceReader) Read(b []byte) (int, error) {
	if r.err != nil {
		return 0, r.err
	}
	if r.off >= ts.PacketSize {
		p, err := r.src.Next()
		if err != nil {
			r.err = err
			if errors.Is(err, io.EOF) {
				return 0, io.EOF
			}
			return 0, fmt.Errorf("demux source: %w", err)
		}
		r.cur, r.off = p, 0
	}
	n := copy(b, r.cur.TS[r.off:])
	r.off += n
	return n, nil
}
