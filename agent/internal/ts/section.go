package ts

// SectionAssembler rebuilds PSI-style sections (table_id .. CRC) from the
// packets of one PID. It handles pointer fields, several sections in one
// packet, sections spanning packets, and 0xFF stuffing. A continuity counter
// gap drops the partial section instead of emitting garbage.
type SectionAssembler struct {
	buf     []byte
	inSec   bool
	lastCC  int // -1 = unknown
	dropped uint64
}

// NewSectionAssembler returns an empty assembler.
func NewSectionAssembler() *SectionAssembler { return &SectionAssembler{lastCC: -1} }

// Dropped returns how many partial sections were thrown away (CC gaps,
// unexpected starts).
func (a *SectionAssembler) Dropped() uint64 { return a.dropped }

// Reset drops any partial section and forgets the continuity counter.
func (a *SectionAssembler) Reset() {
	a.buf = a.buf[:0]
	a.inSec = false
	a.lastCC = -1
}

// Push processes one packet and calls emit with each completed section.
// The slice passed to emit is only valid during the call.
func (a *SectionAssembler) Push(p *Packet, emit func(section []byte)) {
	if !p.HasPayload() || p.TEI() {
		return
	}
	cc := int(p.CC())
	if a.lastCC >= 0 {
		if cc == a.lastCC {
			return // duplicate packet, allowed once by the spec
		}
		if cc != (a.lastCC+1)&0x0F && a.inSec {
			a.dropped++
			a.buf = a.buf[:0]
			a.inSec = false
		}
	}
	a.lastCC = cc

	payload := p.Payload()
	if payload == nil {
		return
	}
	if p.PUSI() {
		ptr := int(payload[0])
		payload = payload[1:]
		if ptr > len(payload) {
			a.dropped++
			a.buf = a.buf[:0]
			a.inSec = false
			return
		}
		// Bytes before the pointer finish the previous section.
		if a.inSec {
			a.buf = append(a.buf, payload[:ptr]...)
			a.drain(emit)
			if a.inSec { // still incomplete: it was truncated
				a.dropped++
			}
		}
		a.buf = append(a.buf[:0], payload[ptr:]...)
		a.inSec = true
		a.drain(emit)
		return
	}
	if !a.inSec {
		return // joined mid-section; wait for the next start
	}
	a.buf = append(a.buf, payload...)
	a.drain(emit)
}

// drain emits every complete section at the front of buf.
func (a *SectionAssembler) drain(emit func([]byte)) {
	for {
		if len(a.buf) == 0 || a.buf[0] == 0xFF {
			// Stuffing: the rest of this packet is padding.
			a.buf = a.buf[:0]
			a.inSec = false
			return
		}
		if len(a.buf) < 3 {
			return
		}
		total := 3 + (int(a.buf[1]&0x0F)<<8 | int(a.buf[2]))
		if len(a.buf) < total {
			return
		}
		emit(a.buf[:total])
		a.buf = a.buf[total:]
	}
}
