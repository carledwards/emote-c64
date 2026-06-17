// Package frames encodes converted PETSCII sequences into the binary blob the
// C64 player walks at runtime (reactions.s, .incbin "frames.bin").
//
// Layout (all offsets relative to the blob start):
//
//	byte 0            numSeq
//	bytes 1..         sequence table, numSeq * 4 bytes:
//	                    frameCount, loopCount, startLo, startHi
//	                    (loopCount: 0 = loop forever; N = play N times then
//	                     fall back to idle. start = offset of frame 0)
//	then              frame data, sequences back to back
//
// Each frame, drawn over a cursor that starts at screen cell 0:
//
//	full   (1)        1 = keyframe, 0 = delta
//	delay  (1)        display time in jiffies
//	if full:          1000 raw color bytes, one per cell (cursor 0..999).
//	                  A keyframe defines every cell, so there is no clear —
//	                  rewriting an unchanged cell with its own value is
//	                  invisible, so looping a keyframe never flashes black.
//	if delta:         count (2, lo/hi) changed cells, then count pairs of
//	                    gap   advance the cursor this many cells (255 = +255
//	                          and read another gap; lets gaps exceed a byte)
//	                    color color to write at the cursor (then cursor += 1)
//
// color 0 draws $20 (space, black background); else $A0 (solid block) + the
// color into color RAM. Frame 0 of every sequence is a keyframe; the rest are
// deltas against the frame before.
package frames

import (
	"bytes"
	"fmt"

	"github.com/carledwards/emote-c64/petscii"
)

const nCells = petscii.Cols * petscii.Rows // 1000

// Seq is one animation to encode. LoopCount is 0 to loop forever (idle), or N
// to play the sequence N times and then return to idle.
type Seq struct {
	Frames    []petscii.Grid
	Jiffies   []byte
	LoopCount byte
}

// Build assembles the blob. Sequence index == mailbox id (0 = idle).
func Build(seqs []Seq) ([]byte, error) {
	if len(seqs) == 0 || len(seqs) > 255 {
		return nil, fmt.Errorf("frames: need 1..255 sequences, got %d", len(seqs))
	}

	var data [][]byte
	for si, s := range seqs {
		if n := len(s.Frames); n == 0 || n > 255 {
			return nil, fmt.Errorf("frames: sequence %d has %d frames (need 1..255)", si, n)
		}
		var buf bytes.Buffer
		for fi, g := range s.Frames {
			full := fi == 0
			var prev petscii.Grid
			if !full {
				prev = s.Frames[fi-1]
			}
			if err := encodeFrame(&buf, g, prev, full, s.Jiffies[fi]); err != nil {
				return nil, err
			}
		}
		data = append(data, buf.Bytes())
	}

	headerLen := 1 + 4*len(seqs)
	var out bytes.Buffer
	out.WriteByte(byte(len(seqs)))
	off := headerLen
	for si, s := range seqs {
		out.WriteByte(byte(len(s.Frames)))
		out.WriteByte(s.LoopCount)
		out.WriteByte(byte(off))
		out.WriteByte(byte(off >> 8))
		off += len(data[si])
	}
	for _, d := range data {
		out.Write(d)
	}
	return out.Bytes(), nil
}

func encodeFrame(buf *bytes.Buffer, g, prev petscii.Grid, full bool, delay byte) error {
	buf.WriteByte(boolByte(full))
	buf.WriteByte(delay)

	if full {
		buf.Write(g[:nCells]) // one raw color byte per cell
		return nil
	}

	// delta: gap-coded run of changed cells
	var cells bytes.Buffer
	count := 0
	cursor := 0
	for idx := 0; idx < nCells; idx++ {
		if g[idx] == prev[idx] {
			continue
		}
		gap := idx - cursor
		for gap >= 255 {
			cells.WriteByte(255)
			gap -= 255
		}
		cells.WriteByte(byte(gap))
		cells.WriteByte(g[idx])
		cursor = idx + 1
		count++
	}
	if count > 0xFFFF {
		return fmt.Errorf("frames: %d changed cells overflow 16-bit count", count)
	}
	buf.WriteByte(byte(count))
	buf.WriteByte(byte(count >> 8))
	buf.Write(cells.Bytes())
	return nil
}

func boolByte(b bool) byte {
	if b {
		return 1
	}
	return 0
}
