// Package tstest builds synthetic transport streams for tests: PAT, PMT and
// SCTE-35 sections, packetized with continuity counters, plus PCR packets.
// It is only imported from _test.go files.
package tstest

import (
	"encoding/binary"

	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/ts"
)

// withCRC appends the MPEG-2 CRC32 to a section.
func withCRC(sec []byte) []byte {
	return binary.BigEndian.AppendUint32(sec, ts.CRC32(sec))
}

// setLen fills in the 12-bit section_length (bytes after the length field,
// including the CRC that withCRC will add).
func setLen(sec []byte, hi byte) []byte {
	n := len(sec) - 3 + 4
	sec[1] = hi | byte(n>>8)&0x0F
	sec[2] = byte(n)
	return sec
}

// PAT returns a PAT section for one program.
func PAT(programNumber, pmtPID uint16) []byte {
	s := []byte{0x00, 0, 0, 0x00, 0x01, 0xC1, 0, 0,
		byte(programNumber >> 8), byte(programNumber), 0xE0 | byte(pmtPID>>8), byte(pmtPID)}
	return withCRC(setLen(s, 0xB0))
}

// ES is one elementary stream entry in a PMT.
type ES struct {
	PID        uint16
	StreamType uint8
}

// PMT returns a PMT section.
func PMT(programNumber, pcrPID uint16, version uint8, streams ...ES) []byte {
	s := []byte{0x02, 0, 0, byte(programNumber >> 8), byte(programNumber),
		0xC1 | (version&0x1F)<<1, 0, 0, 0xE0 | byte(pcrPID>>8), byte(pcrPID), 0xF0, 0}
	for _, es := range streams {
		s = append(s, es.StreamType, 0xE0|byte(es.PID>>8), byte(es.PID), 0xF0, 0)
	}
	return withCRC(setLen(s, 0xB0))
}

// Packetizer splits sections into packets for one PID, keeping the
// continuity counter.
type Packetizer struct {
	PID uint16
	CC  uint8
}

// Packets packetizes one section (pointer field 0, 0xFF stuffing).
func (z *Packetizer) Packets(section []byte) []ts.Packet {
	data := append([]byte{0}, section...)
	var out []ts.Packet
	first := true
	for len(data) > 0 {
		var p ts.Packet
		p[0] = ts.SyncByte
		p[1] = byte(z.PID>>8) & 0x1F
		if first {
			p[1] |= 0x40
		}
		p[2] = byte(z.PID)
		p[3] = 0x10 | z.CC
		z.CC = (z.CC + 1) & 0x0F
		n := copy(p[4:], data)
		for i := 4 + n; i < ts.PacketSize; i++ {
			p[i] = 0xFF
		}
		data = data[n:]
		first = false
		out = append(out, p)
	}
	return out
}

// PCRPacket returns an adaptation-only packet carrying a PCR.
func PCRPacket(pid uint16, base uint64, discontinuity bool, cc uint8) ts.Packet {
	var p ts.Packet
	p[0] = ts.SyncByte
	p[1] = byte(pid>>8) & 0x1F
	p[2] = byte(pid)
	p[3] = 0x20 | cc&0x0F
	p[4] = 183
	p[5] = 0x10
	if discontinuity {
		p[5] |= 0x80
	}
	base &= ts.PCRClockMax - 1
	p[6] = byte(base >> 25)
	p[7] = byte(base >> 17)
	p[8] = byte(base >> 9)
	p[9] = byte(base >> 1)
	p[10] = byte(base<<7) | 0x7E
	for i := 12; i < ts.PacketSize; i++ {
		p[i] = 0xFF
	}
	return p
}

// --- SCTE-35 ---------------------------------------------------------------

// SpliceInfo describes a splice_info_section to encode.
type SpliceInfo struct {
	PTSAdjustment uint64
	Tier          uint16 // default 0xFFF when zero
	Command       Command
	Descriptors   []Segmentation
}

// Command is a splice command.
type Command interface {
	encode() (typ byte, body []byte)
}

// SpliceNull is the splice_null command.
type SpliceNull struct{}

func (SpliceNull) encode() (byte, []byte) { return 0x00, nil }

// TimeSignal is the time_signal command. PTS nil means "immediate".
type TimeSignal struct{ PTS *uint64 }

func (c TimeSignal) encode() (byte, []byte) { return 0x06, spliceTime(c.PTS) }

// SpliceInsert is the splice_insert command (program splice mode).
type SpliceInsert struct {
	EventID         uint32
	Cancel          bool
	OutOfNetwork    bool
	Immediate       bool
	PTS             *uint64 // ignored when Immediate
	Duration        *uint64 // 90 kHz ticks
	AutoReturn      bool
	UniqueProgramID uint16
	AvailNum        uint8
	AvailsExpected  uint8
}

func (c SpliceInsert) encode() (byte, []byte) {
	b := binary.BigEndian.AppendUint32(nil, c.EventID)
	if c.Cancel {
		return 0x05, append(b, 0xFF)
	}
	b = append(b, 0x7F)
	flags := byte(0x40 | 0x0F) // program_splice_flag + reserved
	if c.OutOfNetwork {
		flags |= 0x80
	}
	if c.Duration != nil {
		flags |= 0x20
	}
	if c.Immediate {
		flags |= 0x10
	}
	b = append(b, flags)
	if !c.Immediate {
		b = append(b, spliceTime(c.PTS)...)
	}
	if c.Duration != nil {
		d := *c.Duration
		ar := byte(0x7E)
		if c.AutoReturn {
			ar |= 0x80
		}
		b = append(b, ar|byte(d>>32)&1, byte(d>>24), byte(d>>16), byte(d>>8), byte(d))
	}
	b = binary.BigEndian.AppendUint16(b, c.UniqueProgramID)
	return 0x05, append(b, c.AvailNum, c.AvailsExpected)
}

// Segmentation is a segmentation_descriptor.
type Segmentation struct {
	EventID          uint32
	Cancel           bool
	Duration         *uint64 // 90 kHz ticks
	UPIDType         uint8
	UPID             []byte
	TypeID           uint8
	SegmentNum       uint8
	SegmentsExpected uint8
}

func (s Segmentation) encode() []byte {
	b := []byte{'C', 'U', 'E', 'I'}
	b = binary.BigEndian.AppendUint32(b, s.EventID)
	if s.Cancel {
		b = append(b, 0xFF)
	} else {
		b = append(b, 0x7F)
		flags := byte(0x80 | 0x20 | 0x1F) // program seg, delivery not restricted
		if s.Duration != nil {
			flags |= 0x40
		}
		b = append(b, flags)
		if s.Duration != nil {
			d := *s.Duration
			b = append(b, byte(d>>32), byte(d>>24), byte(d>>16), byte(d>>8), byte(d))
		}
		b = append(b, s.UPIDType, byte(len(s.UPID)))
		b = append(b, s.UPID...)
		b = append(b, s.TypeID, s.SegmentNum, s.SegmentsExpected)
		switch s.TypeID {
		case 0x34, 0x36, 0x38, 0x3A:
			b = append(b, 0, 0) // sub_segment_num, sub_segments_expected
		}
	}
	return append([]byte{0x02, byte(len(b))}, b...)
}

// Encode returns the full section including CRC.
func (si SpliceInfo) Encode() []byte {
	tier := si.Tier
	if tier == 0 {
		tier = 0xFFF
	}
	typ, body := si.Command.encode()
	adj := si.PTSAdjustment
	s := []byte{0xFC, 0, 0, 0x00,
		byte(adj>>32) & 1, byte(adj >> 24), byte(adj >> 16), byte(adj >> 8), byte(adj),
		0xFF,
		byte(tier >> 4), byte(tier<<4) | byte(len(body)>>8)&0x0F, byte(len(body)),
		typ}
	s = append(s, body...)
	var desc []byte
	for _, d := range si.Descriptors {
		desc = append(desc, d.encode()...)
	}
	s = binary.BigEndian.AppendUint16(s, uint16(len(desc)))
	s = append(s, desc...)
	return withCRC(setLen(s, 0x30))
}

func spliceTime(pts *uint64) []byte {
	if pts == nil {
		return []byte{0x7F}
	}
	p := *pts & (ts.PCRClockMax - 1)
	return []byte{0xFE | byte(p>>32)&1, byte(p >> 24), byte(p >> 16), byte(p >> 8), byte(p)}
}

// U64 returns a pointer to v, for optional fields.
func U64(v uint64) *uint64 { return &v }
