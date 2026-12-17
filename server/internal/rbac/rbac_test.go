package rbac

import "testing"

var (
	admin = Role{ID: "admin", Permissions: All, Position: 1000}
	mod   = Role{ID: "mod", Permissions: 2147483136, Position: 500}
	user  = Role{ID: "user", Permissions: 2080243712, Position: 100}
	guest = Role{ID: "guest", Permissions: 10354688, Position: 10}
)

func TestSeedValuesMatchConstants(t *testing.T) {
	want := ViewChannel | Connect | Speak | UseVoiceActivity | Video | ScreenShare | SendMessages |
		AttachFiles | EmbedLinks | CreateTempChannels | DirectMessages | P2PCalls | ChangeNickname
	if user.Permissions != want {
		t.Fatalf("user role seed %d != %d", user.Permissions, want)
	}
	if guest.Permissions != ViewChannel|Connect|Speak|UseVoiceActivity|SendMessages {
		t.Fatal("guest role seed mismatch")
	}
	if mod.Permissions != All&^(ManagementMask&^(KickMembers|BanMembers|MuteMembers|DeafenMembers|MoveMembers|ManageMessages|PrioritySpeaker|BypassChannelLimits)) {
		t.Fatal("moderator role seed mismatch")
	}
}

func TestBase(t *testing.T) {
	if Base(Subject{Roles: []Role{admin}}) != All {
		t.Fatal("administrator must have all permissions")
	}
	p := Base(Subject{Roles: []Role{user, guest}, IsGuest: true})
	if p.Has(AttachFiles) || p.Has(DirectMessages) {
		t.Fatal("guests must never attach files or send DMs")
	}
	if !p.Has(Speak) {
		t.Fatal("guest should be able to speak")
	}
}

func TestInChannel(t *testing.T) {
	s := Subject{Roles: []Role{user}}
	levels := []ChannelLevel{
		{Overwrites: []Overwrite{{RoleID: "user", Deny: Speak}}},
		{Overwrites: []Overwrite{{UserID: "u1", Allow: Speak}}},
	}
	if InChannel(s, "u2", levels).Has(Speak) {
		t.Fatal("role deny should remove SPEAK")
	}
	if !InChannel(s, "u1", levels).Has(Speak) {
		t.Fatal("user allow should restore SPEAK")
	}
	hidden := []ChannelLevel{{Overwrites: []Overwrite{{RoleID: "user", Deny: ViewChannel}}}}
	if InChannel(s, "u1", hidden) != 0 {
		t.Fatal("without VIEW_CHANNEL nothing is allowed")
	}
	grant := []ChannelLevel{{Overwrites: []Overwrite{{RoleID: "user", Allow: ManageRoles | PrioritySpeaker}}}}
	p := InChannel(s, "u1", grant)
	if p.Has(ManageRoles) {
		t.Fatal("channel overwrites must not grant server management")
	}
	if !p.Has(PrioritySpeaker) {
		t.Fatal("channel overwrites may grant PRIORITY_SPEAKER")
	}
	if InChannel(Subject{Roles: []Role{user}, ServerMuted: true}, "u1", nil).Has(Speak) {
		t.Fatal("server-muted users cannot speak")
	}
}

func TestHierarchy(t *testing.T) {
	if !CanManage([]Role{mod}, []Role{user}) || CanManage([]Role{mod}, []Role{mod}) || CanManage([]Role{user}, []Role{mod}) {
		t.Fatal("hierarchy check failed")
	}
	if !CanAssign([]Role{admin}, mod) {
		t.Fatal("admin can assign any role")
	}
	if CanAssign([]Role{mod}, Role{ID: "x", Permissions: ManageRoles, Position: 1}) {
		t.Fatal("cannot hand out permissions one does not have")
	}
	if !CanAssign([]Role{mod}, guest) || CanAssign([]Role{mod}, mod) {
		t.Fatal("moderator may assign only lower roles")
	}
}

func TestTimeout(t *testing.T) {
	user := Role{ID: "u", Permissions: ViewChannel | SendMessages | Connect | Speak | DirectMessages, Position: 1}
	s := Subject{Roles: []Role{user}, TimedOut: true}
	if p := Base(s); p.Has(SendMessages) || p.Has(DirectMessages) || !p.Has(ViewChannel) {
		t.Fatalf("timed out base permissions: %v", p)
	}
	if p := InChannel(s, "u1", nil); p.Has(Connect) || p.Has(Speak) || !p.Has(ViewChannel) {
		t.Fatalf("timed out channel permissions: %v", p)
	}
	admin := Subject{Roles: []Role{{ID: "a", Permissions: Administrator}}, TimedOut: true}
	if Base(admin) != All {
		t.Fatal("administrators are not affected by timeouts")
	}
}
