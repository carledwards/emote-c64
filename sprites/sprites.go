// Package sprites builds the C64 hardware-sprite bitmaps for the reaction
// icons (heart, clap, celebrate) that float up over the PETSCII background
// when a reaction fires. Each icon is a 24x21 single-color (hi-res) sprite
// drawn here as ASCII art, packed into a 64-byte sprite block (63 bytes
// used). Output is len(Icons)*64 bytes, .incbin'd into reactions.s and copied
// into VIC-visible RAM.
//
// Edit the art to restyle an icon — '#' is a lit pixel. Each row must be
// exactly 24 chars and each icon exactly 21 rows.
package sprites

// Icons is the build order; sprite block N holds icon N, and the reaction id
// (1=heart, 2=clap, 3=celebrate) selects block id-1.
var Icons = []string{"heart", "clap", "celebrate"}

var art = map[string][]string{
	// A plump, symmetric heart.
	"heart": {
		"........................",
		"...####......####.......",
		"..######....######......",
		".########..########.....",
		".##################.....",
		".##################.....",
		".##################.....",
		".##################.....",
		".##################.....",
		"..################......",
		"..################......",
		"...##############.......",
		"....############........",
		".....##########.........",
		"......########..........",
		".......######...........",
		"........####............",
		".........##.............",
		"........................",
		"........................",
		"........................",
	},
	// Two hands (finger-bars over a palm) facing each other, sparks above.
	"clap": {
		"........................",
		"........................",
		"........................",
		"..#.#.#.#....#.#.#.#....",
		"..#.#.#.#....#.#.#.#....",
		"..#.#.#.#....#.#.#.#....",
		"..#.#.#.#....#.#.#.#....",
		"..########..########....",
		"..########..########....",
		"..########..########....",
		"..########..########....",
		"..########..########....",
		"..########..########....",
		"..########..########....",
		"...######....######.....",
		"....####......####......",
		"........................",
		"........................",
		"........................",
		"........................",
		"........................",
	},
	// An eight-point sparkle / starburst.
	"celebrate": {
		"...........##...........",
		"...........##...........",
		".....#.....##.....#.....",
		"......#....##....#......",
		".......#...##...#.......",
		"........#..##..#........",
		".#.......#####.......#..",
		"..##.....#####.....##...",
		"...###...#####...###....",
		"#####################...",
		"#####################...",
		"...###...#####...###....",
		"..##.....#####.....##...",
		".#.......#####.......#..",
		"........#..##..#........",
		".......#...##...#.......",
		"......#....##....#......",
		".....#.....##.....#.....",
		"...........##...........",
		"...........##...........",
		"........................",
	},
}

// Build returns len(Icons)*64 bytes: each icon's 21 rows packed 3 bytes per
// row (MSB = leftmost pixel) at the top of a 64-byte sprite block.
func Build() []byte {
	out := make([]byte, len(Icons)*64)
	for i, name := range Icons {
		rows := art[name]
		if len(rows) != 21 {
			panic(name + ": need 21 rows")
		}
		base := i * 64
		for r := 0; r < 21; r++ {
			row := rows[r]
			if len(row) != 24 {
				panic(name + ": every row must be 24 columns")
			}
			for c := 0; c < 24; c++ {
				if row[c] == '#' {
					out[base+r*3+c/8] |= 1 << (7 - uint(c%8))
				}
			}
		}
	}
	return out
}
