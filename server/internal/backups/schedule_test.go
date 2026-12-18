package backups

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

type memSettings struct {
	mu sync.Mutex
	m  map[string]json.RawMessage
}

func (s *memSettings) Raw(_ context.Context, key string) (json.RawMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m[key], nil
}

func (s *memSettings) SetInternal(_ context.Context, key string, value any) error {
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[key] = b
	return nil
}

func TestNextRun(t *testing.T) {
	loc := time.UTC
	at := func(day, hour, minute int) time.Time { return time.Date(2026, 12, day, hour, minute, 0, 0, loc) }
	cases := []struct {
		sc    Schedule
		after time.Time
		want  time.Time
	}{
		{Schedule{IntervalHours: 24, Hour: 3}, at(18, 14, 0), at(19, 3, 0)},
		{Schedule{IntervalHours: 24, Hour: 3}, at(18, 1, 0), at(18, 3, 0)},
		{Schedule{IntervalHours: 24, Hour: 3}, at(18, 3, 0), at(19, 3, 0)},
		{Schedule{IntervalHours: 6, Hour: 3}, at(18, 1, 0), at(18, 3, 0)},
		{Schedule{IntervalHours: 6, Hour: 3}, at(18, 10, 0), at(18, 15, 0)},
		{Schedule{IntervalHours: 1, Hour: 3}, at(18, 1, 30), at(18, 2, 0)},
		{Schedule{IntervalHours: 168, Hour: 0}, at(18, 0, 0), at(25, 0, 0)},
	}
	for _, c := range cases {
		if got := c.sc.NextRun(c.after, loc); !got.Equal(c.want) {
			t.Errorf("every %dh from %d:00 after %s = %s, want %s", c.sc.IntervalHours, c.sc.Hour, c.after, got, c.want)
		}
	}
}

func TestNormalize(t *testing.T) {
	sc := DefaultSchedule
	sc.Target = TargetS3
	sc.S3 = S3Config{Endpoint: " https://s3.example.com/ ", Bucket: "backups", Prefix: "/helium/daily", AccessKey: "AK", SecretKey: "SK"}
	if err := sc.Normalize(); err != nil {
		t.Fatal(err)
	}
	if sc.S3.Endpoint != "https://s3.example.com" || sc.S3.Prefix != "helium/daily/" || sc.S3.Region != "us-east-1" {
		t.Fatalf("normalized %+v", sc.S3)
	}
	for field, mutate := range map[string]func(*Schedule){
		"interval_hours": func(s *Schedule) { s.IntervalHours = 0 },
		"s3.bucket":      func(s *Schedule) { s.S3.Bucket = "No_Caps" },
		"s3.endpoint":    func(s *Schedule) { s.S3.Endpoint = "ftp://x" },
		"s3.secret_key":  func(s *Schedule) { s.S3.SecretKey = "" },
		"webdav.url":     func(s *Schedule) { s.Target = TargetWebDAV; s.WebDAV.URL = "https://u:p@dav.example.com/" },
		"target":         func(s *Schedule) { s.Target = "ftp" },
	} {
		bad := sc
		mutate(&bad)
		var se *ScheduleError
		if err := bad.Normalize(); !errors.As(err, &se) || se.Field != field {
			t.Errorf("%s: got %v", field, err)
		}
	}
}

func TestScheduledRun(t *testing.T) {
	st := &memStore{objects: map[string][]byte{}}
	srv := fakeS3(t, st)
	defer srv.Close()
	m := newManager(t)
	set := &memSettings{m: map[string]json.RawMessage{}}
	s, err := NewScheduler(m, set, []byte("0123456789abcdef0123456789abcdef"), nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 18, 14, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	m.now = s.now
	s.loc = time.UTC
	ctx := context.Background()

	sc := DefaultSchedule
	sc.Enabled, sc.Target, sc.Keep, sc.RemoteKeep = true, TargetS3, 1, 1
	sc.S3 = S3Config{Endpoint: srv.URL, Bucket: "wrong", AccessKey: "AK", SecretKey: "top-secret", PathStyle: true}
	if _, err := s.Save(ctx, sc); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(set.m[scheduleKey]), "top-secret") {
		t.Fatal("secret stored in plain text")
	}
	loaded, err := s.Load(ctx)
	if err != nil || loaded.S3.SecretKey != "top-secret" {
		t.Fatalf("load: %+v %v", loaded.S3, err)
	}
	if next := s.Next(loaded, State{}); !next.Equal(time.Date(2026, 12, 19, 3, 0, 0, 0, time.UTC)) {
		t.Fatalf("next run %s", next)
	}

	// The fake S3 serves bucket "bkt" only: the upload fails, the backup stays.
	res := s.Run(ctx)
	if res.LastBackup == "" || res.LastError != "" || !strings.Contains(res.LastUploadError, "404") {
		t.Fatalf("run with a wrong bucket: %+v", res)
	}
	sc.S3.Bucket = "bkt"
	if _, err := s.Save(ctx, sc); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Second)
	res = s.Run(ctx)
	if res.LastError != "" || res.LastUploadError != "" || res.LastUploadAt == nil {
		t.Fatalf("run: %+v", res)
	}
	if got := st.names(""); len(got) != 1 || got[0] != res.LastBackup+".tar" {
		t.Fatalf("remote holds %v", got)
	}
	if list, _ := m.List(); len(list) != 1 || list[0].Name != res.LastBackup || list[0].Source != "schedule" {
		t.Fatalf("local backups %+v", list)
	}
	if saved := s.State(ctx); saved.LastBackup != res.LastBackup {
		t.Fatalf("state %+v", saved)
	}
}
