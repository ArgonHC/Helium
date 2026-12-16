package sfu

import (
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
)

// Requested video qualities.
const (
	QualityLow    = "low"
	QualityMedium = "medium"
	QualityHigh   = "high"
)

// publishedTrack is a camera, screen or screen-audio track of a publisher,
// with one layer per simulcast encoding (a single layer "" otherwise).
type publishedTrack struct {
	owner *Participant
	kind  string
	codec webrtc.RTPCodecCapability

	mu      sync.RWMutex
	layers  map[string]*webrtc.TrackRemote
	downs   map[*downTrack]struct{}
	lastPLI map[string]time.Time
}

func newPublishedTrack(owner *Participant, kind string, codec webrtc.RTPCodecCapability) *publishedTrack {
	return &publishedTrack{owner: owner, kind: kind, codec: codec,
		layers: map[string]*webrtc.TrackRemote{}, downs: map[*downTrack]struct{}{}, lastPLI: map[string]time.Time{}}
}

// layerRank orders simulcast encodings from low to high resolution.
func layerRank(rid string) int {
	switch strings.ToLower(rid) {
	case "q", "l", "low", "0":
		return 0
	case "h", "m", "mid", "medium", "1":
		return 1
	case "f", "high", "full", "2", "":
		return 2
	}
	return 1
}

// sortedLayers returns the available layers from low to high.
func (t *publishedTrack) sortedLayers() []string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	out := make([]string, 0, len(t.layers))
	for rid := range t.layers {
		out = append(out, rid)
	}
	sort.Slice(out, func(i, j int) bool { return layerRank(out[i]) < layerRank(out[j]) })
	return out
}

// pickLayer maps a requested quality to an available layer.
func (t *publishedTrack) pickLayer(quality string) string {
	layers := t.sortedLayers()
	if len(layers) == 0 {
		return ""
	}
	switch quality {
	case QualityLow:
		return layers[0]
	case QualityMedium:
		return layers[len(layers)/2]
	default:
		return layers[len(layers)-1]
	}
}

func (t *publishedTrack) addLayer(track *webrtc.TrackRemote) {
	t.mu.Lock()
	t.layers[track.RID()] = track
	downs := t.downList()
	t.mu.Unlock()
	for _, d := range downs {
		d.retarget()
	}
}

// removeLayer drops a layer and reports whether the track has none left.
func (t *publishedTrack) removeLayer(rid string) bool {
	t.mu.Lock()
	delete(t.layers, rid)
	empty := len(t.layers) == 0
	downs := t.downList()
	t.mu.Unlock()
	if !empty {
		for _, d := range downs {
			d.retarget()
		}
	}
	return empty
}

func (t *publishedTrack) downList() []*downTrack {
	out := make([]*downTrack, 0, len(t.downs))
	for d := range t.downs {
		out = append(out, d)
	}
	return out
}

func (t *publishedTrack) forward(rid string, pkt *rtpPacket) {
	t.mu.RLock()
	downs := t.downList()
	t.mu.RUnlock()
	for _, d := range downs {
		d.write(rid, pkt)
	}
}

// requestKeyframe asks the publisher for a keyframe on a layer (throttled).
func (t *publishedTrack) requestKeyframe(rid string) {
	if t.codec.MimeType == webrtc.MimeTypeOpus {
		return
	}
	t.mu.Lock()
	track := t.layers[rid]
	if track == nil || time.Since(t.lastPLI[rid]) < 300*time.Millisecond {
		t.mu.Unlock()
		return
	}
	t.lastPLI[rid] = time.Now()
	t.mu.Unlock()
	_ = t.owner.publisher.pc.WriteRTCP([]rtcp.Packet{&rtcp.PictureLossIndication{MediaSSRC: uint32(track.SSRC())}})
}

// downTrack forwards one published track to one subscriber.
type downTrack struct {
	sub     *Participant
	pub     *publishedTrack
	track   *webrtc.TrackLocalStaticRTP
	sender  *webrtc.RTPSender
	quality string

	mu        sync.Mutex
	target    string
	current   string
	started   bool
	seqOffset uint16
	tsOffset  uint32
	lastSeq   uint16
	lastTS    uint32
	lastWrite time.Time
}

func (d *downTrack) setQuality(q string) {
	d.mu.Lock()
	d.quality = q
	d.mu.Unlock()
	d.retarget()
}

func (d *downTrack) retarget() {
	d.mu.Lock()
	target := d.pub.pickLayer(d.quality)
	d.target = target
	switching := d.current != target
	d.mu.Unlock()
	if switching {
		d.pub.requestKeyframe(target)
	}
}

func (d *downTrack) write(rid string, in *rtpPacket) {
	d.mu.Lock()
	if rid != d.current || !d.started {
		if rid != d.target {
			d.mu.Unlock()
			return
		}
		if !isKeyframe(d.pub.codec.MimeType, in.pkt) {
			d.mu.Unlock()
			d.pub.requestKeyframe(rid)
			return
		}
		clock := d.pub.codec.ClockRate / 1000
		if !d.started {
			d.seqOffset, d.tsOffset = 0, 0
		} else {
			gap := clock * 33
			if el := in.arrival.Sub(d.lastWrite); el > 33*time.Millisecond {
				gap = uint32(el.Milliseconds()) * clock
			}
			d.seqOffset = d.lastSeq + 1 - in.pkt.SequenceNumber
			d.tsOffset = d.lastTS + gap - in.pkt.Timestamp
		}
		d.current = rid
		d.started = true
	}
	seq := in.pkt.SequenceNumber + d.seqOffset
	ts := in.pkt.Timestamp + d.tsOffset
	if int16(seq-d.lastSeq) > 0 || d.lastWrite.IsZero() {
		d.lastSeq, d.lastTS = seq, ts
	}
	d.lastWrite = in.arrival
	d.mu.Unlock()

	out := &rtp.Packet{Header: rtp.Header{
		Version: 2, Marker: in.pkt.Marker, PayloadType: in.pkt.PayloadType,
		SequenceNumber: seq, Timestamp: ts, SSRC: in.pkt.SSRC,
	}, Payload: in.pkt.Payload}
	if err := d.track.WriteRTP(out); err == nil {
		d.sub.room.sfu.bytesOut.Add(uint64(len(in.pkt.Payload) + 12))
	}
}

// readRTCP forwards keyframe requests of the subscriber to the publisher.
func (d *downTrack) readRTCP() {
	for {
		pkts, _, err := d.sender.ReadRTCP()
		if err != nil {
			return
		}
		for _, p := range pkts {
			switch p.(type) {
			case *rtcp.PictureLossIndication, *rtcp.FullIntraRequest:
				d.mu.Lock()
				rid := d.current
				if !d.started {
					rid = d.target
				}
				d.mu.Unlock()
				d.pub.requestKeyframe(rid)
			}
		}
	}
}

// isKeyframe detects the start of a VP8 or H.264 keyframe. Audio packets
// always qualify.
func isKeyframe(mime string, pkt *rtp.Packet) bool {
	b := pkt.Payload
	switch mime {
	case webrtc.MimeTypeVP8:
		if len(b) < 1 {
			return false
		}
		start := b[0]&0x10 != 0 && b[0]&0x0f == 0
		i := 1
		if b[0]&0x80 != 0 { // X: extended control bits
			if len(b) < 2 {
				return false
			}
			x := b[1]
			i = 2
			if x&0x80 != 0 { // I: picture id
				if len(b) <= i {
					return false
				}
				if b[i]&0x80 != 0 {
					i += 2
				} else {
					i++
				}
			}
			if x&0x40 != 0 { // L: TL0PICIDX
				i++
			}
			if x&0x20 != 0 || x&0x10 != 0 { // T or K
				i++
			}
		}
		return start && len(b) > i && b[i]&0x01 == 0
	case webrtc.MimeTypeH264:
		if len(b) < 2 {
			return false
		}
		switch nal := b[0] & 0x1f; nal {
		case 5, 7:
			return true
		case 24: // STAP-A
			for off := 1; off+2 < len(b); {
				size := int(b[off])<<8 | int(b[off+1])
				if off+2 >= len(b) {
					break
				}
				if t := b[off+2] & 0x1f; t == 5 || t == 7 {
					return true
				}
				off += 2 + size
			}
			return false
		case 28: // FU-A
			return b[1]&0x80 != 0 && (b[1]&0x1f == 5 || b[1]&0x1f == 7)
		}
		return false
	default:
		return true
	}
}
