package channels

import "github.com/ArgonHC/Helium/server/internal/store"

// View is the client representation of a channel. The password hash is
// never exposed; has_password tells clients to ask for it.
type View struct {
	ID              string  `json:"id"`
	ParentID        *string `json:"parent_id"`
	Kind            string  `json:"kind"`
	Name            string  `json:"name"`
	Topic           *string `json:"topic"`
	Position        int     `json:"position"`
	IsTemporary     bool    `json:"is_temporary"`
	OwnerID         *string `json:"owner_id"`
	IsAFK           bool    `json:"is_afk"`
	MaxParticipants *int    `json:"max_participants"`
	HasPassword     bool    `json:"has_password"`
	AudioBitrate    int     `json:"audio_bitrate"`
	AudioStereo     bool    `json:"audio_stereo"`
	AudioMusicMode  bool    `json:"audio_music_mode"`
	VideoEnabled    bool    `json:"video_enabled"`
	E2EEEnabled     bool    `json:"e2ee_enabled"`
	ForcePushToTalk bool    `json:"force_push_to_talk"`
	SlowmodeSeconds int     `json:"slowmode_seconds"`
	RetentionDays   *int    `json:"retention_days"`
	// Private is set when the everyone overwrites hide the channel (itself
	// or through a parent): only allowed roles and members see it.
	Private     bool  `json:"private"`
	Permissions int64 `json:"permissions"`
}

// ViewOf converts a channel with the viewer's permissions.
func (s *Service) ViewOf(c store.Channel, perms int64) View {
	v := viewOf(c, perms)
	v.Private = s.Private(c.ID)
	return v
}

func viewOf(c store.Channel, perms int64) View {
	return View{
		ID: c.ID, ParentID: c.ParentID, Kind: c.Kind, Name: c.Name, Topic: c.Topic, Position: c.Position,
		IsTemporary: c.IsTemporary, OwnerID: c.OwnerID, IsAFK: c.IsAFK, MaxParticipants: c.MaxParticipants,
		HasPassword: c.PasswordHash != nil, AudioBitrate: c.AudioBitrate, AudioStereo: c.AudioStereo,
		AudioMusicMode: c.AudioMusicMode, VideoEnabled: c.VideoEnabled, E2EEEnabled: c.E2EEEnabled,
		ForcePushToTalk: c.ForcePushToTalk, SlowmodeSeconds: c.SlowmodeSeconds, RetentionDays: c.RetentionDays,
		Permissions: perms,
	}
}

// Views returns the visible channel tree of a subject.
func (s *Service) Views(sub Subject) []View {
	vis := s.Visible(sub)
	out := make([]View, len(vis))
	for i, v := range vis {
		out[i] = s.ViewOf(v.Channel, int64(v.Permissions))
	}
	return out
}
