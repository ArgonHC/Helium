// Package sfu implements Helium's selective forwarding unit on Pion WebRTC.
//
// Every voice participant has two peer connections:
//
//   - publisher: the browser offers its microphone, camera (simulcast) and
//     screen tracks; the server answers.
//   - subscriber: the server offers N audio "slots" for the loudest speakers
//     plus the video tracks the participant subscribed to; the browser
//     answers. Changes are renegotiated by the server.
//
// Audio is routed by loudness (RFC 6464 audio-level header extension): only
// the N loudest participants are forwarded, and slots are re-mapped without
// renegotiation by rewriting RTP sequence numbers and timestamps.
package sfu

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/interceptor"
	"github.com/pion/rtp"
	"github.com/pion/sdp/v3"
	"github.com/pion/webrtc/v4"
)

// Track kinds a participant can publish.
const (
	KindMic         = "mic"
	KindCamera      = "camera"
	KindScreen      = "screen"
	KindScreenAudio = "screen_audio"
)

// ValidKind reports whether k is a publishable kind.
func ValidKind(k string) bool {
	switch k {
	case KindMic, KindCamera, KindScreen, KindScreenAudio:
		return true
	}
	return false
}

// Config configures the SFU.
type Config struct {
	UDPPort  int
	PublicIP netip.Addr
	Log      *slog.Logger
}

// AudioConfig is the per-room Opus configuration.
type AudioConfig struct {
	Bitrate   int  // bit/s
	Stereo    bool // stereo encoding
	MusicMode bool // no DTX, stereo
}

func (a AudioConfig) fmtp() string {
	line := "minptime=10;useinbandfec=1;maxaveragebitrate=" + strconv.Itoa(a.Bitrate)
	if a.Stereo || a.MusicMode {
		line += ";stereo=1;sprop-stereo=1"
	}
	if !a.MusicMode {
		line += ";usedtx=1"
	}
	return line
}

// Listener receives room events. Calls are made from SFU goroutines and
// must not block.
type Listener interface {
	// Signal delivers a signaling message to one participant.
	Signal(roomID, userID, typ string, data any)
	// Levels reports the speaking participants of a room (at most 10 per second).
	Levels(roomID string, levels []Level)
	// Priority reports that a priority speaker started or stopped talking.
	Priority(roomID, userID string, active bool)
	// TracksChanged reports the published track kinds of a participant.
	TracksChanged(roomID, userID string, kinds []string)
	// ConnectionFailed reports that the media connection of a participant failed.
	ConnectionFailed(roomID, userID string)
}

// AudioTap receives the microphone audio of every participant of a room,
// for example to record it. WriteAudio is called from the media goroutines
// with packets that are not modified afterwards; it must not block.
type AudioTap interface {
	WriteAudio(userID string, pkt *rtp.Packet, arrival time.Time)
}

// Level is the speaking state of one participant.
type Level struct {
	UserID string `json:"user_id"`
	Level  int    `json:"level"` // 0-100
}

// Stats are aggregate counters for the admin dashboard.
type Stats struct {
	Rooms        int    `json:"rooms"`
	Participants int    `json:"participants"`
	VideoTracks  int    `json:"video_tracks"`
	BytesIn      uint64 `json:"bytes_in"`
	BytesOut     uint64 `json:"bytes_out"`
}

// SFU owns the UDP socket and all rooms.
type SFU struct {
	cfg      Config
	conn     net.PacketConn
	mux      ice.UDPMux
	listener Listener
	log      *slog.Logger

	mu    sync.Mutex
	rooms map[string]*Room
	taps  map[string]AudioTap // room id -> tap, kept while the room is empty

	bytesIn  atomic.Uint64
	bytesOut atomic.Uint64
}

// New opens the UDP port and creates the SFU.
func New(cfg Config, l Listener) (*SFU, error) {
	conn, err := net.ListenUDP("udp", &net.UDPAddr{Port: cfg.UDPPort})
	if err != nil {
		return nil, fmt.Errorf("sfu: listen udp %d: %w", cfg.UDPPort, err)
	}
	s := &SFU{cfg: cfg, conn: conn, listener: l, log: cfg.Log, rooms: map[string]*Room{}, taps: map[string]AudioTap{}}
	s.mux = webrtc.NewICEUDPMux(nil, conn)
	return s, nil
}

// Close stops all rooms and releases the socket.
func (s *SFU) Close() {
	s.mu.Lock()
	rooms := make([]*Room, 0, len(s.rooms))
	for _, r := range s.rooms {
		rooms = append(rooms, r)
	}
	s.mu.Unlock()
	for _, r := range rooms {
		r.close()
	}
	_ = s.mux.Close()
	_ = s.conn.Close()
}

// newAPI builds a WebRTC API with codecs configured for one room.
func (s *SFU) newAPI(audio AudioConfig) (*webrtc.API, error) {
	me := &webrtc.MediaEngine{}
	videoFB := []webrtc.RTCPFeedback{
		{Type: webrtc.TypeRTCPFBNACK}, {Type: webrtc.TypeRTCPFBNACK, Parameter: "pli"},
		{Type: webrtc.TypeRTCPFBCCM, Parameter: "fir"}, {Type: webrtc.TypeRTCPFBGoogREMB},
		{Type: webrtc.TypeRTCPFBTransportCC},
	}
	codecs := []struct {
		p webrtc.RTPCodecParameters
		t webrtc.RTPCodecType
	}{
		{webrtc.RTPCodecParameters{RTPCodecCapability: webrtc.RTPCodecCapability{
			MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2, SDPFmtpLine: audio.fmtp(),
			RTCPFeedback: []webrtc.RTCPFeedback{{Type: webrtc.TypeRTCPFBTransportCC}},
		}, PayloadType: 111}, webrtc.RTPCodecTypeAudio},
		{webrtc.RTPCodecParameters{RTPCodecCapability: webrtc.RTPCodecCapability{
			MimeType: webrtc.MimeTypeVP8, ClockRate: 90000, RTCPFeedback: videoFB,
		}, PayloadType: 96}, webrtc.RTPCodecTypeVideo},
		{webrtc.RTPCodecParameters{RTPCodecCapability: webrtc.RTPCodecCapability{
			MimeType: webrtc.MimeTypeH264, ClockRate: 90000, RTCPFeedback: videoFB,
			SDPFmtpLine: "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f",
		}, PayloadType: 102}, webrtc.RTPCodecTypeVideo},
	}
	for _, c := range codecs {
		if err := me.RegisterCodec(c.p, c.t); err != nil {
			return nil, err
		}
	}
	if err := me.RegisterHeaderExtension(webrtc.RTPHeaderExtensionCapability{URI: sdp.AudioLevelURI}, webrtc.RTPCodecTypeAudio); err != nil {
		return nil, err
	}
	if err := webrtc.ConfigureSimulcastExtensionHeaders(me); err != nil {
		return nil, err
	}
	ir := &interceptor.Registry{}
	if err := webrtc.RegisterDefaultInterceptors(me, ir); err != nil {
		return nil, err
	}
	se := webrtc.SettingEngine{}
	se.SetICEUDPMux(s.mux)
	se.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4, webrtc.NetworkTypeUDP6})
	se.SetIncludeLoopbackCandidate(false)
	se.SetICEMulticastDNSMode(ice.MulticastDNSModeDisabled)
	if s.cfg.PublicIP.IsValid() && !s.cfg.PublicIP.IsUnspecified() {
		if err := se.SetICEAddressRewriteRules(webrtc.ICEAddressRewriteRule{
			External: []string{s.cfg.PublicIP.String()}, AsCandidateType: webrtc.ICECandidateTypeHost,
			Mode: webrtc.ICEAddressRewriteReplace,
		}); err != nil {
			return nil, err
		}
	}
	return webrtc.NewAPI(webrtc.WithMediaEngine(me), webrtc.WithInterceptorRegistry(ir), webrtc.WithSettingEngine(se)), nil
}

// ErrRoomFull is returned when a room reached its participant limit.
var ErrRoomFull = errors.New("sfu: room is full")

// JoinOptions describe a joining participant.
type JoinOptions struct {
	UserID          string
	Audio           AudioConfig
	Slots           int // number of forwarded speakers (1-5)
	PrioritySpeaker bool
	ServerMuted     bool
	ServerDeafened  bool
	CanVideo        bool
	CanScreen       bool
}

// Join adds a participant to a room (created on demand). If the user is
// already in the room, the old participant is replaced.
func (s *SFU) Join(roomID string, o JoinOptions) (*Participant, error) {
	s.mu.Lock()
	r, ok := s.rooms[roomID]
	if !ok {
		api, err := s.newAPI(o.Audio)
		if err != nil {
			s.mu.Unlock()
			return nil, err
		}
		r = newRoom(s, roomID, api, o.Slots)
		if tap := s.taps[roomID]; tap != nil {
			r.tap.Store(&tap)
		}
		s.rooms[roomID] = r
		go r.run()
	}
	s.mu.Unlock()
	return r.join(o)
}

// SetAudioTap attaches a tap to the microphone audio of a room (nil removes
// it). The tap stays attached when the room empties and is created again.
func (s *SFU) SetAudioTap(roomID string, tap AudioTap) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if tap == nil {
		delete(s.taps, roomID)
	} else {
		s.taps[roomID] = tap
	}
	if r := s.rooms[roomID]; r != nil {
		if tap == nil {
			r.tap.Store(nil)
		} else {
			r.tap.Store(&tap)
		}
	}
}

// AudioTapOf returns the tap attached to a room, or nil.
func (s *SFU) AudioTapOf(roomID string) AudioTap {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.taps[roomID]
}

// Leave removes a participant from its room.
func (s *SFU) Leave(roomID, userID string) {
	s.mu.Lock()
	r := s.rooms[roomID]
	s.mu.Unlock()
	if r != nil {
		r.leave(userID)
	}
}

// Participant returns a participant, if present.
func (s *SFU) Participant(roomID, userID string) *Participant {
	s.mu.Lock()
	r := s.rooms[roomID]
	s.mu.Unlock()
	if r == nil {
		return nil
	}
	return r.participant(userID)
}

// IdleUsers returns users of a room who have not spoken for at least the
// given number of seconds.
func (s *SFU) IdleUsers(roomID string, seconds int) []string {
	s.mu.Lock()
	r := s.rooms[roomID]
	s.mu.Unlock()
	if r == nil {
		return nil
	}
	return r.idleUsers(seconds)
}

func (s *SFU) removeRoom(r *Room) {
	s.mu.Lock()
	if s.rooms[r.id] == r {
		delete(s.rooms, r.id)
	}
	s.mu.Unlock()
}

// Stats returns aggregate counters.
func (s *SFU) Stats() Stats {
	s.mu.Lock()
	rooms := make([]*Room, 0, len(s.rooms))
	for _, r := range s.rooms {
		rooms = append(rooms, r)
	}
	s.mu.Unlock()
	st := Stats{Rooms: len(rooms), BytesIn: s.bytesIn.Load(), BytesOut: s.bytesOut.Load()}
	for _, r := range rooms {
		p, v := r.counts()
		st.Participants += p
		st.VideoTracks += v
	}
	return st
}
