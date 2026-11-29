// Command mkskeleton cuts a small "skeleton" of a transport stream for
// golden-file tests. It keeps everything the cue parser needs and drops the
// audio/video payload:
//
//   - every packet on the SCTE-35 PID(s)
//   - PAT and PMT, about every 500 ms
//   - one PCR about every 100 ms, rewritten as an adaptation-field-only
//     packet (same PID, same PCR value, no payload)
//
// The result keeps the original PCR/PTS timeline, so the parser sees cues at
// the same stream times as in the full file, at a fraction of the size.
//
//	go run ./tools/mkskeleton -in ../dev/media/scte-test.ts -out ../testdata/scte-loop-skeleton.ts
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/ts"
)

func main() {
	in := flag.String("in", "", "input .ts file")
	out := flag.String("out", "", "output .ts file")
	pmt := flag.String("pmt", "0x1000", "PMT PID")
	pcr := flag.String("pcr", "0x100", "PCR PID")
	cues := flag.String("cue", "0x1f0", "SCTE-35 PID(s), comma separated")
	pcrEvery := flag.Int("pcr-ms", 100, "keep one PCR every N ms")
	psiEvery := flag.Int("psi-ms", 500, "keep PAT/PMT every N ms")
	flag.Parse()
	if *in == "" || *out == "" {
		flag.Usage()
		os.Exit(2)
	}
	cfg := config{pmt: pid(*pmt), pcr: pid(*pcr), cue: map[uint16]bool{},
		pcrTicks: uint64(*pcrEvery) * 90, psiTicks: uint64(*psiEvery) * 90}
	for _, c := range strings.Split(*cues, ",") {
		cfg.cue[pid(c)] = true
	}
	n, kept, err := run(*in, *out, cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mkskeleton:", err)
		os.Exit(1)
	}
	fmt.Printf("mkskeleton: read %d packets, wrote %d (%.1f MB)\n", n, kept, float64(kept*ts.PacketSize)/1e6)
}

type config struct {
	pmt, pcr           uint16
	cue                map[uint16]bool
	pcrTicks, psiTicks uint64
}

func pid(s string) uint16 {
	v, err := strconv.ParseUint(strings.TrimSpace(s), 0, 13)
	if err != nil {
		fmt.Fprintln(os.Stderr, "bad PID:", s)
		os.Exit(2)
	}
	return uint16(v)
}

func run(inPath, outPath string, cfg config) (read, kept int, err error) {
	f, err := os.Open(inPath)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	o, err := os.Create(outPath)
	if err != nil {
		return 0, 0, err
	}
	w := bufio.NewWriter(o)

	var (
		p                ts.Packet
		r                = bufio.NewReaderSize(f, 1<<20)
		lastPCR, lastPSI uint64
		havePCR, havePSI bool
		curPCR           uint64
		psiOpen          = map[uint16]bool{} // keeping this PSI PID until its next start
		psiDue           = true
	)
	write := func(p *ts.Packet) error {
		kept++
		_, err := w.Write(p[:])
		return err
	}
	for {
		if _, err = io.ReadFull(r, p[:]); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				err = nil
				break
			}
			return read, kept, err
		}
		read++
		if !p.Valid() {
			return read, kept, fmt.Errorf("packet %d: lost sync", read)
		}
		id := p.PID()
		if id == cfg.pcr {
			if v, ok := p.PCR(); ok {
				curPCR = v
				if !havePSI || ts.PTSDiff(v, lastPSI) >= int64(cfg.psiTicks) || ts.PTSDiff(v, lastPSI) < 0 {
					psiDue = true
				}
				if !havePCR || p.Discontinuity() || ts.PTSDiff(v, lastPCR) >= int64(cfg.pcrTicks) || ts.PTSDiff(v, lastPCR) < 0 {
					q := pcrOnly(&p)
					if err := write(&q); err != nil {
						return read, kept, err
					}
					lastPCR, havePCR = v, true
				}
			}
		}
		switch {
		case cfg.cue[id]:
			if err := write(&p); err != nil {
				return read, kept, err
			}
		case id == ts.PIDPAT || id == cfg.pmt:
			if p.PUSI() {
				psiOpen[id] = psiDue
				if id == cfg.pmt && psiDue {
					psiDue = false
					lastPSI, havePSI = curPCR, true
				}
			}
			if psiOpen[id] {
				if err := write(&p); err != nil {
					return read, kept, err
				}
			}
		}
	}
	if err := w.Flush(); err != nil {
		return read, kept, err
	}
	return read, kept, o.Close()
}

// pcrOnly returns an adaptation-field-only copy of p carrying the same PCR
// (and discontinuity flag). Continuity counter is kept; with no payload it
// does not advance.
func pcrOnly(p *ts.Packet) ts.Packet {
	var q ts.Packet
	q[0], q[1], q[2] = p[0], p[1]&^0x40, p[2]
	q[3] = 0x20 | p.CC()
	q[4] = 183
	q[5] = p[5] & 0x90 // discontinuity + PCR flag
	copy(q[6:12], p[6:12])
	for i := 12; i < ts.PacketSize; i++ {
		q[i] = 0xFF
	}
	return q
}
