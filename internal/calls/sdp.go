package calls

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// MaxSDP bounds one session description.
const MaxSDP = 16 << 10

// CheckAudioOnly accepts a session description only if it has exactly one
// media section, which is audio, and at least one candidate, all of them
// relay candidates. No video and no
// data channel means no channel beside speech; relay candidates only mean
// that no participant's own network address is passed on. It does not parse
// anything else and is no substitute for the browser's own checks.
func CheckAudioOnly(sdp string) error {
	if sdp == "" || len(sdp) > MaxSDP || !utf8.ValidString(sdp) || !strings.HasPrefix(sdp, "v=0") {
		return fmt.Errorf("%w: session description", ErrInvalid)
	}
	media, candidates := 0, 0
	for _, line := range strings.Split(sdp, "\n") {
		line = strings.TrimSuffix(line, "\r")
		for _, r := range line {
			if r < 0x20 || r == 0x7f {
				return fmt.Errorf("%w: control character in session description", ErrInvalid)
			}
		}
		switch {
		case strings.HasPrefix(line, "m="):
			media++
			if media > 1 || !strings.HasPrefix(line, "m=audio ") {
				return fmt.Errorf("%w: only one audio section is allowed", ErrInvalid)
			}
		case strings.HasPrefix(line, "a=candidate:"):
			candidates++
			fields := strings.Fields(line)
			relay := false
			for i := 0; i+1 < len(fields); i++ {
				if fields[i] == "typ" {
					relay = fields[i+1] == "relay"
					break
				}
			}
			if !relay {
				return fmt.Errorf("%w: only relay candidates are allowed", ErrInvalid)
			}
		}
	}
	if media != 1 {
		return fmt.Errorf("%w: one audio section is required", ErrInvalid)
	}
	if candidates == 0 {
		return fmt.Errorf("%w: a relay candidate is required", ErrInvalid)
	}
	return nil
}
