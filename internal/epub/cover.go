package epub

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gomedium"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/webp"
)

const (
	coverWidth, coverHeight = 1600, 2400
	coverMargin             = 160
)

var (
	paper = color.RGBA{244, 241, 234, 255}
	ink   = color.RGBA{33, 35, 40, 255}
	faint = color.RGBA{108, 110, 116, 255}
	rule  = color.RGBA{47, 111, 124, 255}
)

// portable turns a cover into one every reading app shows: Apple asks for JPEG or PNG, and
// WebP is not safe yet. A picture that cannot be decoded is left as it is.
func portable(data []byte, ext string) ([]byte, string, error) {
	if ext != "webp" {
		return data, ext, nil
	}
	img, err := webp.Decode(bytes.NewReader(data))
	if err != nil {
		return data, ext, nil
	}
	flat := image.NewRGBA(img.Bounds())
	draw.Draw(flat, flat.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(flat, flat.Bounds(), img, img.Bounds().Min, draw.Over)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, flat, &jpeg.Options{Quality: 92}); err != nil {
		return nil, "", err
	}
	return out.Bytes(), "jpg", nil
}

// drawable reports whether the font has every character of s.
func drawable(f *sfnt.Font, s string) bool {
	var buf sfnt.Buffer
	for _, r := range s {
		if i, err := f.GlyphIndex(&buf, r); err != nil || i == 0 {
			return false
		}
	}
	return true
}

func wrap(face font.Face, s string, width int) (lines []string, fits bool) {
	line := ""
	for _, word := range strings.Fields(s) {
		joined := strings.TrimSpace(line + " " + word)
		if line != "" && font.MeasureString(face, joined).Ceil() > width {
			lines, joined = append(lines, line), word
		}
		line = joined
	}
	if line != "" {
		lines = append(lines, line)
	}
	for _, l := range lines {
		if font.MeasureString(face, l).Ceil() > width {
			return lines, false
		}
	}
	return lines, true
}

// write centres text from the line at y, shrinking it until it fits, and returns where it ended.
func write(img draw.Image, data []byte, s string, size float64, maxLines, y int, c color.Color) (int, error) {
	f, err := opentype.Parse(data)
	if err != nil {
		return y, err
	}
	if s == "" || !drawable(f, strings.Join(strings.Fields(s), "")) {
		return y, nil // a script these fonts lack: better blank than boxes
	}
	for {
		face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingNone})
		if err != nil {
			return y, err
		}
		lines, fits := wrap(face, s, coverWidth-2*coverMargin)
		if (!fits || len(lines) > maxLines) && size > 24 {
			size *= 0.9
			continue
		}
		step := int(size * 1.28)
		for _, line := range lines[:min(len(lines), maxLines)] {
			x := (coverWidth - font.MeasureString(face, line).Ceil()) / 2
			d := font.Drawer{Dst: img, Src: image.NewUniform(c), Face: face, Dot: fixed.P(x, y)}
			d.DrawString(line)
			y += step
		}
		return y, nil
	}
}

// drawCover makes a plain typographic cover for a book that has none, so it is not a blank
// tile on the shelf.
func drawCover(title, author string) ([]byte, error) {
	img := image.NewRGBA(image.Rect(0, 0, coverWidth, coverHeight))
	draw.Draw(img, img.Bounds(), image.NewUniform(paper), image.Point{}, draw.Src)
	y, err := write(img, gomedium.TTF, title, 150, 7, 640, ink)
	if err != nil {
		return nil, err
	}
	draw.Draw(img, image.Rect(coverWidth/2-100, y, coverWidth/2+100, y+6), image.NewUniform(rule), image.Point{}, draw.Src)
	if _, err := write(img, goregular.TTF, author, 72, 3, coverHeight-360, faint); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
