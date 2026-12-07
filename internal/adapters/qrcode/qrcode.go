// Package qrcode turns text into a QR code's modules, by the barcode library: the one
// package that names it. It draws nothing.
package qrcode

import "github.com/boombuler/barcode/qr"

// Encoder is the library's encoder.
type Encoder struct{}

// Encode is text's code at the middle level of error correction: a square of rows, true
// where a module is dark, with no quiet zone round it.
func (Encoder) Encode(text string) ([][]bool, error) {
	code, err := qr.Encode(text, qr.M, qr.Auto)
	if err != nil {
		return nil, err
	}
	b := code.Bounds()
	grid := make([][]bool, b.Dy())
	for y := range grid {
		grid[y] = make([]bool, b.Dx())
		for x := range grid[y] {
			r, _, _, _ := code.At(b.Min.X+x, b.Min.Y+y).RGBA()
			grid[y][x] = r < 0x8000
		}
	}
	return grid, nil
}
