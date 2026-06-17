// Package sim drives the PETSCII frame player (reactions.s) on a flat-memory
// 6502 (beevik/go6502, as merlin-c64's lockstep does) and checks what it
// writes to the text screen and color RAM.
//
// The decoder tests build their own blobs from known grids (via frames.Build)
// so they pin the exact gap/keyframe encoding the 6502 must reproduce,
// independent of how gen happens to quantize the real GIFs. A smoke test then
// assembles the real frames.bin to prove it decodes and runs.
//
// There's no KERNAL: we invoke setup / advanceFrame / pollMailbox / stepBurst
// directly via a JSR trampoline instead of running the (infinite) main loop.
package sim

import (
	"os"
	"testing"

	"github.com/beevik/go6502/cpu"
	"github.com/carledwards/go6asm/asm"
	"github.com/carledwards/emote-c64/frames"
	"github.com/carledwards/emote-c64/petscii"
	"github.com/carledwards/emote-c64/sprites"
)

const (
	mailbox    = 0xC000
	screenBase = 0x0400
	colorBase  = 0xD800
	trampoline = 0xC100
	trampDone  = 0xC103
	nCells     = petscii.Cols * petscii.Rows
)

type harness struct {
	t    *testing.T
	cpu  *cpu.CPU
	mem  *cpu.FlatMemory
	syms map[string]uint16
}

// newHarness assembles reactions.s against the real frames.bin on disk.
func newHarness(t *testing.T) *harness {
	t.Helper()
	blob, err := os.ReadFile("../frames.bin")
	if err != nil {
		t.Fatal("build frames.bin first (make): " + err.Error())
	}
	return newHarnessBlob(t, blob)
}

// newHarnessBlob assembles reactions.s against a caller-supplied frame blob.
func newHarnessBlob(t *testing.T, blob []byte) *harness {
	t.Helper()
	src, err := os.ReadFile("../reactions.s")
	if err != nil {
		t.Fatal(err)
	}
	r := asm.Assemble(asm.Input{Entry: "reactions.s", Files: []asm.SourceFile{
		{Name: "reactions.s", Content: src},
		{Name: "frames.bin", Content: blob},
		{Name: "sprites.bin", Content: sprites.Build()},
	}})
	if !r.Ok() {
		t.Fatalf("assemble: %v", r.Errors)
	}
	syms := make(map[string]uint16, len(r.Symbols))
	for _, s := range r.Symbols {
		syms[s.Name] = s.Addr
	}
	mem := cpu.NewFlatMemory()
	mem.StoreBytes(r.Origin, r.Image)
	return &harness{t: t, cpu: cpu.NewCPU(cpu.NMOS, mem), mem: mem, syms: syms}
}

func (h *harness) call(label string) {
	h.t.Helper()
	target, ok := h.syms[label]
	if !ok {
		h.t.Fatalf("unknown symbol %q", label)
	}
	h.mem.StoreByte(trampoline, 0x20) // JSR
	h.mem.StoreByte(trampoline+1, byte(target))
	h.mem.StoreByte(trampoline+2, byte(target>>8))
	h.mem.StoreByte(trampoline+3, 0x00) // BRK sentinel
	h.cpu.Reg.SP = 0xFF
	h.cpu.SetPC(trampoline)
	for i := 0; i < 12_000_000; i++ {
		if h.cpu.Reg.PC == trampDone {
			return
		}
		h.cpu.Step()
	}
	h.t.Fatalf("routine %q did not return", label)
}

func (h *harness) peek(a uint16) byte   { return h.mem.LoadByte(a) }
func (h *harness) poke(a uint16, v byte) { h.mem.StoreByte(a, v) }

func (h *harness) sym(name string) uint16 {
	h.t.Helper()
	a, ok := h.syms[name]
	if !ok {
		h.t.Fatalf("unknown symbol %q", name)
	}
	return a
}

// assertGrid checks the screen matches a grid: background cells show a space,
// lit cells a solid block in the right color.
func (h *harness) assertGrid(name string, g petscii.Grid) {
	h.t.Helper()
	for idx := 0; idx < nCells; idx++ {
		scr := h.peek(screenBase + uint16(idx))
		c := g[idx]
		if c == 0 {
			if scr != 0x20 {
				h.t.Fatalf("%s cell %d: screen $%02X, want $20 (space)", name, idx, scr)
			}
			continue
		}
		if scr != 0xA0 {
			h.t.Fatalf("%s cell %d: screen $%02X, want $A0 (block)", name, idx, scr)
		}
		if col := h.peek(colorBase+uint16(idx)) & 0x0F; col != c {
			h.t.Fatalf("%s cell %d: color %d, want %d", name, idx, col, c)
		}
	}
}

// --- grid/sequence builders ------------------------------------------------

func makeGrid(lit map[int]byte) petscii.Grid {
	g := make(petscii.Grid, nCells)
	for idx, c := range lit {
		g[idx] = c
	}
	return g
}

func seqOf(loopCount byte, gs ...petscii.Grid) frames.Seq {
	j := make([]byte, len(gs))
	for i := range j {
		j[i] = 4
	}
	return frames.Seq{Frames: gs, Jiffies: j, LoopCount: loopCount}
}

func build(t *testing.T, seqs ...frames.Seq) []byte {
	t.Helper()
	b, err := frames.Build(seqs)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// onePtCell returns a grid with a single lit cell, handy for tagging which
// sequence/frame is on screen.
func tag(idx int, color byte) petscii.Grid { return makeGrid(map[int]byte{idx: color}) }

// --- decoder tests ---------------------------------------------------------

// TestDecoderKeyframeAndDelta pins the gap/keyframe encoding: a keyframe must
// define every cell, and a delta (including a >255 gap that exercises the
// 255-continue) must transform it exactly into the next grid.
func TestDecoderKeyframeAndDelta(t *testing.T) {
	g0 := makeGrid(map[int]byte{0: 1, 5: 14, 999: 2}) // keyframe
	g1 := makeGrid(map[int]byte{0: 1, 10: 7, 900: 3}) // delta: 5->0, +10, +900 (far gap)

	h := newHarnessBlob(t, build(t, seqOf(0, g0, g1)))
	h.call("setup")
	h.assertGrid("keyframe", g0)
	h.call("advanceFrame")
	h.assertGrid("delta", g1)
}

// TestKeyframeDefinesEveryCell guards the no-flash property: after a keyframe
// no cell is left at the flat-memory default ($00) — the keyframe wrote them
// all itself, so there's no clear-then-redraw flash.
func TestKeyframeDefinesEveryCell(t *testing.T) {
	g0 := makeGrid(map[int]byte{100: 1, 500: 3})
	h := newHarnessBlob(t, build(t, seqOf(0, g0)))
	h.call("setup")
	for idx := 0; idx < nCells; idx++ {
		if scr := h.peek(screenBase + uint16(idx)); scr != 0x20 && scr != 0xA0 {
			t.Fatalf("cell %d = $%02X after keyframe, want $20 or $A0 (undefined)", idx, scr)
		}
	}
}

// --- behavior tests --------------------------------------------------------

// idleAndReactions builds a realistic blob: looping idle + 3 reactions + n
// idle variants, each tagged with a distinct lit cell.
func idleAndReactions(t *testing.T, nVar int) []byte {
	seqs := []frames.Seq{
		seqOf(1, tag(0, 1), tag(1, 1)), // 0 idle_default (loop=1, state machine drives it)
		seqOf(2, tag(2, 2), tag(3, 2)), // 1 heart (2 loops)
		seqOf(2, tag(4, 3), tag(5, 3)), // 2 clap
		seqOf(2, tag(6, 4), tag(7, 4)), // 3 celebrate
	}
	for v := 0; v < nVar; v++ {
		base := 100 + v*10
		seqs = append(seqs, seqOf(1, tag(base, 5), tag(base+1, 5)))
	}
	return build(t, seqs...)
}

// TestTriggerReaction: a heart trigger switches the background to seq 1, arms
// the sprite overlay, plays its loops, then returns to idle (seq 0).
func TestTriggerReaction(t *testing.T) {
	h := newHarnessBlob(t, idleAndReactions(t, 0))
	h.call("setup")
	if got := h.peek(h.sym("curSeq")); got != 0 {
		t.Fatalf("curSeq = %d after setup, want 0", got)
	}

	h.poke(mailbox, 1)
	h.call("pollMailbox")
	if got := h.peek(h.sym("curSeq")); got != 1 {
		t.Fatalf("curSeq = %d after heart trigger, want 1", got)
	}
	if got := h.peek(mailbox); got != 0 {
		t.Errorf("mailbox = %d after trigger, want 0 (consumed)", got)
	}
	for s := uint16(0); s < 8; s++ {
		if got := h.peek(0x07F8 + s); got != 0x0D {
			t.Errorf("sprite %d pointer = $%02X, want $0D (heart block)", s, got)
		}
	}

	for i := 0; i < 50 && h.peek(h.sym("curSeq")) != 0; i++ {
		h.call("advanceFrame")
	}
	if got := h.peek(h.sym("curSeq")); got != 0 {
		t.Errorf("curSeq = %d, reaction never returned to idle", got)
	}
}

// TestIdleFoldsVariant: left to idle, the player must eventually fold in an
// idle variant (curSeq >= VFIRST) and then come back to idle_default.
func TestIdleFoldsVariant(t *testing.T) {
	h := newHarnessBlob(t, idleAndReactions(t, 1)) // one variant at index 4
	h.call("setup")

	sawVariant, backToIdle := false, false
	for i := 0; i < 400; i++ {
		h.call("advanceFrame")
		switch cur := h.peek(h.sym("curSeq")); {
		case cur >= 4:
			sawVariant = true
		case cur == 0 && sawVariant:
			backToIdle = true
		}
		if sawVariant && backToIdle {
			break
		}
	}
	if !sawVariant {
		t.Error("idle never folded in a variant")
	}
	if !backToIdle {
		t.Error("variant never returned to idle_default")
	}
}

// TestReactionSprites: the burst rises and clears itself.
func TestReactionSprites(t *testing.T) {
	h := newHarnessBlob(t, idleAndReactions(t, 0))
	h.call("setup")
	h.poke(mailbox, 1)
	h.call("pollMailbox")

	spY := h.sym("sp_y")
	start := h.peek(spY)
	maxEnabled, rose, cleared := 0, false, false
	for i := 0; i < 400; i++ {
		h.call("stepBurst")
		en := h.peek(0xD015)
		n := 0
		for b := 0; b < 8; b++ {
			if en&(1<<b) != 0 {
				n++
			}
		}
		if n > maxEnabled {
			maxEnabled = n
		}
		if h.peek(h.sym("sp_active")) == 1 && h.peek(spY) < start {
			rose = true
		}
		if maxEnabled > 0 && en == 0 {
			cleared = true
			break
		}
	}
	if !rose {
		t.Error("sprite 0 never rose")
	}
	if maxEnabled < 2 {
		t.Errorf("at most %d sprites enabled at once, want >= 2", maxEnabled)
	}
	if !cleared {
		t.Error("burst never cleared itself")
	}
}

// TestBadTriggerIgnored: an out-of-range id is consumed but changes nothing.
func TestBadTriggerIgnored(t *testing.T) {
	h := newHarnessBlob(t, idleAndReactions(t, 0))
	h.call("setup")
	h.poke(mailbox, 9)
	h.call("pollMailbox")
	if got := h.peek(h.sym("curSeq")); got != 0 {
		t.Errorf("curSeq = %d after bad trigger, want 0 (ignored)", got)
	}
	if got := h.peek(mailbox); got != 0 {
		t.Errorf("mailbox = %d after bad trigger, want 0 (consumed)", got)
	}
}

// TestRealBlobSmoke: the actual frames.bin must decode and run — setup leaves
// us idle with lit cells on screen, and a trigger arms the sprite overlay.
func TestRealBlobSmoke(t *testing.T) {
	h := newHarness(t)
	h.call("setup")
	if got := h.peek(h.sym("curSeq")); got != 0 {
		t.Errorf("curSeq = %d after setup, want 0 (idle)", got)
	}
	lit := 0
	for idx := 0; idx < nCells; idx++ {
		if h.peek(screenBase+uint16(idx)) == 0xA0 {
			lit++
		}
	}
	if lit < 20 {
		t.Errorf("idle keyframe lit %d cells, want >= 20 (face not drawn)", lit)
	}
	h.poke(mailbox, 1)
	h.call("pollMailbox")
	if got := h.peek(0x07F8); got != 0x0D {
		t.Errorf("sprite 0 pointer = $%02X after heart, want $0D", got)
	}
}

// TestBlobRoundTrip: a pure-Go check of the blob header the asm relies on.
func TestBlobRoundTrip(t *testing.T) {
	g := makeGrid(map[int]byte{0: 1})
	blob, err := frames.Build([]frames.Seq{seqOf(0, g, g)})
	if err != nil {
		t.Fatal(err)
	}
	if blob[0] != 1 {
		t.Errorf("numSeq = %d, want 1", blob[0])
	}
	if blob[1] != 2 {
		t.Errorf("frameCount = %d, want 2", blob[1])
	}
	if blob[2] != 0 {
		t.Errorf("loopCount = %d, want 0 (forever)", blob[2])
	}
}
