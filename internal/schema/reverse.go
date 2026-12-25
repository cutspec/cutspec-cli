package schema

import (
	"fmt"
	"math"
	"strings"
)

// MaxReverseBufferBytes bounds the decoded frames that the reversed clips of
// one spec hold in memory: FFmpeg can only play a clip backwards once it has
// every frame of it. At 1080p30 it is about 23 seconds of reversed footage.
const MaxReverseBufferBytes int64 = 2 << 30

// ReverseBufferBytes is the memory the reversed clips of spec need, all of
// them together, at the output size and frame rate.
func ReverseBufferBytes(spec *TimelineSpec) int64 {
	w, h := spec.Output.EffectiveDimensions()
	fps := spec.Output.FPS
	if fps <= 0 {
		fps = 30
	}
	pixFmt := "yuv420p"
	if spec.Output.Encoding != nil && strings.TrimSpace(spec.Output.Encoding.PixelFormat) != "" {
		pixFmt = strings.TrimSpace(spec.Output.Encoding.PixelFormat)
	}
	bytesPerPixel := 1.5
	switch {
	case strings.HasPrefix(pixFmt, "yuv422p"):
		bytesPerPixel = 2
	case strings.HasPrefix(pixFmt, "yuv444p"):
		bytesPerPixel = 3
	}
	if strings.HasSuffix(pixFmt, "10le") {
		bytesPerPixel *= 2
	}
	var total float64
	for _, c := range spec.Timeline {
		if !c.Reverse || c.End <= c.Start {
			continue
		}
		speed := 1.0
		if c.Speed != nil && *c.Speed > 0 {
			speed = *c.Speed
		}
		frames := math.Ceil((c.End - c.Start) / speed * float64(fps))
		total += frames * float64(w) * float64(h) * bytesPerPixel
	}
	if total >= math.MaxInt64/2 {
		return math.MaxInt64 / 2
	}
	return int64(total)
}

// ReverseTooLong explains why the reversed clips of spec cannot be rendered,
// "" when they can.
func ReverseTooLong(spec *TimelineSpec) string {
	need := ReverseBufferBytes(spec)
	if need <= MaxReverseBufferBytes {
		return ""
	}
	w, h := spec.Output.EffectiveDimensions()
	return fmt.Sprintf("the reversed clips are too long: at %dx%d they need %.1f times the memory a render may use for reversing. "+
		"Reverse a shorter part (about 23s in total at 1080p30, less at a higher resolution, fps or bit depth), or lower the output resolution or fps",
		w, h, float64(need)/float64(MaxReverseBufferBytes))
}

// validateReverse checks the memory all reversed clips need together.
func validateReverse(spec *TimelineSpec) []ValidationError {
	msg := ReverseTooLong(spec)
	if msg == "" {
		return nil
	}
	for i, c := range spec.Timeline {
		if c.Reverse {
			return []ValidationError{{
				Field:   fmt.Sprintf("timeline[%d].reverse", i),
				Code:    "REVERSE_TOO_LONG",
				Message: msg,
			}}
		}
	}
	return nil
}
