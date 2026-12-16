package recognizer

import (
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
)

// DecodeImage decodes PNG, JPEG, BMP, or TIFF image data from r.
func DecodeImage(r io.Reader) (image.Image, error) {
	img, _, err := image.Decode(r)
	if err != nil {
		return nil, fmt.Errorf("decode image: %w", err)
	}
	return img, nil
}

// DecodeImageFile opens path and decodes it as an image.
func DecodeImageFile(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open image %s: %w", path, err)
	}
	defer f.Close()
	return DecodeImage(f)
}

// CropImage crops img to (x, y, width, height) with boundary clamping matching
// QrCodeRecognizer.java and BarCodeRecognizer.java.
// If width <= 0 or height <= 0 or the resulting region has zero area, ok is false.
func CropImage(img image.Image, x, y, width, height int) (sub image.Image, offsetX, offsetY int, ok bool) {
	if img == nil || width <= 0 || height <= 0 {
		return nil, 0, 0, false
	}
	b := img.Bounds()
	w := b.Dx()
	h := b.Dy()
	if w <= 0 || h <= 0 {
		return nil, 0, 0, false
	}
	if x < 0 {
		width += x
		x = 0
	}
	if y < 0 {
		height += y
		y = 0
	}
	actualX := min(x, w-1)
	actualY := min(y, h-1)
	actualW := min(width, w-actualX)
	actualH := min(height, h-actualY)
	if actualW <= 0 || actualH <= 0 {
		return nil, 0, 0, false
	}

	rect := image.Rect(b.Min.X+actualX, b.Min.Y+actualY, b.Min.X+actualX+actualW, b.Min.Y+actualY+actualH)
	if si, hasSub := img.(interface {
		SubImage(r image.Rectangle) image.Image
	}); hasSub {
		return si.SubImage(rect), actualX, actualY, true
	}

	dst := image.NewRGBA(image.Rect(0, 0, actualW, actualH))
	draw.Draw(dst, dst.Bounds(), img, rect.Min, draw.Src)
	return dst, actualX, actualY, true
}

// OffsetPoints translates corner coordinates from cropped sub-image coordinates
// back to the original image coordinate system.
func OffsetPoints(results []QRResult, offsetX, offsetY int) {
	if offsetX == 0 && offsetY == 0 {
		return
	}
	fx := float32(offsetX)
	fy := float32(offsetY)
	for i := range results {
		for j := range results[i].Points {
			results[i].Points[j][0] += fx
			results[i].Points[j][1] += fy
		}
	}
}

// ToBGRBytes converts any image.Image into a contiguous pixel buffer suitable for OpenCV:
// 1-channel Gray for *image.Gray, or 3-channel BGR (OpenCV default) for all other image types.
func ToBGRBytes(img image.Image) (data []byte, width, height, stride, channels int) {
	if img == nil {
		return nil, 0, 0, 0, 0
	}
	b := img.Bounds()
	width = b.Dx()
	height = b.Dy()
	if width <= 0 || height <= 0 {
		return nil, 0, 0, 0, 0
	}

	if gray, ok := img.(*image.Gray); ok {
		channels = 1
		stride = width
		if gray.Stride == width && b.Min.X == 0 && b.Min.Y == 0 && len(gray.Pix) >= width*height {
			return gray.Pix[:width*height], width, height, stride, channels
		}
		buf := make([]byte, width*height)
		for y := 0; y < height; y++ {
			srcStart := (b.Min.Y+y-gray.Rect.Min.Y)*gray.Stride + (b.Min.X - gray.Rect.Min.X)
			copy(buf[y*width:(y+1)*width], gray.Pix[srcStart:srcStart+width])
		}
		return buf, width, height, stride, channels
	}

	channels = 3
	stride = width * 3
	buf := make([]byte, stride*height)

	switch src := img.(type) {
	case *image.RGBA:
		for y := 0; y < height; y++ {
			row := (b.Min.Y+y-src.Rect.Min.Y)*src.Stride + (b.Min.X-src.Rect.Min.X)*4
			dst := y * stride
			for x := 0; x < width; x++ {
				s := row + x*4
				d := dst + x*3
				buf[d] = src.Pix[s+2]   // B
				buf[d+1] = src.Pix[s+1] // G
				buf[d+2] = src.Pix[s]   // R
			}
		}
	case *image.NRGBA:
		for y := 0; y < height; y++ {
			row := (b.Min.Y+y-src.Rect.Min.Y)*src.Stride + (b.Min.X-src.Rect.Min.X)*4
			dst := y * stride
			for x := 0; x < width; x++ {
				s := row + x*4
				d := dst + x*3
				buf[d] = src.Pix[s+2]
				buf[d+1] = src.Pix[s+1]
				buf[d+2] = src.Pix[s]
			}
		}
	default:
		for y := 0; y < height; y++ {
			dst := y * stride
			for x := 0; x < width; x++ {
				r16, g16, b16, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
				d := dst + x*3
				buf[d] = uint8(b16 >> 8)
				buf[d+1] = uint8(g16 >> 8)
				buf[d+2] = uint8(r16 >> 8)
			}
		}
	}

	return buf, width, height, stride, channels
}
