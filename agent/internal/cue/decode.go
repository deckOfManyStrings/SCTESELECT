// Package cue decodes SCTE-35 splice_info_sections, maps their PTS to wall
// clock time, and pairs cue-outs with cue-ins into breaks.
package cue

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/Comcast/gots/v3/scte35"

	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/ts"
)

// Command type values (SCTE-35 table 7).
const (
	CmdSpliceNull           = 0x00
	CmdSpliceSchedule       = 0x04
	CmdSpliceInsert         = 0x05
	CmdTimeSignal           = 0x06
	CmdBandwidthReservation = 0x07
	CmdPrivate              = 0xFF
)

// CommandName returns a snake_case name for a splice command type.
func CommandName(t uint8) string {
	switch t {
	case CmdSpliceNull:
		return "splice_null"
	case CmdSpliceSchedule:
		return "splice_schedule"
	case CmdSpliceInsert:
		return "splice_insert"
	case CmdTimeSignal:
		return "time_signal"
	case CmdBandwidthReservation:
		return "bandwidth_reservation"
	case CmdPrivate:
		return "private_command"
	}
	return fmt.Sprintf("reserved_0x%02x", t)
}

// Cue is one decoded splice_info_section. It is the JSON shape logged by
// the agent (and later sent to the control plane).
type Cue struct {
	PID         uint16    `json:"pid"`
	ReceivedAt  time.Time `json:"received_at"`
	Command     string    `json:"command"`
	CommandType uint8     `json:"command_type"`
	CRCOK       bool      `json:"crc_ok"`
	// Error is set when the section could not be fully decoded. The other
	// fields hold whatever could be read.
	Error         string `json:"error,omitempty"`
	PTSAdjustment uint64 `json:"pts_adjustment"`
	Tier          uint16 `json:"tier"`

	// SpliceTimePTS is the splice time including pts_adjustment, when the
	// command carries one. SpliceTime is the same moment in wall-clock time
	// (nil for immediate cues or before the first PCR).
	SpliceTimePTS *uint64    `json:"splice_time_pts,omitempty"`
	SpliceTime    *time.Time `json:"splice_time,omitempty"`

	SpliceInsert  *SpliceInsert  `json:"splice_insert,omitempty"`
	Segmentations []Segmentation `json:"segmentations,omitempty"`

	RawHex string `json:"raw_hex"`
}

// SpliceInsert holds splice_insert fields.
type SpliceInsert struct {
	EventID         uint32   `json:"event_id"`
	Cancel          bool     `json:"cancel"`
	OutOfNetwork    bool     `json:"out_of_network"`
	ProgramSplice   bool     `json:"program_splice"`
	Immediate       bool     `json:"immediate"`
	DurationPTS     *uint64  `json:"duration_pts,omitempty"`
	DurationSeconds *float64 `json:"duration_seconds,omitempty"`
	AutoReturn      bool     `json:"auto_return"`
	UniqueProgramID uint16   `json:"unique_program_id"`
	AvailNum        uint8    `json:"avail_num"`
	AvailsExpected  uint8    `json:"avails_expected"`
}

// Segmentation holds segmentation_descriptor fields.
type Segmentation struct {
	EventID          uint32   `json:"event_id"`
	Cancel           bool     `json:"cancel"`
	TypeID           uint8    `json:"type_id"`
	TypeName         string   `json:"type_name"`
	DurationPTS      *uint64  `json:"duration_pts,omitempty"`
	DurationSeconds  *float64 `json:"duration_seconds,omitempty"`
	UPIDType         uint8    `json:"upid_type"`
	UPID             string   `json:"upid,omitempty"` // text when printable
	UPIDHex          string   `json:"upid_hex,omitempty"`
	SegmentNum       uint8    `json:"segment_num"`
	SegmentsExpected uint8    `json:"segments_expected"`
}

// IsOut reports whether the cue starts something (a splice_insert cue-out
// or a segmentation start).
func (c *Cue) IsOut() bool {
	if c.SpliceInsert != nil && !c.SpliceInsert.Cancel && c.SpliceInsert.OutOfNetwork {
		return true
	}
	for _, s := range c.Segmentations {
		if !s.Cancel && IsSegmentationStart(s.TypeID) {
			return true
		}
	}
	return false
}

// Summary is a one-line plain-language description, used as the log message.
func (c *Cue) Summary() string {
	if c.Error != "" && c.SpliceInsert == nil && len(c.Segmentations) == 0 {
		return fmt.Sprintf("Unreadable %s cue (%s)", c.Command, c.Error)
	}
	var parts []string
	if si := c.SpliceInsert; si != nil {
		switch {
		case si.Cancel:
			parts = append(parts, fmt.Sprintf("Ad break cancelled, event %d", si.EventID))
		case si.OutOfNetwork:
			s := fmt.Sprintf("Ad break start, event %d", si.EventID)
			if si.DurationSeconds != nil {
				s += ", " + fmtSeconds(*si.DurationSeconds)
			}
			parts = append(parts, s)
		default:
			parts = append(parts, fmt.Sprintf("Ad break end, event %d", si.EventID))
		}
	}
	for _, s := range c.Segmentations {
		if s.Cancel {
			parts = append(parts, fmt.Sprintf("Segment cancelled, event %d", s.EventID))
			continue
		}
		p := fmt.Sprintf("%s, event %d", s.TypeName, s.EventID)
		if s.DurationSeconds != nil {
			p += ", " + fmtSeconds(*s.DurationSeconds)
		}
		parts = append(parts, p)
	}
	if len(parts) == 0 {
		switch c.CommandType {
		case CmdSpliceNull:
			return "Heartbeat (splice_null)"
		case CmdTimeSignal:
			return "Time signal with no segmentation"
		}
		return "Cue: " + c.Command
	}
	return strings.Join(parts, "; ")
}

func fmtSeconds(s float64) string {
	d := time.Duration(s * float64(time.Second)).Round(time.Millisecond)
	return d.String()
}

// minimal section header length: table_id .. splice_command_type
const headerLen = 14

// Decode parses one splice_info_section (table_id through CRC_32, no
// pointer field). It never panics on bad input. If the section is
// malformed it returns a Cue with what could be read, Error set, and a
// non-nil error.
func Decode(section []byte) (c Cue, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("decoder panic: %v", r)
			c.Error = err.Error()
		}
	}()
	c.RawHex = hex.EncodeToString(section)
	if len(section) < headerLen+2+4 {
		c.Command = "unknown"
		err = errors.New("section too short")
		c.Error = err.Error()
		return c, err
	}
	c.CommandType = section[13]
	c.Command = CommandName(c.CommandType)
	c.CRCOK = ts.CRC32(section) == 0
	c.PTSAdjustment = uint64(section[4]&1)<<32 | uint64(section[5])<<24 | uint64(section[6])<<16 | uint64(section[7])<<8 | uint64(section[8])
	c.Tier = uint16(section[10])<<4 | uint16(section[11])>>4

	if section[0] != 0xFC {
		err = fmt.Errorf("not a splice_info_section (table_id 0x%02x)", section[0])
		c.Error = err.Error()
		return c, err
	}

	// gots expects a pointer field first.
	sig, gerr := scte35.NewSCTE35(append([]byte{0}, section...))
	if gerr != nil {
		err = fmt.Errorf("decode %s: %w", c.Command, gerr)
		c.Error = err.Error()
		return c, err
	}

	if sig.HasPTS() {
		p := uint64(sig.PTS())
		c.SpliceTimePTS = &p
	}
	if si, ok := sig.CommandInfo().(scte35.SpliceInsertCommand); ok {
		ins := &SpliceInsert{
			EventID:         si.EventID(),
			Cancel:          si.IsEventCanceled(),
			OutOfNetwork:    si.IsOut(),
			ProgramSplice:   si.IsProgramSplice(),
			Immediate:       si.SpliceImmediate(),
			AutoReturn:      si.IsAutoReturn(),
			UniqueProgramID: si.UniqueProgramId(),
			AvailNum:        si.AvailNum(),
			AvailsExpected:  si.AvailsExpected(),
		}
		if !ins.Cancel && si.HasDuration() {
			d := uint64(si.Duration())
			ins.DurationPTS = &d
			ins.DurationSeconds = ptsSeconds(d)
		}
		if ins.Cancel {
			// Fields after the cancel flag are absent.
			ins.OutOfNetwork, ins.ProgramSplice, ins.AutoReturn = false, false, false
			c.SpliceTimePTS = nil
		}
		c.SpliceInsert = ins
	}
	for _, d := range sig.Descriptors() {
		s := Segmentation{
			EventID:          d.EventID(),
			Cancel:           d.IsEventCanceled(),
			TypeID:           uint8(d.TypeID()),
			TypeName:         SegmentationTypeName(uint8(d.TypeID())),
			UPIDType:         uint8(d.UPIDType()),
			SegmentNum:       d.SegmentNumber(),
			SegmentsExpected: d.SegmentsExpected(),
		}
		if !s.Cancel && d.HasDuration() {
			v := uint64(d.Duration())
			s.DurationPTS = &v
			s.DurationSeconds = ptsSeconds(v)
		}
		if u := d.UPID(); len(u) > 0 {
			s.UPIDHex = hex.EncodeToString(u)
			if printable(u) {
				s.UPID = string(u)
			}
		}
		c.Segmentations = append(c.Segmentations, s)
	}
	if !c.CRCOK {
		err = errors.New("CRC32 mismatch")
		c.Error = err.Error()
		return c, err
	}
	return c, nil
}

func ptsSeconds(ticks uint64) *float64 {
	s := float64(ticks) / 90000
	return &s
}

func printable(b []byte) bool {
	for _, r := range string(b) {
		if r == unicode.ReplacementChar || !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}

// IsSegmentationStart reports whether a segmentation type opens a span that
// a later "end" type closes.
func IsSegmentationStart(t uint8) bool {
	_, ok := segEnd[t]
	return ok
}

// segEnd maps start types to the end types that close them.
var segEnd = map[uint8][]uint8{
	0x10: {0x11, 0x12}, // Program Start -> Program End / Early Termination
	0x17: {0x11, 0x12}, // Program Overlap Start
	0x19: {0x11, 0x12}, // Program Start - In Progress
	0x20: {0x21}, 0x22: {0x23}, 0x24: {0x25}, 0x26: {0x27},
	0x30: {0x31}, 0x32: {0x33}, 0x34: {0x35}, 0x36: {0x37},
	0x38: {0x39}, 0x3A: {0x3B}, 0x3C: {0x3D}, 0x3E: {0x3F},
	0x40: {0x41}, 0x42: {0x43}, 0x44: {0x45}, 0x46: {0x47},
	0x50: {0x51},
}

// segStartsFor returns the start types an end type closes.
func segStartsFor(end uint8) []uint8 {
	var out []uint8
	for s, ends := range segEnd {
		for _, e := range ends {
			if e == end {
				out = append(out, s)
			}
		}
	}
	return out
}

// SegmentationTypeName returns the plain-language name of a
// segmentation_type_id (SCTE-35 table 23).
func SegmentationTypeName(t uint8) string {
	if n, ok := segNames[t]; ok {
		return n
	}
	return fmt.Sprintf("Segmentation type 0x%02X", t)
}

var segNames = map[uint8]string{
	0x00: "Not Indicated",
	0x01: "Content Identification",
	0x02: "Private",
	0x10: "Program Start",
	0x11: "Program End",
	0x12: "Program Early Termination",
	0x13: "Program Breakaway",
	0x14: "Program Resumption",
	0x15: "Program Runover Planned",
	0x16: "Program Runover Unplanned",
	0x17: "Program Overlap Start",
	0x18: "Program Blackout Override",
	0x19: "Program Start - In Progress",
	0x20: "Chapter Start",
	0x21: "Chapter End",
	0x22: "Break Start",
	0x23: "Break End",
	0x24: "Opening Credit Start",
	0x25: "Opening Credit End",
	0x26: "Closing Credit Start",
	0x27: "Closing Credit End",
	0x30: "Provider Advertisement Start",
	0x31: "Provider Advertisement End",
	0x32: "Distributor Advertisement Start",
	0x33: "Distributor Advertisement End",
	0x34: "Provider Placement Opportunity Start",
	0x35: "Provider Placement Opportunity End",
	0x36: "Distributor Placement Opportunity Start",
	0x37: "Distributor Placement Opportunity End",
	0x38: "Provider Overlay Placement Opportunity Start",
	0x39: "Provider Overlay Placement Opportunity End",
	0x3A: "Distributor Overlay Placement Opportunity Start",
	0x3B: "Distributor Overlay Placement Opportunity End",
	0x3C: "Provider Promo Start",
	0x3D: "Provider Promo End",
	0x3E: "Distributor Promo Start",
	0x3F: "Distributor Promo End",
	0x40: "Unscheduled Event Start",
	0x41: "Unscheduled Event End",
	0x42: "Alternate Content Opportunity Start",
	0x43: "Alternate Content Opportunity End",
	0x44: "Provider Ad Block Start",
	0x45: "Provider Ad Block End",
	0x46: "Distributor Ad Block Start",
	0x47: "Distributor Ad Block End",
	0x50: "Network Start",
	0x51: "Network End",
}
