// Package files stores uploads on the local file system: size and quota
// checks, content sniffing, metadata stripping, optional virus scanning,
// optional encryption at rest and signed download URLs.
package files

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gabriel-vasile/mimetype"
	"github.com/google/uuid"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/keys"
	"github.com/ArgonHC/Helium/server/internal/settings"
	"github.com/ArgonHC/Helium/server/internal/store"
)

var randReader io.Reader = rand.Reader

// Purposes of uploaded files (see the files table).
const (
	PurposeAttachment  = "attachment"
	PurposeAvatar      = "avatar"
	PurposeLinkPreview = "link_preview"
	PurposeEmoji       = "emoji"
	// PurposeWoWMedia: avatars and class icons copied from Blizzard.
	PurposeWoWMedia = "wow_media"
	// PurposeSound: soundboard sounds.
	PurposeSound = "sound"
	// PurposeRecording: voice channel recordings (Podcaster app).
	PurposeRecording = "recording"
	// PurposeServerIcon: the server icon that replaces the Helium logo.
	PurposeServerIcon = "server_icon"
	// PurposeBanner: banner images on the dashboard.
	PurposeBanner = "banner"
	// PurposePnPMap: battle maps of the Pen & Paper app.
	PurposePnPMap = "pnp_map"
)

const (
	keyVersion = 1
	// Unattached uploads are deleted after this time.
	pendingTTL = 24 * time.Hour
	// Images are processed in memory; larger images are rejected because
	// their metadata could not be removed.
	maxImageBytes  = 64 << 20
	maxAvatarBytes = 10 << 20
	maxEmojiBytes  = 2 << 20
	// MaxServerIconBytes and MaxBannerBytes limit the uploaded originals.
	MaxServerIconBytes = 5 << 20
	MaxBannerBytes     = 15 << 20
	// Files the server generates (recordings) are capped here.
	maxGeneratedBytes = 64 << 30
	// Signed URLs are valid for one to two hours and stable within an hour,
	// so browsers can cache them.
	urlBucket = time.Hour
)

var (
	ErrTooLarge      = apperr.New(http.StatusRequestEntityTooLarge, "file_too_large", "The file is too large.")
	ErrQuota         = apperr.New(http.StatusRequestEntityTooLarge, "quota_exceeded", "Your storage quota is exhausted.")
	ErrServerQuota   = apperr.New(http.StatusInsufficientStorage, "server_quota_exceeded", "The server storage quota is exhausted.")
	ErrDisabled      = apperr.Forbidden("uploads_disabled", "Uploads are disabled on this server.")
	ErrBlockedType   = apperr.New(http.StatusUnsupportedMediaType, "file_type_blocked", "This file type is not allowed.")
	ErrBadImage      = apperr.New(http.StatusUnprocessableEntity, "invalid_image", "The image is invalid, too large or not supported.")
	ErrInfectedFile  = apperr.New(http.StatusUnprocessableEntity, "file_infected", "The file was rejected by the virus scanner.")
	ErrScanFailed    = apperr.New(http.StatusServiceUnavailable, "scan_unavailable", "The virus scanner is unavailable. Please try again later.")
	ErrEmpty         = apperr.Invalid("file", "The file is empty.")
	errInvalidKey    = errors.New("files: invalid storage key")
	storageKeyRegexp = regexp.MustCompile(`^[0-9a-f]{2}/[0-9a-f]{2}/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

// Service manages stored files.
type Service struct {
	store    *store.Store
	settings *settings.Service
	root     *os.Root // <data dir>/files; all access is confined to it
	tmpDir   string
	kek      []byte
	signKey  []byte
	clam     *ClamAV
	log      *slog.Logger
	now      func() time.Time
}

// Options configures the service.
type Options struct {
	DataDir    string
	RootKey    []byte // HELIUM_ENCRYPTION_KEY
	ClamAVAddr string
	Log        *slog.Logger
}

// New opens (and creates) the storage directories.
func New(st *store.Store, set *settings.Service, opt Options) (*Service, error) {
	dir := path.Join(opt.DataDir, "files")
	tmp := path.Join(opt.DataDir, "tmp")
	for _, d := range []string{dir, tmp} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, fmt.Errorf("files: create %s: %w", d, err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("files: open %s: %w", dir, err)
	}
	s := &Service{
		store:    st,
		settings: set,
		root:     root,
		tmpDir:   tmp,
		kek:      keys.Derive(opt.RootKey, keys.PurposeFilesKEK),
		signKey:  keys.Derive(opt.RootKey, keys.PurposeTokenHMAC),
		log:      opt.Log,
		now:      time.Now,
	}
	if opt.ClamAVAddr != "" {
		s.clam = &ClamAV{Addr: opt.ClamAVAddr}
	}
	return s, nil
}

// Close releases the storage root.
func (s *Service) Close() error { return s.root.Close() }

// ScannerConfigured reports whether a clamd address is configured.
func (s *Service) ScannerConfigured() bool { return s.clam != nil }

// ---------------------------------------------------------------------------
// Signed URLs
// ---------------------------------------------------------------------------

// URL returns a signed download path for a file.
func (s *Service) URL(fileID string) string {
	exp := s.now().Truncate(urlBucket).Add(2 * urlBucket).Unix()
	return "/api/files/" + fileID + "?exp=" + strconv.FormatInt(exp, 10) + "&sig=" + s.sign(fileID, exp)
}

func (s *Service) sign(fileID string, exp int64) string {
	mac := keys.HMAC(s.signKey, "file:"+fileID+":"+strconv.FormatInt(exp, 10))
	return base64.RawURLEncoding.EncodeToString(mac[:18])
}

// VerifyURL checks the signature of a download link.
func (s *Service) VerifyURL(fileID, expRaw, sig string) bool {
	exp, err := strconv.ParseInt(expRaw, 10, 64)
	if err != nil || s.now().Unix() > exp || exp > s.now().Add(3*urlBucket).Unix() {
		return false
	}
	return hmac.Equal([]byte(s.sign(fileID, exp)), []byte(sig))
}

// ---------------------------------------------------------------------------
// Upload pipeline
// ---------------------------------------------------------------------------

// UploadInput describes a new file.
type UploadInput struct {
	UploaderID *string
	Purpose    string
	Name       string
	Body       io.Reader
	// SkipQuota is set for server-owned files (link preview images).
	SkipQuota bool
	// MaxBytes overrides the configured limit when smaller (0 = setting).
	MaxBytes int64
	// Generated marks files the server produced itself (recordings): they
	// are stored while uploads are disabled and are not bound to the upload
	// size limit (only to MaxBytes), the quotas, the type block list or the
	// virus scanner.
	Generated bool
}

// Upload validates, processes and stores a file and returns its row.
// Attachments expire unless they are attached to a message within 24 hours.
func (s *Service) Upload(ctx context.Context, in UploadInput) (*store.File, error) {
	// Images the server fetches itself and the server's own branding
	// (uploaded by administrators) are stored even with uploads off.
	serverFetched := in.Purpose == PurposeLinkPreview || in.Purpose == PurposeWoWMedia || in.Generated
	branding := in.Purpose == PurposeServerIcon || in.Purpose == PurposeBanner
	if !serverFetched && !branding && !s.settings.Bool(ctx, settings.UploadsEnabled, true) {
		return nil, ErrDisabled
	}
	limit := s.settings.Int(ctx, settings.UploadsMaxFileBytes, 100<<20)
	if in.Generated {
		limit = maxGeneratedBytes
	}
	if in.Purpose == PurposeAvatar && limit > maxAvatarBytes {
		limit = maxAvatarBytes
	}
	if in.Purpose == PurposeEmoji && limit > maxEmojiBytes {
		limit = maxEmojiBytes
	}
	switch in.Purpose {
	case PurposeServerIcon:
		limit = MaxServerIconBytes
	case PurposeBanner:
		limit = MaxBannerBytes
	}
	if in.MaxBytes > 0 && in.MaxBytes < limit {
		limit = in.MaxBytes
	}

	tmp, size, err := s.spool(in.Body, limit)
	if err != nil {
		return nil, err
	}
	defer func() {
		tmp.Close()
		os.Remove(tmp.Name())
	}()
	if size == 0 {
		return nil, ErrEmpty
	}

	if !in.SkipQuota && !in.Generated {
		if err := s.checkQuota(ctx, in.UploaderID, size); err != nil {
			return nil, err
		}
	}

	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	mt, err := mimetype.DetectReader(tmp)
	if err != nil {
		return nil, err
	}
	if !in.Generated && s.blocked(ctx, mt) {
		return nil, ErrBlockedType
	}
	mime := baseMime(mt.String())
	name := sanitizeName(in.Name)

	f := store.File{
		UploaderID:   in.UploaderID,
		Purpose:      in.Purpose,
		MimeType:     mime,
		ScanStatus:   "skipped",
		OriginalName: name,
	}

	// content is either an in-memory processed image or the spooled file.
	var content io.ReadSeeker = tmp
	contentSize := size
	if in.Purpose == PurposeAvatar || in.Purpose == PurposeEmoji || branding || isProcessableImage(mime) {
		if size > maxImageBytes {
			return nil, ErrBadImage
		}
		if _, err := tmp.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
		raw, err := io.ReadAll(tmp)
		if err != nil {
			return nil, err
		}
		var out []byte
		switch in.Purpose {
		case PurposeAvatar:
			out, err = makeAvatar(raw)
			f.MimeType, f.OriginalName = "image/webp", "avatar.webp"
		case PurposeEmoji:
			out, err = makeEmoji(raw)
			f.MimeType, f.OriginalName = "image/webp", "emoji.webp"
		case PurposeServerIcon:
			out, err = makeServerIcon(raw)
			f.MimeType, f.OriginalName = "image/webp", "server-icon.webp"
		case PurposeBanner:
			var ext string
			out, f.MimeType, ext, err = makeBanner(mime, raw)
			f.OriginalName = "banner." + ext
		default:
			if _, _, err = checkDimensions(raw); err == nil {
				out, err = stripMetadata(mime, raw)
			}
		}
		if err != nil {
			return nil, ErrBadImage
		}
		w, h, err := checkDimensions(out)
		if err != nil {
			return nil, ErrBadImage
		}
		f.Width, f.Height = &w, &h
		f.MetadataStripped = true
		content = bytes.NewReader(out)
		contentSize = int64(len(out))
	}

	if s.clam != nil && !in.Generated && s.settings.Bool(ctx, settings.UploadsVirusScan, false) {
		if _, err := content.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
		switch err := s.clam.Scan(ctx, content); {
		case err == nil:
			f.ScanStatus = "clean"
		case errors.As(err, new(*ErrInfected)):
			s.log.Warn("upload rejected by virus scanner", "error", err, "uploader", deref(in.UploaderID))
			return nil, ErrInfectedFile
		default:
			s.log.Error("virus scan failed", "error", err)
			return nil, ErrScanFailed
		}
	}

	if _, err := content.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	sum := sha256.New()
	if _, err := io.Copy(sum, content); err != nil {
		return nil, err
	}
	f.SHA256 = sum.Sum(nil)
	f.SizeBytes = contentSize

	id, err := uuid.NewV7()
	if err != nil {
		return nil, err
	}
	f.ID = id.String()
	f.StorageKey = storageKey(f.ID)
	if in.Purpose == PurposeAttachment {
		exp := s.now().Add(pendingTTL)
		f.ExpiresAt = &exp
	}

	encrypt := s.settings.Bool(ctx, settings.UploadsEncryptAtRest, false)
	if _, err := content.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	wrapped, err := s.writeBlob(f.StorageKey, f.ID, content, contentSize, encrypt)
	if err != nil {
		return nil, err
	}
	if encrypt {
		v := int16(keyVersion)
		f.IsEncrypted, f.WrappedKey, f.KeyVersion = true, wrapped, &v
	}
	row, err := s.store.CreateFile(ctx, f)
	if err != nil {
		_ = s.DeleteBlob(f.StorageKey)
		return nil, err
	}
	return row, nil
}

// spool copies at most limit bytes of r into a private temporary file.
func (s *Service) spool(r io.Reader, limit int64) (*os.File, int64, error) {
	tmp, err := os.CreateTemp(s.tmpDir, "upload-*")
	if err != nil {
		return nil, 0, err
	}
	n, err := io.Copy(tmp, io.LimitReader(r, limit+1))
	if err == nil && n > limit {
		err = ErrTooLarge
	}
	if err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			err = ErrTooLarge
		}
		return nil, 0, err
	}
	return tmp, n, nil
}

func (s *Service) checkQuota(ctx context.Context, uploaderID *string, size int64) error {
	if uploaderID != nil {
		if quota := s.settings.Int(ctx, settings.UploadsUserQuotaBytes, 0); quota > 0 {
			used, err := s.store.UsedStorage(ctx, *uploaderID)
			if err != nil {
				return err
			}
			if used+size > quota {
				return ErrQuota
			}
		}
	}
	if quota := s.settings.Int(ctx, settings.UploadsServerQuotaBytes, 0); quota > 0 {
		used, err := s.store.UsedStorage(ctx, "")
		if err != nil {
			return err
		}
		if used+size > quota {
			return ErrServerQuota
		}
	}
	return nil
}

// blocked reports whether the detected type (or any of its parents, for
// example text/plain for a shell script) is on the block list.
func (s *Service) blocked(ctx context.Context, mt *mimetype.MIME) bool {
	raw, err := s.settings.Raw(ctx, settings.UploadsBlockedMimeTypes)
	if err != nil {
		return false
	}
	var list []string
	if json.Unmarshal(raw, &list) != nil {
		return false
	}
	for _, b := range list {
		for m := mt; m != nil; m = m.Parent() {
			if m.Is(b) {
				return true
			}
		}
	}
	return false
}

func isProcessableImage(mime string) bool {
	switch mime {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
		return true
	}
	return false
}

func baseMime(m string) string {
	if i := strings.IndexByte(m, ';'); i >= 0 {
		m = m[:i]
	}
	m = strings.ToLower(strings.TrimSpace(m))
	if m == "" {
		return "application/octet-stream"
	}
	return m
}

// sanitizeName keeps only the base name and removes control and
// bidirectional formatting characters.
func sanitizeName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = path.Base(name)
	if !utf8.ValidString(name) {
		name = strings.ToValidUTF8(name, "_")
	}
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '"' {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == "/" || name == ".." {
		name = "file"
	}
	for len(name) > 255 {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	return name
}

// storageKey spreads files over 65536 directories using the random tail
// of the UUIDv7.
func storageKey(id string) string {
	return id[len(id)-2:] + "/" + id[len(id)-4:len(id)-2] + "/" + id
}

// ---------------------------------------------------------------------------
// Blob storage
// ---------------------------------------------------------------------------

func (s *Service) writeBlob(key, fileID string, r io.Reader, size int64, encrypt bool) ([]byte, error) {
	if !storageKeyRegexp.MatchString(key) {
		return nil, errInvalidKey
	}
	dir := path.Dir(key)
	if err := s.root.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	partial := key + ".part"
	out, err := s.root.OpenFile(partial, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	var wrapped []byte
	err = func() error {
		if encrypt {
			dataKey := make([]byte, 32)
			if _, err := io.ReadFull(randReader, dataKey); err != nil {
				return err
			}
			if wrapped, err = wrapKey(s.kek, dataKey, fileID); err != nil {
				return err
			}
			if err := encryptStream(out, r, size, dataKey, fileID); err != nil {
				return err
			}
		} else if _, err := io.Copy(out, r); err != nil {
			return err
		}
		return out.Sync()
	}()
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = s.root.Rename(partial, key)
	}
	if err != nil {
		_ = s.root.Remove(partial)
		return nil, err
	}
	return wrapped, nil
}

// Blob is an opened file body.
type Blob struct {
	io.ReadSeeker
	Size    int64
	ModTime time.Time
	closer  io.Closer
}

// Close closes the underlying file.
func (b *Blob) Close() error { return b.closer.Close() }

// Open returns the (decrypted) content of a file.
func (s *Service) Open(f *store.File) (*Blob, error) {
	if !storageKeyRegexp.MatchString(f.StorageKey) {
		return nil, errInvalidKey
	}
	fh, err := s.root.Open(f.StorageKey)
	if err != nil {
		return nil, err
	}
	st, err := fh.Stat()
	if err != nil {
		fh.Close()
		return nil, err
	}
	if !f.IsEncrypted {
		return &Blob{ReadSeeker: fh, Size: st.Size(), ModTime: f.CreatedAt, closer: fh}, nil
	}
	if f.KeyVersion == nil || *f.KeyVersion != keyVersion {
		fh.Close()
		return nil, fmt.Errorf("files: unsupported key version")
	}
	dataKey, err := unwrapKey(s.kek, f.WrappedKey, f.ID)
	if err != nil {
		fh.Close()
		return nil, err
	}
	dr, err := newDecryptReader(fh, st.Size(), dataKey, f.ID)
	if err != nil {
		fh.Close()
		return nil, err
	}
	return &Blob{ReadSeeker: dr, Size: dr.size, ModTime: f.CreatedAt, closer: fh}, nil
}

// DeleteBlob removes a stored blob; a missing blob is not an error.
func (s *Service) DeleteBlob(key string) error {
	if !storageKeyRegexp.MatchString(key) {
		return errInvalidKey
	}
	if err := s.root.Remove(key); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// PurgeDeleted removes blobs and rows of soft-deleted files. It returns the
// number of purged files.
func (s *Service) PurgeDeleted(ctx context.Context) (int, error) {
	total := 0
	for {
		list, err := s.store.DeletedFiles(ctx, 200)
		if err != nil {
			return total, err
		}
		if len(list) == 0 {
			return total, nil
		}
		for _, f := range list {
			if err := s.DeleteBlob(f.StorageKey); err != nil {
				return total, err
			}
			if err := s.store.PurgeFile(ctx, f.ID); err != nil {
				return total, err
			}
			total++
		}
		if len(list) < 200 {
			return total, nil
		}
	}
}

// CleanTemp removes stale temporary upload files (left over after a crash).
func (s *Service) CleanTemp(olderThan time.Duration) {
	entries, err := os.ReadDir(s.tmpDir)
	if err != nil {
		return
	}
	cutoff := s.now().Add(-olderThan)
	for _, e := range entries {
		info, err := e.Info()
		if err == nil && info.ModTime().Before(cutoff) {
			os.Remove(path.Join(s.tmpDir, e.Name()))
		}
	}
}

// DiskUsage returns the number of bytes stored on disk by all files.
func (s *Service) DiskUsage(ctx context.Context) (int64, error) {
	return s.store.UsedStorage(ctx, "")
}

// Inline reports whether a MIME type may be shown inline by browsers.
// Everything else is served as an attachment.
func Inline(mime string) bool {
	switch {
	case isProcessableImage(mime):
		return true
	case strings.HasPrefix(mime, "audio/"), strings.HasPrefix(mime, "video/"):
		return true
	}
	return false
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
