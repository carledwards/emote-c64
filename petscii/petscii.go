// Package petscii converts animated GIFs into Commodore 64 text-mode
// ("PETSCII") frames: a 40x25 grid of color cells, each cell a single C64
// color drawn as a reversed-space block. The whole image is rendered by
// writing screen codes ($20 = black background, $A0 = solid foreground) and
// color RAM — no sprites, no bitmap mode. A glowing face like the idle GIF
// reduces to bright cells on a black field, which is cheap to store and fast
// to draw.
package petscii

import (
	"image"
	"image/color"
	"image/gif"
	"os"
)

const (
	Cols = 40
	Rows = 25
)

// Opts tunes the conversion. The defaults (Default) are a good starting point;
// gen raises BlackCut and caps MaxFrames to fit everything in the C64's RAM.
type Opts struct {
	// BlackCut: cells dimmer than this (max channel) collapse to background.
	// Higher = more of the noisy dark video stays pure black, so frame deltas
	// (and the blob) shrink.
	BlackCut int
	// MaxFrames: if > 0, evenly subsample down to this many frames (delays are
	// merged so total runtime is preserved).
	MaxFrames int
	// Palette: if non-empty, quantize only to these C64 color indices.
	// Restricting the glow to a few colors makes adjacent frames pick the same
	// index, which shrinks deltas (and the blob) a lot.
	Palette []byte
	// Width, Height: draw the image into this many cells, centered on the
	// 40x25 screen (the rest stays black). Shrinking the face means fewer
	// cells change per frame, so deltas — and the per-frame render cost —
	// shrink with the area. 0 means full screen.
	Width, Height int
	// Grayscale: map each cell by luminance instead of hue (for a mono/OLED
	// display). Pair with Palette = GrayPalette.
	Grayscale bool
}

// Default conversion options.
var Default = Opts{BlackCut: 64, MaxFrames: 0}

// GlowPalette is tuned for the blue-white glowing face: black, white, the
// blue/light-blue/cyan halo, and a dim grey fringe. No warm colors — the idle
// face has none, and a light-red bucket would catch its neutral-grey edge
// pixels (whose luminance matches light red) and tint them brown.
var GlowPalette = []byte{0, 1, 14, 6, 3, 11}

// GlowWarmPalette adds light red for the reaction clips (the heart's warm
// accents). Used only for sequences that actually contain red, so idle's grey
// edges aren't mis-mapped to it.
var GlowWarmPalette = []byte{0, 1, 14, 6, 3, 11, 10}

// GrayPalette is the C64's black->white grey ramp, for a mono/OLED display:
// black, dark grey ($0B), grey ($0C), light grey ($0F), white. Use with
// Opts.Grayscale.
var GrayPalette = []byte{0, 11, 12, 15, 1}

// Pal is the Pepto VIC-II palette, index 0..15.
var Pal = [16][3]int{
	{0, 0, 0}, {255, 255, 255}, {104, 55, 43}, {112, 164, 178},
	{111, 61, 134}, {88, 141, 67}, {53, 40, 121}, {184, 199, 111},
	{111, 79, 37}, {67, 57, 0}, {154, 103, 89}, {68, 68, 68},
	{108, 108, 108}, {154, 210, 132}, {108, 94, 181}, {149, 149, 149},
}

// Nearest maps an RGB triple to the closest C64 color index. Inputs dimmer
// than cut snap to 0 (black/background). If allowed is non-empty, only those
// color indices are considered.
func Nearest(r, g, b, cut int, allowed []byte) byte {
	if r < cut && g < cut && b < cut {
		return 0
	}
	best, bd := 0, 1<<62
	consider := func(i int) {
		p := Pal[i]
		dr, dg, db := r-p[0], g-p[1], b-p[2]
		if d := dr*dr + dg*dg + db*db; d < bd {
			bd, best = d, i
		}
	}
	if len(allowed) == 0 {
		for i := range Pal {
			consider(i)
		}
	} else {
		for _, i := range allowed {
			consider(int(i))
		}
	}
	return byte(best)
}

// Grid is one frame: Cols*Rows color indices, row-major. 0 = background.
type Grid []byte

// At returns the color index at (col,row).
func (g Grid) At(col, row int) byte { return g[row*Cols+col] }

// Sequence is a converted GIF: one Grid per frame plus a per-frame display
// time in jiffies (1/60 s).
type Sequence struct {
	Frames  []Grid
	Jiffies []byte
}

// Load decodes a GIF with the default options.
func Load(path string) (*Sequence, error) { return LoadOpts(path, Default) }

// LoadOpts decodes a GIF and downsamples every (composited) frame to a 40x25
// color grid, applying opts. GIF frames may be partial/delta-coded, so we
// paint each onto a running canvas before sampling.
func LoadOpts(path string, opts Opts) (*Sequence, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	g, err := gif.DecodeAll(f)
	if err != nil {
		return nil, err
	}
	cut := opts.BlackCut
	if cut == 0 {
		cut = Default.BlackCut
	}
	w, h := opts.Width, opts.Height
	if w <= 0 || w > Cols {
		w = Cols
	}
	if h <= 0 || h > Rows {
		h = Rows
	}

	keep := chooseFrames(len(g.Image), opts.MaxFrames)
	b := g.Image[0].Bounds()
	canvas := image.NewRGBA(b)
	seq := &Sequence{}
	pendingDelay := 0
	for i, fr := range g.Image {
		// composite this frame's pixels onto the canvas
		fb := fr.Bounds()
		for y := fb.Min.Y; y < fb.Max.Y; y++ {
			for x := fb.Min.X; x < fb.Max.X; x++ {
				canvas.Set(x, y, fr.At(x, y))
			}
		}
		pendingDelay += g.Delay[i]
		if !keep[i] {
			continue // dropped frame: its delay rolls into the next kept one
		}
		seq.Frames = append(seq.Frames, sample(canvas, b, cut, opts.Palette, w, h, opts.Grayscale))

		j := pendingDelay * 6 / 10 // centiseconds -> jiffies (60 Hz)
		pendingDelay = 0
		if j < 1 {
			j = 1
		}
		if j > 255 {
			j = 255
		}
		seq.Jiffies = append(seq.Jiffies, byte(j))
	}
	return seq, nil
}

// chooseFrames marks which of n frames to keep, evenly spaced, at most max
// (max <= 0 keeps all).
func chooseFrames(n, max int) []bool {
	keep := make([]bool, n)
	if max <= 0 || n <= max {
		for i := range keep {
			keep[i] = true
		}
		return keep
	}
	for k := 0; k < max; k++ {
		keep[k*n/max] = true
	}
	return keep
}

// sample maps the source image into a w*h block of cells centered on the
// 40x25 screen (cells outside it stay background), averaging each cell's source
// pixels and quantizing to a C64 color.
func sample(img *image.RGBA, b image.Rectangle, cut int, pal []byte, w, h int, gray bool) Grid {
	out := make(Grid, Cols*Rows)
	ox, oy := (Cols-w)/2, (Rows-h)/2
	for fy := 0; fy < h; fy++ {
		for fx := 0; fx < w; fx++ {
			x0 := b.Min.X + fx*b.Dx()/w
			x1 := b.Min.X + (fx+1)*b.Dx()/w
			y0 := b.Min.Y + fy*b.Dy()/h
			y1 := b.Min.Y + (fy+1)*b.Dy()/h
			var sr, sg, sb, n int
			for y := y0; y < y1; y++ {
				for x := x0; x < x1; x++ {
					c := color.RGBAModel.Convert(img.At(x, y)).(color.RGBA)
					sr += int(c.R)
					sg += int(c.G)
					sb += int(c.B)
					n++
				}
			}
			if n == 0 {
				n = 1
			}
			r, gg, bl := sr/n, sg/n, sb/n
			if gray {
				// perceived luminance; grays are on the R=G=B diagonal, so
				// Nearest then snaps to the closest step of the grey ramp.
				l := (r*30 + gg*59 + bl*11) / 100
				r, gg, bl = l, l, l
			}
			out[(oy+fy)*Cols+(ox+fx)] = Nearest(r, gg, bl, cut, pal)
		}
	}
	return out
}
