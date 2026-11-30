// Command icongen draws the AppVault mark without any external dependencies
// and writes the icon set used by the window, the shortcut and the release
// archive.
//
//	go run ./tools/icongen
//
// The mark is a rounded square in the product gradient with a vault dial:
// a ring, four ticks and a keyhole. Everything is drawn from signed
// distances at 6x and box-filtered down, so the 16px variant still reads.
package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"os"
	"path/filepath"
	"strconv"
)

const ss = 6 // supersampling factor

var (
	cTop = [3]float64{0x7d, 0x9c, 0xff}
	cBot = [3]float64{0x33, 0x4c, 0xe0}
)

func main() {
	outDir := "assets"
	if len(os.Args) > 1 {
		outDir = os.Args[1]
	}
	guiDir := filepath.Join("internal", "gui", "assets")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(guiDir, 0o755); err != nil {
		log.Fatal(err)
	}

	sizes := []int{16, 20, 24, 32, 40, 48, 64, 128, 256}
	var pngs [][]byte
	for _, s := range sizes {
		var buf bytes.Buffer
		if err := png.Encode(&buf, render(s)); err != nil {
			log.Fatal(err)
		}
		pngs = append(pngs, buf.Bytes())
		if os.Getenv("ICONGEN_DUMP") != "" {
			write(filepath.Join(os.Getenv("ICONGEN_DUMP"), "icon-"+strconv.Itoa(s)+".png"), buf.Bytes())
		}
		if s == 256 {
			write(filepath.Join(outDir, "icon-256.png"), buf.Bytes())
			write(filepath.Join(guiDir, "icon-256.png"), buf.Bytes())
		}
	}
	ico := encodeICO(sizes, pngs)
	write(filepath.Join(outDir, "icon.ico"), ico)
	write(filepath.Join(guiDir, "favicon.ico"), ico)
	write(filepath.Join(outDir, "icon.svg"), []byte(svg))
	log.Printf("wrote icon set: %d sizes, %d bytes of .ico", len(sizes), len(ico))
}

func write(path string, data []byte) {
	if err := os.WriteFile(path, data, 0o644); err != nil {
		log.Fatal(err)
	}
}

// ── drawing ─────────────────────────────────────────────────────────────

func render(size int) image.Image {
	w := size * ss
	buf := make([]float64, w*w*3) // linear-ish accumulation buffer, 0..255

	// Background: diagonal gradient inside a rounded square.
	radius := float64(w) * 0.225
	for y := 0; y < w; y++ {
		for x := 0; x < w; x++ {
			fx, fy := (float64(x)+0.5)/float64(w), (float64(y)+0.5)/float64(w)
			inside := roundRectSDF(fx, fy, 0, 0, 1, 1, radius/float64(w))
			if inside > 0 {
				continue
			}
			t := clamp((fx*0.55 + fy*0.75), 0, 1)
			// A soft highlight towards the top-left keeps it from looking flat.
			glow := math.Max(0, 1-(math.Hypot(fx-0.18, fy-0.08)+0.0)/0.95) * 0.22
			c := [3]float64{
				lerp(cTop[0], cBot[0], t) + glow*60,
				lerp(cTop[1], cBot[1], t) + glow*60,
				lerp(cTop[2], cBot[2], t) + glow*60,
			}
			i := (y*w + x) * 3
			buf[i], buf[i+1], buf[i+2] = clamp(c[0], 0, 255), clamp(c[1], 0, 255), clamp(c[2], 0, 255)
		}
	}

	paint := func(x, y int, a float64) {
		if a <= 0 {
			return
		}
		i := (y*w + x) * 3
		if a > 1 {
			a = 1
		}
		for k := 0; k < 3; k++ {
			buf[i+k] = buf[i+k]*(1-a) + 255*a
		}
	}

	cx, cy := 0.5, 0.5
	// Dial ring.
	ringOuter, ringInner := 0.312, 0.244
	// Keyhole.
	headR, headY := 0.099, 0.437
	stemApex, stemBase, stemHalf := 0.492, 0.676, 0.058

	for y := 0; y < w; y++ {
		for x := 0; x < w; x++ {
			fx, fy := (float64(x)+0.5)/float64(w), (float64(y)+0.5)/float64(w)
			dx, dy := fx-cx, fy-cy
			d := math.Hypot(dx, dy)

			// ring: 1px soft edge so the downsample stays clean
			edge := 0.7 / float64(w)
			if d <= ringOuter && d >= ringInner {
				a := 1.0
				if d > ringOuter-edge {
					a = (ringOuter - d) / edge
				}
				if d < ringInner+edge {
					a = math.Min(a, (d-ringInner)/edge)
				}
				paint(x, y, a)
				continue
			}

			// keyhole head
			if dh := math.Hypot(fx-cx, fy-headY); dh <= headR {
				paint(x, y, 1)
				continue
			}
			// keyhole stem: trapezoid, half width grows from 0.02 to stemHalf
			if fy >= stemApex && fy <= stemBase {
				t := (fy - stemApex) / (stemBase - stemApex)
				half := 0.018 + t*stemHalf
				if math.Abs(fx-cx) <= half {
					paint(x, y, 1)
				}
			}
		}
	}

	return downsample(buf, w, size)
}

func downsample(buf []float64, w, size int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	n := ss * ss
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var r, g, b float64
			for yy := 0; yy < ss; yy++ {
				for xx := 0; xx < ss; xx++ {
					i := ((y*ss+yy)*w + (x*ss + xx)) * 3
					r += buf[i]
					g += buf[i+1]
					b += buf[i+2]
				}
			}
			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8(clamp(r/float64(n), 0, 255)),
				G: uint8(clamp(g/float64(n), 0, 255)),
				B: uint8(clamp(b/float64(n), 0, 255)),
				A: 255,
			})
		}
	}
	return img
}

// roundRectSDF returns <0 inside, >0 outside, in the same units as x/y.
func roundRectSDF(px, py, x0, y0, x1, y1, r float64) float64 {
	cx, cy := (x0+x1)/2, (y0+y1)/2
	hw, hh := (x1-x0)/2-r, (y1-y0)/2-r
	qx := math.Abs(px-cx) - hw
	qy := math.Abs(py-cy) - hh
	return math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - r
}

func angleDelta(a, b float64) float64 {
	d := math.Mod(a-b+math.Pi, 2*math.Pi)
	if d < 0 {
		d += 2 * math.Pi
	}
	return d - math.Pi
}

func lerp(a, b, t float64) float64 { return a + (b-a)*t }

func clamp(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }

// ── ICO container ───────────────────────────────────────────────────────

// encodeICO writes a PNG-compressed icon directory, which Windows has
// supported since Vista and every current shell reads without trouble.
func encodeICO(sizes []int, pngs [][]byte) []byte {
	var head [6]byte
	binary.LittleEndian.PutUint16(head[2:], 1)                  // type: icon
	binary.LittleEndian.PutUint16(head[4:], uint16(len(sizes))) // count

	var entries, body bytes.Buffer
	offset := 6 + 16*len(sizes)
	for i, s := range sizes {
		dim := byte(s)
		if s >= 256 {
			dim = 0
		}
		var e [16]byte
		e[0] = dim                                                 // width
		e[1] = dim                                                 // height
		e[2] = 0                                                   // palette
		e[3] = 0                                                   // reserved
		binary.LittleEndian.PutUint16(e[4:], 1)                    // planes
		binary.LittleEndian.PutUint16(e[6:], 32)                   // bpp
		binary.LittleEndian.PutUint32(e[8:], uint32(len(pngs[i]))) // size
		binary.LittleEndian.PutUint32(e[12:], uint32(offset))      // offset
		entries.Write(e[:])
		offset += len(pngs[i])
		body.Write(pngs[i])
	}
	var out bytes.Buffer
	out.Write(head[:])
	out.Write(entries.Bytes())
	out.Write(body.Bytes())
	return out.Bytes()
}

const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 256 256" width="256" height="256">
  <defs>
    <linearGradient id="g" x1="0" y1="0" x2="1" y2="1">
      <stop offset="0" stop-color="#7d9cff"/>
      <stop offset="1" stop-color="#334ce0"/>
    </linearGradient>
  </defs>
  <rect x="0" y="0" width="256" height="256" rx="58" fill="url(#g)"/>
  <circle cx="128" cy="129" r="65" fill="none" stroke="#fff" stroke-width="17"/>
  <circle cx="128" cy="112" r="26.6" fill="#fff"/>
  <path d="M123.4 127h9.2l14 49.2h-37.2z" fill="#fff"/>
  <g stroke="#fff" stroke-width="8" stroke-linecap="round" opacity=".85">
    <path d="M169 84l13-13"/><path d="M87 84l-13-13"/>
    <path d="M169 174l13 13"/><path d="M87 174l-13 13"/>
  </g>
</svg>
`
