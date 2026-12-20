package app_test

import (
	"context"
	"testing"

	"github.com/ArgonHC/Helium/server/internal/rbac"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// channelsByName lists the channels a client can see, by name.
func channelsByName(c *client) map[string]map[string]any {
	c.t.Helper()
	r := c.expect(c.do("GET", "/api/channels", nil), 200, "channels")
	out := map[string]map[string]any{}
	for _, raw := range r.body["channels"].([]any) {
		ch := raw.(map[string]any)
		out[str(ch, "name")] = ch
	}
	return out
}

func TestChannelPermissions(t *testing.T) {
	a, base := setup(t)
	ctx := context.Background()
	for _, name := range []string{"boss", "lead", "ulla"} {
		createUser(t, a, name, "user")
	}
	createUser(t, a, "mod", "moderator")
	role := func(name string, perms rbac.Permissions, pos int) *store.Role {
		r, err := a.Store.CreateRole(ctx, store.RoleInput{Name: name, Permissions: int64(perms), Position: pos})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	give := func(user string, r *store.Role) {
		u, err := a.Store.GetUserByLogin(ctx, user)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.Store.AddUserRole(ctx, u.ID, r.ID, nil); err != nil {
			t.Fatal(err)
		}
	}
	channelAdmin := role("Channel Admin", rbac.ManageChannels|rbac.ManageRoles, 400)
	raider := role("Raider", 0, 150)
	raidLead := role("Raid Lead", 0, 200)
	give("boss", channelAdmin)
	give("lead", raider)
	give("lead", raidLead)
	boss, _ := login(t, base, "boss")
	lead, _ := login(t, base, "lead")
	ulla, _ := login(t, base, "ulla")
	mod, _ := login(t, base, "mod")

	general := str(channelsByName(ulla)["general"], "id")

	// --- Sorting needs MANAGE_CHANNELS (it used to be open to every member).
	move := map[string]any{"items": []map[string]any{{"id": general, "parent_id": nil, "position": 7}}}
	ulla.expect(ulla.do("PUT", "/api/channels/positions", move), 403, "member reorders channels")
	lead.expect(lead.do("PUT", "/api/channels/positions", move), 403, "raid lead reorders top level")

	// --- A private category: hidden from everyone, visible for raiders.
	r := boss.expect(boss.do("POST", "/api/channels", map[string]any{"kind": "category", "name": "Raid"}), 201, "create category")
	raid := str(r.body, "id")
	r = boss.expect(boss.do("POST", "/api/channels", map[string]any{"kind": "text", "name": "raid-chat", "parent_id": raid}), 201, "create channel")
	raidChat := str(r.body, "id")
	r = boss.expect(boss.do("POST", "/api/channels", map[string]any{"kind": "voice", "name": "Raid Voice", "parent_id": raid}), 201, "create voice")
	raidVoice := str(r.body, "id")

	private := []map[string]any{
		{"everyone": true, "deny": int64(rbac.ViewChannel)},
		{"role_id": raider.ID, "allow": int64(rbac.ViewChannel)},
		{"role_id": raidLead.ID, "allow": int64(rbac.ManageChannels)},
	}
	if r := boss.expect(boss.do("PUT", "/api/channels/"+raid+"/overwrites", map[string]any{"overwrites": private}), 400, "self lockout"); str(r.body, "code") != "self_lockout" {
		t.Fatalf("unexpected error: %v", r.body)
	}
	private = append(private, map[string]any{"role_id": channelAdmin.ID, "allow": int64(rbac.ViewChannel)})
	boss.expect(boss.do("PUT", "/api/channels/"+raid+"/overwrites", map[string]any{"overwrites": private}), 204, "make category private")

	if _, ok := channelsByName(ulla)["Raid"]; ok {
		t.Fatal("plain members must not see the private category")
	}
	if _, ok := channelsByName(ulla)["raid-chat"]; ok {
		t.Fatal("plain members must not see channels in the private category")
	}
	if _, ok := channelsByName(mod)["raid-chat"]; ok {
		t.Fatal("moderators without the raider role must not see the private category")
	}
	ulla.expect(ulla.do("GET", "/api/channels/"+raidChat+"/messages", nil), 404, "read a hidden channel")
	leadView := channelsByName(lead)
	if leadView["raid-chat"]["private"] != true || leadView["Raid"]["private"] != true {
		t.Fatalf("channels in the private category must be marked private: %v", leadView["raid-chat"])
	}
	if channelsByName(boss)["general"]["private"] == true {
		t.Fatal("general is not private")
	}
	if !rbac.Permissions(int64(leadView["raid-chat"]["permissions"].(float64))).Has(rbac.ManageChannels) {
		t.Fatal("the raid lead must manage channels in the raid category")
	}

	// --- Overwrites list the inherited category rules.
	r = boss.expect(boss.do("GET", "/api/channels/"+raidChat+"/overwrites", nil), 200, "overwrites")
	inherited := r.body["inherited"].([]any)
	if len(inherited) != 1 || str(inherited[0].(map[string]any), "channel_id") != raid {
		t.Fatalf("inherited levels: %v", inherited)
	}
	if first := inherited[0].(map[string]any)["overwrites"].([]any)[0].(map[string]any); first["everyone"] != true {
		t.Fatalf("the everyone overwrite comes back with everyone=true: %v", first)
	}

	// --- Delegated channel management inside the category.
	r = lead.expect(lead.do("POST", "/api/channels", map[string]any{"kind": "text", "name": "loot", "parent_id": raid}), 201, "lead creates channel")
	loot := str(r.body, "id")
	lead.expect(lead.do("POST", "/api/channels", map[string]any{"kind": "text", "name": "outside"}), 403, "lead creates at the top level")
	lead.expect(lead.do("POST", "/api/channels", map[string]any{"kind": "voice", "name": "afk", "parent_id": raid, "is_afk": true}), 403, "lead creates the AFK channel")
	lead.expect(lead.do("PATCH", "/api/channels/"+raidChat, map[string]any{"topic": "Tonight 20:00"}), 200, "lead edits channel")
	lead.expect(lead.do("PATCH", "/api/channels/"+general, map[string]any{"topic": "x"}), 403, "lead edits general")
	lead.expect(lead.do("PATCH", "/api/channels/"+raidChat, map[string]any{"clear_parent": true}), 403, "lead moves channel out")
	sorted := map[string]any{"items": []map[string]any{
		{"id": loot, "parent_id": raid, "position": 0},
		{"id": raidChat, "parent_id": raid, "position": 1},
		{"id": raidVoice, "parent_id": raid, "position": 2},
	}}
	lead.expect(lead.do("PUT", "/api/channels/positions", sorted), 204, "lead sorts the category")
	out := map[string]any{"items": []map[string]any{{"id": loot, "parent_id": nil, "position": 9}}}
	lead.expect(lead.do("PUT", "/api/channels/positions", out), 403, "lead moves a channel to the top level")
	into := map[string]any{"items": []map[string]any{{"id": general, "parent_id": raid, "position": 9}}}
	lead.expect(lead.do("PUT", "/api/channels/positions", into), 403, "lead moves general into the category")
	nest := map[string]any{"items": []map[string]any{{"id": loot, "parent_id": raidChat, "position": 0}}}
	boss.expect(boss.do("PUT", "/api/channels/positions", nest), 422, "channel below a text channel")
	boss.expect(boss.do("POST", "/api/channels", map[string]any{"kind": "text", "name": "x", "parent_id": raidChat}), 422, "create below a text channel")
	lead.expect(lead.do("PUT", "/api/channels/"+loot+"/overwrites", map[string]any{"overwrites": []any{}}), 403, "overwrites need MANAGE_ROLES")

	// --- Members can only change permissions they hold in the channel.
	grant := map[string]any{"overwrites": []map[string]any{{"role_id": raider.ID, "allow": int64(rbac.MoveMembers)}}}
	if r := boss.expect(boss.do("PUT", "/api/channels/"+raidVoice+"/overwrites", grant), 403, "grant MOVE_MEMBERS"); str(r.body, "code") != "permission_escalation" {
		t.Fatalf("unexpected error: %v", r.body)
	}
	server := map[string]any{"overwrites": []map[string]any{{"role_id": raider.ID, "allow": int64(rbac.BanMembers)}}}
	boss.expect(boss.do("PUT", "/api/channels/"+raidVoice+"/overwrites", server), 422, "server permission per channel")
	twice := map[string]any{"overwrites": []map[string]any{{"everyone": true, "deny": int64(rbac.Speak)}, {"everyone": true, "deny": int64(rbac.Video)}}}
	boss.expect(boss.do("PUT", "/api/channels/"+raidVoice+"/overwrites", twice), 422, "two everyone overwrites")

	// --- A sub-channel deny wins over the category grant; deleting the
	// category then needs rights on every channel below it.
	deny := map[string]any{"overwrites": []map[string]any{{"role_id": raidLead.ID, "deny": int64(rbac.ManageChannels)}}}
	boss.expect(boss.do("PUT", "/api/channels/"+loot+"/overwrites", deny), 204, "deny the lead in loot")
	lead.expect(lead.do("PATCH", "/api/channels/"+loot, map[string]any{"topic": "x"}), 403, "lead edits loot")
	if r := lead.expect(lead.do("DELETE", "/api/channels/"+raid, nil), 403, "lead deletes the category"); str(r.body, "code") != "channel_subtree" {
		t.Fatalf("unexpected error: %v", r.body)
	}
	lead.expect(lead.do("DELETE", "/api/channels/"+raidVoice, nil), 204, "lead deletes a channel")

	// --- The access overview lists the overwrites of every visible channel.
	r = boss.expect(boss.do("GET", "/api/admin/channel-access", nil), 200, "channel access")
	if got := r.body["overwrites"].(map[string]any)[loot].([]any); len(got) != 1 {
		t.Fatalf("loot overwrites: %v", got)
	}
	lead.expect(lead.do("GET", "/api/admin/channel-access", nil), 403, "channel access without MANAGE_ROLES")

	// --- Opening the category again shows it to everyone.
	boss.expect(boss.do("PUT", "/api/channels/"+raid+"/overwrites", map[string]any{"overwrites": []any{}}), 204, "make category public")
	if ch, ok := channelsByName(ulla)["raid-chat"]; !ok || ch["private"] == true {
		t.Fatal("members must see the category again")
	}
}
