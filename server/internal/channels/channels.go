// Package channels caches the channel tree and computes effective
// permissions per channel.
package channels

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/ArgonHC/Helium/server/internal/rbac"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// Subject is everything needed to compute a user's permissions.
type Subject struct {
	UserID         string
	Roles          []rbac.Role
	IsGuest        bool
	ServerMuted    bool
	ServerDeafened bool
	// TimeoutUntil is set while the user is timed out.
	TimeoutUntil *time.Time
}

// TimedOut reports whether the user is timed out right now.
func (s Subject) TimedOut() bool { return s.TimeoutUntil != nil && time.Now().Before(*s.TimeoutUntil) }

func (s Subject) rbac() rbac.Subject {
	return rbac.Subject{Roles: s.Roles, IsGuest: s.IsGuest, ServerMuted: s.ServerMuted, ServerDeafened: s.ServerDeafened,
		TimedOut: s.TimedOut()}
}

// Base returns the server-wide permissions.
func (s Subject) Base() rbac.Permissions { return rbac.Base(s.rbac()) }

// Service holds an in-memory copy of all channels and overwrites. The
// tree is small (hundreds of rows) and changes rarely; every change calls
// Reload.
type Service struct {
	store *store.Store

	mu         sync.RWMutex
	channels   map[string]*store.Channel
	overwrites map[string][]rbac.Overwrite
	raw        map[string][]store.ChannelOverwrite
	// fed holds shared channels and local copies of other servers' channels.
	fed map[string]*store.ChannelFederation
}

// New creates the service; call Reload before use.
func New(s *store.Store) *Service {
	return &Service{store: s, channels: map[string]*store.Channel{}, overwrites: map[string][]rbac.Overwrite{},
		fed: map[string]*store.ChannelFederation{}}
}

// Reload reads all channels and overwrites from the database.
func (s *Service) Reload(ctx context.Context) error {
	list, err := s.store.ListChannels(ctx)
	if err != nil {
		return err
	}
	ows, err := s.store.ListOverwrites(ctx)
	if err != nil {
		return err
	}
	fed, err := s.store.ChannelFederations(ctx)
	if err != nil {
		return err
	}
	chans := make(map[string]*store.Channel, len(list))
	for i := range list {
		chans[list[i].ID] = &list[i]
	}
	ow := map[string][]rbac.Overwrite{}
	raw := map[string][]store.ChannelOverwrite{}
	for _, o := range ows {
		ow[o.ChannelID] = append(ow[o.ChannelID], overwriteOf(o))
		raw[o.ChannelID] = append(raw[o.ChannelID], o)
	}
	s.mu.Lock()
	s.channels, s.overwrites, s.raw, s.fed = chans, ow, raw, fed
	s.mu.Unlock()
	return nil
}

// overwriteOf converts a stored overwrite; without role and user it applies
// to everyone.
func overwriteOf(o store.ChannelOverwrite) rbac.Overwrite {
	x := rbac.Overwrite{Allow: rbac.Permissions(o.Allow), Deny: rbac.Permissions(o.Deny)}
	if o.RoleID != nil {
		x.RoleID = *o.RoleID
	}
	if o.UserID != nil {
		x.UserID = *o.UserID
	}
	return x
}

func toRBAC(list []store.ChannelOverwrite) []rbac.Overwrite {
	out := make([]rbac.Overwrite, len(list))
	for i, o := range list {
		out[i] = overwriteOf(o)
	}
	return out
}

// Federation returns how a channel takes part in federation (nil for
// channels that are neither shared nor copies of another server's channel).
func (s *Service) Federation(id string) *store.ChannelFederation {
	s.mu.RLock()
	defer s.mu.RUnlock()
	f := s.fed[id]
	if f == nil {
		return nil
	}
	c := *f
	c.Servers = append([]store.ServerRef(nil), f.Servers...)
	return &c
}

// Linked reports whether a channel is the local copy of another server's
// channel, the host's server id, and whether the host still shares it.
func (s *Service) Linked(id string) (hostServerID string, available, ok bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	f := s.fed[id]
	if f == nil || f.HostServerID == nil {
		return "", false, false
	}
	return *f.HostServerID, f.Available, true
}

// Shared reports whether other servers have accepted the channel.
func (s *Service) Shared(id string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	f := s.fed[id]
	return f != nil && f.HostServerID == nil && len(f.Servers) > 0
}

// Federated reports whether a channel is shared or a copy.
func (s *Service) Federated(id string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.fed[id] != nil
}

// Get returns a copy of a channel.
func (s *Service) Get(id string) (store.Channel, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c, ok := s.channels[id]
	if !ok {
		return store.Channel{}, false
	}
	return *c, true
}

// All returns all channels ordered by parent and position.
func (s *Service) All() []store.Channel {
	s.mu.RLock()
	out := make([]store.Channel, 0, len(s.channels))
	for _, c := range s.channels {
		out = append(out, *c)
	}
	s.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].Position != out[j].Position {
			return out[i].Position < out[j].Position
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out
}

// Overwrites returns the raw overwrites of a channel.
func (s *Service) Overwrites(id string) []store.ChannelOverwrite {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]store.ChannelOverwrite(nil), s.raw[id]...)
}

// levels returns the overwrite chain from the root to the channel.
func (s *Service) levels(id string) ([]rbac.ChannelLevel, bool) {
	var chain []string
	cur := id
	for depth := 0; cur != "" && depth < 16; depth++ {
		c, ok := s.channels[cur]
		if !ok {
			return nil, false
		}
		chain = append(chain, cur)
		if c.ParentID == nil {
			break
		}
		cur = *c.ParentID
	}
	levels := make([]rbac.ChannelLevel, len(chain))
	for i := range chain {
		levels[len(chain)-1-i] = rbac.ChannelLevel{Overwrites: s.overwrites[chain[i]]}
	}
	return levels, true
}

// Permissions returns the effective permissions of a subject in a channel
// (0 if the channel does not exist or is not visible).
func (s *Service) Permissions(sub Subject, channelID string) rbac.Permissions {
	s.mu.RLock()
	defer s.mu.RUnlock()
	levels, ok := s.levels(channelID)
	if !ok {
		return 0
	}
	return rbac.InChannel(sub.rbac(), sub.UserID, levels)
}

// PermissionsWith returns the permissions a subject would have in a channel
// if its own overwrites were replaced by list (the ancestors keep theirs).
// It answers "would this change lock me out?" before saving.
func (s *Service) PermissionsWith(sub Subject, channelID string, list []store.ChannelOverwrite) rbac.Permissions {
	s.mu.RLock()
	defer s.mu.RUnlock()
	levels, ok := s.levels(channelID)
	if !ok {
		return 0
	}
	levels[len(levels)-1] = rbac.ChannelLevel{Overwrites: toRBAC(list)}
	return rbac.InChannel(sub.rbac(), sub.UserID, levels)
}

// Private reports whether the everyone overwrites hide a channel, itself or
// through one of its parents.
func (s *Service) Private(channelID string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	levels, ok := s.levels(channelID)
	return ok && rbac.HiddenFromEveryone(levels)
}

// Ancestors returns the parents of a channel, root first.
func (s *Service) Ancestors(channelID string) []store.Channel {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []store.Channel
	c, ok := s.channels[channelID]
	for depth := 0; ok && c.ParentID != nil && depth < 16; depth++ {
		c, ok = s.channels[*c.ParentID]
		if ok {
			out = append([]store.Channel{*c}, out...)
		}
	}
	return out
}

// Can reports whether a subject has all given permissions in a channel.
func (s *Service) Can(sub Subject, channelID string, perm rbac.Permissions) bool {
	return s.Permissions(sub, channelID).Has(perm)
}

// Visible returns the channels a subject can see, with their permissions.
// A channel is only visible if its parent is visible too.
func (s *Service) Visible(sub Subject) []VisibleChannel {
	all := s.All()
	perms := make(map[string]rbac.Permissions, len(all))
	for _, c := range all {
		perms[c.ID] = s.Permissions(sub, c.ID)
	}
	var out []VisibleChannel
	for _, c := range all {
		p := perms[c.ID]
		if !p.Has(rbac.ViewChannel) {
			continue
		}
		visible := true
		for cur := c.ParentID; cur != nil; {
			if !perms[*cur].Has(rbac.ViewChannel) {
				visible = false
				break
			}
			parent, ok := s.Get(*cur)
			if !ok {
				break
			}
			cur = parent.ParentID
		}
		if visible {
			out = append(out, VisibleChannel{Channel: c, Permissions: p})
		}
	}
	return out
}

// CanView reports whether a subject can see a channel and all its parents.
func (s *Service) CanView(sub Subject, channelID string) bool {
	for cur, depth := channelID, 0; depth < 16; depth++ {
		if !s.Can(sub, cur, rbac.ViewChannel) {
			return false
		}
		c, ok := s.Get(cur)
		if !ok {
			return false
		}
		if c.ParentID == nil {
			return true
		}
		cur = *c.ParentID
	}
	return false
}

// VisibleIDs returns the ids of visible channels.
func (s *Service) VisibleIDs(sub Subject) []string {
	vis := s.Visible(sub)
	out := make([]string, len(vis))
	for i, v := range vis {
		out[i] = v.Channel.ID
	}
	return out
}

// VisibleChannel is a channel plus the viewer's effective permissions.
type VisibleChannel struct {
	Channel     store.Channel
	Permissions rbac.Permissions
}

// AFKChannel returns the AFK channel, if one is configured.
func (s *Service) AFKChannel() (store.Channel, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, c := range s.channels {
		if c.IsAFK {
			return *c, true
		}
	}
	return store.Channel{}, false
}

// Descendants returns a channel and all channels below it.
func (s *Service) Descendants(id string) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []string{id}
	for i := 0; i < len(out); i++ {
		for _, c := range s.channels {
			if c.ParentID != nil && *c.ParentID == out[i] {
				out = append(out, c.ID)
			}
		}
	}
	return out
}
