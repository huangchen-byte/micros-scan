package barcode

import (
	"image"
	"image/color"
)

// toGray converts img to an 8-bit grayscale image with origin (0, 0).
func toGray(img image.Image) *image.Gray {
	b := img.Bounds()
	dst := image.NewGray(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			dst.SetGray(x, y, color.GrayModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.Gray))
		}
	}
	return dst
}

// upscaleBilinear enlarges src by an integer factor using bilinear interpolation.
func upscaleBilinear(src *image.Gray, k int) *image.Gray {
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	if k <= 1 || sw == 0 || sh == 0 {
		return src
	}
	dw, dh := sw*k, sh*k
	dst := image.NewGray(image.Rect(0, 0, dw, dh))
	fk := float64(k)
	for y := 0; y < dh; y++ {
		fy := max((float64(y)+0.5)/fk-0.5, 0)
		y0 := int(fy)
		y1 := min(y0+1, sh-1)
		ty := fy - float64(y0)
		for x := 0; x < dw; x++ {
			fx := max((float64(x)+0.5)/fk-0.5, 0)
			x0 := int(fx)
			x1 := min(x0+1, sw-1)
			tx := fx - float64(x0)
			v := float64(src.GrayAt(x0, y0).Y)*(1-tx)*(1-ty) +
				float64(src.GrayAt(x1, y0).Y)*tx*(1-ty) +
				float64(src.GrayAt(x0, y1).Y)*(1-tx)*ty +
				float64(src.GrayAt(x1, y1).Y)*tx*ty
			dst.SetGray(x, y, color.Gray{Y: uint8(v + 0.5)})
		}
	}
	return dst
}

// binarize converts img in place to pure black (<= threshold) and white pixels.
func binarize(img *image.Gray, threshold uint8) {
	for i, v := range img.Pix {
		if v > threshold {
			img.Pix[i] = 255
		} else {
			img.Pix[i] = 0
		}
	}
}
