// Package ts holds small, allocation-free helpers for 188-byte MPEG-TS
// packets: header fields, PCR, and a framer that splits a byte stream into
// aligned packets. Standard library only.
package ts

const (
	// PacketSize is the size of one MPEG-TS packet in bytes.
	PacketSize = 188
	// SyncByte starts every packet.
	SyncByte = 0x47
	// PIDNull is the null (stuffing) PID.
	PIDNull = 0x1FFF
	// PIDPAT carries the Program Association Table.
	PIDPAT = 0x0000
	// PCRClockMax is 2^33: PTS and PCR base values wrap at this point.
	PCRClockMax = uint64(1) << 33
)

// Packet is one raw TS packet. The pipeline passes these by value so stages
// cannot alias each other's buffers.
type Packet [PacketSize]byte

// Valid reports whether the packet starts with the sync byte.
func (p *Packet) Valid() bool { return p[0] == SyncByte }

// PID returns the 13-bit packet identifier.
func (p *Packet) PID() uint16 { return uint16(p[1]&0x1F)<<8 | uint16(p[2]) }

// TEI reports the transport_error_indicator.
func (p *Packet) TEI() bool { return p[1]&0x80 != 0 }

// PUSI reports the payload_unit_start_indicator.
func (p *Packet) PUSI() bool { return p[1]&0x40 != 0 }

// CC returns the 4-bit continuity counter.
func (p *Packet) CC() uint8 { return p[3] & 0x0F }

// HasAdaptationField reports whether an adaptation field is present.
func (p *Packet) HasAdaptationField() bool { return p[3]&0x20 != 0 }

// HasPayload reports whether a payload is present.
func (p *Packet) HasPayload() bool { return p[3]&0x10 != 0 }

// adaptationLen returns the adaptation_field_length, or 0 if absent.
func (p *Packet) adaptationLen() int {
	if !p.HasAdaptationField() {
		return 0
	}
	return int(p[4])
}

// WellFormed reports whether the header and adaptation field are
// structurally valid: sync byte, no transport error, adaptation field length
// within the packet, and some content (adaptation field or payload).
func (p *Packet) WellFormed() bool {
	if p[0] != SyncByte || p.TEI() {
		return false
	}
	afc := p[3] >> 4 & 0x3
	switch afc {
	case 0:
		return false // reserved
	case 2: // adaptation only
		return p[4] == 183
	case 3: // adaptation + payload
		return p[4] <= 182
	}
	return true
}

// Discontinuity reports the adaptation field discontinuity_indicator.
func (p *Packet) Discontinuity() bool {
	return p.adaptationLen() > 0 && p[5]&0x80 != 0
}

// PCR returns the 33-bit PCR base (90 kHz units) if the packet carries one.
// The 27 MHz extension is ignored; 90 kHz precision is plenty for cue timing.
func (p *Packet) PCR() (base uint64, ok bool) {
	if p.adaptationLen() < 7 || p[5]&0x10 == 0 {
		return 0, false
	}
	b := p[6:12]
	base = uint64(b[0])<<25 | uint64(b[1])<<17 | uint64(b[2])<<9 | uint64(b[3])<<1 | uint64(b[4])>>7
	return base, true
}

// Payload returns the payload bytes, or nil if there are none or the
// adaptation field length is invalid.
func (p *Packet) Payload() []byte {
	if !p.HasPayload() {
		return nil
	}
	start := 4
	if p.HasAdaptationField() {
		start += 1 + int(p[4])
	}
	if start >= PacketSize {
		return nil
	}
	return p[start:]
}

// PTSDiff returns a-b for 33-bit timestamps, as a signed value in the range
// [-2^32, 2^32). It handles wraparound: a value just after the wrap is
// "later" than one just before it.
func PTSDiff(a, b uint64) int64 {
	d := (a - b) & (PCRClockMax - 1)
	if d >= PCRClockMax/2 {
		return int64(d) - int64(PCRClockMax)
	}
	return int64(d)
}
