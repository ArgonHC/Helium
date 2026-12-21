package app_test

import (
	"context"
	"testing"

	"github.com/ArgonHC/Helium/server/internal/rbac"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// sameIDs reports whether a JSON list holds exactly the given ids.
func sameIDs(raw any, ids ...string) bool {
	list, ok := raw.([]any)
	if !ok || len(list) != len(ids) {
		return false
	}
	for i, id := range ids {
		if list[i] != id {
			return false
		}
	}
	return true
}

func TestRoleMentionsAndSlowmode(t *testing.T) {
	a, base := setup(t)
	ctx := context.Background()
	for _, name := range []string{"ulla", "uwe", "jan", "bea"} {
		createUser(t, a, name, "user")
	}
	createUser(t, a, "mod", "moderator")
	role := func(name string, perms rbac.Permissions, pos int, mentionable bool) *store.Role {
		r, err := a.Store.CreateRole(ctx, store.RoleInput{Name: name, Permissions: int64(perms), Position: pos, Mentionable: mentionable})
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
	raiders := role("Raiders", 0, 150, true)
	officers := role("Officers", 0, 160, false)
	give("ulla", raiders)
	give("ulla", officers)
	give("uwe", raiders)
	give("jan", role("Janitor", rbac.ManageMessages, 170, false))
	give("bea", role("Regular", rbac.BypassChannelLimits, 180, false))
	give("mod", role("Channel Manager", rbac.ManageChannels|rbac.ManageRoles, 400, false))
	ulla, ullaID := login(t, base, "ulla")
	uwe, uweID := login(t, base, "uwe")
	jan, _ := login(t, base, "jan")
	bea, _ := login(t, base, "bea")
	mod, _ := login(t, base, "mod")
	general := str(channelsByName(ulla)["general"], "id")

	mentionCount := func(c *client, channelID string) float64 {
		t.Helper()
		r := c.expect(c.do("GET", "/api/read-states", nil), 200, "read states")
		for _, raw := range r.body["read_states"].([]any) {
			if s := raw.(map[string]any); s["channel_id"] == channelID {
				n, _ := s["mention_count"].(float64)
				return n
			}
		}
		return 0
	}

	// --- Roles that allow mentions can be mentioned by every member, other
	// roles only with MENTION_EVERYONE. Code spans are not mentions.
	ws, _ := dialWS(t, base, ulla.token)
	r := uwe.expect(uwe.do("POST", "/api/channels/"+general+"/messages", map[string]any{
		"content": "Pull at 8 <@&" + raiders.ID + "> <@&" + officers.ID + "> `<@&" + raiders.ID + ">`",
	}), 201, "member mentions roles")
	msgID := str(r.body, "id")
	if !sameIDs(r.body["mention_roles"], raiders.ID) {
		t.Fatalf("mention_roles = %v, want only the mentionable role", r.body["mention_roles"])
	}
	if ev := ws.waitFor("message.created"); !sameIDs(ev.D["mention_roles"], raiders.ID) {
		t.Fatalf("event mention_roles = %v", ev.D["mention_roles"])
	}
	if n := mentionCount(ulla, general); n != 1 {
		t.Fatalf("role member mention count = %v, want 1", n)
	}
	if n := mentionCount(uwe, general); n != 0 {
		t.Fatalf("the author is not mentioned by their own role mention, count = %v", n)
	}
	r = mod.expect(mod.do("POST", "/api/channels/"+general+"/messages", map[string]any{
		"content": "<@&" + officers.ID + "> and <@" + ullaID + ">",
	}), 201, "moderator mentions a closed role")
	if !sameIDs(r.body["mention_roles"], officers.ID) || !sameIDs(r.body["mentions"], ullaID) {
		t.Fatalf("moderator mentions: roles %v, users %v", r.body["mention_roles"], r.body["mentions"])
	}
	if n := mentionCount(ulla, general); n != 2 {
		t.Fatalf("a user mentioned directly and through a role counts once per message, got %v, want 2", n)
	}

	// --- Edits update the mentioned roles but notify nobody again.
	r = uwe.expect(uwe.do("PATCH", "/api/messages/"+msgID, map[string]string{"content": "Pull at 9, no ping"}), 200, "edit role mention away")
	if !sameIDs(r.body["mention_roles"]) {
		t.Fatalf("edited mention_roles = %v, want none", r.body["mention_roles"])
	}
	r = uwe.expect(uwe.do("PATCH", "/api/messages/"+msgID, map[string]string{"content": "Pull at 9 <@&" + raiders.ID + ">"}), 200, "edit role mention back")
	if !sameIDs(r.body["mention_roles"], raiders.ID) {
		t.Fatalf("edited mention_roles = %v", r.body["mention_roles"])
	}
	if n := mentionCount(ulla, general); n != 2 {
		t.Fatalf("edits must not raise mention counts, got %v", n)
	}

	// --- Members who cannot see the channel are not counted.
	modRole, err := a.Store.GetRoleBySystemKey(ctx, "moderator")
	if err != nil {
		t.Fatal(err)
	}
	r = mod.expect(mod.do("POST", "/api/channels", map[string]any{"kind": "text", "name": "officers"}), 201, "create private channel")
	private := str(r.body, "id")
	mod.expect(mod.do("PUT", "/api/channels/"+private+"/overwrites", map[string]any{"overwrites": []map[string]any{
		{"everyone": true, "deny": int64(rbac.ViewChannel)},
		{"role_id": officers.ID, "allow": int64(rbac.ViewChannel)},
		{"role_id": modRole.ID, "allow": int64(rbac.ViewChannel)},
	}}), 204, "make channel private")
	mod.expect(mod.do("POST", "/api/channels/"+private+"/messages", map[string]any{"content": "<@&" + raiders.ID + ">"}), 201, "mention raiders in private channel")
	var hidden int
	if err := a.Pool.QueryRow(ctx, `SELECT count(*) FROM read_states WHERE user_id = $1 AND channel_id = $2 AND mention_count > 0`,
		uweID, private).Scan(&hidden); err != nil || hidden != 0 {
		t.Fatalf("a member who cannot see the channel was counted: %d, %v", hidden, err)
	}
	if n := mentionCount(ulla, private); n != 1 {
		t.Fatalf("visible role member mention count = %v, want 1", n)
	}

	// --- Direct messages carry no role mentions.
	r = uwe.expect(uwe.do("POST", "/api/dms", map[string]any{"user_id": ullaID}), 201, "open DM")
	dm := str(r.body, "id")
	r = uwe.expect(uwe.do("POST", "/api/dms/"+dm+"/messages", map[string]any{"content": "<@&" + raiders.ID + ">"}), 201, "role mention in DM")
	if !sameIDs(r.body["mention_roles"]) {
		t.Fatalf("DM mention_roles = %v, want none", r.body["mention_roles"])
	}

	// --- Slow mode: BYPASS_CHANNEL_LIMITS skips it, MANAGE_MESSAGES alone
	// does not.
	r = mod.expect(mod.do("POST", "/api/channels", map[string]any{"kind": "text", "name": "slow"}), 201, "create slow channel")
	slow := str(r.body, "id")
	mod.expect(mod.do("PATCH", "/api/channels/"+slow, map[string]any{"slowmode_seconds": 60}), 200, "turn on slow mode")
	for _, c := range []struct {
		name   string
		client *client
		second int
	}{{"member", uwe, 429}, {"manage messages", jan, 429}, {"bypass channel limits", bea, 201}, {"moderator", mod, 201}} {
		send := func() resp {
			return c.client.do("POST", "/api/channels/"+slow+"/messages", map[string]any{"content": "hello from " + c.name})
		}
		c.client.expect(send(), 201, c.name+" first message")
		if r := c.client.expect(send(), c.second, c.name+" second message"); c.second == 429 && str(r.body, "code") != "slowmode" {
			t.Fatalf("%s: unexpected error %v", c.name, r.body)
		}
	}
}
