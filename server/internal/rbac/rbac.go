// Package rbac defines Helium's permission bits and the effective permission
// calculation. Keep the bit numbers in sync with migration 000002 and
// docs/architecture.md (section 8.4).
package rbac

import (
	"math/bits"
	"sort"
)

// Permissions is a set of permission bits.
type Permissions uint64

// Permission bits.
const (
	Administrator       Permissions = 1 << 0
	ManageServer        Permissions = 1 << 1
	ManageRoles         Permissions = 1 << 2
	ManageChannels      Permissions = 1 << 3
	ManageUsers         Permissions = 1 << 4
	ViewAuditLog        Permissions = 1 << 5
	ManageInvites       Permissions = 1 << 6
	ManageUpdates       Permissions = 1 << 7
	ManageBackups       Permissions = 1 << 8
	KickMembers         Permissions = 1 << 9
	BanMembers          Permissions = 1 << 10
	MuteMembers         Permissions = 1 << 11
	DeafenMembers       Permissions = 1 << 12
	MoveMembers         Permissions = 1 << 13
	ManageMessages      Permissions = 1 << 14
	PrioritySpeaker     Permissions = 1 << 15
	BypassChannelLimits Permissions = 1 << 16
	ViewChannel         Permissions = 1 << 17
	Connect             Permissions = 1 << 18
	Speak               Permissions = 1 << 19
	UseVoiceActivity    Permissions = 1 << 20
	Video               Permissions = 1 << 21
	ScreenShare         Permissions = 1 << 22
	SendMessages        Permissions = 1 << 23
	AttachFiles         Permissions = 1 << 24
	EmbedLinks          Permissions = 1 << 25
	MentionEveryone     Permissions = 1 << 26
	CreateTempChannels  Permissions = 1 << 27
	DirectMessages      Permissions = 1 << 28
	P2PCalls            Permissions = 1 << 29
	ChangeNickname      Permissions = 1 << 30
)

// All contains every defined permission bit.
const All Permissions = (1 << 31) - 1

// ManagementMask contains server-wide management permissions (bits 0-16).
const ManagementMask Permissions = (1 << 17) - 1

// GuestForbidden are permissions a guest account never has, whatever roles
// it is given.
const GuestForbidden = ManagementMask | AttachFiles | CreateTempChannels |
	DirectMessages | P2PCalls | MentionEveryone

// ChannelScoped are the permissions channel overwrites can allow or deny:
// everything a member does inside a channel plus the channel-bound
// management and moderation rights. MANAGE_CHANNELS in a category lets a
// role create, edit, sort and delete the channels in it. The other
// management bits (server settings, roles, users, bans, ...) are
// server-wide and always come from the roles alone.
const ChannelScoped = (All &^ ManagementMask) | ManageChannels | KickMembers | MuteMembers | DeafenMembers |
	MoveMembers | ManageMessages | PrioritySpeaker | BypassChannelLimits

// TimeoutDenied are the permissions a member loses while timed out: they can
// still read, but not write, react, talk, share or start calls.
const TimeoutDenied = SendMessages | AttachFiles | EmbedLinks | MentionEveryone | Connect | Speak | Video |
	ScreenShare | PrioritySpeaker | CreateTempChannels | DirectMessages | P2PCalls

var names = map[Permissions]string{
	Administrator: "ADMINISTRATOR", ManageServer: "MANAGE_SERVER", ManageRoles: "MANAGE_ROLES",
	ManageChannels: "MANAGE_CHANNELS", ManageUsers: "MANAGE_USERS", ViewAuditLog: "VIEW_AUDIT_LOG",
	ManageInvites: "MANAGE_INVITES", ManageUpdates: "MANAGE_UPDATES", ManageBackups: "MANAGE_BACKUPS",
	KickMembers: "KICK_MEMBERS", BanMembers: "BAN_MEMBERS", MuteMembers: "MUTE_MEMBERS",
	DeafenMembers: "DEAFEN_MEMBERS", MoveMembers: "MOVE_MEMBERS", ManageMessages: "MANAGE_MESSAGES",
	PrioritySpeaker: "PRIORITY_SPEAKER", BypassChannelLimits: "BYPASS_CHANNEL_LIMITS",
	ViewChannel: "VIEW_CHANNEL", Connect: "CONNECT", Speak: "SPEAK", UseVoiceActivity: "USE_VOICE_ACTIVITY",
	Video: "VIDEO", ScreenShare: "SCREEN_SHARE", SendMessages: "SEND_MESSAGES", AttachFiles: "ATTACH_FILES",
	EmbedLinks: "EMBED_LINKS", MentionEveryone: "MENTION_EVERYONE", CreateTempChannels: "CREATE_TEMP_CHANNELS",
	DirectMessages: "DIRECT_MESSAGES", P2PCalls: "P2P_CALLS", ChangeNickname: "CHANGE_NICKNAME",
}

// Has reports whether p contains all bits of want. ADMINISTRATOR implies
// every permission.
func (p Permissions) Has(want Permissions) bool {
	if p&Administrator != 0 {
		return true
	}
	return p&want == want
}

// Names returns the permission names contained in p, sorted by bit.
func (p Permissions) Names() []string {
	out := make([]string, 0, bits.OnesCount64(uint64(p)))
	for i := 0; i < 31; i++ {
		bit := Permissions(1) << i
		if p&bit != 0 {
			out = append(out, names[bit])
		}
	}
	return out
}

// Valid reports whether p contains only defined bits.
func Valid(p int64) bool {
	return p >= 0 && Permissions(p)&^All == 0
}

// Role is the subset of a role relevant for permission calculations.
type Role struct {
	ID          string
	Permissions Permissions
	Position    int
}

// Subject is the user whose permissions are evaluated.
type Subject struct {
	Roles          []Role
	IsGuest        bool
	ServerMuted    bool
	ServerDeafened bool
	// TimedOut removes TimeoutDenied (administrators are not affected).
	TimedOut bool
}

// Base returns the server-wide permissions of a subject.
func Base(s Subject) Permissions {
	var p Permissions
	for _, r := range s.Roles {
		p |= r.Permissions
	}
	if p&Administrator != 0 && !s.IsGuest {
		return All
	}
	if s.IsGuest {
		p &^= GuestForbidden
	}
	if s.TimedOut {
		p &^= TimeoutDenied
	}
	return p
}

// HighestPosition returns the highest role position of a subject (-1 if
// the subject has no roles).
func HighestPosition(roles []Role) int {
	highest := -1
	for _, r := range roles {
		if r.Position > highest {
			highest = r.Position
		}
	}
	return highest
}

// Overwrite is a channel permission overwrite for a role, a user or, with
// both ids empty, everyone.
type Overwrite struct {
	RoleID string // empty for user and everyone overwrites
	UserID string // empty for role and everyone overwrites
	Allow  Permissions
	Deny   Permissions
}

// Everyone reports whether the overwrite applies to every member.
func (o Overwrite) Everyone() bool { return o.RoleID == "" && o.UserID == "" }

// ChannelLevel holds the overwrites of one channel in the ancestry chain.
type ChannelLevel struct {
	Overwrites []Overwrite
}

// InChannel computes effective permissions in a channel. levels must be
// ordered from the root ancestor down to the channel itself. On every level
// the everyone overwrite applies first, then the combined role overwrites
// (an allow of one role beats a deny of another), then the user overwrite.
// Only ChannelScoped bits change; the other bits always come from the
// roles.
func InChannel(s Subject, userID string, levels []ChannelLevel) Permissions {
	base := Base(s)
	if base&Administrator != 0 {
		return All
	}
	roleIDs := make(map[string]struct{}, len(s.Roles))
	for _, r := range s.Roles {
		roleIDs[r.ID] = struct{}{}
	}
	p := base
	for _, level := range levels {
		var allow, deny Permissions
		var everyoneOW, userOW *Overwrite
		for i := range level.Overwrites {
			ow := &level.Overwrites[i]
			switch {
			case ow.Everyone():
				everyoneOW = ow
			case ow.UserID != "":
				if ow.UserID == userID {
					userOW = ow
				}
			default:
				if _, ok := roleIDs[ow.RoleID]; ok {
					allow |= ow.Allow
					deny |= ow.Deny
				}
			}
		}
		if everyoneOW != nil {
			p = (p &^ everyoneOW.Deny) | everyoneOW.Allow
		}
		p = (p &^ deny) | allow
		if userOW != nil {
			p = (p &^ userOW.Deny) | userOW.Allow
		}
	}
	// Server-wide permissions can neither be granted nor taken away per
	// channel.
	p = (p & ChannelScoped) | (base &^ ChannelScoped)
	if s.IsGuest {
		p &^= GuestForbidden
	}
	if s.ServerMuted {
		p &^= Speak | Video | ScreenShare
	}
	if s.TimedOut {
		p &^= TimeoutDenied
	}
	if p&ViewChannel == 0 {
		return 0
	}
	return p
}

// HiddenFromEveryone reports whether the everyone overwrites alone hide a
// channel: it is private itself or sits below a private category or
// channel. levels are ordered from the root down to the channel; a channel
// is only visible when all its ancestors are visible too.
func HiddenFromEveryone(levels []ChannelLevel) bool {
	hidden := false
	for _, level := range levels {
		for _, ow := range level.Overwrites {
			if !ow.Everyone() {
				continue
			}
			if ow.Deny&ViewChannel != 0 {
				hidden = true
			} else if ow.Allow&ViewChannel != 0 {
				hidden = false
			}
		}
		if hidden {
			return true
		}
	}
	return false
}

// CanManage reports whether an actor may act on a target (moderation, role
// changes): administrators may act on everyone except other administrators'
// last remaining admin rights (checked elsewhere); everyone else only on
// targets whose highest role is strictly lower than their own.
func CanManage(actor, target []Role) bool {
	if Base(Subject{Roles: actor})&Administrator != 0 {
		return true
	}
	return HighestPosition(actor) > HighestPosition(target)
}

// CanAssign reports whether an actor may grant or revoke the given role.
func CanAssign(actor []Role, role Role) bool {
	actorPerms := Base(Subject{Roles: actor})
	if actorPerms&Administrator != 0 {
		return true
	}
	if role.Permissions&^actorPerms != 0 {
		// Nobody can hand out permissions they do not have themselves.
		return false
	}
	return HighestPosition(actor) > role.Position
}

// SortRoles orders roles by position, highest first.
func SortRoles(roles []Role) {
	sort.SliceStable(roles, func(i, j int) bool { return roles[i].Position > roles[j].Position })
}
