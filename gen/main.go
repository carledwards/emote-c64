// Command gen converts the GIFs in assets/ into the two blobs reactions.s
// pulls in via .incbin: frames.bin (the PETSCII background sequences) and
// sprites.bin (the reaction-icon sprite bitmaps).
//
// Sequence layout in frames.bin (index = how the player addresses it):
//
//	0           idle_default     the home animation (most time spent here)
//	1 heart     2 clap  3 celebrate    reactions (mailbox ids 1..3)
//	4..         idle variants    blink/cry/gaze/... folded in at random
//
// Reaction slots glob assets/<name>*.gif; idle variants are every
// assets/idle_*.gif except idle_default. Reactions play reactionLoops times
// then return to idle; idle variants play once; idle_default's repetition is
// driven by the player (a random run before it folds in a variant).
//
//	go run ./gen -o frames.bin -sprites sprites.bin
//	go run ./gen -print idle_default
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/carledwards/emote-c64/frames"
	"github.com/carledwards/emote-c64/petscii"
	"github.com/carledwards/emote-c64/sprites"
)

const (
	reactionLoops = 2 // background-track loops per reaction before idle
	variantLoops  = 1 // an idle variant plays once, then back to idle_default
)

// Per-category frame budgets: idle_default and the reactions are on screen the
// most, so they get more frames; the variants flash by briefly, so they get
// few. (Total blob must fit in C64 RAM.) Overridable via flags for tuning.
var (
	// With the small 24x15 render area each frame is cheap, so we can keep the
	// reactions at full frame rate (75) and idle_default whole (32). Variants
	// are capped a little. maxVariants stays at 4 so the blob fits below the
	// BASIC ROM ($A000) with no banking tricks.
	defaultFrames  = 80
	reactionFrames = 80
	variantFrames  = 80 // budgets above every clip's length -> no frames dropped
	maxVariants    = 5
)

type slot struct {
	name      string
	path      string // "" -> use a built-in placeholder (reactions only)
	loopCount byte
	maxFrames int
	palette   []byte // reactions get warm (red); idle/variants stay blue-white
}

// slotPlan returns the fixed sequence order: idle_default, the three
// reactions, then the discovered idle variants.
func slotPlan() []slot {
	warm := petscii.GlowWarmPalette
	cool := petscii.GlowPalette
	plan := []slot{
		{"idle_default", "assets/idle_default.gif", 1, defaultFrames, cool},
		{"heart", firstGlob("assets/heart*.gif"), reactionLoops, reactionFrames, warm},
		{"clap", firstGlob("assets/clap*.gif"), reactionLoops, reactionFrames, warm},
		{"celebrate", firstGlob("assets/celebrate*.gif"), reactionLoops, reactionFrames, warm},
	}
	vs := idleVariants()
	if maxVariants > 0 && len(vs) > maxVariants {
		vs = vs[:maxVariants]
	}
	for _, p := range vs {
		name := filepath.Base(p)
		name = name[:len(name)-len(filepath.Ext(name))]
		plan = append(plan, slot{name, p, variantLoops, variantFrames, cool})
	}
	return plan
}

// idleVariants is every assets/idle_*.gif except idle_default, sorted.
func idleVariants() []string {
	all, _ := filepath.Glob("assets/idle_*.gif")
	var out []string
	for _, p := range all {
		if filepath.Base(p) != "idle_default.gif" {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

func firstGlob(pat string) string {
	m, _ := filepath.Glob(pat)
	if len(m) > 0 {
		return m[0]
	}
	return ""
}

var loadOpts petscii.Opts

func main() {
	out := flag.String("o", "frames.bin", "frame blob output file")
	sprOut := flag.String("sprites", "sprites.bin", "sprite-bitmap output file")
	print := flag.String("print", "", "render a sequence by name as ASCII and exit")
	flag.IntVar(&loadOpts.BlackCut, "blackcut", 120, "dark cutoff -> background (higher = smaller blob)")
	flag.IntVar(&defaultFrames, "df", defaultFrames, "idle_default frame budget")
	flag.IntVar(&reactionFrames, "rf", reactionFrames, "reaction frame budget")
	flag.IntVar(&variantFrames, "vf", variantFrames, "idle-variant frame budget")
	flag.IntVar(&maxVariants, "maxvariants", maxVariants, "cap idle variants folded in")
	flag.IntVar(&loadOpts.Width, "rw", 28, "render width in cells, centered (0 = full 40)")
	flag.IntVar(&loadOpts.Height, "rh", 18, "render height in cells, centered (0 = full 25)")
	flag.Parse()
	// Palette is chosen per slot (see slotPlan); BlackCut/MaxFrames/size are
	// the shared knobs.

	plan := slotPlan()

	if *print != "" {
		printSeq(plan, *print)
		return
	}

	seqs := make([]frames.Seq, len(plan))
	for i, s := range plan {
		if s.path == "" {
			ph := placeholder(s.name)
			seqs[i] = frames.Seq{Frames: ph.frames, Jiffies: jiffies(ph), LoopCount: s.loopCount}
			fmt.Fprintf(os.Stderr, "%2d %-14s (no gif) -> placeholder %d frames\n", i, s.name, len(ph.frames))
			continue
		}
		seq := mustLoad(s.path, s.maxFrames, s.palette)
		seqs[i] = frames.Seq{Frames: seq.Frames, Jiffies: seq.Jiffies, LoopCount: s.loopCount}
		fmt.Fprintf(os.Stderr, "%2d %-14s %-28s %d frames\n", i, s.name, s.path, len(seq.Frames))
	}

	blob, err := frames.Build(seqs)
	if err != nil {
		fail(err)
	}
	if err := os.WriteFile(*out, blob, 0o644); err != nil {
		fail(err)
	}
	fmt.Fprintf(os.Stderr, "%s: %d bytes, %d sequences (%d variants)\n",
		*out, len(blob), len(seqs), len(seqs)-4)

	if err := os.WriteFile(*sprOut, sprites.Build(), 0o644); err != nil {
		fail(err)
	}
	fmt.Fprintf(os.Stderr, "%s: %d bytes\n", *sprOut, len(sprites.Build()))
}

func printSeq(plan []slot, name string) {
	var grids []petscii.Grid
	for _, s := range plan {
		if s.name != name {
			continue
		}
		if s.path == "" {
			grids = placeholder(name).frames
		} else {
			grids = mustLoad(s.path, s.maxFrames, s.palette).Frames
		}
	}
	if grids == nil {
		fail(fmt.Errorf("unknown sequence %q", name))
	}
	n := len(grids)
	if n > 8 {
		n = 8
	}
	for fi := 0; fi < n; fi++ {
		fmt.Printf("--- %s frame %d ---\n", name, fi)
		g := grids[fi]
		for row := 0; row < petscii.Rows; row++ {
			line := make([]byte, petscii.Cols)
			for col := 0; col < petscii.Cols; col++ {
				c := g[row*petscii.Cols+col]
				if c == 0 {
					line[col] = '.'
				} else {
					line[col] = "0123456789abcdef"[c]
				}
			}
			fmt.Println(string(line))
		}
	}
}

func mustLoad(path string, maxFrames int, palette []byte) *petscii.Sequence {
	opts := loadOpts
	opts.MaxFrames = maxFrames
	opts.Palette = palette
	s, err := petscii.LoadOpts(path, opts)
	if err != nil {
		fail(err)
	}
	return s
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
