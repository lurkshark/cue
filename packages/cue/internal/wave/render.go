package wave

import (
	"bytes"
	"encoding/binary"
	"fmt"
)

// Source holds a bounded snapshot, so inspection and rendering see identical bytes.
type Source struct {
	*Info
	Data []byte
}

func Decode(data []byte) (*Source, error) {
	w, err := Inspect(bytes.NewReader(data))
	if err != nil || w.Frames == 0 || (w.Rate != 24000 && w.Rate != 48000) {
		return nil, ErrInvalid
	}
	return &Source{w, data}, nil
}

type Clip struct {
	Source   string `json:"source"`
	Start    int64  `json:"start"`
	End      int64  `json:"end"`
	OutStart int64  `json:"out_start"`
	OutEnd   int64  `json:"out_end"`
}

type Sources map[string]*Source

// Map sets the cumulative stereo frame offsets for an independent cut list.
func (s Sources) Map(clips []Clip) (int64, error) {
	if len(clips) < 1 || len(clips) > 16 {
		return 0, fmt.Errorf("use 1 to 16 clips per option")
	}
	var total int64
	for i := range clips {
		c := &clips[i]
		w := s[c.Source]
		if w == nil {
			return 0, fmt.Errorf("missing %s audio", c.Source)
		}
		if c.Start < 0 || c.Start >= c.End || c.End > w.Frames {
			return 0, fmt.Errorf("clip %d requires 0 <= start < end <= %d (%s frames)", i+1, w.Frames, c.Source)
		}
		c.OutStart = total
		total += (c.End - c.Start) * (48000 / w.Rate)
		if total > 60*48000 {
			return 0, fmt.Errorf("limit each option to 60 seconds")
		}
		c.OutEnd = total
	}
	return total, nil
}

func (s Sources) Render(clips []Clip) ([]byte, error) {
	frames, err := s.Map(clips)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 44, 44+frames*4)
	copy(out, header(48000, 2, frames))
	for _, c := range clips {
		w := s[c.Source]
		width := w.Channels * 2
		pcm := w.Data[w.offset+c.Start*width : w.offset+c.End*width]
		if w.Rate == 48000 && w.Channels == 2 {
			out = append(out, pcm...)
			continue
		}
		le := binary.LittleEndian
		for len(pcm) > 0 {
			// A mono source feeds both channels. Never interpolate across a cut.
			left, right := le.Uint16(pcm), le.Uint16(pcm[width-2:])
			out = le.AppendUint16(out, left)
			out = le.AppendUint16(out, right)
			pcm = pcm[width:]
			if w.Rate == 24000 {
				if len(pcm) > 0 {
					left = middle(left, le.Uint16(pcm))
					right = middle(right, le.Uint16(pcm[width-2:]))
				}
				out = le.AppendUint16(out, left)
				out = le.AppendUint16(out, right)
			}
		}
	}
	return out, nil
}

func middle(a, b uint16) uint16 { return uint16((int32(int16(a)) + int32(int16(b))) / 2) }
