package backups

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// Signatures computed with botocore (S3SigV4Auth, unsigned payload) for the
// same requests.
func TestS3Signature(t *testing.T) {
	at := time.Date(2026, 12, 18, 3, 30, 0, 0, time.UTC)
	cases := []struct {
		name   string
		s3     *S3
		method string
		target func(s *S3) *url.URL
		ctype  string
		want   string
	}{
		{
			name:   "virtual-hosted PUT",
			s3:     &S3{Endpoint: mustURL(t, "https://s3.eu-central-1.amazonaws.com"), Bucket: "backups", Prefix: "helium/"},
			method: http.MethodPut,
			target: func(s *S3) *url.URL { return s.objectURL(s.key("scheduled-20261218-030000.tar")) },
			ctype:  "application/octet-stream",
			want:   "SignedHeaders=content-type;host;x-amz-content-sha256;x-amz-date, Signature=67324399b70ee18793d83b345afb6d8f248382ca1f747a807ac24c675d46cde4",
		},
		{
			name:   "path-style list",
			s3:     &S3{Endpoint: mustURL(t, "https://minio.example.com:9000"), Bucket: "backups", Prefix: "helium/", PathStyle: true},
			method: http.MethodGet,
			target: func(s *S3) *url.URL {
				u := s.objectURL("")
				u.RawQuery = url.Values{"list-type": {"2"}, "prefix": {"helium/"}, "delimiter": {"/"}, "continuation-token": {"a+b="}}.Encode()
				return u
			},
			want: "SignedHeaders=host;x-amz-content-sha256;x-amz-date, Signature=fe467c9293900c51c9c76085794cdc4ea277104da08c4749ca2d1cdce990e728",
		},
	}
	for _, c := range cases {
		c.s3.Region, c.s3.AccessKey, c.s3.SecretKey = "eu-central-1", "AKIDEXAMPLE", "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY"
		req, err := http.NewRequest(c.method, c.target(c.s3).String(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if c.ctype != "" {
			req.Header.Set("Content-Type", c.ctype)
		}
		c.s3.sign(req, at)
		want := "AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/20261218/eu-central-1/s3/aws4_request, " + c.want
		if got := req.Header.Get("Authorization"); got != want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, want)
		}
	}
}

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestArchiveSize(t *testing.T) {
	m, name := scheduledBackup(t)
	dir := filepath.Join(m.dir, name)
	var buf bytes.Buffer
	if err := writeArchive(&buf, dir, name, time.Now()); err != nil {
		t.Fatal(err)
	}
	var sizes []int64
	for _, f := range archiveFiles {
		st, _ := os.Stat(filepath.Join(dir, f))
		sizes = append(sizes, st.Size())
	}
	if got := archiveSize(sizes); got != int64(buf.Len()) {
		t.Fatalf("archiveSize = %d, archive has %d bytes", got, buf.Len())
	}
}

func scheduledBackup(t *testing.T) (*Manager, string) {
	t.Helper()
	m := newManager(t)
	name, err := m.CreateScheduled(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return m, name
}

// memStore is an in-memory bucket or WebDAV folder.
type memStore struct {
	mu      sync.Mutex
	objects map[string][]byte
	folder  bool
}

func (s *memStore) names(prefix string) []string {
	var out []string
	for k := range s.objects {
		if rest, ok := strings.CutPrefix(k, prefix); ok && !strings.Contains(rest, "/") {
			out = append(out, rest)
		}
	}
	sort.Strings(out)
	return out
}

// fakeS3 serves path-style requests for bucket "bkt" and checks that every
// request is signed.
func fakeS3(t *testing.T, st *memStore) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=AK/") || r.Header.Get("X-Amz-Content-Sha256") != unsignedPayload {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		key, ok := strings.CutPrefix(r.URL.Path, "/bkt/")
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		st.mu.Lock()
		defer st.mu.Unlock()
		switch r.Method {
		case http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			if int64(len(body)) != r.ContentLength {
				t.Errorf("body %d bytes, Content-Length %d", len(body), r.ContentLength)
			}
			st.objects[key] = body
		case http.MethodDelete:
			delete(st.objects, key)
			w.WriteHeader(http.StatusNoContent)
		case http.MethodGet:
			prefix := r.URL.Query().Get("prefix")
			var b strings.Builder
			b.WriteString(`<ListBucketResult><IsTruncated>false</IsTruncated>`)
			for _, n := range st.names(prefix) {
				fmt.Fprintf(&b, "<Contents><Key>%s%s</Key></Contents>", prefix, n)
			}
			b.WriteString(`</ListBucketResult>`)
			_, _ = io.WriteString(w, b.String())
		}
	}))
}

func TestS3UploadAndPrune(t *testing.T) {
	st := &memStore{objects: map[string][]byte{}}
	srv := fakeS3(t, st)
	defer srv.Close()
	m, name := scheduledBackup(t)
	s3 := &S3{Endpoint: mustURL(t, srv.URL), Region: "us-east-1", Bucket: "bkt", Prefix: "helium/", AccessKey: "AK", SecretKey: "SK", PathStyle: true}
	ctx := context.Background()
	if err := TestRemote(ctx, s3); err != nil {
		t.Fatal(err)
	}
	if err := m.Upload(ctx, s3, name); err != nil {
		t.Fatal(err)
	}
	archive := st.objects["helium/"+name+".tar"]
	tr := tar.NewReader(bytes.NewReader(archive))
	var files []string
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, h.Name)
	}
	want := []string{name + "/", name + "/database.dump", name + "/manifest.json", name + "/SHA256SUMS"}
	if strings.Join(files, ",") != strings.Join(want, ",") {
		t.Fatalf("archive holds %v", files)
	}
	for _, old := range []string{"scheduled-20250101-000000.tar", "scheduled-20250102-000000.tar", "manual-20250101-000000.tar"} {
		st.objects["helium/"+old] = []byte("x")
	}
	deleted, err := PruneRemote(ctx, s3, ScheduledKind, 2)
	if err != nil || len(deleted) != 1 || deleted[0] != "scheduled-20250101-000000.tar" {
		t.Fatalf("pruned %v, %v", deleted, err)
	}
	if _, ok := st.objects["helium/manual-20250101-000000.tar"]; !ok {
		t.Fatal("other kinds must stay")
	}
}

// fakeWebDAV serves one folder /dav/ (created with MKCOL).
func fakeWebDAV(st *memStore) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "me" || p != "pw" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		st.mu.Lock()
		defer st.mu.Unlock()
		name := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/dav"), "/")
		switch r.Method {
		case "MKCOL":
			st.folder = true
			w.WriteHeader(http.StatusCreated)
		case "PROPFIND":
			if !st.folder {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.WriteHeader(http.StatusMultiStatus)
			var b strings.Builder
			b.WriteString(`<d:multistatus xmlns:d="DAV:"><d:response><d:href>/dav/</d:href><d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop></d:propstat></d:response>`)
			for _, n := range st.names("") {
				fmt.Fprintf(&b, `<d:response><d:href>/dav/%s</d:href><d:propstat><d:prop><d:resourcetype/></d:prop></d:propstat></d:response>`, n)
			}
			b.WriteString(`</d:multistatus>`)
			_, _ = io.WriteString(w, b.String())
		case http.MethodPut:
			if !st.folder {
				w.WriteHeader(http.StatusConflict)
				return
			}
			body, _ := io.ReadAll(r.Body)
			st.objects[name] = body
			w.WriteHeader(http.StatusCreated)
		case http.MethodDelete:
			delete(st.objects, name)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
}

func TestWebDAVUploadAndPrune(t *testing.T) {
	st := &memStore{objects: map[string][]byte{}}
	srv := fakeWebDAV(st)
	defer srv.Close()
	m, name := scheduledBackup(t)
	dav := &WebDAV{URL: mustURL(t, srv.URL+"/dav/"), Username: "me", Password: "pw"}
	ctx := context.Background()
	if err := TestRemote(ctx, dav); err != nil {
		t.Fatal(err)
	}
	if err := m.Upload(ctx, dav, name); err != nil {
		t.Fatal(err)
	}
	st.objects["scheduled-20250101-000000.tar"] = []byte("x")
	deleted, err := PruneRemote(ctx, dav, ScheduledKind, 1)
	if err != nil || len(deleted) != 1 || deleted[0] != "scheduled-20250101-000000.tar" {
		t.Fatalf("pruned %v, %v", deleted, err)
	}
	if got := st.names(""); len(got) != 1 || got[0] != name+".tar" {
		t.Fatalf("folder holds %v", got)
	}
	bad := &WebDAV{URL: dav.URL, Username: "me", Password: "wrong"}
	if err := TestRemote(ctx, bad); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("wrong password: %v", err)
	}
}

func TestPruneLocal(t *testing.T) {
	m := newManager(t)
	// The oldest scheduled backup comes from backup.sh and is not pruned.
	for _, n := range []string{"scheduled-20241231-000000", "scheduled-20250101-000000", "scheduled-20250102-000000", "scheduled-20250103-000000", "manual-20250101-000000"} {
		dir := filepath.Join(m.dir, n)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if n != "scheduled-20241231-000000" {
			if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(`{"format":1,"source":"schedule"}`), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	deleted, err := m.Prune(ScheduledKind, ScheduleSource, 2)
	if err != nil || len(deleted) != 1 || deleted[0] != "scheduled-20250101-000000" {
		t.Fatalf("pruned %v, %v", deleted, err)
	}
	if list, _ := m.List(); len(list) != 4 {
		t.Fatalf("left %d backups", len(list))
	}
}
