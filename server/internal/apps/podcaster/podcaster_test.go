package podcaster

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/pion/rtp"

	"github.com/ArgonHC/Helium/server/internal/apps/soundboard"
)

func TestOpusSamples(t *testing.T) {
	cases := []struct {
		pkt  []byte
		want int
	}{
		{silenceFrame, 960},             // CELT 20 ms, one frame
		{[]byte{0x00, 0x01}, 480},       // SILK NB 10 ms
		{[]byte{0x18, 0x01}, 2880},      // SILK NB 60 ms
		{[]byte{0x09 | 1, 1, 2}, 1920},  // SILK NB 20 ms, two frames
		{[]byte{0x78 | 3, 3, 0}, 2880},  // hybrid FB 20 ms, three frames
		{[]byte{0xE0 | 3, 48, 0}, 5760}, // CELT 2.5 ms x 48 = 120 ms
		{[]byte{0xE0 | 3, 49}, 0},       // more than 120 ms
		{[]byte{0x03}, 0},               // code 3 without frame count
		{nil, 0},
	}
	for _, c := range cases {
		if got := opusSamples(c.pkt); got != c.want {
			t.Errorf("opusSamples(% x) = %d, want %d", c.pkt, got, c.want)
		}
	}
}

// oggPackets returns the audio packets of an Ogg Opus stream.
func oggPackets(t *testing.T, data []byte) [][]byte {
	t.Helper()
	var out [][]byte
	var pending []byte
	n := 0
	for len(data) >= 27 {
		segs := data[27 : 27+int(data[26])]
		body := data[27+len(segs):]
		off := 0
		for _, s := range segs {
			pending = append(pending, body[off:off+int(s)]...)
			off += int(s)
			if s < 255 {
				if n >= 2 {
					out = append(out, pending)
				}
				n++
				pending = nil
			}
		}
		data = body[off:]
	}
	return out
}

func TestOggRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	w, err := newOggWriter(&buf, 7, 2, []string{"ENCODER=Helium", "ALBUM=Folge 1"})
	if err != nil {
		t.Fatal(err)
	}
	big := bytes.Repeat([]byte{0xFC}, 600) // needs three lacing values
	for i := range 120 {
		p := []byte{0xFC, byte(i)}
		if i == 5 {
			p = big
		}
		if err := w.writePacket(p, 960); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.silence(120*960 + 2*960 + 100); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	info, err := readOgg(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if info.Channels != 2 || len(info.Comments) != 2 || info.Comments[1] != "ALBUM=Folge 1" || !info.EOS {
		t.Fatalf("unexpected header: %+v", info)
	}
	if info.Packets != 122 || info.Granule != 122*960 {
		t.Fatalf("packets %d, granule %d", info.Packets, info.Granule)
	}
	pkts := oggPackets(t, buf.Bytes())
	if len(pkts) != 122 || !bytes.Equal(pkts[5], big) || pkts[7][1] != 7 || !bytes.Equal(pkts[121], silenceFrame) {
		t.Fatalf("packets do not round-trip (%d)", len(pkts))
	}

	// A file cut in the middle of a page (crash) still reads up to its last
	// complete page.
	cut := buf.Bytes()[:buf.Len()-40]
	info, err = readOgg(bytes.NewReader(cut))
	if err != nil || info.EOS || info.Granule == 0 || info.Granule >= 122*960 {
		t.Fatalf("truncated file: %+v, %v", info, err)
	}
	// A damaged page is reported.
	bad := bytes.Clone(buf.Bytes())
	bad[len(bad)/2] ^= 0xFF
	if _, err := readOgg(bytes.NewReader(bad)); err == nil {
		t.Fatal("damaged file accepted")
	}
	if _, err := readOgg(bytes.NewReader([]byte("OggS"))); err == nil {
		t.Fatal("file without headers accepted")
	}
}

func pkt(ssrc uint32, seq uint16, ts uint32, payload []byte) *rtp.Packet {
	return &rtp.Packet{Header: rtp.Header{SSRC: ssrc, SequenceNumber: seq, Timestamp: ts}, Payload: payload}
}

func TestRecorderAlignment(t *testing.T) {
	dir := t.TempDir()
	start := time.Date(2026, 12, 19, 20, 0, 0, 0, time.UTC)
	r, err := newRecorder(dir, start, 1, "Folge 1", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	const alice, bob, carol = "0193e4a0-0000-7000-8000-00000000000a", "0193e4a0-0000-7000-8000-00000000000b", "0193e4a0-0000-7000-8000-00000000000c"
	voice := []byte{0xFC, 0x01, 0x02} // CELT FB 20 ms
	at := func(ms int) time.Time { return start.Add(time.Duration(ms) * time.Millisecond) }

	// Alice speaks from 100 ms for one second, pauses 500 ms (no packets,
	// RTP clock continues) and says one more packet.
	var seq uint16 = 1000
	ts := uint32(4_294_960_000) // wraps around during the recording
	for i := range 50 {
		r.WriteAudio(alice, pkt(1, seq, ts, voice), at(100+20*i))
		seq++
		ts += 960
	}
	r.WriteAudio(alice, pkt(1, seq-1, ts-960, voice), at(1100)) // duplicate
	ts += 25 * 960
	r.WriteAudio(alice, pkt(1, seq+25, ts, voice), at(1600))

	// Bob joins after two seconds; his RTP clock starts anywhere.
	r.WriteAudio(bob, pkt(9, 5, 123, voice), at(2000))
	r.WriteAudio(bob, pkt(9, 6, 123+960, voice), at(2020))
	// Bob's browser restarts the stream (new SSRC): realigned to the clock.
	r.WriteAudio(bob, pkt(10, 1, 999, voice), at(3000))
	// A broken packet is ignored.
	r.WriteAudio(bob, pkt(10, 2, 999+960, nil), at(3020))

	order, err := r.Close()
	if err != nil {
		t.Fatal(err)
	}
	if len(order) != 2 || order[0] != alice || order[1] != bob {
		t.Fatalf("order %v", order)
	}
	if got := recoverSpeakers(dir); len(got) != 2 || got[0] != alice {
		t.Fatalf("recoverSpeakers = %v", got)
	}
	// Writes after Close are ignored.
	r.WriteAudio(carol, pkt(3, 1, 1, voice), at(4000))

	positions := func(user string) []int64 {
		raw, err := os.ReadFile(trackPath(dir, user))
		if err != nil {
			t.Fatal(err)
		}
		var out []int64
		var pos int64
		for _, p := range oggPackets(t, raw) {
			if !bytes.Equal(p, silenceFrame) {
				out = append(out, pos)
			}
			pos += int64(opusSamples(p))
		}
		return out
	}
	a := positions(alice)
	if len(a) != 51 || a[0] != 4800 || a[49] != 4800+49*960 || a[50] != 4800+75*960 {
		t.Fatalf("alice at %v", a)
	}
	b := positions(bob)
	if len(b) != 3 || b[0] != 96000 || b[1] != 96960 || b[2] != 144000 {
		t.Fatalf("bob at %v", b)
	}
	if _, err := os.Stat(trackPath(dir, carol)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("track written after close")
	}
	n, err := trackDuration(trackPath(dir, bob))
	if err != nil || n != 144000+960 {
		t.Fatalf("bob duration %d, %v", n, err)
	}
}

func TestMix(t *testing.T) {
	if _, _, err := mixTools(); err != nil {
		t.Skip("opusdec or lame not installed")
	}
	dir := t.TempDir()
	start := time.Now()
	r, err := newRecorder(dir, start, 1, "", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	for i := range 100 { // 2 s
		r.WriteAudio("a", pkt(1, uint16(i), uint32(i*960), silenceFrame), start.Add(time.Duration(i)*20*time.Millisecond))
	}
	for i := range 50 { // 1 s, starting at 2.5 s
		r.WriteAudio("b", pkt(2, uint16(i), uint32(i*960), silenceFrame), start.Add(2500*time.Millisecond+time.Duration(i)*20*time.Millisecond))
	}
	order, err := r.Close()
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "mix.mp3")
	if err := mix(context.Background(), []string{trackPath(dir, order[0]), trackPath(dir, order[1])}, 1, out); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	a, err := soundboard.Probe(data)
	if err != nil {
		t.Fatal(err)
	}
	// 3.5 s plus up to one MP3 frame of padding.
	if a.Format != "mp3" || a.Duration < 3480*time.Millisecond || a.Duration > 3600*time.Millisecond {
		t.Fatalf("mix: %+v", a)
	}
	if err := mix(context.Background(), []string{filepath.Join(dir, "missing.opus")}, 1, out); err == nil {
		t.Fatal("missing track mixed")
	}
}

func TestSoftClip(t *testing.T) {
	for _, x := range []float64{0, 0.5, -0.9} {
		if softClip(x) != x {
			t.Errorf("softClip(%v) changed a quiet sample", x)
		}
	}
	for _, x := range []float64{1.2, 3, -5} {
		if y := softClip(x); y > 1 || y < -1 || (y > 0) != (x > 0) {
			t.Errorf("softClip(%v) = %v", x, y)
		}
	}
}

func TestNormalizeTitle(t *testing.T) {
	str := func(s string) *string { return &s }
	if got, err := NormalizeTitle(str("  Folge   12:\tGäste ")); err != nil || *got != "Folge 12: Gäste" {
		t.Fatalf("got %v, %v", got, err)
	}
	if got, err := NormalizeTitle(str("   ")); err != nil || got != nil {
		t.Fatalf("blank title: %v, %v", got, err)
	}
	if got, err := NormalizeTitle(nil); err != nil || got != nil {
		t.Fatal("nil title")
	}
	for _, bad := range []string{string(bytes.Repeat([]byte("x"), 101)), "a\x00b", "a\u202eb", "\xff"} {
		if _, err := NormalizeTitle(str(bad)); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestValidateSettings(t *testing.T) {
	if _, err := Validate(Defaults()); err != nil {
		t.Fatal(err)
	}
	for _, s := range []Settings{{9, 30}, {721, 30}, {60, -1}, {60, 366}} {
		if _, err := Validate(s); err == nil {
			t.Errorf("accepted %+v", s)
		}
	}
	if _, err := Validate(Settings{MaxDurationMinutes: 720, RetentionDays: 0}); err != nil {
		t.Fatal(err)
	}
}

func TestSafeName(t *testing.T) {
	cases := map[string]string{
		`Talk: "A/B" <1>?`: "Talk_ _A_B_ _1__",
		"  ..  ":           "Recording",
		"Lena\u202e":       "Lena_",
		"Gäste 2026-12-19": "Gäste 2026-12-19",
	}
	for in, want := range cases {
		if got := safeName(in); got != want {
			t.Errorf("safeName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestReadOpusencFile(t *testing.T) {
	// readOgg checks the page checksums, so reading a file made by opusenc
	// verifies the CRC implementation (when the tool is installed).
	opusenc, err := exec.LookPath("opusenc")
	if err != nil {
		t.Skip("opusenc not installed")
	}
	dir := t.TempDir()
	wav := filepath.Join(dir, "in.wav")
	var b bytes.Buffer
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, uint32(36+9600))
	b.WriteString("WAVEfmt ")
	for _, v := range []any{uint32(16), uint16(1), uint16(1), uint32(48000), uint32(96000), uint16(2), uint16(16)} {
		_ = binary.Write(&b, binary.LittleEndian, v)
	}
	b.WriteString("data")
	_ = binary.Write(&b, binary.LittleEndian, uint32(9600))
	b.Write(make([]byte, 9600))
	if err := os.WriteFile(wav, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out.opus")
	if err := exec.Command(opusenc, "--quiet", wav, out).Run(); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	info, err := readOgg(f)
	if err != nil || info.Channels != 1 || info.Packets == 0 || !info.EOS {
		t.Fatalf("reading an opusenc file: %+v, %v", info, err)
	}
}
