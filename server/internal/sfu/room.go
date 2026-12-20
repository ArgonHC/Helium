package sfu

import (
	"math"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/webrtc/v4"
)

const (
	tickInterval     = 50 * time.Millisecond
	levelsEvery      = 2    // ticks: 100 ms -> max 10 updates per second
	speakingScore    = 77.0 // 127 - 50: louder than -50 dBov
	holdTime         = 500 * time.Millisecond
	emaAlpha         = 0.154 // 1 - exp(-50ms / 300ms)
	maxSlots         = 5
	defaultSlotCount = 3
)

// Room is one voice channel with at least one participant.
type Room struct {
	id    string
	sfu   *SFU
	api   *webrtc.API
	slots int

	mu           sync.RWMutex
	participants map[string]*Participant
	closed       bool
	done         chan struct{}

	// routes maps a publisher to the subscriber slots it currently feeds.
	routes atomic.Pointer[map[string][]*slot]
	// tap receives the microphone audio (recording), if set.
	tap atomic.Pointer[AudioTap]
	// lastLevels is the last reported speaking set.
	lastLevels []Level
	tick       int
}

func newRoom(s *SFU, id string, api *webrtc.API, slots int) *Room {
	if slots <= 0 {
		slots = defaultSlotCount
	}
	slots = min(slots, maxSlots)
	r := &Room{id: id, sfu: s, api: api, slots: slots, participants: map[string]*Participant{}, done: make(chan struct{})}
	empty := map[string][]*slot{}
	r.routes.Store(&empty)
	return r
}

func (r *Room) join(o JoinOptions) (*Participant, error) {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		// The room is shutting down; retry creates a fresh room.
		r.sfu.removeRoom(r)
		return r.sfu.Join(r.id, o)
	}
	old := r.participants[o.UserID]
	r.mu.Unlock()
	if old != nil {
		r.leave(o.UserID)
	}
	p, err := newParticipant(r, o)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	r.participants[o.UserID] = p
	r.mu.Unlock()
	// Offer existing video tracks list to the newcomer via TracksChanged of
	// every other participant.
	for _, other := range r.snapshot() {
		if other != p {
			if kinds := other.publishedKinds(); len(kinds) > 0 {
				r.sfu.listener.TracksChanged(r.id, other.userID, kinds)
			}
		}
	}
	// The caller starts negotiation with Participant.Negotiate once it can
	// deliver signaling messages to the client.
	return p, nil
}

func (r *Room) leave(userID string) {
	r.mu.Lock()
	p := r.participants[userID]
	delete(r.participants, userID)
	empty := len(r.participants) == 0
	if empty {
		r.closed = true
	}
	r.mu.Unlock()
	if p != nil {
		p.close()
		// Drop video subscriptions of others to this participant's tracks.
		for _, other := range r.snapshot() {
			other.dropPublisher(userID)
		}
		r.rebuildRoutes()
	}
	if empty {
		r.close()
	}
}

func (r *Room) close() {
	r.mu.Lock()
	ps := make([]*Participant, 0, len(r.participants))
	for _, p := range r.participants {
		ps = append(ps, p)
	}
	r.participants = map[string]*Participant{}
	alreadyClosed := false
	select {
	case <-r.done:
		alreadyClosed = true
	default:
		close(r.done)
	}
	r.closed = true
	r.mu.Unlock()
	if !alreadyClosed {
		for _, p := range ps {
			p.close()
		}
	}
	r.sfu.removeRoom(r)
}

func (r *Room) participant(userID string) *Participant {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.participants[userID]
}

func (r *Room) snapshot() []*Participant {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*Participant, 0, len(r.participants))
	for _, p := range r.participants {
		out = append(out, p)
	}
	return out
}

func (r *Room) counts() (participants, video int) {
	for _, p := range r.snapshot() {
		participants++
		video += p.videoTrackCount()
	}
	return participants, video
}

func (r *Room) idleUsers(seconds int) []string {
	cutoff := time.Now().Add(-time.Duration(seconds) * time.Second).UnixNano()
	var out []string
	for _, p := range r.snapshot() {
		if p.lastSpoke.Load() < cutoff && p.joinedAt.UnixNano() < cutoff {
			out = append(out, p.userID)
		}
	}
	return out
}

// run evaluates loudness every 50 ms and re-maps audio slots.
func (r *Room) run() {
	t := time.NewTicker(tickInterval)
	defer t.Stop()
	for {
		select {
		case <-r.done:
			return
		case now := <-t.C:
			r.evaluate(now)
		}
	}
}

type candidate struct {
	p        *Participant
	score    float64
	priority bool
}

func (r *Room) evaluate(now time.Time) {
	ps := r.snapshot()
	var speaking []candidate
	levels := make([]Level, 0, 8)
	for _, p := range ps {
		peak := float64(p.peak.Swap(0)) // 0 = silence, 127 = 0 dBov
		p.ema = p.ema + emaAlpha*(peak-p.ema)
		if peak >= speakingScore && p.canSpeak() {
			p.speakingUntil = now.Add(holdTime)
			p.lastSpoke.Store(now.UnixNano())
		}
		isSpeaking := now.Before(p.speakingUntil) && p.canSpeak()
		if active := p.prioritySpeaker.Load() && isSpeaking; active != p.priorityActive {
			p.priorityActive = active
			r.sfu.listener.Priority(r.id, p.userID, active)
		}
		if isSpeaking {
			speaking = append(speaking, candidate{p: p, score: p.ema, priority: p.prioritySpeaker.Load()})
			lvl := int(math.Round(math.Max(0, (p.ema-speakingScore+20)/(127-speakingScore+20)*100)))
			levels = append(levels, Level{UserID: p.userID, Level: min(100, max(1, lvl))})
		}
	}
	sort.Slice(speaking, func(i, j int) bool {
		if speaking[i].priority != speaking[j].priority {
			return speaking[i].priority
		}
		return speaking[i].score > speaking[j].score
	})
	// Top slots+1 so that every subscriber still gets "slots" speakers after
	// excluding itself.
	top := make([]string, 0, r.slots+1)
	for i := 0; i < len(speaking) && len(top) < r.slots+1; i++ {
		top = append(top, speaking[i].p.userID)
	}
	changed := false
	for _, sub := range ps {
		if sub.assign(top) {
			changed = true
			sub.signalSlots()
		}
	}
	if changed {
		r.rebuildRoutes()
	}

	r.tick++
	if r.tick%levelsEvery == 0 {
		if len(levels) > 0 || len(r.lastLevels) > 0 {
			sort.Slice(levels, func(i, j int) bool { return levels[i].UserID < levels[j].UserID })
			r.sfu.listener.Levels(r.id, levels)
		}
		r.lastLevels = levels
	}
}

// rebuildRoutes recomputes the publisher -> slots map.
func (r *Room) rebuildRoutes() {
	routes := map[string][]*slot{}
	for _, sub := range r.snapshot() {
		for _, s := range sub.slots {
			if pub := s.publisherID(); pub != "" {
				routes[pub] = append(routes[pub], s)
			}
		}
	}
	r.routes.Store(&routes)
}

// forwardAudio sends a microphone packet to the slots mapped to its publisher.
func (r *Room) forwardAudio(pub *Participant, pkt *rtpPacket) {
	routes := *r.routes.Load()
	for _, s := range routes[pub.userID] {
		if s.owner.receivesAudio() {
			s.write(pub.userID, pkt)
		}
	}
}

// publisherTrack returns a published track of a participant.
func (r *Room) publisherTrack(userID, kind string) *publishedTrack {
	p := r.participant(userID)
	if p == nil {
		return nil
	}
	return p.published(kind)
}
