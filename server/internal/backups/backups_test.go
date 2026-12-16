package backups

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const fakeDump = `#!/bin/sh
for a in "$@"; do
	case "$a" in
		--file=*) f="${a#--file=}" ;;
		--dbname=*) d="${a#--dbname=}" ;;
	esac
done
[ "$PGPASSWORD" = "secret" ] || { echo "missing password" >&2; exit 2; }
case "$d" in *secret*|*pool_max_conns*) echo "bad dsn $d" >&2; exit 3 ;; esac
[ -n "$FAKE_DUMP_SLEEP" ] && sleep "$FAKE_DUMP_SLEEP"
[ -n "$FAKE_DUMP_FAIL" ] && { echo "connection refused" >&2; exit 1; }
printf 'PGDMP fake archive' > "$f"
`

const fakeRestore = `#!/bin/sh
head -c 5 "$2" | grep -q PGDMP || { echo "not an archive" >&2; exit 1; }
`

func newManager(t *testing.T) *Manager {
	t.Helper()
	bin := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(bin, name)
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	return New(Options{
		Dir:         filepath.Join(t.TempDir(), "backups"),
		DatabaseURL: "postgres://helium_app:secret@db:5432/helium?sslmode=disable&pool_max_conns=20",
		RootKey:     []byte("0123456789abcdef0123456789abcdef"),
		Version:     "1.2.3",
		Commit:      "abc",
		PgDump:      write("pg_dump", fakeDump),
		PgRestore:   write("pg_restore", fakeRestore),
	})
}

func waitJob(t *testing.T, m *Manager) *Job {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if j := m.Status(); j != nil && !j.Running {
			return j
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("backup did not finish")
	return nil
}

func TestCreateAndList(t *testing.T) {
	m := newManager(t)
	list, err := m.List()
	if err != nil || len(list) != 0 {
		t.Fatalf("empty dir: %v %v", list, err)
	}
	job, err := m.Start()
	if err != nil {
		t.Fatal(err)
	}
	if !ValidName(job.Name) || !strings.HasPrefix(job.Name, "manual-") {
		t.Fatalf("unexpected name %q", job.Name)
	}
	if j := waitJob(t, m); j.Error != "" {
		t.Fatalf("job failed: %s", j.Error)
	}
	list, err = m.List()
	if err != nil || len(list) != 1 {
		t.Fatalf("list: %v %v", list, err)
	}
	b := list[0]
	if !b.Complete || b.Source != "admin-panel" || b.Version != "1.2.3" || b.IncludesUploads || b.IncludesConfig {
		t.Fatalf("unexpected info %+v", b)
	}
	if b.DatabaseBytes != int64(len("PGDMP fake archive")) || b.TotalBytes <= b.DatabaseBytes {
		t.Fatalf("sizes %+v", b)
	}

	// SHA256SUMS matches the files (format of `sha256sum ./file`).
	dir := filepath.Join(m.Dir(), b.Name)
	sums, err := os.ReadFile(filepath.Join(dir, "SHA256SUMS"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(sums)), "\n") {
		hash, file, ok := strings.Cut(line, "  ")
		if !ok {
			t.Fatalf("bad line %q", line)
		}
		data, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != hash {
			t.Fatalf("checksum mismatch for %s", file)
		}
	}
	if st, _ := os.Stat(filepath.Join(dir, DumpFile)); st.Mode().Perm() != 0o600 {
		t.Fatalf("dump mode %v", st.Mode())
	}

	f, st, err := m.OpenDump(b.Name)
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	if st.Size() != b.DatabaseBytes {
		t.Fatal("OpenDump size mismatch")
	}
}

func TestFailedBackupIsRemoved(t *testing.T) {
	m := newManager(t)
	t.Setenv("FAKE_DUMP_FAIL", "1")
	if _, err := m.Start(); err != nil {
		t.Fatal(err)
	}
	j := waitJob(t, m)
	if !strings.Contains(j.Error, "connection refused") {
		t.Fatalf("error %q", j.Error)
	}
	if list, _ := m.List(); len(list) != 0 {
		t.Fatalf("failed backup kept: %+v", list)
	}
}

func TestOnlyOneBackupAtATime(t *testing.T) {
	m := newManager(t)
	t.Setenv("FAKE_DUMP_SLEEP", "0.5")
	job, err := m.Start()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Start(); !errors.Is(err, ErrRunning) {
		t.Fatalf("second start: %v", err)
	}
	if err := m.Delete(job.Name); !errors.Is(err, ErrRunning) {
		t.Fatalf("delete running: %v", err)
	}
	waitJob(t, m)
}

func TestScriptBackupsAndDelete(t *testing.T) {
	m := newManager(t)
	name := "scheduled-20260101-033000"
	dir := filepath.Join(m.Dir(), name)
	if err := os.MkdirAll(filepath.Join(dir, "config"), 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := `{"format":1,"kind":"scheduled","created_at":"2026-01-01T03:30:05Z","version":"1.0.0","commit":"x","database":"helium","includes_uploads":true}`
	for file, body := range map[string]string{"manifest.json": manifest, DumpFile: "PGDMP", "uploads.tar.gz": "tar", "config/VERSION": "1.0.0"} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Not backups: wrong names and plain files are ignored.
	_ = os.MkdirAll(filepath.Join(m.Dir(), "something-else"), 0o700)
	_ = os.WriteFile(filepath.Join(m.Dir(), "manual-20260101-000000"), []byte("x"), 0o600)
	// An incomplete backup (no manifest yet).
	_ = os.MkdirAll(filepath.Join(m.Dir(), "manual-20260102-000000"), 0o700)

	list, err := m.List()
	if err != nil || len(list) != 2 {
		t.Fatalf("list %+v %v", list, err)
	}
	if list[0].Name != "manual-20260102-000000" || list[0].Complete {
		t.Fatalf("incomplete backup first: %+v", list[0])
	}
	b := list[1]
	if b.Source != "script" || !b.IncludesUploads || !b.IncludesConfig || !b.Complete || b.Kind != "scheduled" ||
		!b.CreatedAt.Equal(time.Date(2026, 1, 1, 3, 30, 5, 0, time.UTC)) {
		t.Fatalf("script backup %+v", b)
	}
	if _, _, err := m.OpenDump("manual-20260102-000000"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("incomplete dump opened: %v", err)
	}
	for _, bad := range []string{"../etc", "manual-1", "weekly-20260101-000000", ""} {
		if err := m.Delete(bad); !errors.Is(err, ErrInvalidName) {
			t.Fatalf("delete %q: %v", bad, err)
		}
	}
	if err := m.Delete("manual-20250101-000000"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete missing: %v", err)
	}
	if err := m.Delete(name); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("backup not deleted")
	}
}

func TestDownloadSignature(t *testing.T) {
	m := newManager(t)
	now := time.Unix(1_800_000_000, 0)
	m.now = func() time.Time { return now }
	name := "manual-20260101-000000"
	u, exp := m.DownloadURL(name)
	if !exp.Equal(now.Add(urlLifetime)) {
		t.Fatalf("expiry %v", exp)
	}
	var expRaw, sig string
	if _, err := fmt.Sscanf(strings.SplitN(u, "?", 2)[1], "exp=%s", &expRaw); err != nil {
		t.Fatal(err)
	}
	expRaw, sig, _ = strings.Cut(expRaw, "&sig=")
	if !m.VerifyDownload(name, expRaw, sig) {
		t.Fatal("valid signature rejected")
	}
	if m.VerifyDownload("manual-20260101-000001", expRaw, sig) {
		t.Fatal("signature accepted for another backup")
	}
	tampered := "A" + sig[1:]
	if sig[0] == 'A' {
		tampered = "B" + sig[1:]
	}
	if m.VerifyDownload(name, expRaw, tampered) {
		t.Fatal("tampered signature accepted")
	}
	now = now.Add(urlLifetime + time.Second)
	if m.VerifyDownload(name, expRaw, sig) {
		t.Fatal("expired link accepted")
	}
}

func TestLibpqURL(t *testing.T) {
	dsn, pw, db, err := libpqURL("postgres://helium_app:p%40ss@postgres:5432/helium?sslmode=disable&pool_max_conns=10")
	if err != nil {
		t.Fatal(err)
	}
	if pw != "p@ss" || db != "helium" || strings.Contains(dsn, "p%40ss") || strings.Contains(dsn, "pool_") ||
		dsn != "postgres://helium_app@postgres:5432/helium?sslmode=disable" {
		t.Fatalf("dsn %q pw %q db %q", dsn, pw, db)
	}
	if _, _, _, err := libpqURL("mysql://x"); err == nil {
		t.Fatal("foreign scheme accepted")
	}
}
