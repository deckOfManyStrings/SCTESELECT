package ts

import (
	"bytes"
	"testing"
)

// mkPacket builds a packet with the given PID, CC, PUSI and payload
// (padded with 0xFF).
func mkPacket(pid uint16, cc uint8, pusi bool, payload []byte) Packet {
	var p Packet
	p[0] = SyncByte
	p[1] = byte(pid>>8) & 0x1F
	if pusi {
		p[1] |= 0x40
	}
	p[2] = byte(pid)
	p[3] = 0x10 | cc&0x0F
	n := copy(p[4:], payload)
	for i := 4 + n; i < PacketSize; i++ {
		p[i] = 0xFF
	}
	return p
}

func mkPCRPacket(pid uint16, base uint64, disc bool) Packet {
	var p Packet
	p[0] = SyncByte
	p[1] = byte(pid>>8) & 0x1F
	p[2] = byte(pid)
	p[3] = 0x20 // adaptation only
	p[4] = 183
	p[5] = 0x10
	if disc {
		p[5] |= 0x80
	}
	p[6] = byte(base >> 25)
	p[7] = byte(base >> 17)
	p[8] = byte(base >> 9)
	p[9] = byte(base >> 1)
	p[10] = byte(base<<7) | 0x7E
	for i := 12; i < PacketSize; i++ {
		p[i] = 0xFF
	}
	return p
}

func TestPacketFields(t *testing.T) {
	p := mkPacket(0x1F0, 7, true, []byte{1, 2, 3})
	if !p.Valid() || p.PID() != 0x1F0 || p.CC() != 7 || !p.PUSI() || !p.HasPayload() || p.HasAdaptationField() {
		t.Fatalf("header fields wrong: pid=%#x cc=%d pusi=%v", p.PID(), p.CC(), p.PUSI())
	}
	if got := p.Payload()[:3]; !bytes.Equal(got, []byte{1, 2, 3}) {
		t.Fatalf("payload = %v", got)
	}
	if _, ok := p.PCR(); ok {
		t.Fatal("unexpected PCR")
	}
}

func TestPCR(t *testing.T) {
	tests := []struct {
		name string
		base uint64
		disc bool
	}{
		{"zero", 0, false},
		{"typical", 5_532_000, false},
		{"max", PCRClockMax - 1, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := mkPCRPacket(0x100, tt.base, tt.disc)
			got, ok := p.PCR()
			if !ok || got != tt.base {
				t.Fatalf("PCR = %d,%v want %d", got, ok, tt.base)
			}
			if p.Discontinuity() != tt.disc {
				t.Fatalf("discontinuity = %v", p.Discontinuity())
			}
			if p.Payload() != nil {
				t.Fatal("adaptation-only packet has payload")
			}
		})
	}
}

func TestPTSDiff(t *testing.T) {
	tests := []struct {
		name string
		a, b uint64
		want int64
	}{
		{"equal", 100, 100, 0},
		{"forward", 190_000, 100_000, 90_000},
		{"backward", 100_000, 190_000, -90_000},
		{"across wrap", 1000, PCRClockMax - 1000, 2000},
		{"across wrap backward", PCRClockMax - 1000, 1000, -2000},
		{"loop seam (10 min back)", 1_000_000, 1_000_000 + 54_000_000, -54_000_000},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := PTSDiff(tt.a, tt.b); got != tt.want {
				t.Fatalf("PTSDiff(%d,%d) = %d want %d", tt.a, tt.b, got, tt.want)
			}
		})
	}
}

func TestCRC32(t *testing.T) {
	// Known value: "123456789" -> 0x0376E6E7 for CRC-32/MPEG-2.
	if got := CRC32([]byte("123456789")); got != 0x0376E6E7 {
		t.Fatalf("CRC32 = %#08x", got)
	}
}

func TestFramer(t *testing.T) {
	p1 := mkPacket(1, 0, false, nil)
	p2 := mkPacket(2, 0, false, nil)
	p3 := mkPacket(3, 0, false, nil)
	aligned := append(append(append([]byte{}, p1[:]...), p2[:]...), p3[:]...)

	tests := []struct {
		name    string
		chunks  [][]byte
		want    []uint16
		skipped uint64
	}{
		{"aligned", [][]byte{aligned}, []uint16{1, 2, 3}, 0},
		{"split mid packet", [][]byte{aligned[:100], aligned[100:300], aligned[300:]}, []uint16{1, 2, 3}, 0},
		{"one byte at a time", splitEvery(aligned, 1), []uint16{1, 2, 3}, 0},
		{"leading garbage", [][]byte{append([]byte{0, 1, 2, 0x47, 9}, aligned...)}, []uint16{1, 2, 3}, 5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var f Framer
			var got []uint16
			for _, c := range tt.chunks {
				f.Push(c, func(p *Packet) { got = append(got, p.PID()) })
			}
			if !equalU16(got, tt.want) {
				t.Fatalf("PIDs = %v want %v", got, tt.want)
			}
			if f.Skipped() != tt.skipped {
				t.Fatalf("skipped = %d want %d", f.Skipped(), tt.skipped)
			}
		})
	}
}

func TestSectionAssembler(t *testing.T) {
	sec := func(n int, fill byte) []byte {
		s := make([]byte, n)
		s[0] = 0xFC
		s[1] = 0x30 | byte((n-3)>>8)
		s[2] = byte(n - 3)
		for i := 3; i < n; i++ {
			s[i] = fill
		}
		return s
	}
	small := sec(30, 0xAA)
	small2 := sec(20, 0xBB)
	big := sec(400, 0xCC) // spans 3 packets

	// pusiPayload makes a PUSI payload: pointer field + data.
	pusiPayload := func(ptr byte, data ...[]byte) []byte {
		out := []byte{ptr}
		for _, d := range data {
			out = append(out, d...)
		}
		return out
	}

	tests := []struct {
		name    string
		packets []Packet
		want    [][]byte
		dropped uint64
	}{
		{
			name:    "single section in one packet",
			packets: []Packet{mkPacket(0x1F0, 0, true, pusiPayload(0, small))},
			want:    [][]byte{small},
		},
		{
			name:    "two sections in one packet",
			packets: []Packet{mkPacket(0x1F0, 0, true, pusiPayload(0, small, small2))},
			want:    [][]byte{small, small2},
		},
		{
			name: "section spanning packets",
			packets: []Packet{
				mkPacket(0x1F0, 0, true, pusiPayload(0, big[:183])),
				mkPacket(0x1F0, 1, false, big[183:367]),
				mkPacket(0x1F0, 2, false, big[367:]),
			},
			want: [][]byte{big},
		},
		{
			name: "pointer field finishes previous section",
			packets: []Packet{
				mkPacket(0x1F0, 0, true, pusiPayload(0, big[:183])),
				mkPacket(0x1F0, 1, false, big[183:367]),
				mkPacket(0x1F0, 2, true, pusiPayload(byte(len(big)-367), big[367:], small)),
			},
			want: [][]byte{big, small},
		},
		{
			name: "CC gap drops partial section",
			packets: []Packet{
				mkPacket(0x1F0, 0, true, pusiPayload(0, big[:183])),
				mkPacket(0x1F0, 2, false, big[183:367]), // CC 1 missing
				mkPacket(0x1F0, 3, false, big[367:]),
				mkPacket(0x1F0, 4, true, pusiPayload(0, small)),
			},
			want:    [][]byte{small},
			dropped: 1,
		},
		{
			name: "duplicate packet ignored",
			packets: []Packet{
				mkPacket(0x1F0, 5, true, pusiPayload(0, small)),
				mkPacket(0x1F0, 5, true, pusiPayload(0, small)),
			},
			want: [][]byte{small},
		},
		{
			name: "join mid section",
			packets: []Packet{
				mkPacket(0x1F0, 1, false, big[183:367]),
				mkPacket(0x1F0, 2, true, pusiPayload(10, make([]byte, 10), small)),
			},
			want: [][]byte{small},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := NewSectionAssembler()
			var got [][]byte
			for i := range tt.packets {
				a.Push(&tt.packets[i], func(s []byte) { got = append(got, append([]byte{}, s...)) })
			}
			if len(got) != len(tt.want) {
				t.Fatalf("got %d sections want %d", len(got), len(tt.want))
			}
			for i := range got {
				if !bytes.Equal(got[i], tt.want[i]) {
					t.Fatalf("section %d differs (len %d vs %d)", i, len(got[i]), len(tt.want[i]))
				}
			}
			if a.Dropped() != tt.dropped {
				t.Fatalf("dropped = %d want %d", a.Dropped(), tt.dropped)
			}
		})
	}
}

func splitEvery(b []byte, n int) [][]byte {
	var out [][]byte
	for len(b) > 0 {
		k := min(n, len(b))
		out = append(out, b[:k])
		b = b[k:]
	}
	return out
}

func equalU16(a, b []uint16) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestWellFormed(t *testing.T) {
	good := mkPacket(0x100, 0, false, nil)
	pcr := mkPCRPacket(0x100, 1, false)
	tests := []struct {
		name string
		mod  func(p *Packet)
		base Packet
		want bool
	}{
		{"payload only", func(*Packet) {}, good, true},
		{"adaptation only", func(*Packet) {}, pcr, true},
		{"no sync", func(p *Packet) { p[0] = 0 }, good, false},
		{"TEI", func(p *Packet) { p[1] |= 0x80 }, good, false},
		{"reserved AFC", func(p *Packet) { p[3] &^= 0x30 }, good, false},
		{"AF too long", func(p *Packet) { p[3] |= 0x30; p[4] = 200 }, good, false},
		{"AF-only wrong length", func(p *Packet) { p[4] = 100 }, pcr, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := tt.base
			tt.mod(&p)
			if got := p.WellFormed(); got != tt.want {
				t.Fatalf("WellFormed = %v want %v", got, tt.want)
			}
		})
	}
}
