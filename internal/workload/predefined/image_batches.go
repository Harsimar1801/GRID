package predefined

import (
	"grid.local/grid/internal/workload"
)

func imageResults(r Result) ([]ImageResult, error) {
	n := r.Metrics.RecordsOut
	if n < 1 || n > 4 || r.Metrics.RecordsIn != n {
		return nil, workload.ErrInvalid
	}
	var images []ImageResult
	if n == 1 {
		var img ImageResult
		if strict(r.Data, &img) != nil {
			return nil, workload.ErrInvalid
		}
		return []ImageResult{img}, nil
	}
	if strict(r.Data, &images) != nil || int64(len(images)) != n {
		return nil, workload.ErrInvalid
	}
	return images, nil
}

func mergeImages(c Config, results []Result) ([]byte, error) {
	if !CanBatchImages(c) {
		return nil, workload.ErrInvalid
	}
	var images []ImageResult
	var metrics Metrics
	for _, r := range results {
		next, err := imageResults(r)
		if err != nil || len(images)+len(next) > 4 {
			return nil, workload.ErrInvalid
		}
		images = append(images, next...)
		metrics.InputBytes += r.Metrics.InputBytes
		metrics.RecordsIn += r.Metrics.RecordsIn
		metrics.RecordsOut += r.Metrics.RecordsOut
		metrics.ElapsedMicros += r.Metrics.ElapsedMicros
	}
	if len(images) == 1 {
		return encode(c, "partition", metrics, images[0], MaxResult)
	}
	return encode(c, "partition", metrics, images, MaxResult)
}

// CanBatchImages admits four incompressible RGBA images of this size fit within the structured
// receipt cap even after PNG overhead and base64. Larger output modes keep
// their existing one-image partitions.
func CanBatchImages(c Config) bool {
	return c.Kind == "image.resize" && c.Image != nil && c.Image.Width <= 128 && c.Image.Height <= 128
}
