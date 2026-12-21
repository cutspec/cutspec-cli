package schema

import (
	"fmt"
	"unicode/utf8"
)

// Text that drives paid generation is scanned by the content-safety provider
// and then synthesized, so its length is bounded (audit lead: a funded account
// could make the platform scan arbitrarily long text per request).
const (
	MaxTTSTextLen    = 5000 // characters of tts text (inline audio_overlay and /v1/media/tts)
	MaxTTSAuxTextLen = 1000 // characters of tts instructions and reference_text

	// Avatar limits, as documented in the agent skill (timeline-capabilities.md).
	MaxAvatarSpeechLen     = 1000
	MaxAvatarPromptLen     = 4000
	MaxAvatarVoiceStyleLen = 400
)

// TTSInputsTooLong returns a message naming the first TTS input over its limit,
// or "" when all fit.
func TTSInputsTooLong(text, instructions, referenceText string) string {
	if n := utf8.RuneCountInString(text); n > MaxTTSTextLen {
		return fmt.Sprintf("text is %d characters; the limit is %d (split it into several requests)", n, MaxTTSTextLen)
	}
	if n := utf8.RuneCountInString(instructions); n > MaxTTSAuxTextLen {
		return fmt.Sprintf("instructions is %d characters; the limit is %d", n, MaxTTSAuxTextLen)
	}
	if n := utf8.RuneCountInString(referenceText); n > MaxTTSAuxTextLen {
		return fmt.Sprintf("reference_text is %d characters; the limit is %d", n, MaxTTSAuxTextLen)
	}
	return ""
}
