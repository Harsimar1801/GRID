package predefined

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"

	"grid.local/grid/internal/workload"
)

type ImageResult struct {
	Format  string `json:"format"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	Content []byte `json:"content_base64"`
}

type cappedBuffer struct{ bytes.Buffer }

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if len(p) > MaxResult*3/4-1024-b.Len() {
		return 0, workload.ErrInvalid
	}
	return b.Buffer.Write(p)
}

func runImage(c Config, src io.Reader) (ImageResult, error) {
	// DecodeConfig checks dimensions before allocating a raster.
	var result ImageResult
	raw, err := io.ReadAll(io.LimitReader(src, (16<<20)+1))
	if err != nil || len(raw) > 16<<20 {
		return result, workload.ErrInvalid
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Height <= 0 || cfg.Width <= 0 || cfg.Width > 4_000_000/cfg.Height {
		return result, workload.ErrInvalid
	}
	srcImage, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return result, workload.ErrInvalid
	}
	options := ImageOptions{}
	if c.Image != nil {
		options = *c.Image
	}
	w, h := cfg.Width, cfg.Height
	if c.Kind == "image.resize" {
		w, h = options.Width, options.Height
	}
	if c.Kind == "image.compress" {
		format = "jpeg"
	}
	if options.Format != "" {
		format = options.Format
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	bounds := srcImage.Bounds()
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			col := color.NRGBAModel.Convert(srcImage.At(bounds.Min.X+x*cfg.Width/w, bounds.Min.Y+y*cfg.Height/h)).(color.NRGBA)
			if c.Kind == "image.grayscale" {
				gray := color.GrayModel.Convert(color.NRGBA{R: col.R, G: col.G, B: col.B, A: 255}).(color.Gray).Y
				col.R, col.G, col.B = gray, gray, gray
			}
			if format == "jpeg" && col.A != 255 {
				a := uint32(col.A)
				overWhite := func(v uint8) uint8 { return uint8((uint32(v)*a + 255*(255-a)) / 255) }
				col = color.NRGBA{R: overWhite(col.R), G: overWhite(col.G), B: overWhite(col.B), A: 255}
			}
			dst.SetNRGBA(x, y, col)
		}
	}
	var output cappedBuffer
	if format == "jpeg" {
		quality := options.Quality
		if quality == 0 {
			quality = 75
		}
		err = jpeg.Encode(&output, dst, &jpeg.Options{Quality: quality})
	} else {
		err = png.Encode(&output, dst)
	}
	if err != nil {
		return result, err
	}
	return ImageResult{format, w, h, output.Bytes()}, nil
}
