package sfu

import (
	"sync"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
)

// rtpPacket is a received packet plus its arrival time.
type rtpPacket struct {
	pkt     *rtp.Packet
	arrival time.Time
}

// slot is one receive-only audio stream of a subscriber. It carries the
// audio of one publisher at a time; switching publishers keeps the outgoing
// sequence numbers and timestamps continuous.
type slot struct {
	owner *Participant
	index int
	track *webrtc.TrackLocalStaticRTP

	mu        sync.Mutex
	publisher string // assigned publisher (routing)
	current   string // publisher of the last written packet
	started   bool
	seqOffset uint16
	tsOffset  uint32
	lastSeq   uint16
	lastTS    uint32
	lastWrite time.Time
}

func (s *slot) publisherID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.publisher
}

func (s *slot) setPublisher(id string) {
	s.mu.Lock()
	s.publisher = id
	s.mu.Unlock()
}

// write forwards a packet of publisher pubID, rewriting sequence number and
// timestamp so that the subscriber sees one continuous stream.
func (s *slot) write(pubID string, in *rtpPacket) {
	s.mu.Lock()
	if s.publisher != pubID {
		s.mu.Unlock()
		return
	}
	if s.current != pubID || !s.started {
		if !s.started {
			s.seqOffset, s.tsOffset = 0, 0
		} else {
			// Continue right after the last packet; advance the clock by the
			// wall time that passed (at least one 20 ms frame).
			gap := uint32(960)
			if el := in.arrival.Sub(s.lastWrite); el > 20*time.Millisecond {
				gap = uint32(el.Milliseconds() * 48)
			}
			s.seqOffset = s.lastSeq + 1 - in.pkt.SequenceNumber
			s.tsOffset = s.lastTS + gap - in.pkt.Timestamp
		}
		s.current = pubID
		s.started = true
	}
	seq := in.pkt.SequenceNumber + s.seqOffset
	ts := in.pkt.Timestamp + s.tsOffset
	// Track the newest packet (allowing for reordering).
	if int16(seq-s.lastSeq) > 0 || s.lastWrite.IsZero() {
		s.lastSeq, s.lastTS = seq, ts
	}
	s.lastWrite = in.arrival
	s.mu.Unlock()

	out := &rtp.Packet{Header: rtp.Header{
		Version: 2, Marker: in.pkt.Marker, PayloadType: in.pkt.PayloadType,
		SequenceNumber: seq, Timestamp: ts, SSRC: in.pkt.SSRC,
	}, Payload: in.pkt.Payload}
	if err := s.track.WriteRTP(out); err == nil {
		s.owner.room.sfu.bytesOut.Add(uint64(len(in.pkt.Payload) + 12))
	}
}

// assign maps the loudest speakers (excluding the participant itself) to
// its slots. Speakers that keep their place keep their slot. It reports
// whether any mapping changed.
func (p *Participant) assign(top []string) bool {
	want := make([]string, 0, len(p.slots))
	for _, id := range top {
		if id != p.userID && len(want) < len(p.slots) {
			want = append(want, id)
		}
	}
	inWant := make(map[string]bool, len(want))
	for _, id := range want {
		inWant[id] = true
	}
	placed := map[string]bool{}
	for _, s := range p.slots {
		if pub := s.publisherID(); inWant[pub] {
			placed[pub] = true
		}
	}
	changed := false
	for _, id := range want {
		if placed[id] {
			continue
		}
		// Prefer an empty slot, then one whose speaker fell out of the set.
		var target *slot
		for _, s := range p.slots {
			if s.publisherID() == "" {
				target = s
				break
			}
		}
		if target == nil {
			for _, s := range p.slots {
				if !inWant[s.publisherID()] {
					target = s
					break
				}
			}
		}
		if target == nil {
			break
		}
		target.setPublisher(id)
		placed[id] = true
		changed = true
	}
	return changed
}

// clearPublisher frees the slots that carry a publisher.
func (p *Participant) clearPublisher(pubID string) bool {
	changed := false
	for _, s := range p.slots {
		if s.publisherID() == pubID {
			s.setPublisher("")
			changed = true
		}
	}
	return changed
}

// audioLevel extracts the RFC 6464 level as a loudness score (0 = silence,
// 127 = 0 dBov). Packets without the extension count as silence.
func audioLevel(pkt *rtp.Packet, extID uint8) uint32 {
	if extID == 0 {
		return 0
	}
	raw := pkt.GetExtension(extID)
	if len(raw) == 0 {
		return 0
	}
	var ext rtp.AudioLevelExtension
	if err := ext.Unmarshal(raw); err != nil {
		return 0
	}
	return uint32(127 - ext.Level)
}
