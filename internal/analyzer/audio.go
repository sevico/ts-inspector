package analyzer

import "bytes"

var adtsSampleRates = [...]int{96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350}
var adtsProfiles = [...]string{"Main", "LC", "SSR", "LTP"}
var adtsChannels = [...]int{0, 1, 2, 3, 4, 5, 6, 8}
var adtsLayouts = [...]string{"", "mono", "stereo", "3.0", "4.0", "5.0", "5.1", "7.1"}

type adtsConfig struct {
	sampleRate int
	profile    byte
	channels   byte
	mpeg2      bool
}

// Only ADTS header bytes and the remaining frame length need to be retained.
// With no PMT declaration, confirm two consecutive matching complete frames.
type adtsScan struct {
	header     [7]byte
	positions  [7]location
	size       int
	remaining  int
	firstFrame location
	current    adtsConfig
	previous   adtsConfig
}

func (a *adtsScan) append(data []byte, where location, requireTwo bool) (Stream, bool) {
	for len(data) > 0 {
		if a.remaining > 0 {
			consumed := min(a.remaining, len(data))
			data = data[consumed:]
			a.remaining -= consumed
			if a.remaining == 0 {
				if !requireTwo || a.current == a.previous {
					return Stream{
						Codec: "aac", Kind: "audio", Profile: adtsProfiles[a.current.profile],
						SampleRate: a.current.sampleRate, Channels: adtsChannels[a.current.channels],
						ChannelLayout: adtsLayouts[a.current.channels],
					}, true
				}
				a.previous = a.current
			}
			continue
		}
		if a.size == 0 {
			start := bytes.IndexByte(data, 0xff)
			if start != 0 {
				a.previous = adtsConfig{}
			}
			if start < 0 {
				break
			}
			data = data[start:]
		}
		added := copy(a.header[a.size:], data)
		for index := a.size; index < a.size+added; index++ {
			a.positions[index] = where
		}
		a.size += added
		data = data[added:]
		if a.size < len(a.header) {
			continue
		}
		config, length := readADTS(a.header)
		if length == 0 {
			a.previous = adtsConfig{}
			// A candidate can be followed by a real sync word within these bytes.
			a.size = 0
			if next := bytes.IndexByte(a.header[1:], 0xff); next >= 0 {
				a.size = copy(a.header[:], a.header[next+1:])
				copy(a.positions[:], a.positions[next+1:])
			}
			continue
		}
		if config != a.previous {
			a.firstFrame = a.positions[0]
		}
		a.current = config
		a.remaining = length - len(a.header)
		a.size = 0
	}
	return Stream{}, false
}

func readADTS(data [7]byte) (adtsConfig, int) {
	profile := data[2] >> 6
	rate := (data[2] >> 2) & 15
	mpeg2 := data[1]&8 != 0
	if data[0] != 0xff || data[1]&0xf6 != 0xf0 || int(rate) >= len(adtsSampleRates) || (mpeg2 && profile == 3) {
		return adtsConfig{}, 0
	}
	frameLength := int(data[3]&3)<<11 | int(data[4])<<3 | int(data[5]>>5)
	headerLength := len(data)
	if data[1]&1 == 0 {
		headerLength += 2 + 2*int(data[6]&3) // CRC and raw data block positions.
	}
	if frameLength <= headerLength {
		return adtsConfig{}, 0
	}
	return adtsConfig{
		sampleRate: adtsSampleRates[rate], profile: profile, channels: (data[2]&1)<<2 | data[3]>>6, mpeg2: mpeg2,
	}, frameLength
}
