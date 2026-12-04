package subtitle

import (
	"image"
	"image/color"
)

const (
	// Tesseract reads small light-on-dark pictures badly: the text is made dark on white, three times as large, with a margin.
	scale  = 3
	margin = 20
)

// Prepare crops a cue picture to its text and makes it what Tesseract reads well: dark text on white, enlarged, with a white margin.
// nil when the picture has nothing in it.
func Prepare(src image.Image) *image.Gray {
	bounds := src.Bounds()
	box := image.Rectangle{Min: bounds.Max, Max: bounds.Min}
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			if _, _, _, a := src.At(x, y).RGBA(); a != 0 {
				box = box.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	if box.Empty() {
		return nil
	}
	// The picture over black, as grey, then negated. The decoder's colours are not premultiplied (a clear pixel can still be white), so the
	// weight of each pixel is its own alpha.
	grey := image.NewGray(image.Rect(0, 0, box.Dx(), box.Dy()))
	for y := 0; y < box.Dy(); y++ {
		for x := 0; x < box.Dx(); x++ {
			r, g, b, a := src.At(box.Min.X+x, box.Min.Y+y).RGBA()
			luma := (299*r + 587*g + 114*b) / 1000 * a / 0xffff
			grey.SetGray(x, y, color.Gray{Y: uint8(255 - min(luma, 0xffff)>>8)})
		}
	}
	out := image.NewGray(image.Rect(0, 0, grey.Bounds().Dx()*scale+2*margin, grey.Bounds().Dy()*scale+2*margin))
	for i := range out.Pix {
		out.Pix[i] = 255
	}
	enlarge(out, grey)
	return out
}

// enlarge draws src scale times as large into dst, inside the margin, with bilinear interpolation.
func enlarge(dst, src *image.Gray) {
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	at := func(x, y int) float64 {
		x = min(max(x, 0), sw-1)
		y = min(max(y, 0), sh-1)
		return float64(src.Pix[y*src.Stride+x])
	}
	for y := 0; y < sh*scale; y++ {
		fy := (float64(y)+0.5)/scale - 0.5
		y0 := int(fy)
		if fy < 0 {
			y0 = -1
		}
		ty := fy - float64(y0)
		for x := 0; x < sw*scale; x++ {
			fx := (float64(x)+0.5)/scale - 0.5
			x0 := int(fx)
			if fx < 0 {
				x0 = -1
			}
			tx := fx - float64(x0)
			top := at(x0, y0)*(1-tx) + at(x0+1, y0)*tx
			bottom := at(x0, y0+1)*(1-tx) + at(x0+1, y0+1)*tx
			dst.Pix[(y+margin)*dst.Stride+x+margin] = uint8(top*(1-ty) + bottom*ty + 0.5)
		}
	}
}
