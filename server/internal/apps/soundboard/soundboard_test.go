package soundboard

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"
)

// mp3File builds an MPEG 1 layer III file of 128 kbit/s at 44.1 kHz with
// silent frames.
func mp3File(frames int, info bool, tags bool) []byte {
	var b bytes.Buffer
	if tags {
		// ID3v2.4 tag of 20 bytes.
		b.Write([]byte{'I', 'D', '3', 4, 0, 0, 0, 0, 0, 20})
		b.Write(make([]byte, 20))
	}
	frame := func(tag string) {
		f := make([]byte, 417)
		copy(f, []byte{0xff, 0xfb, 0x90, 0x00})
		copy(f[36:], tag)
		b.Write(f)
	}
	if info {
		frame("Info")
	}
	for range frames {
		frame("")
	}
	if tags {
		t := make([]byte, 128)
		copy(t, "TAG")
		b.Write(t)
	}
	return b.Bytes()
}

func wavFile(rate, channels, bits, frames int) []byte {
	var b bytes.Buffer
	data := frames * channels * bits / 8
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, uint32(36+8+data))
	b.WriteString("WAVE")
	// An unknown chunk before fmt with odd size (padded).
	b.WriteString("LIST")
	_ = binary.Write(&b, binary.LittleEndian, uint32(3))
	b.Write([]byte{1, 2, 3, 0})
	b.WriteString("fmt ")
	_ = binary.Write(&b, binary.LittleEndian, uint32(16))
	_ = binary.Write(&b, binary.LittleEndian, uint16(1))
	_ = binary.Write(&b, binary.LittleEndian, uint16(channels))
	_ = binary.Write(&b, binary.LittleEndian, uint32(rate))
	_ = binary.Write(&b, binary.LittleEndian, uint32(rate*channels*bits/8))
	_ = binary.Write(&b, binary.LittleEndian, uint16(channels*bits/8))
	_ = binary.Write(&b, binary.LittleEndian, uint16(bits))
	b.WriteString("data")
	_ = binary.Write(&b, binary.LittleEndian, uint32(data))
	b.Write(make([]byte, data))
	return b.Bytes()
}

func oggPage(b *bytes.Buffer, granule int64, serial uint32, body []byte) {
	b.WriteString("OggS")
	b.WriteByte(0)
	b.WriteByte(0)
	_ = binary.Write(b, binary.LittleEndian, granule)
	_ = binary.Write(b, binary.LittleEndian, serial)
	b.Write(make([]byte, 8)) // sequence number, CRC
	b.WriteByte(1)
	b.WriteByte(byte(len(body)))
	b.Write(body)
}

func opusFile(preSkip int, granules ...int64) []byte {
	var b bytes.Buffer
	head := make([]byte, 19)
	copy(head, "OpusHead")
	head[8], head[9] = 1, 2
	binary.LittleEndian.PutUint16(head[10:], uint16(preSkip))
	oggPage(&b, 0, 7, head)
	oggPage(&b, 0, 7, []byte("OpusTags"))
	for _, g := range granules {
		oggPage(&b, g, 7, make([]byte, 40))
	}
	return b.Bytes()
}

func vorbisFile(rate uint32, last int64) []byte {
	var b bytes.Buffer
	head := make([]byte, 30)
	copy(head, "\x01vorbis")
	head[11] = 2
	binary.LittleEndian.PutUint32(head[12:], rate)
	oggPage(&b, 0, 9, head)
	oggPage(&b, last/2, 9, make([]byte, 50))
	// A page of another stream does not count.
	oggPage(&b, last*10, 10, make([]byte, 10))
	oggPage(&b, -1, 9, make([]byte, 50))
	oggPage(&b, last, 9, make([]byte, 50))
	return b.Bytes()
}

func TestProbe(t *testing.T) {
	frameTime := 1152 * time.Second / 44100
	cases := []struct {
		name   string
		data   []byte
		format string
		want   time.Duration
	}{
		{"mp3", mp3File(100, false, false), "mp3", 100 * frameTime},
		{"mp3 with tags and info frame", mp3File(50, true, true), "mp3", 50 * frameTime},
		{"wav", wavFile(48000, 2, 16, 72000), "wav", 1500 * time.Millisecond},
		{"wav mono 8 bit", wavFile(8000, 1, 8, 4000), "wav", 500 * time.Millisecond},
		{"opus", opusFile(312, 48312, 96312), "ogg", 2 * time.Second},
		{"vorbis", vorbisFile(44100, 132300), "ogg", 3 * time.Second},
	}
	for _, c := range cases {
		a, err := Probe(c.data)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if a.Format != c.format || a.Duration.Round(time.Millisecond) != c.want.Round(time.Millisecond) {
			t.Errorf("%s: got %s %v, want %s %v", c.name, a.Format, a.Duration, c.format, c.want)
		}
	}

	truncated := wavFile(48000, 2, 16, 48000)
	flac := append([]byte("fLaC"), make([]byte, 100)...)
	mp2 := mp3File(10, false, false)
	for i := 0; i < len(mp2); i += 417 {
		mp2[i+1] = 0xfd // layer II
	}
	bad := map[string][]byte{
		"empty":         {},
		"text":          []byte("hello world, this is not audio at all"),
		"flac":          flac,
		"mp2":           mp2,
		"wav no data":   truncated[:52],
		"ogg no stream": opusFile(0)[:20],
		"ogg unknown": func() []byte {
			var b bytes.Buffer
			oggPage(&b, 100, 1, []byte("fishead\x00........"))
			return b.Bytes()
		}(),
	}
	for name, data := range bad {
		if a, err := Probe(data); err == nil {
			t.Errorf("%s: accepted as %+v", name, a)
		}
	}
}

func TestNormalize(t *testing.T) {
	smile := "😀"
	thumbs := "👍🏽"
	flag := "🏳️‍🌈"
	keycap := "1️⃣"
	in, err := Normalize(SoundInput{Name: "  Air   horn ", Emoji: &smile, Volume: 80})
	if err != nil || in.Name != "Air horn" || *in.Emoji != smile {
		t.Fatalf("normalize: %+v %v", in, err)
	}
	for _, e := range []string{thumbs, flag, keycap, "★"} {
		if _, err := Normalize(SoundInput{Name: "x", Emoji: &e, Volume: 1}); err != nil {
			t.Errorf("emoji %q refused: %v", e, err)
		}
	}
	empty := " "
	if in, err := Normalize(SoundInput{Name: "x", Emoji: &empty, Volume: 100}); err != nil || in.Emoji != nil {
		t.Errorf("blank emoji: %+v %v", in, err)
	}
	long := "😀😀😀😀😀😀😀😀😀"
	for _, e := range []string{"abc", "a😀", "😀 😀", long, "1"} {
		if _, err := Normalize(SoundInput{Name: "x", Emoji: &e, Volume: 50}); err == nil {
			t.Errorf("emoji %q accepted", e)
		}
	}
	for _, c := range []SoundInput{
		{Name: "", Volume: 50},
		{Name: "123456789012345678901234567890123", Volume: 50},
		{Name: "tab\x07", Volume: 50},
		{Name: "ok", Volume: 0},
		{Name: "ok", Volume: 101},
	} {
		if _, err := Normalize(c); err == nil {
			t.Errorf("%+v accepted", c)
		}
	}
}

func TestValidateSettings(t *testing.T) {
	if _, err := Validate(Defaults()); err != nil {
		t.Fatal(err)
	}
	for _, s := range []Settings{{CooldownSeconds: 0, MaxDurationSeconds: 10}, {CooldownSeconds: 61, MaxDurationSeconds: 10},
		{CooldownSeconds: 3, MaxDurationSeconds: 0}, {CooldownSeconds: 3, MaxDurationSeconds: 31}} {
		if _, err := Validate(s); err == nil {
			t.Errorf("%+v accepted", s)
		}
	}
}

func TestCooldown(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	s := &Service{now: func() time.Time { return now }, last: map[string]time.Time{}}
	if err := s.cooldown("a", 3*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := s.cooldown("b", 3*time.Second); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Second)
	if err := s.cooldown("a", 3*time.Second); err == nil {
		t.Fatal("second sound within the cooldown")
	}
	now = now.Add(1 * time.Second)
	if err := s.cooldown("a", 3*time.Second); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Minute)
	if err := s.cooldown("a", 3*time.Second); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.last["b"]; ok {
		t.Fatal("old entries are not pruned")
	}
}
