package srtio

import (
	"context"
	"testing"
	"time"

	"github.com/haivision/srtgo"
)

// dialForTest connects a caller socket using in's address and options,
// retrying until ctx ends.
func dialForTest(ctx context.Context, t *testing.T, in *Input) *srtgo.SrtSocket {
	t.Helper()
	Init()
	host, port, err := SplitHostPort(in.Address)
	if err != nil {
		t.Fatal(err)
	}
	for ctx.Err() == nil {
		s := srtgo.NewSrtSocket(host, port, in.Options.socketOptions("caller"))
		if s != nil {
			if err := s.Connect(); err == nil {
				return s
			}
			s.Close()
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("could not connect")
	return nil
}
