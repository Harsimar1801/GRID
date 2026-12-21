package videojob

import (
	"math"
)

const GraphKind = "grid.video-segments.v1"
const MaxSegments = 8

// Index is an ordered source range. Index == Count denotes the final assembly.
type Shard struct {
	Index int `json:"index"`
	Count int `json:"count"`
}

func (s Shard) Valid() bool {
	return s.Count >= 2 && s.Count <= MaxSegments && s.Index >= 0 && s.Index <= s.Count
}
func (s Shard) Assembly() bool { return s.Index == s.Count }

func (s Shard) Range(frames int) (first, end int) {
	if s.Assembly() {
		return 0, frames
	}
	return frames * s.Index / s.Count, frames * (s.Index + 1) / s.Count
}

// Segment binds a receipt to a range and the inspected source timeline.
type Segment struct {
	Shard
	First   int    `json:"first_frame"`
	Total   int    `json:"total_frames"`
	RateNum int    `json:"rate_num"`
	RateDen int    `json:"rate_den"`
	Codec   string `json:"source_codec"`
}

func (s Segment) Valid(frames int) bool {
	if !s.Shard.Valid() || s.Total < s.Count || s.Total > 36000 || s.RateNum < 1 || s.RateNum > 120000 || s.RateDen < 1 || s.RateDen > 1001 || s.RateNum > 60*s.RateDen ||
		(s.Codec != "h264" && s.Codec != "mpeg4") {
		return false
	}
	first, end := s.Range(s.Total)
	return s.First == first && frames == end-first
}

// ValidSegments checks completeness, order and one consistent source timeline.
func ValidSegments(results []Result, count int, final *Result) bool {
	if count < 2 || count > MaxSegments || len(results) != count {
		return false
	}
	first := results[0]
	if first.Segment == nil {
		return false
	}
	for i, r := range results {
		if r.Segment == nil || !r.Segment.Valid(r.Frames) || r.Segment.Index != i || r.Segment.Count != count || r.Audio ||
			!sameTimeline(first, r) {
			return false
		}
	}
	return final == nil || (final.Segment != nil && final.Segment.Valid(final.Frames) && final.Segment.Count == count &&
		final.Segment.Assembly() && sameTimeline(first, *final))
}
func sameTimeline(a, b Result) bool {
	return a.Width == b.Width && a.Height == b.Height && a.DurationMS == b.DurationMS && a.Approval == b.Approval && a.Operation == b.Operation &&
		a.Segment.Total == b.Segment.Total && a.Segment.RateNum == b.Segment.RateNum && a.Segment.RateDen == b.Segment.RateDen && a.Segment.Codec == b.Segment.Codec
}

type Worker struct {
	CPU     float64
	Memory  int
	Network float64
	RTT     float64
}

// ChooseSegments estimates the marginal cost of another full source transfer
// plus a final assembly. Measurements guide the choice without granting work.
func ChooseSegments(size int64, workers []Worker, cpu, ram int) int {
	if size < 96<<10 || size > 16<<20 {
		return 1
	}
	// Encoding cost prior only. At least two reasonably fast eligible peers
	// must beat the whole-file estimate by the cost of a separate assembly.
	encode := math.Max(3, float64(size)/(768<<10)) * 100 / float64(max(10, cpu))
	count := 1
	for n := 2; n <= min(len(workers), MaxSegments); n++ {
		useful := 0
		for _, w := range workers {
			if w.CPU < float64(cpu)/100 || w.Memory < ram {
				continue
			}
			transfer := float64(size)/math.Max(1, w.Network) + 3*w.RTT
			if transfer+1.25+encode/float64(n) < encode {
				useful++
			}
		}
		if useful >= n {
			count = n
		}
	}
	return count
}

func MatchesShard(r Result, s *Shard) bool {
	if s == nil {
		return r.Segment == nil
	}
	return r.Segment != nil && r.Segment.Shard == *s
}
