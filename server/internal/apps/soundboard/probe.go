package soundboard

import (
	"bytes"
	"encoding/binary"
	"errors"
	"time"
)

// Audio describes an uploaded sound file.
type Audio struct {
	// Format is "mp3", "ogg" or "wav".
	Format   string
	Duration time.Duration
}

// errUnsupported is returned for files that are no MP3, Ogg Vorbis, Ogg
// Opus or PCM WAV file, or that are damaged.
var errUnsupported = errors.New("soundboard: unsupported or damaged audio file")

// Probe identifies the format of an audio file and measures its duration
// without decoding it: MP3 frames are counted, Ogg streams report their
// last granule position and WAV files their data size. Browsers decode all
// three formats with decodeAudioData.
func Probe(data []byte) (Audio, error) {
	var (
		format string
		d      time.Duration
		err    error
	)
	switch {
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WAVE":
		format = "wav"
		d, err = wavDuration(data)
	case len(data) >= 4 && string(data[:4]) == "OggS":
		format = "ogg"
		d, err = oggDuration(data)
	default:
		format = "mp3"
		d, err = mp3Duration(data)
	}
	if err != nil {
		return Audio{}, err
	}
	if d <= 0 {
		return Audio{}, errUnsupported
	}
	return Audio{Format: format, Duration: d}, nil
}

func samplesDuration(samples, rate int64) time.Duration {
	if rate <= 0 || samples <= 0 {
		return 0
	}
	return time.Duration(samples * int64(time.Second) / rate)
}

// ---------------------------------------------------------------------------
// WAV
// ---------------------------------------------------------------------------

func wavDuration(data []byte) (time.Duration, error) {
	var (
		byteRate uint32
		haveFmt  bool
	)
	for p := 12; p+8 <= len(data); {
		id := string(data[p : p+4])
		size := int64(binary.LittleEndian.Uint32(data[p+4 : p+8]))
		body := p + 8
		switch id {
		case "fmt ":
			if size < 16 || int64(body)+16 > int64(len(data)) {
				return 0, errUnsupported
			}
			f := data[body:]
			format := binary.LittleEndian.Uint16(f[0:2])
			channels := binary.LittleEndian.Uint16(f[2:4])
			rate := binary.LittleEndian.Uint32(f[4:8])
			byteRate = binary.LittleEndian.Uint32(f[8:12])
			bits := binary.LittleEndian.Uint16(f[14:16])
			// PCM, IEEE float or WAVE_FORMAT_EXTENSIBLE.
			if format != 1 && format != 3 && format != 0xfffe {
				return 0, errUnsupported
			}
			if channels == 0 || channels > 8 || rate < 8000 || rate > 192000 || bits == 0 || bits > 64 || byteRate == 0 {
				return 0, errUnsupported
			}
			haveFmt = true
		case "data":
			if !haveFmt {
				return 0, errUnsupported
			}
			// Streamed files may not know their size: take what is there.
			if rest := int64(len(data) - body); size > rest {
				size = rest
			}
			return samplesDuration(size, int64(byteRate)), nil
		}
		p = body + int(size) + int(size&1)
		if size < 0 || p < body {
			break
		}
	}
	return 0, errUnsupported
}

// ---------------------------------------------------------------------------
// Ogg (Vorbis, Opus)
// ---------------------------------------------------------------------------

func oggDuration(data []byte) (time.Duration, error) {
	var (
		serial  uint32
		codec   string
		rate    int64
		preSkip int64
		last    int64 = -1
		first         = true
	)
	for p := 0; p+27 <= len(data); {
		if string(data[p:p+4]) != "OggS" || data[p+4] != 0 {
			return 0, errUnsupported
		}
		granule := int64(binary.LittleEndian.Uint64(data[p+6 : p+14]))
		pageSerial := binary.LittleEndian.Uint32(data[p+14 : p+18])
		segments := int(data[p+26])
		head := p + 27 + segments
		if head > len(data) {
			return 0, errUnsupported
		}
		size := 0
		for _, s := range data[p+27 : head] {
			size += int(s)
		}
		end := head + size
		if end > len(data) {
			// A cut off last page still counts up to the previous one.
			break
		}
		body := data[head:end]
		if first {
			first = false
			serial = pageSerial
			switch {
			case len(body) >= 19 && string(body[:8]) == "OpusHead":
				codec, rate = "opus", 48000
				preSkip = int64(binary.LittleEndian.Uint16(body[10:12]))
			case len(body) >= 30 && string(body[:7]) == "\x01vorbis":
				codec = "vorbis"
				rate = int64(binary.LittleEndian.Uint32(body[12:16]))
			default:
				return 0, errUnsupported
			}
		}
		// -1 marks pages on which no packet ends.
		if pageSerial == serial && granule >= 0 {
			last = granule
		}
		p = end
	}
	if codec == "" || last < 0 {
		return 0, errUnsupported
	}
	return samplesDuration(last-preSkip, rate), nil
}

// ---------------------------------------------------------------------------
// MP3 (MPEG audio layer III)
// ---------------------------------------------------------------------------

var (
	// Layer III bitrates in kbit/s: MPEG 1, MPEG 2 and 2.5.
	mpegBitrates = [2][15]int64{
		{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320},
		{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160},
	}
	mpegRates = map[byte][3]int64{
		3: {44100, 48000, 32000}, // MPEG 1
		2: {22050, 24000, 16000}, // MPEG 2
		0: {11025, 12000, 8000},  // MPEG 2.5
	}
)

type mpegFrame struct {
	size    int
	samples int64
	rate    int64
	// sideInfo is where a Xing/Info header would start.
	sideInfo int
}

// mpegHeader parses the MPEG audio layer III frame header at data[p:].
// Layers I and II are refused: browsers do not decode them.
func mpegHeader(data []byte, p int) (mpegFrame, bool) {
	if p+4 > len(data) || data[p] != 0xff || data[p+1]&0xe0 != 0xe0 {
		return mpegFrame{}, false
	}
	version := (data[p+1] >> 3) & 3
	layer := (data[p+1] >> 1) & 3
	bitrateIdx := data[p+2] >> 4
	rateIdx := (data[p+2] >> 2) & 3
	padding := int64((data[p+2] >> 1) & 1)
	rates, ok := mpegRates[version]
	if !ok || layer != 1 || bitrateIdx == 0 || bitrateIdx == 15 || rateIdx == 3 {
		return mpegFrame{}, false
	}
	mpeg1 := version == 3
	f := mpegFrame{rate: rates[rateIdx], samples: 576}
	v := 1
	if mpeg1 {
		v, f.samples = 0, 1152
	}
	f.size = int(f.samples/8*mpegBitrates[v][bitrateIdx]*1000/f.rate + padding)
	mono := data[p+3]>>6 == 3
	switch {
	case mpeg1 && !mono:
		f.sideInfo = 32
	case mpeg1 || !mono:
		f.sideInfo = 17
	default:
		f.sideInfo = 9
	}
	f.sideInfo += 4
	if data[p+1]&1 == 0 { // protected: a CRC follows the header
		f.sideInfo += 2
	}
	return f, true
}

// mpegSync reports whether a frame starts at p and is followed by another
// frame or the end of the audio data.
func mpegSync(data []byte, p int) bool {
	f, ok := mpegHeader(data, p)
	if !ok {
		return false
	}
	next := p + f.size
	if next >= len(data)-4 {
		return next <= len(data)
	}
	if _, ok := mpegHeader(data, next); ok {
		return true
	}
	return mpegTrailer(data[next:])
}

// mpegTrailer reports whether data starts with a tag that may follow the
// last frame.
func mpegTrailer(data []byte) bool {
	return bytes.HasPrefix(data, []byte("TAG")) || bytes.HasPrefix(data, []byte("APETAGEX")) || bytes.HasPrefix(data, []byte("LYRICSBEGIN"))
}

func mpegInfoFrame(frame []byte, sideInfo int) bool {
	at := func(off int, tag string) bool {
		return off+len(tag) <= len(frame) && string(frame[off:off+len(tag)]) == tag
	}
	return at(sideInfo, "Xing") || at(sideInfo, "Info") || at(36, "VBRI")
}

func mp3Duration(data []byte) (time.Duration, error) {
	p := 0
	// ID3v2 tags at the start (possibly several).
	for p+10 <= len(data) && string(data[p:p+3]) == "ID3" {
		size := int(data[p+6]&0x7f)<<21 | int(data[p+7]&0x7f)<<14 | int(data[p+8]&0x7f)<<7 | int(data[p+9]&0x7f)
		footer := 0
		if data[p+5]&0x10 != 0 {
			footer = 10
		}
		p += 10 + size + footer
	}
	// Find the first frame within a short distance (padding, junk).
	start := -1
	for q := p; q < len(data)-4 && q < p+64<<10; q++ {
		if mpegSync(data, q) {
			start = q
			break
		}
	}
	if start < 0 {
		return 0, errUnsupported
	}
	var samples, rate int64
	frames := 0
	for q := start; ; {
		f, ok := mpegHeader(data, q)
		if !ok || q+f.size > len(data) {
			break
		}
		if frames == 0 {
			rate = f.rate
			// A Xing, Info or VBRI header frame carries no audio.
			if mpegInfoFrame(data[q:q+f.size], f.sideInfo) {
				frames++
				q += f.size
				continue
			}
		}
		if f.rate != rate {
			break
		}
		samples += f.samples
		frames++
		q += f.size
	}
	if samples == 0 {
		return 0, errUnsupported
	}
	return samplesDuration(samples, rate), nil
}
