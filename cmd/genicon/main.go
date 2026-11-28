package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/vector"

	"kameleo/internal/converter"
)

type pt struct{ x, y float64 }

func evalCubic(p0, p1, p2, p3 pt, t float64) pt {
	u := 1 - t
	tt := t * t
	uu := u * u
	uuu := uu * u
	ttt := tt * t
	return pt{
		x: uuu*p0.x + 3*uu*t*p1.x + 3*u*tt*p2.x + ttt*p3.x,
		y: uuu*p0.y + 3*uu*t*p1.y + 3*u*tt*p2.y + ttt*p3.y,
	}
}

func distToSegmentSq(p, a, b pt) float64 {
	vx, vy := b.x-a.x, b.y-a.y
	wx, wy := p.x-a.x, p.y-a.y
	l2 := vx*vx + vy*vy
	if l2 == 0 {
		return wx*wx + wy*wy
	}
	t := (wx*vx + wy*vy) / l2
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	dx := p.x - (a.x + t*vx)
	dy := p.y - (a.y + t*vy)
	return dx*dx + dy*dy
}

func lerpColor(c0, c1 color.NRGBA, t float64) color.NRGBA {
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return color.NRGBA{
		R: uint8(math.Round(float64(c0.R)*(1-t) + float64(c1.R)*t)),
		G: uint8(math.Round(float64(c0.G)*(1-t) + float64(c1.G)*t)),
		B: uint8(math.Round(float64(c0.B)*(1-t) + float64(c1.B)*t)),
		A: uint8(math.Round(float64(c0.A)*(1-t) + float64(c1.A)*t)),
	}
}

func blendOver(dst *image.RGBA, x, y int, src color.NRGBA, cov float64) {
	if cov <= 0 || src.A == 0 {
		return
	}
	if cov > 1 {
		cov = 1
	}
	sa := (float64(src.A) / 255.0) * cov
	off := dst.PixOffset(x, y)
	dr := float64(dst.Pix[off+0]) / 255.0
	dg := float64(dst.Pix[off+1]) / 255.0
	db := float64(dst.Pix[off+2]) / 255.0
	da := float64(dst.Pix[off+3]) / 255.0

	outA := sa + da*(1-sa)
	if outA <= 0 {
		return
	}
	sr := float64(src.R) / 255.0
	sg := float64(src.G) / 255.0
	sb := float64(src.B) / 255.0

	// Premultiplied RGBA storage in image.RGBA
	pr := sr*sa + dr*(1-sa)
	pg := sg*sa + dg*(1-sa)
	pb := sb*sa + db*(1-sa)

	dst.Pix[off+0] = uint8(math.Round(math.Min(1, pr) * 255))
	dst.Pix[off+1] = uint8(math.Round(math.Min(1, pg) * 255))
	dst.Pix[off+2] = uint8(math.Round(math.Min(1, pb) * 255))
	dst.Pix[off+3] = uint8(math.Round(math.Min(1, outA) * 255))
}

func roundedRectSDF(px, py, x0, y0, w, h, r float64) float64 {
	cx := x0 + w*0.5
	cy := y0 + h*0.5
	hx := w*0.5 - r
	hy := h*0.5 - r
	qx := math.Abs(px-cx) - hx
	qy := math.Abs(py-cy) - hy
	ox := math.Max(qx, 0)
	oy := math.Max(qy, 0)
	outside := math.Hypot(ox, oy)
	inside := math.Min(math.Max(qx, qy), 0)
	return outside + inside - r
}

func renderKameleoMaster(sz int) *image.RGBA {
	scale := float64(sz) / 128.0
	aa := 1.0 / scale
	canvas := image.NewRGBA(image.Rect(0, 0, sz, sz))

	bgStart := color.NRGBA{R: 0x10, G: 0xB9, B: 0x81, A: 0xFF} // #10B981
	bgEnd := color.NRGBA{R: 0x02, G: 0x84, B: 0xC7, A: 0xFF}   // #0284C7

	// 1. Rounded Rect <rect x="8" y="8" width="112" height="112" rx="28" fill="url(#kameleoBg)"/>
	for y := 0; y < sz; y++ {
		vy := (float64(y) + 0.5) / scale
		for x := 0; x < sz; x++ {
			vx := (float64(x) + 0.5) / scale
			d := roundedRectSDF(vx, vy, 8, 8, 112, 112, 28)
			cov := 0.5 - d/aa
			if cov > 0 {
				t := ((vx - 8) + (vy - 8)) / 224.0
				blendOver(canvas, x, y, lerpColor(bgStart, bgEnd, t), cov)
			}
		}
	}

	// 2. Chameleon spiral stroke:
	// M 88 46 C 78 30, 44 28, 32 54 C 22 76, 38 100, 62 98 C 78 96, 86 82, 76 70 C 68 60, 52 64, 52 76 C 52 83, 59 86, 64 82
	// stroke-width="11" stroke-linecap="round" stroke-linejoin="round" stroke="url(#accentGrad)"
	curves := [][4]pt{
		{{88, 46}, {78, 30}, {44, 28}, {32, 54}},
		{{32, 54}, {22, 76}, {38, 100}, {62, 98}},
		{{62, 98}, {78, 96}, {86, 82}, {76, 70}},
		{{76, 70}, {68, 60}, {52, 64}, {52, 76}},
		{{52, 76}, {52, 83}, {59, 86}, {64, 82}},
	}
	var poly []pt
	const stepsPerCurve = 96
	for ci, c := range curves {
		startStep := 0
		if ci > 0 {
			startStep = 1
		}
		for s := startStep; s <= stepsPerCurve; s++ {
			poly = append(poly, evalCubic(c[0], c[1], c[2], c[3], float64(s)/float64(stepsPerCurve)))
		}
	}

	acStart := color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF} // #FFFFFF
	acEnd := color.NRGBA{R: 0xE0, G: 0xF2, B: 0xFE, A: 0xFF}   // #E0F2FE
	halfStroke := 11.0 / 2.0

	for y := 0; y < sz; y++ {
		vy := (float64(y) + 0.5) / scale
		if vy < 20 || vy > 110 {
			continue
		}
		for x := 0; x < sz; x++ {
			vx := (float64(x) + 0.5) / scale
			if vx < 16 || vx > 102 {
				continue
			}
			minD2 := 1e18
			p := pt{vx, vy}
			for i := 0; i+1 < len(poly); i++ {
				d2 := distToSegmentSq(p, poly[i], poly[i+1])
				if d2 < minD2 {
					minD2 = d2
				}
			}
			d := math.Sqrt(minD2) - halfStroke
			cov := 0.5 - d/aa
			if cov > 0 {
				t := ((vx - 28) + (vy - 34)) / (60.0 + 64.0)
				blendOver(canvas, x, y, lerpColor(acStart, acEnd, t), cov)
			}
		}
	}

	// 3. Head path: M 76 42 L 104 48 C 108 49, 108 55, 103 57 L 84 62 C 76 64, 70 56, 72 48 Z fill="#FFFFFF"
	s := func(v float64) float32 { return float32(v * scale) }
	headRast := vector.NewRasterizer(sz, sz)
	headRast.MoveTo(s(76), s(42))
	headRast.LineTo(s(104), s(48))
	headRast.CubeTo(s(108), s(49), s(108), s(55), s(103), s(57))
	headRast.LineTo(s(84), s(62))
	headRast.CubeTo(s(76), s(64), s(70), s(56), s(72), s(48))
	headRast.ClosePath()
	headMask := image.NewAlpha(image.Rect(0, 0, sz, sz))
	headRast.Draw(headMask, headMask.Bounds(), image.Opaque, image.Point{})
	draw.DrawMask(canvas, canvas.Bounds(), &image.Uniform{C: color.White}, image.Point{}, headMask, image.Point{}, draw.Over)

	// 4. Eye circle: <circle cx="88" cy="50" r="4" fill="#0284C7"/>
	// 5. Eye highlight: <circle cx="89.5" cy="48.5" r="1.3" fill="#FFFFFF"/>
	drawCircle := func(cx, cy, r float64, col color.NRGBA) {
		for y := int((cy - r - 2) * scale); y <= int((cy+r+2)*scale); y++ {
			if y < 0 || y >= sz {
				continue
			}
			vy := (float64(y) + 0.5) / scale
			for x := int((cx - r - 2) * scale); x <= int((cx+r+2)*scale); x++ {
				if x < 0 || x >= sz {
					continue
				}
				vx := (float64(x) + 0.5) / scale
				d := math.Hypot(vx-cx, vy-cy) - r
				cov := 0.5 - d/aa
				if cov > 0 {
					blendOver(canvas, x, y, col, cov)
				}
			}
		}
	}
	drawCircle(88, 50, 4.0, bgEnd)
	drawCircle(89.5, 48.5, 1.3, color.NRGBA{255, 255, 255, 255})

	// 6. Mint accent triangle: <path d="M 96 68 L 106 68 L 101 76 Z" fill="#A7F3D0" opacity="0.9"/>
	triRast := vector.NewRasterizer(sz, sz)
	triRast.MoveTo(s(96), s(68))
	triRast.LineTo(s(106), s(68))
	triRast.LineTo(s(101), s(76))
	triRast.ClosePath()
	triMask := image.NewAlpha(image.Rect(0, 0, sz, sz))
	triRast.Draw(triMask, triMask.Bounds(), image.Opaque, image.Point{})
	mint := color.RGBA{
		R: uint8(math.Round(float64(0xA7) * 0.9)),
		G: uint8(math.Round(float64(0xF3) * 0.9)),
		B: uint8(math.Round(float64(0xD0) * 0.9)),
		A: uint8(math.Round(255.0 * 0.9)),
	}
	draw.DrawMask(canvas, canvas.Bounds(), &image.Uniform{C: mint}, image.Point{}, triMask, image.Point{}, draw.Over)

	return canvas
}

func main() {
	svgPath := filepath.Join("assets", "kameleo.svg")
	if _, err := os.Stat(svgPath); err != nil {
		panic(fmt.Errorf("missing %s: %w", svgPath, err))
	}

	pngOut := filepath.Join("assets", "kameleo.png")
	icoOut := filepath.Join("assets", "kameleo.ico")

	hiRes := renderKameleoMaster(1024)

	img256 := image.NewRGBA(image.Rect(0, 0, 256, 256))
	xdraw.CatmullRom.Scale(img256, img256.Bounds(), hiRes, hiRes.Bounds(), draw.Src, nil)

	pf, err := os.Create(pngOut)
	if err != nil {
		panic(err)
	}
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(pf, img256); err != nil {
		_ = pf.Close()
		panic(err)
	}
	_ = pf.Close()

	icf, err := os.Create(icoOut)
	if err != nil {
		panic(err)
	}
	if err := converter.EncodeMultiICO(icf, hiRes, converter.StandardIconSizes); err != nil {
		_ = icf.Close()
		panic(err)
	}
	_ = icf.Close()

	fmt.Printf("Generated %s and %s with high-precision SDF/vector rasterization.\n", pngOut, icoOut)
}
