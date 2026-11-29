package pipeline

import (
	"errors"
	"io"
	"log/slog"
	"testing"
)

type fnStage struct {
	name string
	fn   func(p Packet, emit func(Packet)) error
}

func (s fnStage) Name() string                              { return s.name }
func (s fnStage) Process(p Packet, emit func(Packet)) error { return s.fn(p, emit) }
func (s fnStage) Close() error                              { return nil }

func pkt(tag byte) Packet {
	var p Packet
	p.TS[0] = 0x47
	p.TS[4] = tag
	return p
}

var (
	pass = fnStage{"pass", func(p Packet, emit func(Packet)) error { emit(p); return nil }}
	drop = fnStage{"drop", func(p Packet, emit func(Packet)) error { return nil }}
	dup  = fnStage{"dup", func(p Packet, emit func(Packet)) error { emit(p); emit(p); return nil }}
	bump = fnStage{"bump", func(p Packet, emit func(Packet)) error { p.TS[4]++; emit(p); return nil }}
	fail = fnStage{"fail", func(p Packet, emit func(Packet)) error {
		emit(pkt(99)) // partial output must be discarded
		return errors.New("boom")
	}}
	panics = fnStage{"panics", func(p Packet, emit func(Packet)) error { panic("bad cue") }}
)

func TestChain(t *testing.T) {
	tests := []struct {
		name   string
		stages []Stage
		want   []byte // payload tags out, for input tag 1
		errs   map[string]uint64
	}{
		{"no stages is pass-through", nil, []byte{1}, nil},
		{"pass", []Stage{pass}, []byte{1}, nil},
		{"drop", []Stage{drop}, nil, nil},
		{"dup then bump", []Stage{dup, bump}, []byte{2, 2}, nil},
		{"rewrite then dup", []Stage{bump, dup}, []byte{2, 2}, nil},
		{"error passes input unchanged", []Stage{fail}, []byte{1}, map[string]uint64{"fail": 1}},
		{"error mid-chain continues with next stage", []Stage{bump, fail, bump}, []byte{3}, map[string]uint64{"fail": 1}},
		{"panic is recovered", []Stage{panics, bump}, []byte{2}, map[string]uint64{"panics": 1}},
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := NewChain(log, tt.stages...)
			var got []byte
			c.Process(pkt(1), func(p Packet) { got = append(got, p.TS[4]) })
			if string(got) != string(tt.want) {
				t.Fatalf("out = %v want %v", got, tt.want)
			}
			for k, v := range tt.errs {
				if c.Errors[k] != v {
					t.Fatalf("Errors[%s] = %d want %d", k, c.Errors[k], v)
				}
			}
		})
	}
}

func TestChainReusesBuffersAcrossCalls(t *testing.T) {
	c := NewChain(slog.New(slog.NewTextHandler(io.Discard, nil)), dup, bump)
	for i := range 3 {
		var got []byte
		c.Process(pkt(byte(i)), func(p Packet) { got = append(got, p.TS[4]) })
		if len(got) != 2 || got[0] != byte(i+1) || got[1] != byte(i+1) {
			t.Fatalf("call %d: out = %v", i, got)
		}
	}
}
