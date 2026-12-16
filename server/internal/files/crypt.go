package files

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// Encrypted blob format (version 1):
//
//	"HEF1" | chunk 0 | chunk 1 | ... | chunk n
//
// Every chunk holds up to 64 KiB of plaintext sealed with AES-256-GCM
// (16-byte tag). The nonce is the 96-bit big-endian chunk index; it is
// unique because every file has its own random data key. The additional
// data binds the chunk to the file id, its index and whether it is the last
// chunk, which prevents reordering, swapping between files and truncation.
const (
	magic      = "HEF1"
	chunkPlain = 64 << 10
	tagSize    = 16
	chunkFull  = chunkPlain + tagSize
)

var errCorrupt = errors.New("files: encrypted blob is corrupt")

func chunkNonce(i uint64) []byte {
	n := make([]byte, 12)
	binary.BigEndian.PutUint64(n[4:], i)
	return n
}

func chunkAAD(fileID string, i uint64, last bool) []byte {
	b := make([]byte, 0, len(fileID)+9)
	b = append(b, fileID...)
	b = binary.BigEndian.AppendUint64(b, i)
	if last {
		b = append(b, 1)
	} else {
		b = append(b, 0)
	}
	return b
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// encryptStream copies plaintext of known size from r to w in the format above.
func encryptStream(w io.Writer, r io.Reader, size int64, key []byte, fileID string) error {
	gcm, err := newGCM(key)
	if err != nil {
		return err
	}
	if _, err := io.WriteString(w, magic); err != nil {
		return err
	}
	chunks := numChunks(size)
	buf := make([]byte, chunkPlain)
	out := make([]byte, 0, chunkFull)
	for i := uint64(0); i < chunks; i++ {
		n := chunkPlain
		if rem := size - int64(i)*chunkPlain; rem < chunkPlain {
			n = int(rem)
		}
		if _, err := io.ReadFull(r, buf[:n]); err != nil {
			return fmt.Errorf("files: read plaintext: %w", err)
		}
		out = gcm.Seal(out[:0], chunkNonce(i), buf[:n], chunkAAD(fileID, i, i == chunks-1))
		if _, err := w.Write(out); err != nil {
			return err
		}
	}
	return nil
}

// numChunks returns the chunk count; an empty file has one empty chunk.
func numChunks(size int64) uint64 {
	if size == 0 {
		return 1
	}
	return uint64((size + chunkPlain - 1) / chunkPlain)
}

// decryptReader is an io.ReadSeeker over an encrypted blob, decrypting
// one chunk at a time (needed for HTTP range requests).
type decryptReader struct {
	src    io.ReaderAt
	gcm    cipher.AEAD
	fileID string
	size   int64 // plaintext size
	chunks uint64

	pos      int64
	curIndex uint64
	cur      []byte
	haveCur  bool
	raw      []byte
}

func newDecryptReader(src io.ReaderAt, blobSize int64, key []byte, fileID string) (*decryptReader, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	head := make([]byte, len(magic))
	if _, err := src.ReadAt(head, 0); err != nil || string(head) != magic {
		return nil, errCorrupt
	}
	body := blobSize - int64(len(magic))
	if body < tagSize {
		return nil, errCorrupt
	}
	full := body / chunkFull
	rest := body % chunkFull
	var size int64
	var chunks uint64
	switch {
	case rest == 0:
		chunks = uint64(full)
		size = full * chunkPlain
	case rest >= tagSize:
		chunks = uint64(full) + 1
		size = full*chunkPlain + rest - tagSize
	default:
		return nil, errCorrupt
	}
	d := &decryptReader{src: src, gcm: gcm, fileID: fileID, size: size, chunks: chunks, raw: make([]byte, chunkFull)}
	// Authenticate the last chunk up front: this detects truncation and a
	// wrong key before any byte is served.
	if err := d.load(chunks - 1); err != nil {
		return nil, err
	}
	return d, nil
}

func (d *decryptReader) load(i uint64) error {
	if d.haveCur && d.curIndex == i {
		return nil
	}
	off := int64(len(magic)) + int64(i)*chunkFull
	n := chunkFull
	if i == d.chunks-1 {
		n = int(d.size-int64(i)*chunkPlain) + tagSize
	}
	if _, err := d.src.ReadAt(d.raw[:n], off); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	plain, err := d.gcm.Open(d.cur[:0], chunkNonce(i), d.raw[:n], chunkAAD(d.fileID, i, i == d.chunks-1))
	if err != nil {
		return errCorrupt
	}
	d.cur, d.curIndex, d.haveCur = plain, i, true
	return nil
}

func (d *decryptReader) Read(p []byte) (int, error) {
	if d.pos >= d.size {
		return 0, io.EOF
	}
	i := uint64(d.pos / chunkPlain)
	if err := d.load(i); err != nil {
		return 0, err
	}
	off := d.pos - int64(i)*chunkPlain
	n := copy(p, d.cur[off:])
	d.pos += int64(n)
	return n, nil
}

func (d *decryptReader) Seek(offset int64, whence int) (int64, error) {
	var abs int64
	switch whence {
	case io.SeekStart:
		abs = offset
	case io.SeekCurrent:
		abs = d.pos + offset
	case io.SeekEnd:
		abs = d.size + offset
	default:
		return 0, errors.New("files: invalid whence")
	}
	if abs < 0 {
		return 0, errors.New("files: negative position")
	}
	d.pos = abs
	return abs, nil
}

// wrapKey encrypts a data key with the key-encryption key.
func wrapKey(kek, dataKey []byte, fileID string) ([]byte, error) {
	gcm, err := newGCM(kek)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(randReader, nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, dataKey, []byte(fileID)), nil
}

func unwrapKey(kek, wrapped []byte, fileID string) ([]byte, error) {
	gcm, err := newGCM(kek)
	if err != nil {
		return nil, err
	}
	if len(wrapped) < gcm.NonceSize()+tagSize {
		return nil, errCorrupt
	}
	key, err := gcm.Open(nil, wrapped[:gcm.NonceSize()], wrapped[gcm.NonceSize():], []byte(fileID))
	if err != nil {
		return nil, errCorrupt
	}
	return key, nil
}
