package podcaster

import (
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pion/rtp"
)

const (
	// reanchorSamples: when a track's RTP clock and the wall clock drift
	// apart by more than this (sender restarted, clock jump), the track is
	// realigned to the wall clock.
	reanchorSamples = 2 * sampleRate
	// syncInterval is how often pending pages are written to disk.
	syncInterval = 5 * time.Second
	// speakersFile lists the user ids of the tracks in order, one per line.
	speakersFile = "speakers.txt"
)

// recorder receives the microphone audio of one voice channel and writes one
// Ogg Opus file per speaker into dir. It implements sfu.AudioTap.
type recorder struct {
	dir      string
	start    time.Time
	channels int
	title    string
	log      *slog.Logger

	mu       sync.Mutex
	tracks   map[string]*track
	order    []string // user ids in order of their first packet
	closed   bool
	err      error
	lastSync time.Time
}

// track is the file of one speaker.
type track struct {
	file *os.File
	ogg  *oggWriter

	ssrc     uint32
	anchored bool
	baseTS   uint32 // RTP timestamp at the anchor
	basePos  int64  // stream position (samples) at the anchor
	lastSeq  uint16
}

func newRecorder(dir string, start time.Time, channels int, title string, log *slog.Logger) (*recorder, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &recorder{
		dir: dir, start: start, channels: channels, title: title, log: log,
		tracks: map[string]*track{}, lastSync: start,
	}, nil
}

func trackPath(dir, userID string) string { return filepath.Join(dir, userID+".opus") }

// WriteAudio implements sfu.AudioTap.
func (r *recorder) WriteAudio(userID string, pkt *rtp.Packet, arrival time.Time) {
	samples := opusSamples(pkt.Payload)
	if samples == 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || r.err != nil {
		return
	}
	if err := r.write(userID, pkt, samples, arrival); err != nil {
		r.err = err
		r.log.Error("recording: write failed", "dir", r.dir, "error", err)
	}
	if arrival.Sub(r.lastSync) >= syncInterval {
		r.lastSync = arrival
		for _, t := range r.tracks {
			if err := t.ogg.Sync(); err != nil && r.err == nil {
				r.err = err
			}
		}
	}
}

func (r *recorder) write(userID string, pkt *rtp.Packet, samples int, arrival time.Time) error {
	t := r.tracks[userID]
	if t == nil {
		var err error
		if t, err = r.openTrack(userID); err != nil {
			return err
		}
	}
	clock := max(0, arrival.Sub(r.start).Nanoseconds()*sampleRate/int64(time.Second))
	if t.anchored && t.ssrc == pkt.SSRC {
		if d := int16(pkt.SequenceNumber - t.lastSeq); d <= 0 {
			return nil // duplicate or reordered packet that is already covered
		}
	}
	target := t.basePos + int64(int32(pkt.Timestamp-t.baseTS))
	if !t.anchored || t.ssrc != pkt.SSRC || target-clock > reanchorSamples || clock-target > reanchorSamples {
		t.anchored, t.ssrc = true, pkt.SSRC
		t.baseTS, t.basePos = pkt.Timestamp, max(clock, t.ogg.granule)
		target = t.basePos
	}
	t.lastSeq = pkt.SequenceNumber
	if target < t.ogg.granule-frameSamples/2 {
		// Overlaps audio already written (late packet after a re-anchor).
		return nil
	}
	if err := t.ogg.silence(target); err != nil {
		return err
	}
	payload := make([]byte, len(pkt.Payload))
	copy(payload, pkt.Payload)
	return t.ogg.writePacket(payload, samples)
}

func (r *recorder) openTrack(userID string) (*track, error) {
	f, err := os.OpenFile(trackPath(r.dir, userID), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, err
	}
	h := fnv.New32a()
	h.Write([]byte(userID))
	comments := []string{"ENCODER=Helium", "DATE=" + r.start.UTC().Format(time.RFC3339)}
	if r.title != "" {
		comments = append(comments, "ALBUM="+r.title)
	}
	w, err := newOggWriter(f, h.Sum32(), r.channels, comments)
	if err != nil {
		f.Close()
		return nil, err
	}
	// The speaker list survives a crash (see recoverSpeakers).
	list, err := os.OpenFile(filepath.Join(r.dir, speakersFile), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err == nil {
		_, err = list.WriteString(userID + "\n")
		if cerr := list.Close(); err == nil {
			err = cerr
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	t := &track{file: f, ogg: w}
	r.tracks[userID] = t
	r.order = append(r.order, userID)
	return t, nil
}

// failed reports whether writing failed (disk full, for example).
func (r *recorder) failed() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.err != nil
}

// Close ends every track and returns the speakers in order.
func (r *recorder) Close() ([]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return r.order, r.err
	}
	r.closed = true
	var errs []error
	if r.err != nil {
		errs = append(errs, r.err)
	}
	for _, id := range r.order {
		t := r.tracks[id]
		if err := t.ogg.Close(); err != nil {
			errs = append(errs, fmt.Errorf("close track %s: %w", id, err))
		}
		if err := t.file.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return r.order, errors.Join(errs...)
}

// recoverSpeakers returns the speakers of a recording directory left behind
// by a previous run, in order, skipping missing or damaged tracks.
func recoverSpeakers(dir string) []string {
	raw, err := os.ReadFile(filepath.Join(dir, speakersFile))
	if err != nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, id := range strings.Split(string(raw), "\n") {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] || !validID(id) {
			continue
		}
		seen[id] = true
		if _, err := trackDuration(trackPath(dir, id)); err == nil {
			out = append(out, id)
		}
	}
	return out
}
