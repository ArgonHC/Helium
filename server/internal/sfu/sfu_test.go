package sfu

import (
	"io"
	"log/slog"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/rtp"
	"github.com/pion/sdp/v3"
	"github.com/pion/webrtc/v4"
)

// testListener routes SFU signals to in-process test clients.
type testListener struct {
	mu      sync.Mutex
	clients map[string]*testClient
	levels  map[string]int
}

func (l *testListener) client(id string) *testClient {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.clients[id]
}

func (l *testListener) Signal(_, userID, typ string, data any) {
	if c := l.client(userID); c != nil {
		c.signals <- signal{typ: typ, data: data}
	}
}

func (l *testListener) Levels(_ string, levels []Level) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, lv := range levels {
		l.levels[lv.UserID]++
	}
}

func (l *testListener) Priority(string, string, bool)          {}
func (l *testListener) TracksChanged(string, string, []string) {}
func (l *testListener) ConnectionFailed(string, string)        {}

type signal struct {
	typ  string
	data any
}

// testClient is a minimal browser: a publisher connection sending Opus with
// the audio level extension and a subscriber connection answering the
// server's offers.
type testClient struct {
	t       *testing.T
	id      string
	p       *Participant
	pub     *webrtc.PeerConnection
	sub     *webrtc.PeerConnection
	track   *webrtc.TrackLocalStaticRTP
	signals chan signal

	mu       sync.Mutex
	received int
}

func newClientAPI(t *testing.T) *webrtc.API {
	me := &webrtc.MediaEngine{}
	if err := me.RegisterCodec(webrtc.RTPCodecParameters{
		RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2},
		PayloadType:        111,
	}, webrtc.RTPCodecTypeAudio); err != nil {
		t.Fatal(err)
	}
	if err := me.RegisterHeaderExtension(webrtc.RTPHeaderExtensionCapability{URI: sdp.AudioLevelURI}, webrtc.RTPCodecTypeAudio); err != nil {
		t.Fatal(err)
	}
	se := webrtc.SettingEngine{}
	se.SetIncludeLoopbackCandidate(true)
	se.SetICEMulticastDNSMode(ice.MulticastDNSModeDisabled)
	se.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4})
	return webrtc.NewAPI(webrtc.WithMediaEngine(me), webrtc.WithSettingEngine(se))
}

func connect(t *testing.T, s *SFU, l *testListener, id string) *testClient {
	api := newClientAPI(t)
	c := &testClient{t: t, id: id, signals: make(chan signal, 64)}
	l.mu.Lock()
	l.clients[id] = c
	l.mu.Unlock()
	p, err := s.Join("room", JoinOptions{UserID: id, Audio: AudioConfig{Bitrate: 64000}, Slots: 3})
	if err != nil {
		t.Fatal(err)
	}
	c.p = p
	if c.pub, err = api.NewPeerConnection(webrtc.Configuration{}); err != nil {
		t.Fatal(err)
	}
	if c.sub, err = api.NewPeerConnection(webrtc.Configuration{}); err != nil {
		t.Fatal(err)
	}
	c.pub.OnICECandidate(func(ic *webrtc.ICECandidate) {
		if ic != nil {
			_ = p.AddCandidate("pub", ic.ToJSON())
		}
	})
	c.sub.OnICECandidate(func(ic *webrtc.ICECandidate) {
		if ic != nil {
			_ = p.AddCandidate("sub", ic.ToJSON())
		}
	})
	c.sub.OnTrack(func(tr *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		for {
			if _, _, err := tr.ReadRTP(); err != nil {
				return
			}
			c.mu.Lock()
			c.received++
			c.mu.Unlock()
		}
	})
	go c.handleSignals()

	c.track, err = webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2}, "mic", id)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := c.pub.AddTransceiverFromTrack(c.track, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionSendonly})
	if err != nil {
		t.Fatal(err)
	}
	offer, err := c.pub.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.pub.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	answer, err := p.HandlePublishOffer(offer.SDP, map[string]string{tr.Mid(): KindMic})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.pub.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: answer}); err != nil {
		t.Fatal(err)
	}
	p.Negotiate()
	return c
}

func (c *testClient) handleSignals() {
	for s := range c.signals {
		m, _ := s.data.(map[string]any)
		switch s.typ {
		case "rtc.offer":
			if err := c.sub.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: m["sdp"].(string)}); err != nil {
				c.t.Errorf("%s: set offer: %v", c.id, err)
				continue
			}
			ans, err := c.sub.CreateAnswer(nil)
			if err == nil {
				err = c.sub.SetLocalDescription(ans)
			}
			if err == nil {
				err = c.p.HandleSubscribeAnswer(ans.SDP)
			}
			if err != nil {
				c.t.Errorf("%s: answer: %v", c.id, err)
			}
		case "rtc.candidate":
			cand := m["candidate"].(webrtc.ICECandidateInit)
			if m["target"] == "pub" {
				_ = c.pub.AddICECandidate(cand)
			} else {
				_ = c.sub.AddICECandidate(cand)
			}
		}
	}
}

// speak sends loud Opus packets (-10 dBov) with the audio level extension.
func (c *testClient) speak(stop <-chan struct{}) {
	extID := 0
	for _, s := range c.pub.GetSenders() {
		for _, e := range s.GetParameters().HeaderExtensions {
			if e.URI == sdp.AudioLevelURI {
				extID = e.ID
			}
		}
	}
	if extID == 0 {
		c.t.Error("audio level extension not negotiated")
		return
	}
	payload := make([]byte, 60)
	t := time.NewTicker(20 * time.Millisecond)
	defer t.Stop()
	var seq uint16
	var ts uint32
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		pkt := &rtp.Packet{Header: rtp.Header{Version: 2, PayloadType: 111, SequenceNumber: seq, Timestamp: ts}, Payload: payload}
		_ = pkt.SetExtension(uint8(extID), []byte{0x80 | 10}) // voice activity, -10 dBov
		if err := c.track.WriteRTP(pkt); err != nil && err != io.ErrClosedPipe {
			return
		}
		seq++
		ts += 960
	}
}

type testTap struct {
	mu      sync.Mutex
	packets map[string]int
}

func (tt *testTap) WriteAudio(userID string, _ *rtp.Packet, _ time.Time) {
	tt.mu.Lock()
	defer tt.mu.Unlock()
	if tt.packets == nil {
		tt.packets = map[string]int{}
	}
	tt.packets[userID]++
}

func (tt *testTap) count(userID string) int {
	tt.mu.Lock()
	defer tt.mu.Unlock()
	return tt.packets[userID]
}

func TestActiveSpeakerForwarding(t *testing.T) {
	if testing.Short() {
		t.Skip("media test")
	}
	l := &testListener{clients: map[string]*testClient{}, levels: map[string]int{}}
	s, err := New(Config{UDPPort: 0, PublicIP: netip.MustParseAddr("127.0.0.1"), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}, l)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	alice := connect(t, s, l, "alice")
	bob := connect(t, s, l, "bob")
	defer alice.pub.Close()
	defer alice.sub.Close()
	defer bob.pub.Close()
	defer bob.sub.Close()

	// A tap attached before the speaker starts receives her microphone.
	tap := &testTap{}
	s.SetAudioTap("room", tap)
	if s.AudioTapOf("room") != tap {
		t.Fatal("tap not attached")
	}

	stop := make(chan struct{})
	defer close(stop)
	go alice.speak(stop)

	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		bob.mu.Lock()
		n := bob.received
		bob.mu.Unlock()
		if n > 20 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	bob.mu.Lock()
	got := bob.received
	bob.mu.Unlock()
	if got <= 20 {
		t.Fatalf("bob received %d packets from the active speaker", got)
	}
	alice.mu.Lock()
	echo := alice.received
	alice.mu.Unlock()
	if echo != 0 {
		t.Fatalf("alice received her own audio (%d packets)", echo)
	}
	l.mu.Lock()
	lv := l.levels["alice"]
	l.mu.Unlock()
	if lv == 0 {
		t.Fatal("no speaking levels reported for alice")
	}
	slots := bob.p.SlotMap()
	found := false
	for _, m := range slots {
		if m["user_id"] == "alice" {
			found = true
		}
	}
	if !found {
		t.Fatalf("slot map of bob does not contain alice: %v", slots)
	}

	if n := tap.count("alice"); n == 0 {
		t.Fatal("the audio tap received no packets")
	}
	s.SetAudioTap("room", nil)
	time.Sleep(100 * time.Millisecond)
	before := tap.count("alice")
	time.Sleep(300 * time.Millisecond)
	if after := tap.count("alice"); after != before || s.AudioTapOf("room") != nil {
		t.Fatalf("detached tap still receives packets (%d -> %d)", before, after)
	}

	// Self mute stops forwarding.
	alice.p.SetSelfState(true, false)
	time.Sleep(700 * time.Millisecond)
	bob.mu.Lock()
	before = bob.received
	bob.mu.Unlock()
	time.Sleep(500 * time.Millisecond)
	bob.mu.Lock()
	after := bob.received
	bob.mu.Unlock()
	if after != before {
		t.Fatalf("muted audio was forwarded (%d -> %d)", before, after)
	}
}
