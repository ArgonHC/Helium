package podcaster

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"os"
)

// Ogg Opus container (RFC 3533, RFC 7845), written by hand: the recorder
// stores the Opus packets it receives without decoding them, filling gaps
// with silence frames so that every track starts at the beginning of the
// recording and stays aligned with the others.

const (
	sampleRate = 48000
	// frameSamples is the length of one silence frame (20 ms).
	frameSamples = 960
	// pageSamples is how much audio one page holds before it is written.
	pageSamples = sampleRate
	maxSegments = 255
)

// silenceFrame is a 20 ms Opus (CELT, fullband, mono) frame that decodes to
// silence.
var silenceFrame = []byte{0xF8, 0xFF, 0xFE}

var crcTable = func() [256]uint32 {
	var t [256]uint32
	for i := range t {
		r := uint32(i) << 24
		for range 8 {
			if r&0x80000000 != 0 {
				r = r<<1 ^ 0x04C11DB7
			} else {
				r <<= 1
			}
		}
		t[i] = r
	}
	return t
}()

func oggCRC(b []byte) uint32 {
	var crc uint32
	for _, c := range b {
		crc = crc<<8 ^ crcTable[byte(crc>>24)^c]
	}
	return crc
}

// opusSamples returns the number of 48 kHz samples in an Opus packet
// (RFC 6716, section 3.1), or 0 if the packet is malformed.
func opusSamples(p []byte) int {
	if len(p) == 0 {
		return 0
	}
	toc := p[0]
	config := toc >> 3
	var per int // samples per frame
	switch {
	case config < 12: // SILK: 10, 20, 40, 60 ms
		per = []int{480, 960, 1920, 2880}[config&3]
	case config < 16: // hybrid: 10, 20 ms
		per = []int{480, 960}[config&1]
	default: // CELT: 2.5, 5, 10, 20 ms
		per = []int{120, 240, 480, 960}[config&3]
	}
	frames := 0
	switch toc & 3 {
	case 0:
		frames = 1
	case 1, 2:
		frames = 2
	case 3:
		if len(p) < 2 {
			return 0
		}
		frames = int(p[1] & 0x3F)
	}
	n := per * frames
	if frames == 0 || n > 5760 { // at most 120 ms per packet
		return 0
	}
	return n
}

// oggWriter writes one Ogg Opus stream.
type oggWriter struct {
	w       *bufio.Writer
	serial  uint32
	pageSeq uint32
	granule int64 // samples written so far

	segs        []byte // lacing values of the pending page
	body        []byte // packet data of the pending page
	pageGranule int64  // granule position at the end of the pending page
	pageStart   int64
}

// opusHead returns the identification header.
func opusHead(channels int) []byte {
	b := make([]byte, 19)
	copy(b, "OpusHead")
	b[8] = 1 // version
	b[9] = byte(channels)
	binary.LittleEndian.PutUint16(b[10:], 0) // pre-skip
	binary.LittleEndian.PutUint32(b[12:], sampleRate)
	binary.LittleEndian.PutUint16(b[16:], 0) // output gain
	b[18] = 0                                // channel mapping family
	return b
}

// opusTags returns the comment header with "KEY=value" comments.
func opusTags(comments []string) []byte {
	const vendor = "Helium"
	b := []byte("OpusTags")
	b = binary.LittleEndian.AppendUint32(b, uint32(len(vendor)))
	b = append(b, vendor...)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(comments)))
	for _, c := range comments {
		b = binary.LittleEndian.AppendUint32(b, uint32(len(c)))
		b = append(b, c...)
	}
	return b
}

// newOggWriter writes the two header pages.
func newOggWriter(w io.Writer, serial uint32, channels int, comments []string) (*oggWriter, error) {
	o := &oggWriter{w: bufio.NewWriterSize(w, 32<<10), serial: serial}
	if err := o.page([][]byte{opusHead(channels)}, 0, 0x02); err != nil {
		return nil, err
	}
	if err := o.page([][]byte{opusTags(comments)}, 0, 0); err != nil {
		return nil, err
	}
	return o, o.w.Flush()
}

func lacing(n int) []byte {
	out := make([]byte, 0, n/255+1)
	for n >= 255 {
		out = append(out, 255)
		n -= 255
	}
	return append(out, byte(n))
}

// page writes complete packets as one page.
func (o *oggWriter) page(packets [][]byte, granule int64, flags byte) error {
	var segs, body []byte
	for _, p := range packets {
		segs = append(segs, lacing(len(p))...)
		body = append(body, p...)
	}
	return o.writePage(segs, body, granule, flags)
}

func (o *oggWriter) writePage(segs, body []byte, granule int64, flags byte) error {
	if len(segs) > maxSegments {
		return errors.New("ogg: too many segments")
	}
	h := make([]byte, 27, 27+len(segs)+len(body))
	copy(h, "OggS")
	h[4] = 0
	h[5] = flags
	binary.LittleEndian.PutUint64(h[6:], uint64(granule))
	binary.LittleEndian.PutUint32(h[14:], o.serial)
	binary.LittleEndian.PutUint32(h[18:], o.pageSeq)
	h[26] = byte(len(segs))
	h = append(h, segs...)
	h = append(h, body...)
	binary.LittleEndian.PutUint32(h[22:], oggCRC(h))
	o.pageSeq++
	_, err := o.w.Write(h)
	return err
}

// writePacket adds an audio packet of the given length in samples. Full
// pages are written out; the last page stays pending until Close.
func (o *oggWriter) writePacket(p []byte, samples int) error {
	lace := lacing(len(p))
	if len(o.segs) > 0 && (len(o.segs)+len(lace) > maxSegments || o.pageGranule-o.pageStart >= pageSamples) {
		if err := o.flush(0); err != nil {
			return err
		}
	}
	if len(o.segs) == 0 {
		o.pageStart = o.granule
	}
	o.segs = append(o.segs, lace...)
	o.body = append(o.body, p...)
	o.granule += int64(samples)
	o.pageGranule = o.granule
	return nil
}

// silence writes silence frames until the stream reaches pos (rounded down
// to whole frames).
func (o *oggWriter) silence(pos int64) error {
	for o.granule+frameSamples <= pos {
		if err := o.writePacket(silenceFrame, frameSamples); err != nil {
			return err
		}
	}
	return nil
}

func (o *oggWriter) flush(flags byte) error {
	if err := o.writePage(o.segs, o.body, o.pageGranule, flags); err != nil {
		return err
	}
	o.segs, o.body = o.segs[:0], o.body[:0]
	return o.w.Flush()
}

// Close writes the pending page with the end-of-stream flag.
func (o *oggWriter) Close() error {
	if len(o.segs) == 0 {
		// Every stream ends with a packet: one silence frame.
		if err := o.writePacket(silenceFrame, frameSamples); err != nil {
			return err
		}
	}
	return o.flush(0x04)
}

// Sync writes the pending page so that the file on disk is complete up to
// now (used periodically, so that a crash loses at most a few seconds).
func (o *oggWriter) Sync() error {
	if len(o.segs) == 0 {
		return nil
	}
	return o.flush(0)
}

// oggInfo is what readOgg learns about an Ogg Opus file.
type oggInfo struct {
	Channels int
	Comments []string
	Packets  int   // audio packets
	Granule  int64 // granule position of the last complete page
	EOS      bool
}

// readOgg reads the pages of an Ogg Opus file, checking every CRC. A
// truncated last page (crash while writing) ends the file without error.
func readOgg(r io.Reader) (oggInfo, error) {
	var info oggInfo
	br := bufio.NewReader(r)
	header := make([]byte, 27)
	var pending []byte
	packetNo := 0
	for {
		if _, err := io.ReadFull(br, header); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return info, finish(info, packetNo)
			}
			return info, err
		}
		if string(header[:4]) != "OggS" {
			return info, errors.New("ogg: bad capture pattern")
		}
		segs := make([]byte, header[26])
		if _, err := io.ReadFull(br, segs); err != nil {
			return info, finish(info, packetNo)
		}
		size := 0
		for _, s := range segs {
			size += int(s)
		}
		body := make([]byte, size)
		if _, err := io.ReadFull(br, body); err != nil {
			return info, finish(info, packetNo)
		}
		want := binary.LittleEndian.Uint32(header[22:])
		page := append(append(append([]byte{}, header...), segs...), body...)
		binary.LittleEndian.PutUint32(page[22:], 0)
		if oggCRC(page) != want {
			return info, errors.New("ogg: checksum mismatch")
		}
		off := 0
		for _, s := range segs {
			pending = append(pending, body[off:off+int(s)]...)
			off += int(s)
			if s == 255 {
				continue
			}
			switch packetNo {
			case 0:
				if len(pending) < 19 || string(pending[:8]) != "OpusHead" {
					return info, errors.New("ogg: missing OpusHead")
				}
				info.Channels = int(pending[9])
			case 1:
				c, err := parseTags(pending)
				if err != nil {
					return info, err
				}
				info.Comments = c
			default:
				info.Packets++
			}
			packetNo++
			pending = pending[:0]
		}
		if packetNo > 2 {
			info.Granule = int64(binary.LittleEndian.Uint64(header[6:]))
		}
		if header[5]&0x04 != 0 {
			info.EOS = true
			return info, nil
		}
	}
}

func finish(info oggInfo, packets int) error {
	if packets < 2 {
		return errors.New("ogg: missing Opus headers")
	}
	return nil
}

func parseTags(b []byte) ([]string, error) {
	bad := errors.New("ogg: bad OpusTags")
	if len(b) < 16 || string(b[:8]) != "OpusTags" {
		return nil, bad
	}
	b = b[8:]
	n := int(binary.LittleEndian.Uint32(b))
	if n > len(b)-8 {
		return nil, bad
	}
	b = b[4+n:]
	count := int(binary.LittleEndian.Uint32(b))
	b = b[4:]
	var out []string
	for range count {
		if len(b) < 4 {
			return nil, bad
		}
		l := int(binary.LittleEndian.Uint32(b))
		if l > len(b)-4 {
			return nil, bad
		}
		out = append(out, string(b[4:4+l]))
		b = b[4+l:]
	}
	return out, nil
}

// trackDuration returns the length of a track file in samples.
func trackDuration(path string) (int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	info, err := readOgg(f)
	return info.Granule, err
}
