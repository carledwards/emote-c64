package main

import "github.com/carledwards/emote-c64/petscii"

// Procedural placeholder animations, used when a reaction GIF is absent so a
// trigger still shows something recognizable. Drop a real assets/<name>.gif in
// to replace one. Each is a short one-shot that returns to idle.

// colorKey maps an art character to a C64 color index ('.'/' ' = background).
var colorKey = map[byte]byte{
	'R': 2, 'r': 10, 'W': 1, 'Y': 7, 'C': 3,
	'G': 5, 'B': 14, 'P': 4, 'O': 8, 'L': 13,
}

// monoGrid stamps a '#'-art block (single color) at (top,left) on a blank grid.
func monoGrid(top, left int, col byte, rows []string) petscii.Grid {
	g := make(petscii.Grid, petscii.Cols*petscii.Rows)
	for r, line := range rows {
		for c := 0; c < len(line); c++ {
			if line[c] == '#' {
				stamp(g, top+r, left+c, col)
			}
		}
	}
	return g
}

// colorGrid stamps a multi-color art block where each character is a colorKey.
func colorGrid(top, left int, rows []string) petscii.Grid {
	g := make(petscii.Grid, petscii.Cols*petscii.Rows)
	for r, line := range rows {
		for c := 0; c < len(line); c++ {
			if col, ok := colorKey[line[c]]; ok {
				stamp(g, top+r, left+c, col)
			}
		}
	}
	return g
}

func stamp(g petscii.Grid, row, col int, c byte) {
	if row < 0 || row >= petscii.Rows || col < 0 || col >= petscii.Cols {
		return
	}
	g[row*petscii.Cols+col] = c
}

// a plump heart, 20 wide x 14 tall
var heartArt = []string{
	"..####......####....",
	".######....######...",
	"########..########..",
	"####################",
	"####################",
	"####################",
	".##################.",
	"..################..",
	"...##############...",
	"....############....",
	".....##########.....",
	"......########......",
	".......######.......",
	"........####........",
}

// heart placeholder: a red beat (red <-> light red), centered.
func heartSeq() seqData {
	var frames []petscii.Grid
	for i := 0; i < 6; i++ {
		col := byte(2) // red
		if i%2 == 1 {
			col = 10 // light red — the "beat"
		}
		frames = append(frames, monoGrid(5, 10, col, heartArt))
	}
	return seqData{frames, 10}
}

// two yellow hands; frame A apart, frame B together with sparks.
var handsApart = []string{
	".##.##.##.............##.##.##.",
	".##.##.##.............##.##.##.",
	".##########.........##########.",
	".##########.........##########.",
	".##########.........##########.",
	"..########...........########..",
	"...######.............######...",
}
var handsTogether = []string{
	"......W.....##.##.##.....W.....",
	"...........##.##.##...........",
	".W........##########........W.",
	"..........##########..........",
	".........###########.........",
	"..........#########.W.........",
	"...........#######...........",
}

func clapSeq() seqData {
	a := monoGrid(9, 5, 7, handsApart)     // yellow
	b := monoGrid(9, 5, 7, handsTogether)  // yellow + white sparks via colorKey? mono so '#'->yellow, W ignored
	// add the sparks (W) in frame b as white
	for _, p := range []struct{ r, c int }{{9, 11}, {11, 6}, {14, 25}} {
		stamp(b, p.r, p.c, 1)
	}
	return seqData{[]petscii.Grid{a, b, a, b, a, b}, 9}
}

// a scatter of multi-color stars that twinkle (colors shift between frames).
func star(g petscii.Grid, top, left int, c byte) {
	stamp(g, top, left+1, c)
	stamp(g, top+1, left, c)
	stamp(g, top+1, left+1, c)
	stamp(g, top+1, left+2, c)
	stamp(g, top+2, left+1, c)
}

var starSpots = []struct{ r, c int }{
	{4, 6}, {3, 18}, {5, 30}, {10, 10}, {9, 24}, {12, 33},
	{15, 8}, {17, 20}, {14, 16}, {11, 4}, {7, 14}, {16, 28},
}
var starPalettes = [][]byte{
	{3, 7, 2, 5, 14, 8},  // cyan/yellow/red/green/lblue/orange
	{1, 5, 7, 14, 2, 13}, // shifted
	{7, 2, 14, 8, 5, 3},
}

func celebrateSeq() seqData {
	var frames []petscii.Grid
	for f := 0; f < 6; f++ {
		g := make(petscii.Grid, petscii.Cols*petscii.Rows)
		pal := starPalettes[f%len(starPalettes)]
		for i, s := range starSpots {
			star(g, s.r, s.c, pal[i%len(pal)])
		}
		frames = append(frames, g)
	}
	return seqData{frames, 8}
}

type seqData struct {
	frames []petscii.Grid
	delay  byte
}

// jiffies expands a placeholder's single delay to one entry per frame.
func jiffies(ph seqData) []byte {
	out := make([]byte, len(ph.frames))
	for i := range out {
		out[i] = ph.delay
	}
	return out
}

// placeholder returns a one-shot sequence for a reaction slot name.
func placeholder(name string) seqData {
	switch name {
	case "heart":
		return heartSeq()
	case "clap":
		return clapSeq()
	case "celebrate":
		return celebrateSeq()
	}
	// fallback: a single blank frame
	return seqData{[]petscii.Grid{make(petscii.Grid, petscii.Cols*petscii.Rows)}, 30}
}
