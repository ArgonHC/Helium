package files

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"testing"
	"time"
)

func TestEncryptDecryptRoundTrip(t *testing.T) {
	key := make([]byte, 32)
	rand.Read(key)
	for _, size := range []int{0, 1, chunkPlain - 1, chunkPlain, chunkPlain + 1, 3*chunkPlain + 17} {
		plain := make([]byte, size)
		rand.Read(plain)
		var blob bytes.Buffer
		if err := encryptStream(&blob, bytes.NewReader(plain), int64(size), key, "file-a"); err != nil {
			t.Fatal(err)
		}
		dr, err := newDecryptReader(bytes.NewReader(blob.Bytes()), int64(blob.Len()), key, "file-a")
		if err != nil {
			t.Fatalf("size %d: %v", size, err)
		}
		if dr.size != int64(size) {
			t.Fatalf("size %d: decoded size %d", size, dr.size)
		}
		got, err := io.ReadAll(dr)
		if err != nil || !bytes.Equal(got, plain) {
			t.Fatalf("size %d: round trip mismatch (%v)", size, err)
		}
		if size > 10 {
			off := int64(size / 2)
			if _, err := dr.Seek(off, io.SeekStart); err != nil {
				t.Fatal(err)
			}
			part := make([]byte, 5)
			if _, err := io.ReadFull(dr, part); err != nil || !bytes.Equal(part, plain[off:off+5]) {
				t.Fatalf("size %d: seek read mismatch", size)
			}
		}
		// Bound to the file id.
		if wrong, err := newDecryptReader(bytes.NewReader(blob.Bytes()), int64(blob.Len()), key, "file-b"); err == nil {
			if _, err := io.ReadAll(wrong); err == nil {
				t.Fatalf("size %d: decrypted with wrong file id", size)
			}
		}
	}
}

func TestTruncationDetected(t *testing.T) {
	key := make([]byte, 32)
	plain := make([]byte, 2*chunkPlain+5)
	var blob bytes.Buffer
	if err := encryptStream(&blob, bytes.NewReader(plain), int64(len(plain)), key, "f"); err != nil {
		t.Fatal(err)
	}
	cut := blob.Bytes()[:len(magic)+2*chunkFull] // drop the last chunk
	if _, err := newDecryptReader(bytes.NewReader(cut), int64(len(cut)), key, "f"); err == nil {
		t.Fatal("truncated blob opened without error")
	}
}

func TestWrapKey(t *testing.T) {
	kek := make([]byte, 32)
	rand.Read(kek)
	dk := []byte("0123456789abcdef0123456789abcdef")
	w, err := wrapKey(kek, dk, "id1")
	if err != nil {
		t.Fatal(err)
	}
	got, err := unwrapKey(kek, w, "id1")
	if err != nil || !bytes.Equal(got, dk) {
		t.Fatal("unwrap failed")
	}
	if _, err := unwrapKey(kek, w, "id2"); err == nil {
		t.Fatal("unwrapped with wrong id")
	}
}

func testImage(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 100, 255})
		}
	}
	return img
}

// exifSegment builds an APP1 EXIF segment with an orientation tag and a
// fake GPS marker string.
func exifSegment(orientation uint16) []byte {
	tiff := []byte("MM\x00\x2a\x00\x00\x00\x08")
	tiff = binary.BigEndian.AppendUint16(tiff, 1) // one IFD entry
	tiff = binary.BigEndian.AppendUint16(tiff, 0x0112)
	tiff = binary.BigEndian.AppendUint16(tiff, 3) // SHORT
	tiff = binary.BigEndian.AppendUint32(tiff, 1)
	tiff = binary.BigEndian.AppendUint16(tiff, orientation)
	tiff = append(tiff, 0, 0, 0, 0, 0, 0)
	tiff = append(tiff, []byte("GPS-SECRET-LOCATION")...)
	payload := append([]byte("Exif\x00\x00"), tiff...)
	seg := []byte{0xFF, 0xE1}
	seg = binary.BigEndian.AppendUint16(seg, uint16(len(payload)+2))
	return append(seg, payload...)
}

func jpegWithExif(t *testing.T, w, h int, orientation uint16) []byte {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, testImage(w, h), nil); err != nil {
		t.Fatal(err)
	}
	b := buf.Bytes()
	out := append([]byte{}, b[:2]...)
	out = append(out, exifSegment(orientation)...)
	out = append(out, 0xFF, 0xFE, 0x00, 0x08, 'n', 'o', 't', 'e', '!', '!') // COM
	return append(out, b[2:]...)
}

func TestStripJPEG(t *testing.T) {
	in := jpegWithExif(t, 40, 20, 1)
	if jpegOrientation(in) != 1 {
		t.Fatal("orientation parse")
	}
	out, err := stripMetadata("image/jpeg", in)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, []byte("GPS-SECRET")) || bytes.Contains(out, []byte("note!!")) {
		t.Fatal("metadata survived")
	}
	if _, err := jpeg.Decode(bytes.NewReader(out)); err != nil {
		t.Fatalf("stripped JPEG does not decode: %v", err)
	}
}

func TestStripJPEGRotates(t *testing.T) {
	in := jpegWithExif(t, 40, 20, 6)
	if jpegOrientation(in) != 6 {
		t.Fatalf("orientation = %d", jpegOrientation(in))
	}
	out, err := stripMetadata("image/jpeg", in)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(out))
	if err != nil || cfg.Width != 20 || cfg.Height != 40 {
		t.Fatalf("rotation not applied: %+v %v", cfg, err)
	}
	if bytes.Contains(out, []byte("GPS-SECRET")) {
		t.Fatal("metadata survived re-encode")
	}
}

func pngChunk(typ string, data []byte) []byte {
	c := binary.BigEndian.AppendUint32(nil, uint32(len(data)))
	c = append(c, typ...)
	c = append(c, data...)
	return binary.BigEndian.AppendUint32(c, 0) // CRC is not verified by stripPNG
}

func TestStripPNG(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, testImage(8, 8)); err != nil {
		t.Fatal(err)
	}
	b := buf.Bytes()
	ihdrEnd := len(pngSig) + 12 + 13
	in := append([]byte{}, b[:ihdrEnd]...)
	in = append(in, pngChunk("tEXt", []byte("Author\x00Secret Person"))...)
	in = append(in, b[ihdrEnd:]...)
	out, err := stripMetadata("image/png", in)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, []byte("Secret Person")) {
		t.Fatal("tEXt survived")
	}
	if _, err := png.Decode(bytes.NewReader(out)); err != nil {
		t.Fatalf("stripped PNG does not decode: %v", err)
	}
}

func TestMakeAvatar(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, testImage(600, 300)); err != nil {
		t.Fatal(err)
	}
	out, err := makeAvatar(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(out))
	if err != nil || format != "webp" || cfg.Width != avatarSize || cfg.Height != avatarSize {
		t.Fatalf("avatar: %v %s %+v", err, format, cfg)
	}
	if _, err := makeAvatar([]byte("not an image")); err == nil {
		t.Fatal("garbage accepted")
	}
}

func TestSanitizeName(t *testing.T) {
	cases := map[string]string{
		"../../etc/passwd":         "passwd",
		"C:\\Users\\x\\report.pdf": "report.pdf",
		"evil\u202Egnp.exe":        "evilgnp.exe",
		"":                         "file",
		"..":                       "file",
		"line\nbreak\".txt":        "linebreak.txt",
		"  spaced name.png  ":      "spaced name.png",
	}
	for in, want := range cases {
		if got := sanitizeName(in); got != want {
			t.Errorf("sanitizeName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSignedURL(t *testing.T) {
	s := &Service{signKey: []byte("k"), now: time.Now}
	u := s.URL("abc")
	var id, exp, sig string
	if _, err := fmtSscanURL(u, &id, &exp, &sig); err != nil {
		t.Fatal(err)
	}
	if !s.VerifyURL("abc", exp, sig) {
		t.Fatal("valid signature rejected")
	}
	if s.VerifyURL("abd", exp, sig) {
		t.Fatal("signature accepted for other file")
	}
	s.now = func() time.Time { return time.Now().Add(3 * time.Hour) }
	if s.VerifyURL("abc", exp, sig) {
		t.Fatal("expired signature accepted")
	}
}

func fmtSscanURL(u string, id, exp, sig *string) (int, error) {
	const prefix = "/api/files/"
	rest := u[len(prefix):]
	q := bytes.IndexByte([]byte(rest), '?')
	*id = rest[:q]
	parts := bytes.Split([]byte(rest[q+1:]), []byte("&"))
	*exp = string(parts[0][len("exp="):])
	*sig = string(parts[1][len("sig="):])
	return 3, nil
}

func TestStorageKey(t *testing.T) {
	id := "01936f8e-1234-7abc-8def-0123456789ab"
	k := storageKey(id)
	if k != "ab/89/"+id || !storageKeyRegexp.MatchString(k) {
		t.Fatalf("storageKey = %s", k)
	}
}

func TestParseClamReply(t *testing.T) {
	if parseClamReply([]byte("stream: OK\x00")) != nil {
		t.Fatal("OK not clean")
	}
	err := parseClamReply([]byte("stream: Eicar-Signature FOUND\x00"))
	if ie, ok := err.(*ErrInfected); !ok || ie.Signature != "Eicar-Signature" {
		t.Fatalf("infected parse: %v", err)
	}
	if parseClamReply([]byte("INSTREAM size limit exceeded. ERROR")) == nil {
		t.Fatal("error reply treated as clean")
	}
}

func TestMakeEmoji(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, testImage(600, 300)); err != nil {
		t.Fatal(err)
	}
	out, err := makeEmoji(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(out))
	if err != nil || format != "webp" || cfg.Width != emojiSize || cfg.Height != emojiSize/2 {
		t.Fatalf("emoji: %v %s %+v", err, format, cfg)
	}
	buf.Reset()
	if err := png.Encode(&buf, testImage(40, 20)); err != nil {
		t.Fatal(err)
	}
	if out, err = makeEmoji(buf.Bytes()); err != nil {
		t.Fatal(err)
	}
	if cfg, _, err = image.DecodeConfig(bytes.NewReader(out)); err != nil || cfg.Width != 40 || cfg.Height != 20 {
		t.Fatalf("small emoji was scaled: %v %+v", err, cfg)
	}
	if _, err := makeEmoji([]byte("not an image")); err == nil {
		t.Fatal("garbage accepted")
	}
}

func TestMakeServerIcon(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, testImage(1024, 512)); err != nil {
		t.Fatal(err)
	}
	out, err := makeServerIcon(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(out))
	if err != nil || format != "webp" || cfg.Width != serverIconSize || cfg.Height != serverIconSize/2 {
		t.Fatalf("icon: %v %s %+v", err, format, cfg)
	}
	if _, err := makeServerIcon([]byte("<svg></svg>")); err == nil {
		t.Fatal("SVG accepted")
	}
}

func TestMakeBanner(t *testing.T) {
	// Small banners keep their format.
	var buf bytes.Buffer
	if err := png.Encode(&buf, testImage(1500, 500)); err != nil {
		t.Fatal(err)
	}
	out, mime, ext, err := makeBanner("image/png", buf.Bytes())
	if err != nil || mime != "image/png" || ext != "png" {
		t.Fatalf("small banner: %v %s %s", err, mime, ext)
	}
	if cfg, err := png.DecodeConfig(bytes.NewReader(out)); err != nil || cfg.Width != 1500 {
		t.Fatalf("small banner changed: %v %+v", err, cfg)
	}

	// Large opaque banners become a JPEG that fits 2400x1200.
	buf.Reset()
	if err := png.Encode(&buf, testImage(4800, 1200)); err != nil {
		t.Fatal(err)
	}
	out, mime, ext, err = makeBanner("image/png", buf.Bytes())
	if err != nil || mime != "image/jpeg" || ext != "jpg" {
		t.Fatalf("large banner: %v %s %s", err, mime, ext)
	}
	if cfg, err := jpeg.DecodeConfig(bytes.NewReader(out)); err != nil || cfg.Width != bannerMaxWidth || cfg.Height != 600 {
		t.Fatalf("large banner size: %v %+v", err, cfg)
	}

	// Large transparent banners stay transparent (WebP).
	img := image.NewNRGBA(image.Rect(0, 0, 3000, 1000))
	img.Set(10, 10, color.NRGBA{255, 0, 0, 255})
	buf.Reset()
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	out, mime, _, err = makeBanner("image/png", buf.Bytes())
	if err != nil || mime != "image/webp" {
		t.Fatalf("transparent banner: %v %s", err, mime)
	}
	if cfg, format, err := image.DecodeConfig(bytes.NewReader(out)); err != nil || format != "webp" || cfg.Width != bannerMaxWidth || cfg.Height != 800 {
		t.Fatalf("transparent banner size: %v %s %+v", err, format, cfg)
	}

	if _, _, _, err := makeBanner("application/pdf", []byte("%PDF-1.7")); err == nil {
		t.Fatal("PDF accepted")
	}
}
