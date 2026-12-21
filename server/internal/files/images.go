package files

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/draw"
	_ "image/gif" // decoder registration
	"image/jpeg"
	_ "image/png" // decoder registration

	"github.com/HugoSmits86/nativewebp"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // decoder registration
)

const (
	maxImagePixels = 50_000_000 // decompression bomb guard
	maxImageSide   = 20_000
	avatarSize     = 256
	emojiSize      = 128
	serverIconSize = 512
	// Banners larger than this are scaled down (they span the dashboard).
	bannerMaxWidth  = 2400
	bannerMaxHeight = 1200
	bannerQuality   = 88
)

var errBadImage = errors.New("files: invalid or unsupported image")

// checkDimensions reads the image header and enforces size limits.
func checkDimensions(data []byte) (int, int, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0, errBadImage
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxImageSide || cfg.Height > maxImageSide ||
		int64(cfg.Width)*int64(cfg.Height) > maxImagePixels {
		return 0, 0, errBadImage
	}
	return cfg.Width, cfg.Height, nil
}

// stripMetadata removes EXIF, XMP, comments and text chunks from an image
// without re-encoding where possible. JPEGs with a non-default EXIF
// orientation are rotated and re-encoded so they still display upright.
func stripMetadata(mime string, data []byte) ([]byte, error) {
	switch mime {
	case "image/jpeg":
		if o := jpegOrientation(data); o > 1 && o <= 8 {
			return reencodeJPEG(data, o)
		}
		return stripJPEG(data)
	case "image/png":
		return stripPNG(data)
	case "image/gif":
		return stripGIF(data)
	case "image/webp":
		return stripWebP(data)
	}
	return nil, errBadImage
}

// ---------------------------------------------------------------------------
// JPEG
// ---------------------------------------------------------------------------

// stripJPEG drops APP1-APP15 (EXIF, XMP, Photoshop/IPTC ...) and COM
// segments but keeps APP0 (JFIF) and APP2 ICC colour profiles.
func stripJPEG(b []byte) ([]byte, error) {
	if len(b) < 4 || b[0] != 0xFF || b[1] != 0xD8 {
		return nil, errBadImage
	}
	out := make([]byte, 0, len(b))
	out = append(out, 0xFF, 0xD8)
	i := 2
	for i+4 <= len(b) {
		if b[i] != 0xFF {
			return nil, errBadImage
		}
		marker := b[i+1]
		if marker == 0xFF { // fill byte
			i++
			continue
		}
		if marker == 0xDA { // start of scan: copy the rest verbatim
			out = append(out, b[i:]...)
			return out, nil
		}
		if marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			out = append(out, b[i:i+2]...)
			i += 2
			continue
		}
		size := int(binary.BigEndian.Uint16(b[i+2:]))
		end := i + 2 + size
		if size < 2 || end > len(b) {
			return nil, errBadImage
		}
		drop := marker == 0xFE || (marker >= 0xE1 && marker <= 0xEF && !isICC(marker, b[i+4:end]))
		if !drop {
			out = append(out, b[i:end]...)
		}
		i = end
	}
	return nil, errBadImage
}

func isICC(marker byte, payload []byte) bool {
	return marker == 0xE2 && bytes.HasPrefix(payload, []byte("ICC_PROFILE\x00"))
}

// jpegOrientation returns the EXIF orientation tag (1 if absent).
func jpegOrientation(b []byte) int {
	i := 2
	for i+4 <= len(b) && b[i] == 0xFF {
		marker := b[i+1]
		if marker == 0xDA {
			return 1
		}
		size := int(binary.BigEndian.Uint16(b[i+2:]))
		end := i + 2 + size
		if size < 2 || end > len(b) {
			return 1
		}
		if marker == 0xE1 && bytes.HasPrefix(b[i+4:end], []byte("Exif\x00\x00")) {
			return exifOrientation(b[i+10 : end])
		}
		i = end
	}
	return 1
}

func exifOrientation(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var bo binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 1
	}
	off := int(bo.Uint32(t[4:]))
	if off+2 > len(t) {
		return 1
	}
	n := int(bo.Uint16(t[off:]))
	for k := 0; k < n; k++ {
		e := off + 2 + k*12
		if e+12 > len(t) {
			return 1
		}
		if bo.Uint16(t[e:]) == 0x0112 {
			return int(bo.Uint16(t[e+8:]))
		}
	}
	return 1
}

func reencodeJPEG(data []byte, orientation int) ([]byte, error) {
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, errBadImage
	}
	img = orient(img, orientation)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 92}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// orient applies an EXIF orientation (2-8).
func orient(src image.Image, o int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	swap := o >= 5
	dw, dh := w, h
	if swap {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var dx, dy int
			switch o {
			case 2:
				dx, dy = w-1-x, y
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dx, dy = x, h-1-y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			default:
				dx, dy = x, y
			}
			dst.Set(dx, dy, src.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return dst
}

// ---------------------------------------------------------------------------
// PNG
// ---------------------------------------------------------------------------

var pngSig = []byte("\x89PNG\r\n\x1a\n")

func stripPNG(b []byte) ([]byte, error) {
	if !bytes.HasPrefix(b, pngSig) {
		return nil, errBadImage
	}
	out := append(make([]byte, 0, len(b)), pngSig...)
	i := len(pngSig)
	for i+12 <= len(b) {
		n := int(binary.BigEndian.Uint32(b[i:]))
		end := i + 12 + n
		if n < 0 || end > len(b) {
			return nil, errBadImage
		}
		typ := string(b[i+4 : i+8])
		switch typ {
		case "tEXt", "zTXt", "iTXt", "eXIf", "tIME":
		default:
			out = append(out, b[i:end]...)
		}
		i = end
		if typ == "IEND" {
			return out, nil
		}
	}
	return nil, errBadImage
}

// ---------------------------------------------------------------------------
// GIF
// ---------------------------------------------------------------------------

// stripGIF removes comment extensions and application extensions other
// than the animation loop count (NETSCAPE2.0 / ANIMEXTS1.0).
func stripGIF(b []byte) ([]byte, error) {
	if len(b) < 13 || (string(b[:6]) != "GIF87a" && string(b[:6]) != "GIF89a") {
		return nil, errBadImage
	}
	out := make([]byte, 0, len(b))
	i := 13
	if b[10]&0x80 != 0 {
		i += 3 << (int(b[10]&0x07) + 1)
	}
	if i > len(b) {
		return nil, errBadImage
	}
	out = append(out, b[:i]...)
	skipBlocks := func(j int) (int, error) {
		for j < len(b) {
			n := int(b[j])
			j += 1 + n
			if n == 0 {
				return j, nil
			}
		}
		return 0, errBadImage
	}
	for i < len(b) {
		switch b[i] {
		case 0x3B: // trailer
			return append(out, 0x3B), nil
		case 0x2C: // image descriptor
			if i+10 > len(b) {
				return nil, errBadImage
			}
			j := i + 10
			if b[i+9]&0x80 != 0 {
				j += 3 << (int(b[i+9]&0x07) + 1)
			}
			j++ // LZW minimum code size
			end, err := skipBlocks(j)
			if err != nil {
				return nil, err
			}
			out = append(out, b[i:end]...)
			i = end
		case 0x21: // extension
			if i+2 > len(b) {
				return nil, errBadImage
			}
			label := b[i+1]
			end, err := skipBlocks(i + 2)
			if err != nil {
				return nil, err
			}
			keep := true
			switch label {
			case 0xFE: // comment
				keep = false
			case 0xFF: // application
				keep = i+14 <= len(b) && (string(b[i+3:i+14]) == "NETSCAPE2.0" || string(b[i+3:i+14]) == "ANIMEXTS1.0")
			}
			if keep {
				out = append(out, b[i:end]...)
			}
			i = end
		default:
			return nil, errBadImage
		}
	}
	return nil, errBadImage
}

// ---------------------------------------------------------------------------
// WebP
// ---------------------------------------------------------------------------

func stripWebP(b []byte) ([]byte, error) {
	if len(b) < 12 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
		return nil, errBadImage
	}
	out := make([]byte, 12, len(b))
	copy(out, b[:12])
	i := 12
	for i+8 <= len(b) {
		typ := string(b[i : i+4])
		n := int(binary.LittleEndian.Uint32(b[i+4:]))
		end := i + 8 + n + n%2
		if n < 0 || i+8+n > len(b) {
			return nil, errBadImage
		}
		if end > len(b) {
			end = len(b)
		}
		switch typ {
		case "EXIF", "XMP ":
		case "VP8X":
			chunk := append([]byte(nil), b[i:end]...)
			if len(chunk) > 8 {
				chunk[8] &^= 0x08 | 0x04 // EXIF and XMP flags
			}
			out = append(out, chunk...)
		default:
			out = append(out, b[i:end]...)
		}
		i = end
	}
	binary.LittleEndian.PutUint32(out[4:], uint32(len(out)-8))
	return out, nil
}

// ---------------------------------------------------------------------------
// Avatars
// ---------------------------------------------------------------------------

// makeAvatar decodes an image, crops the centre square and encodes a
// 256x256 lossless WebP without any metadata.
func makeAvatar(data []byte) ([]byte, error) {
	if _, _, err := checkDimensions(data); err != nil {
		return nil, err
	}
	src, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, errBadImage
	}
	if format == "jpeg" {
		if o := jpegOrientation(data); o > 1 && o <= 8 {
			src = orient(src, o)
		}
	}
	b := src.Bounds()
	side := min(b.Dx(), b.Dy())
	crop := image.Rect(b.Min.X+(b.Dx()-side)/2, b.Min.Y+(b.Dy()-side)/2, 0, 0)
	crop.Max = crop.Min.Add(image.Pt(side, side))
	size := min(avatarSize, side)
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, crop, draw.Src, nil)
	var buf bytes.Buffer
	if err := nativewebp.Encode(&buf, dst, nil); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// makeEmoji decodes an image and encodes it as a lossless WebP that fits
// into emojiSize x emojiSize (keeping the aspect ratio, never upscaling).
// Animations are reduced to their first frame.
func makeEmoji(data []byte) ([]byte, error) {
	src, err := decodeUpright(data)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := nativewebp.Encode(&buf, fit(src, emojiSize, emojiSize), nil); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ---------------------------------------------------------------------------
// Server icon and banners
// ---------------------------------------------------------------------------

// decodeUpright decodes an image and applies the EXIF orientation of JPEGs.
func decodeUpright(data []byte) (image.Image, error) {
	if _, _, err := checkDimensions(data); err != nil {
		return nil, err
	}
	src, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, errBadImage
	}
	if format == "jpeg" {
		if o := jpegOrientation(data); o > 1 && o <= 8 {
			src = orient(src, o)
		}
	}
	return src, nil
}

// fit scales src down (never up) so that it fits into maxW x maxH.
func fit(src image.Image, maxW, maxH int) *image.NRGBA {
	b := src.Bounds()
	scale := min(1, float64(maxW)/float64(b.Dx()), float64(maxH)/float64(b.Dy()))
	w, h := max(1, int(float64(b.Dx())*scale+0.5)), max(1, int(float64(b.Dy())*scale+0.5))
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
	return dst
}

// makeServerIcon encodes the server icon as a lossless WebP that fits into
// 512x512 (keeping the aspect ratio and transparency, never upscaling).
// Animations are reduced to their first frame.
func makeServerIcon(data []byte) ([]byte, error) {
	src, err := decodeUpright(data)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := nativewebp.Encode(&buf, fit(src, serverIconSize, serverIconSize), nil); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// makeBanner returns a dashboard banner with its MIME type and file
// extension. Images up to 2400x1200 keep their format (animated GIFs stay
// animated) and only lose their metadata. Larger images are scaled down and
// stored as JPEG, or as lossless WebP when they have transparent pixels.
func makeBanner(mime string, data []byte) ([]byte, string, string, error) {
	ext := map[string]string{"image/jpeg": "jpg", "image/png": "png", "image/gif": "gif", "image/webp": "webp"}[mime]
	if ext == "" {
		return nil, "", "", errBadImage
	}
	w, h, err := checkDimensions(data)
	if err != nil {
		return nil, "", "", err
	}
	if w <= bannerMaxWidth && h <= bannerMaxHeight {
		out, err := stripMetadata(mime, data)
		return out, mime, ext, err
	}
	src, err := decodeUpright(data)
	if err != nil {
		return nil, "", "", err
	}
	dst := fit(src, bannerMaxWidth, bannerMaxHeight)
	var buf bytes.Buffer
	if dst.Opaque() {
		if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: bannerQuality}); err != nil {
			return nil, "", "", err
		}
		return buf.Bytes(), "image/jpeg", "jpg", nil
	}
	if err := nativewebp.Encode(&buf, dst, nil); err != nil {
		return nil, "", "", err
	}
	return buf.Bytes(), "image/webp", "webp", nil
}
