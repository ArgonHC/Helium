package httpapi

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/chat"
	"github.com/ArgonHC/Helium/server/internal/push"
	"github.com/ArgonHC/Helium/server/internal/settings"
)

// clientInfo identifies a Helium server to the mobile and desktop apps,
// whose server picker runs on its own origin (CORS, no credentials).
func (a *API) clientInfo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	writeJSON(w, http.StatusOK, map[string]any{
		"app":         "helium",
		"server_name": a.Settings.String(r.Context(), settings.ServerName, "Helium"),
		// The current address; differs from the one the app used after a
		// domain change.
		"url": a.Config.PublicURL,
	})
}

// clientDownloads lists the app installers of the GitHub releases (known
// from the last update check).
func (a *API) clientDownloads(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.Updates.Downloads(r.Context()))
}

// pushNativeStatus tells the apps whether the server sends native push to
// their platform.
func (a *API) pushNativeStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.Push.NativeStatus())
}

func (a *API) pushRegisterDevice(w http.ResponseWriter, r *http.Request) {
	var req push.DeviceInput
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	p := principalFrom(r.Context())
	sid := p.SessionID
	if err := a.Push.RegisterDevice(r.Context(), p.UserID, &sid, req); err != nil {
		a.fail(w, r, err)
		return
	}
	noContent(w)
}

func (a *API) pushUnregisterDevice(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.Push.UnregisterDevice(r.Context(), userFrom(r.Context()).ID, req.Token); err != nil {
		a.fail(w, r, err)
		return
	}
	noContent(w)
}

func (a *API) adminGetPush(w http.ResponseWriter, r *http.Request) {
	v, err := a.Push.NativeAdmin(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (a *API) adminPutPush(w http.ResponseWriter, r *http.Request) {
	var req push.NativeInput
	if err := decodeLimit(w, r, &req, 64<<10); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.Push.ConfigureNative(r.Context(), req); err != nil {
		a.fail(w, r, err)
		return
	}
	st := a.Push.NativeStatus()
	a.Audit.Log(r.Context(), audit.Event{Action: "push.native_updated", TargetType: "push",
		Metadata: map[string]any{"android": st.Android, "ios": st.IOS}})
	a.adminGetPush(w, r)
}

// adminTestPush sends a test notification to the admin's own app
// installations.
func (a *API) adminTestPush(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title string `json:"title"`
		Body  string `json:"body"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	title := clip(strings.TrimSpace(req.Title), 100)
	if title == "" {
		title = a.Settings.String(r.Context(), settings.ServerName, "Helium")
	}
	body := clip(strings.TrimSpace(req.Body), 200)
	if body == "" {
		body = "Push notifications work."
	}
	res, err := a.Push.SendTest(r.Context(), userFrom(r.Context()).ID, chat.Notification{
		Title: title, Body: body, URL: "/", Tag: "test", Kind: "test",
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
