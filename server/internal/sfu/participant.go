package sfu

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/sdp/v3"
	"github.com/pion/webrtc/v4"
)

// Errors returned to signaling.
var (
	ErrNotPublished = errors.New("sfu: track is not published")
	ErrForbidden    = errors.New("sfu: not allowed")
	ErrClosed       = errors.New("sfu: participant left")
)

// peer wraps one peer connection with trickle-ICE buffering and, for the
// subscriber, server-driven renegotiation.
type peer struct {
	owner *Participant
	role  string // "pub" or "sub"
	pc    *webrtc.PeerConnection

	mu           sync.Mutex
	remoteSet    bool
	pendingCands []webrtc.ICECandidateInit
	awaitAnswer  bool
	renegotiate  bool
	offerSentAt  time.Time
}

func (pr *peer) addCandidate(c webrtc.ICECandidateInit) error {
	pr.mu.Lock()
	if !pr.remoteSet {
		if len(pr.pendingCands) < 64 {
			pr.pendingCands = append(pr.pendingCands, c)
		}
		pr.mu.Unlock()
		return nil
	}
	pr.mu.Unlock()
	return pr.pc.AddICECandidate(c)
}

func (pr *peer) flushCandidates() {
	pr.mu.Lock()
	cands := pr.pendingCands
	pr.pendingCands = nil
	pr.remoteSet = true
	pr.mu.Unlock()
	for _, c := range cands {
		_ = pr.pc.AddICECandidate(c)
	}
}

// negotiate sends a new offer on the subscriber connection, or schedules
// one if an answer is still outstanding.
func (pr *peer) negotiate() {
	pr.mu.Lock()
	if pr.awaitAnswer && time.Since(pr.offerSentAt) < 10*time.Second {
		pr.renegotiate = true
		pr.mu.Unlock()
		return
	}
	pr.awaitAnswer = true
	pr.renegotiate = false
	pr.offerSentAt = time.Now()
	pr.mu.Unlock()

	if pr.pc.SignalingState() == webrtc.SignalingStateHaveLocalOffer {
		// A previous offer was never answered: roll it back.
		_ = pr.pc.SetLocalDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeRollback})
	}
	offer, err := pr.pc.CreateOffer(nil)
	if err == nil {
		err = pr.pc.SetLocalDescription(offer)
	}
	if err != nil {
		pr.owner.room.sfu.log.Warn("sfu: create offer failed", "user", pr.owner.userID, "error", err)
		pr.mu.Lock()
		pr.awaitAnswer = false
		pr.mu.Unlock()
		return
	}
	pr.owner.signal("rtc.offer", map[string]any{"sdp": offer.SDP})
}

func (pr *peer) handleAnswer(sdpText string) error {
	if err := pr.pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: sdpText}); err != nil {
		return err
	}
	pr.flushCandidates()
	pr.mu.Lock()
	pr.awaitAnswer = false
	again := pr.renegotiate
	pr.mu.Unlock()
	if again {
		pr.negotiate()
	}
	return nil
}

// Participant is one user in a room.
type Participant struct {
	room     *Room
	userID   string
	joinedAt time.Time

	publisher  *peer
	subscriber *peer
	slots      []*slot

	// Loudness state; peak is written by the media goroutine, the rest
	// only by the room loop.
	peak            atomic.Uint32
	ema             float64
	speakingUntil   time.Time
	lastSpoke       atomic.Int64
	prioritySpeaker atomic.Bool
	priorityActive  bool

	mu             sync.Mutex
	selfMuted      bool
	selfDeafened   bool
	serverMuted    bool
	serverDeafened bool
	canVideo       bool
	canScreen      bool
	closed         bool
	midKinds       map[string]string
	tracks         map[string]*publishedTrack
	downs          map[string]*downTrack // key: publisher/kind
}

func newParticipant(r *Room, o JoinOptions) (*Participant, error) {
	p := &Participant{
		room: r, userID: o.UserID, joinedAt: time.Now(),
		serverMuted: o.ServerMuted, serverDeafened: o.ServerDeafened,
		canVideo: o.CanVideo, canScreen: o.CanScreen,
		midKinds: map[string]string{}, tracks: map[string]*publishedTrack{}, downs: map[string]*downTrack{},
	}
	p.lastSpoke.Store(time.Now().UnixNano())
	p.prioritySpeaker.Store(o.PrioritySpeaker)
	pubPC, err := r.api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		return nil, err
	}
	subPC, err := r.api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		_ = pubPC.Close()
		return nil, err
	}
	p.publisher = &peer{owner: p, role: "pub", pc: pubPC}
	p.subscriber = &peer{owner: p, role: "sub", pc: subPC}

	for i := 0; i < r.slots; i++ {
		track, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2},
			fmt.Sprintf("slot-%d", i), "helium-slots")
		if err != nil {
			p.closePCs()
			return nil, err
		}
		tr, err := subPC.AddTransceiverFromTrack(track, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionSendonly})
		if err != nil {
			p.closePCs()
			return nil, err
		}
		go drainRTCP(tr.Sender())
		p.slots = append(p.slots, &slot{owner: p, index: i, track: track})
	}

	for _, pr := range []*peer{p.publisher, p.subscriber} {
		pr := pr
		pr.pc.OnICECandidate(func(c *webrtc.ICECandidate) {
			if c == nil {
				return
			}
			p.signal("rtc.candidate", map[string]any{"target": pr.role, "candidate": c.ToJSON()})
		})
		pr.pc.OnConnectionStateChange(func(s webrtc.PeerConnectionState) {
			if s == webrtc.PeerConnectionStateFailed {
				p.room.sfu.listener.ConnectionFailed(p.room.id, p.userID)
			}
		})
	}
	pubPC.OnTrack(p.onTrack)
	return p, nil
}

func drainRTCP(s *webrtc.RTPSender) {
	buf := make([]byte, 1500)
	for {
		if _, _, err := s.Read(buf); err != nil {
			return
		}
	}
}

func (p *Participant) signal(typ string, data any) {
	p.mu.Lock()
	closed := p.closed
	p.mu.Unlock()
	if !closed {
		p.room.sfu.listener.Signal(p.room.id, p.userID, typ, data)
	}
}

func (p *Participant) closePCs() {
	if p.publisher != nil {
		_ = p.publisher.pc.Close()
	}
	if p.subscriber != nil {
		_ = p.subscriber.pc.Close()
	}
}

func (p *Participant) close() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.closed = true
	p.mu.Unlock()
	p.closePCs()
}

// canSpeak reports whether the microphone audio may be forwarded.
func (p *Participant) canSpeak() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.selfMuted && !p.serverMuted && !p.closed
}

func (p *Participant) receivesAudio() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.selfDeafened && !p.serverDeafened && !p.closed
}

// SetSelfState updates self mute/deafen.
func (p *Participant) SetSelfState(muted, deafened bool) {
	p.mu.Lock()
	p.selfMuted, p.selfDeafened = muted, deafened
	p.mu.Unlock()
}

// SetServerState updates server mute/deafen (moderation).
func (p *Participant) SetServerState(muted, deafened bool) {
	p.mu.Lock()
	p.serverMuted, p.serverDeafened = muted, deafened
	p.mu.Unlock()
	if muted {
		p.unpublish(KindScreenAudio)
	}
}

// SetPermissions updates what the participant may publish.
func (p *Participant) SetPermissions(prioritySpeaker, canVideo, canScreen bool) {
	p.mu.Lock()
	p.canVideo, p.canScreen = canVideo, canScreen
	p.mu.Unlock()
	p.prioritySpeaker.Store(prioritySpeaker)
	if !canVideo {
		p.unpublish(KindCamera)
	}
	if !canScreen {
		p.unpublish(KindScreen)
		p.unpublish(KindScreenAudio)
	}
}

// HandlePublishOffer applies an offer of the browser's publisher
// connection. mids maps transceiver mids to track kinds.
func (p *Participant) HandlePublishOffer(offerSDP string, mids map[string]string) (string, error) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return "", ErrClosed
	}
	for mid, kind := range mids {
		if ValidKind(kind) && len(mid) <= 32 {
			p.midKinds[mid] = kind
		}
	}
	p.mu.Unlock()
	pc := p.publisher.pc
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: offerSDP}); err != nil {
		return "", err
	}
	p.publisher.flushCandidates()
	answer, err := pc.CreateAnswer(nil)
	if err != nil {
		return "", err
	}
	if err := pc.SetLocalDescription(answer); err != nil {
		return "", err
	}
	return answer.SDP, nil
}

// HandleSubscribeAnswer applies the browser's answer for the subscriber connection.
func (p *Participant) HandleSubscribeAnswer(answerSDP string) error {
	return p.subscriber.handleAnswer(answerSDP)
}

// AddCandidate adds a remote ICE candidate for "pub" or "sub".
func (p *Participant) AddCandidate(target string, c webrtc.ICECandidateInit) error {
	switch target {
	case "pub":
		return p.publisher.addCandidate(c)
	case "sub":
		return p.subscriber.addCandidate(c)
	}
	return errors.New("sfu: unknown candidate target")
}

func (p *Participant) kindForReceiver(r *webrtc.RTPReceiver) string {
	for _, t := range p.publisher.pc.GetTransceivers() {
		if t.Receiver() == r {
			p.mu.Lock()
			defer p.mu.Unlock()
			return p.midKinds[t.Mid()]
		}
	}
	return ""
}

func (p *Participant) allowed(kind string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch kind {
	case KindMic:
		// Always accepted; forwarding is gated by canSpeak so that a
		// server unmute takes effect without renegotiation.
		return true
	case KindCamera:
		return p.canVideo
	case KindScreen:
		return p.canScreen
	case KindScreenAudio:
		return p.canScreen && !p.serverMuted
	}
	return false
}

func (p *Participant) onTrack(track *webrtc.TrackRemote, receiver *webrtc.RTPReceiver) {
	kind := p.kindForReceiver(receiver)
	if kind == KindMic && track.Kind() != webrtc.RTPCodecTypeAudio ||
		kind == KindScreenAudio && track.Kind() != webrtc.RTPCodecTypeAudio ||
		(kind == KindCamera || kind == KindScreen) && track.Kind() != webrtc.RTPCodecTypeVideo {
		kind = ""
	}
	if kind == "" || !p.allowed(kind) {
		p.discard(track)
		return
	}
	if kind == KindMic {
		p.readMic(track, receiver)
		return
	}
	p.readPublished(kind, track)
}

func (p *Participant) discard(track *webrtc.TrackRemote) {
	for {
		if _, _, err := track.ReadRTP(); err != nil {
			return
		}
	}
}

func (p *Participant) readMic(track *webrtc.TrackRemote, receiver *webrtc.RTPReceiver) {
	var extID uint8
	for _, e := range receiver.GetParameters().HeaderExtensions {
		if e.URI == sdp.AudioLevelURI {
			extID = uint8(e.ID)
		}
	}
	sfu := p.room.sfu
	for {
		pkt, _, err := track.ReadRTP()
		if err != nil {
			return
		}
		sfu.bytesIn.Add(uint64(len(pkt.Payload) + 12))
		if !p.canSpeak() {
			continue
		}
		lvl := audioLevel(pkt, extID)
		for {
			cur := p.peak.Load()
			if lvl <= cur || p.peak.CompareAndSwap(cur, lvl) {
				break
			}
		}
		in := &rtpPacket{pkt: pkt, arrival: time.Now()}
		if tap := p.room.tap.Load(); tap != nil {
			(*tap).WriteAudio(p.userID, pkt, in.arrival)
		}
		p.room.forwardAudio(p, in)
	}
}

func (p *Participant) readPublished(kind string, track *webrtc.TrackRemote) {
	p.mu.Lock()
	pt := p.tracks[kind]
	isNew := pt == nil
	if isNew {
		pt = newPublishedTrack(p, kind, track.Codec().RTPCodecCapability)
		p.tracks[kind] = pt
	}
	p.mu.Unlock()
	pt.addLayer(track)
	if isNew {
		p.room.sfu.listener.TracksChanged(p.room.id, p.userID, p.publishedKinds())
	}
	rid := track.RID()
	sfu := p.room.sfu
	for {
		pkt, _, err := track.ReadRTP()
		if err != nil {
			break
		}
		sfu.bytesIn.Add(uint64(len(pkt.Payload) + 12))
		if !p.allowed(kind) {
			continue
		}
		pt.forward(rid, &rtpPacket{pkt: pkt, arrival: time.Now()})
	}
	if pt.removeLayer(rid) {
		p.removePublished(kind, pt)
	}
}

// removePublished drops a published track and its subscriptions.
func (p *Participant) removePublished(kind string, pt *publishedTrack) {
	p.mu.Lock()
	if p.tracks[kind] != pt {
		p.mu.Unlock()
		return
	}
	delete(p.tracks, kind)
	p.mu.Unlock()
	for _, other := range p.room.snapshot() {
		other.Unsubscribe(p.userID, kind)
	}
	p.room.sfu.listener.TracksChanged(p.room.id, p.userID, p.publishedKinds())
}

// unpublish stops forwarding a kind (the browser keeps sending until it
// renegotiates, but nothing is forwarded).
func (p *Participant) unpublish(kind string) {
	p.mu.Lock()
	pt := p.tracks[kind]
	p.mu.Unlock()
	if pt != nil {
		p.removePublished(kind, pt)
	}
}

func (p *Participant) published(kind string) *publishedTrack {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.tracks[kind]
}

func (p *Participant) publishedKinds() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]string, 0, len(p.tracks))
	for _, k := range []string{KindCamera, KindScreen, KindScreenAudio} {
		if p.tracks[k] != nil {
			out = append(out, k)
		}
	}
	return out
}

func (p *Participant) videoTrackCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.tracks)
}

// Subscribe forwards a published track of another participant. Screen
// subscriptions include the screen audio if it is published.
func (p *Participant) Subscribe(pubUserID, kind, quality string) error {
	if pubUserID == p.userID {
		return ErrForbidden
	}
	kinds := []string{kind}
	if kind == KindScreen {
		kinds = append(kinds, KindScreenAudio)
	}
	added := false
	for _, k := range kinds {
		pt := p.room.publisherTrack(pubUserID, k)
		if pt == nil {
			if k == kind {
				return ErrNotPublished
			}
			continue
		}
		key := pubUserID + "/" + k
		p.mu.Lock()
		if p.closed {
			p.mu.Unlock()
			return ErrClosed
		}
		if d := p.downs[key]; d != nil {
			p.mu.Unlock()
			d.setQuality(quality)
			continue
		}
		p.mu.Unlock()
		track, err := webrtc.NewTrackLocalStaticRTP(pt.codec, k, pubUserID)
		if err != nil {
			return err
		}
		sender, err := p.subscriber.pc.AddTrack(track)
		if err != nil {
			return err
		}
		d := &downTrack{sub: p, pub: pt, track: track, sender: sender, quality: quality}
		p.mu.Lock()
		p.downs[key] = d
		p.mu.Unlock()
		pt.mu.Lock()
		pt.downs[d] = struct{}{}
		pt.mu.Unlock()
		go d.readRTCP()
		d.retarget()
		added = true
	}
	if added {
		p.subscriber.negotiate()
	}
	return nil
}

// Unsubscribe stops forwarding a track (and the screen audio with a screen).
func (p *Participant) Unsubscribe(pubUserID, kind string) {
	kinds := []string{kind}
	if kind == KindScreen {
		kinds = append(kinds, KindScreenAudio)
	}
	removed := false
	for _, k := range kinds {
		key := pubUserID + "/" + k
		p.mu.Lock()
		d := p.downs[key]
		delete(p.downs, key)
		p.mu.Unlock()
		if d == nil {
			continue
		}
		d.pub.mu.Lock()
		delete(d.pub.downs, d)
		d.pub.mu.Unlock()
		_ = p.subscriber.pc.RemoveTrack(d.sender)
		removed = true
	}
	if removed {
		p.subscriber.negotiate()
	}
}

// dropPublisher removes everything related to a participant who left.
func (p *Participant) dropPublisher(pubUserID string) {
	for _, k := range []string{KindCamera, KindScreen, KindScreenAudio} {
		p.Unsubscribe(pubUserID, k)
	}
	if p.clearPublisher(pubUserID) {
		p.signalSlots()
	}
}

// SlotMap returns which user each audio slot carries.
func (p *Participant) SlotMap() []map[string]any {
	out := make([]map[string]any, len(p.slots))
	for i, s := range p.slots {
		var uid any
		if id := s.publisherID(); id != "" {
			uid = id
		}
		out[i] = map[string]any{"slot": i, "track_id": fmt.Sprintf("slot-%d", i), "user_id": uid}
	}
	return out
}

func (p *Participant) signalSlots() {
	p.signal("voice.slots", map[string]any{"slots": p.SlotMap()})
}

// Negotiate starts the initial subscriber negotiation.
func (p *Participant) Negotiate() { p.subscriber.negotiate() }

// UserID returns the participant's user id.
func (p *Participant) UserID() string { return p.userID }

// MarkActive records client activity (input events) so that the AFK mover
// does not move a user who is present but silent.
func (p *Participant) MarkActive() { p.lastSpoke.Store(time.Now().UnixNano()) }
