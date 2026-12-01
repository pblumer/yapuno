package calls

import (
	"errors"
	"strings"
	"testing"
)

const audioOffer = "v=0\r\no=- 46117 2 IN IP4 127.0.0.1\r\ns=-\r\nt=0 0\r\na=group:BUNDLE 0\r\nm=audio 9 UDP/TLS/RTP/SAVPF 111\r\nc=IN IP4 0.0.0.0\r\na=mid:0\r\na=sendrecv\r\na=rtpmap:111 opus/48000/2\r\na=fingerprint:sha-256 AB:CD\r\na=candidate:1 1 udp 41885439 203.0.113.7 49152 typ relay raddr 0.0.0.0 rport 0\r\na=end-of-candidates\r\n"

func TestOnlyOneAudioSectionWithRelayCandidatesIsAccepted(t *testing.T) {
	if err := CheckAudioOnly(audioOffer); err != nil {
		t.Fatalf("audio offer refused: %v", err)
	}
	if err := CheckAudioOnly(strings.ReplaceAll(audioOffer, "\r\n", "\n")); err != nil {
		t.Fatalf("LF line endings refused: %v", err)
	}
	video := audioOffer + "m=video 9 UDP/TLS/RTP/SAVPF 96\r\na=mid:1\r\n"
	data := audioOffer + "m=application 9 UDP/DTLS/SCTP webrtc-datachannel\r\na=mid:1\r\n"
	twoAudio := audioOffer + "m=audio 9 UDP/TLS/RTP/SAVPF 111\r\na=mid:1\r\n"
	host := strings.Replace(audioOffer, "typ relay raddr 0.0.0.0 rport 0", "typ host", 1)
	srflx := strings.Replace(audioOffer, "typ relay", "typ srflx", 1)
	for name, sdp := range map[string]string{
		"video":            video,
		"data channel":     data,
		"two audio":        twoAudio,
		"no media":         "v=0\r\ns=-\r\n",
		"video only":       strings.Replace(audioOffer, "m=audio", "m=video", 1),
		"host candidate":   host,
		"srflx candidate":  srflx,
		"empty":            "",
		"not sdp":          "hello",
		"too large":        audioOffer + strings.Repeat("a=x:"+strings.Repeat("y", 100)+"\r\n", 200),
		"control char":     strings.Replace(audioOffer, "s=-", "s=\x00", 1),
		"invalid utf8":     audioOffer + "a=x:\xff\r\n",
		"candidate no typ": strings.Replace(audioOffer, " typ relay raddr 0.0.0.0 rport 0", "", 1),
		// Without a relay candidate no connection is possible: refuse early
		// instead of showing a call that cannot carry sound.
		"no candidate": strings.Replace(audioOffer, "a=candidate:1 1 udp 41885439 203.0.113.7 49152 typ relay raddr 0.0.0.0 rport 0\r\n", "", 1),
	} {
		if err := CheckAudioOnly(sdp); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s accepted: %v", name, err)
		}
	}
}
