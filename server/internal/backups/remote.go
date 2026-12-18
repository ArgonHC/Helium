package backups

import (
	"archive/tar"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Remote storage for off-site copies. Each backup is stored as one
// uncompressed tar archive "<name>.tar" (the dump is already compressed)
// that contains the backup directory, so it can be extracted into the
// backup directory and restored with scripts/restore.sh.
type Remote interface {
	// Put uploads an object of the given size.
	Put(ctx context.Context, name string, body io.Reader, size int64) error
	// List returns the object names below the configured prefix.
	List(ctx context.Context) ([]string, error)
	Delete(ctx context.Context, name string) error
}

// RemoteError is a failed request to the storage service.
type RemoteError struct {
	Op     string
	Status int
	Detail string
}

func (e *RemoteError) Error() string {
	if e.Detail != "" {
		return fmt.Sprintf("%s: HTTP %d: %s", e.Op, e.Status, e.Detail)
	}
	return fmt.Sprintf("%s: HTTP %d", e.Op, e.Status)
}

func remoteError(op string, resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	detail := strings.TrimSpace(string(body))
	// S3 errors are XML: keep the code and message only.
	var x struct {
		Code    string `xml:"Code"`
		Message string `xml:"Message"`
	}
	if xml.Unmarshal(body, &x) == nil && x.Code != "" {
		detail = strings.TrimSpace(x.Code + " " + x.Message)
	}
	if len(detail) > 200 {
		detail = detail[:200]
	}
	return &RemoteError{Op: op, Status: resp.StatusCode, Detail: detail}
}

// archiveFiles are the files of a server backup that are copied off-site.
var archiveFiles = []string{DumpFile, manifestFile, sumsFile}

// archiveSize returns the exact size of the tar archive written by
// writeArchive (USTAR headers, 512-byte blocks, two zero blocks at the end).
func archiveSize(sizes []int64) int64 {
	total := int64(512) // directory entry
	for _, s := range sizes {
		total += 512 + (s+511)/512*512
	}
	return total + 1024
}

// writeArchive streams the backup directory as a tar archive.
func writeArchive(w io.Writer, dir, name string, mod time.Time) error {
	tw := tar.NewWriter(w)
	if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: name + "/", Mode: 0o700, ModTime: mod, Format: tar.FormatUSTAR}); err != nil {
		return err
	}
	for _, f := range archiveFiles {
		fh, err := os.Open(filepath.Join(dir, f))
		if err != nil {
			return err
		}
		st, err := fh.Stat()
		if err == nil {
			err = tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: name + "/" + f, Mode: 0o600, Size: st.Size(), ModTime: mod, Format: tar.FormatUSTAR})
		}
		if err == nil {
			_, err = io.Copy(tw, fh)
		}
		_ = fh.Close()
		if err != nil {
			return err
		}
	}
	return tw.Close()
}

// preparer is implemented by remotes that need setup before an upload.
type preparer interface {
	Prepare(ctx context.Context) error
}

func prepare(ctx context.Context, r Remote) error {
	if p, ok := r.(preparer); ok {
		return p.Prepare(ctx)
	}
	return nil
}

// Upload copies a complete backup to the remote storage as "<name>.tar".
func (m *Manager) Upload(ctx context.Context, r Remote, name string) error {
	if !ValidName(name) {
		return ErrInvalidName
	}
	if err := prepare(ctx, r); err != nil {
		return err
	}
	info := m.inspect(name)
	if !info.Complete {
		return ErrNotFound
	}
	dir := filepath.Join(m.dir, name)
	sizes := make([]int64, len(archiveFiles))
	for i, f := range archiveFiles {
		st, err := os.Stat(filepath.Join(dir, f))
		if err != nil {
			return fmt.Errorf("backups: %s: %w", f, err)
		}
		sizes[i] = st.Size()
	}
	pr, pw := io.Pipe()
	go func() {
		pw.CloseWithError(writeArchive(pw, dir, name, info.CreatedAt))
	}()
	err := r.Put(ctx, name+".tar", pr, archiveSize(sizes))
	_ = pr.CloseWithError(errors.New("upload finished"))
	return err
}

// PruneRemote deletes the oldest remote copies of a kind so that keep
// remain (keep 0 keeps all).
func PruneRemote(ctx context.Context, r Remote, kind string, keep int) ([]string, error) {
	if keep <= 0 {
		return nil, nil
	}
	objects, err := r.List(ctx)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, o := range objects {
		base, ok := strings.CutSuffix(o, ".tar")
		if ok && ValidName(base) && strings.HasPrefix(base, kind+"-") {
			names = append(names, o)
		}
	}
	// Names end in a UTC timestamp: newest first.
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	var deleted []string
	for i := keep; i < len(names); i++ {
		if err := r.Delete(ctx, names[i]); err != nil {
			return deleted, err
		}
		deleted = append(deleted, names[i])
	}
	return deleted, nil
}

// TestRemote checks write, list and delete access with a small object.
func TestRemote(ctx context.Context, r Remote) error {
	const name = ".helium-connection-test"
	body := "Helium backup connection test\n"
	if err := prepare(ctx, r); err != nil {
		return err
	}
	if err := r.Put(ctx, name, strings.NewReader(body), int64(len(body))); err != nil {
		return err
	}
	if _, err := r.List(ctx); err != nil {
		return err
	}
	return r.Delete(ctx, name)
}

// ---------------------------------------------------------------------------
// S3-compatible storage (AWS Signature Version 4)
// ---------------------------------------------------------------------------

// S3 stores objects in a bucket of an S3-compatible service (AWS S3,
// MinIO, Cloudflare R2, Backblaze B2, Wasabi, ...).
type S3 struct {
	Endpoint  *url.URL // https://s3.eu-central-1.amazonaws.com
	Region    string
	Bucket    string
	Prefix    string // "helium/" (may be empty)
	AccessKey string
	SecretKey string
	// PathStyle addresses the bucket in the path (MinIO) instead of the
	// host name (bucket.s3.example.com).
	PathStyle bool
	Client    *http.Client
	now       func() time.Time
}

func (s *S3) objectURL(key string) *url.URL {
	u := *s.Endpoint
	u.RawQuery = ""
	base := strings.TrimSuffix(u.Path, "/")
	if s.PathStyle {
		u.Path = base + "/" + s.Bucket + "/" + key
	} else {
		u.Host = s.Bucket + "." + u.Host
		u.Path = base + "/" + key
	}
	// Send the path exactly as it is signed.
	u.RawPath = s3Escape(u.Path, false)
	return &u
}

func (s *S3) do(ctx context.Context, method string, u *url.URL, body io.Reader, size int64) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.ContentLength = size
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	now := time.Now
	if s.now != nil {
		now = s.now
	}
	s.sign(req, now().UTC())
	client := s.Client
	if client == nil {
		client = http.DefaultClient
	}
	return client.Do(req)
}

const unsignedPayload = "UNSIGNED-PAYLOAD"

// sign adds the SigV4 headers. Uploads are streamed, so the payload is not
// hashed (UNSIGNED-PAYLOAD); TLS protects its integrity in transit.
func (s *S3) sign(req *http.Request, now time.Time) {
	amzDate := now.Format("20060102T150405Z")
	day := now.Format("20060102")
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", unsignedPayload)
	headers := map[string]string{
		"host":                 req.URL.Host,
		"x-amz-content-sha256": unsignedPayload,
		"x-amz-date":           amzDate,
	}
	if ct := req.Header.Get("Content-Type"); ct != "" {
		headers["content-type"] = ct
	}
	names := make([]string, 0, len(headers))
	for k := range headers {
		names = append(names, k)
	}
	sort.Strings(names)
	var canonHeaders strings.Builder
	for _, k := range names {
		canonHeaders.WriteString(k + ":" + strings.TrimSpace(headers[k]) + "\n")
	}
	signed := strings.Join(names, ";")
	canonical := strings.Join([]string{
		req.Method,
		s3Escape(req.URL.Path, false),
		canonicalQuery(req.URL.Query()),
		canonHeaders.String(),
		signed,
		unsignedPayload,
	}, "\n")
	scope := day + "/" + s.Region + "/s3/aws4_request"
	sum := sha256.Sum256([]byte(canonical))
	toSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + hex.EncodeToString(sum[:])
	key := hmacSHA256([]byte("AWS4"+s.SecretKey), day)
	key = hmacSHA256(key, s.Region)
	key = hmacSHA256(key, "s3")
	key = hmacSHA256(key, "aws4_request")
	sig := hex.EncodeToString(hmacSHA256(key, toSign))
	req.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+s.AccessKey+"/"+scope+", SignedHeaders="+signed+", Signature="+sig)
}

func hmacSHA256(key []byte, msg string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(msg))
	return h.Sum(nil)
}

// s3Escape percent-encodes like AWS: everything except unreserved
// characters (and "/" in paths).
func s3Escape(s string, encodeSlash bool) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-', c == '_', c == '.', c == '~':
			b.WriteByte(c)
		case c == '/' && !encodeSlash:
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func canonicalQuery(q url.Values) string {
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		vals := append([]string(nil), q[k]...)
		sort.Strings(vals)
		for _, v := range vals {
			parts = append(parts, s3Escape(k, true)+"="+s3Escape(v, true))
		}
	}
	return strings.Join(parts, "&")
}

func (s *S3) key(name string) string { return s.Prefix + name }

// Put uploads one object (at most 5 GiB, the limit of a single PUT).
func (s *S3) Put(ctx context.Context, name string, body io.Reader, size int64) error {
	if size > 5<<30 {
		return errors.New("s3: backups larger than 5 GiB cannot be uploaded")
	}
	resp, err := s.do(ctx, http.MethodPut, s.objectURL(s.key(name)), body, size)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return remoteError("s3 upload", resp)
	}
	return nil
}

// List returns the object names directly below the prefix.
func (s *S3) List(ctx context.Context) ([]string, error) {
	var out []string
	token := ""
	for {
		u := s.objectURL("")
		q := url.Values{"list-type": {"2"}, "prefix": {s.Prefix}, "delimiter": {"/"}}
		if token != "" {
			q.Set("continuation-token", token)
		}
		u.RawQuery = q.Encode()
		resp, err := s.do(ctx, http.MethodGet, u, nil, 0)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusOK {
			err := remoteError("s3 list", resp)
			resp.Body.Close()
			return nil, err
		}
		var res struct {
			Contents []struct {
				Key string `xml:"Key"`
			} `xml:"Contents"`
			IsTruncated           bool   `xml:"IsTruncated"`
			NextContinuationToken string `xml:"NextContinuationToken"`
		}
		err = xml.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&res)
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("s3 list: %w", err)
		}
		for _, c := range res.Contents {
			out = append(out, strings.TrimPrefix(c.Key, s.Prefix))
		}
		if !res.IsTruncated || res.NextContinuationToken == "" {
			return out, nil
		}
		token = res.NextContinuationToken
	}
}

// Delete removes one object.
func (s *S3) Delete(ctx context.Context, name string) error {
	resp, err := s.do(ctx, http.MethodDelete, s.objectURL(s.key(name)), nil, 0)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 && resp.StatusCode != http.StatusNotFound {
		return remoteError("s3 delete", resp)
	}
	return nil
}

// ---------------------------------------------------------------------------
// WebDAV (Nextcloud, ownCloud, Synology, Hetzner Storage Box, ...)
// ---------------------------------------------------------------------------

// WebDAV stores files in a folder of a WebDAV server.
type WebDAV struct {
	URL      *url.URL // folder URL, for example https://cloud.example.com/remote.php/dav/files/me/helium/
	Username string
	Password string
	Client   *http.Client
}

func (d *WebDAV) fileURL(name string) string {
	u := *d.URL
	u.Path = strings.TrimSuffix(u.Path, "/") + "/" + name
	u.RawPath = ""
	return u.String()
}

func (d *WebDAV) do(ctx context.Context, method, target string, body io.Reader, size int64, hdr map[string]string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.ContentLength = size
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	if d.Username != "" || d.Password != "" {
		req.SetBasicAuth(d.Username, d.Password)
	}
	client := d.Client
	if client == nil {
		client = http.DefaultClient
	}
	return client.Do(req)
}

// Put uploads a file (the folder must exist, see Prepare).
func (d *WebDAV) Put(ctx context.Context, name string, body io.Reader, size int64) error {
	resp, err := d.do(ctx, http.MethodPut, d.fileURL(name), body, size, map[string]string{"Content-Type": "application/octet-stream"})
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return remoteError("webdav upload", resp)
	}
	return nil
}

func (d *WebDAV) mkcol(ctx context.Context) error {
	resp, err := d.do(ctx, "MKCOL", d.URL.String(), nil, 0, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 && resp.StatusCode != http.StatusMethodNotAllowed {
		return remoteError("webdav create folder", resp)
	}
	return nil
}

// Prepare creates the folder when it is missing.
func (d *WebDAV) Prepare(ctx context.Context) error {
	if _, err := d.List(ctx); err == nil {
		return nil
	} else if re := (*RemoteError)(nil); !errors.As(err, &re) || re.Status != http.StatusNotFound {
		return err
	}
	return d.mkcol(ctx)
}

const propfindBody = `<?xml version="1.0" encoding="utf-8"?><d:propfind xmlns:d="DAV:"><d:prop><d:resourcetype/></d:prop></d:propfind>`

// List returns the file names in the folder.
func (d *WebDAV) List(ctx context.Context) ([]string, error) {
	resp, err := d.do(ctx, "PROPFIND", d.URL.String(), strings.NewReader(propfindBody), int64(len(propfindBody)),
		map[string]string{"Depth": "1", "Content-Type": "application/xml"})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusMultiStatus {
		return nil, remoteError("webdav list", resp)
	}
	var ms struct {
		Responses []struct {
			Href       string `xml:"href"`
			Collection *struct {
			} `xml:"propstat>prop>resourcetype>collection"`
		} `xml:"response"`
	}
	if err := xml.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&ms); err != nil {
		return nil, fmt.Errorf("webdav list: %w", err)
	}
	var out []string
	for _, r := range ms.Responses {
		if r.Collection != nil {
			continue
		}
		p := r.Href
		if u, err := url.Parse(r.Href); err == nil {
			p = u.Path
		}
		out = append(out, path.Base(p))
	}
	return out, nil
}

// Delete removes a file.
func (d *WebDAV) Delete(ctx context.Context, name string) error {
	resp, err := d.do(ctx, http.MethodDelete, d.fileURL(name), nil, 0, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 && resp.StatusCode != http.StatusNotFound {
		return remoteError("webdav delete", resp)
	}
	return nil
}
