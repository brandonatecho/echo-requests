package update

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"time"
)

// Register adds the update API to mux:
//
//	GET  /api/update[?refresh=1]   the status; refresh asks GitHub again (rate limited)
//	POST /api/update/skip          {"version": "x.y.z"}: do not prompt for this version again
//	POST /api/update/install       download, verify and install the latest release
//	POST /api/update/restart       restart into the installed version (restart is called after replying)
//
// Installing and restarting change the machine the program runs on, so they are only accepted from
// that machine: a request that arrives from another host, or through a proxy (X-Forwarded-For), is
// refused and the status says why. Anything can read the status and skip a prompt.
func Register(mux *http.ServeMux, u *Updater, restart func()) {
	mux.HandleFunc("GET /api/update", func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		if r.URL.Query().Get("refresh") == "1" {
			cctx, cancel := contextWithTimeout(ctx, 20*time.Second)
			defer cancel()
			_, _ = u.Check(cctx, true) // a failure is reported in the status
		}
		s := u.Wait(ctx, 4*time.Second) // the startup check may still be running
		writeJSON(w, http.StatusOK, localOnly(s, r))
	})
	mux.HandleFunc("POST /api/update/skip", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Version string `json:"version"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&in); err != nil || in.Version == "" {
			writeErr(w, http.StatusBadRequest, `send {"version": "x.y.z"}`)
			return
		}
		if err := u.Skip(in.Version); err != nil {
			writeErr(w, http.StatusConflict, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, localOnly(u.Status(), r))
	})
	mux.HandleFunc("POST /api/update/install", func(w http.ResponseWriter, r *http.Request) {
		if !fromThisMachine(r) {
			writeErr(w, http.StatusForbidden, notLocalReason)
			return
		}
		res, err := u.Install(r.Context())
		if err != nil {
			writeErr(w, http.StatusConflict, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, res)
	})
	mux.HandleFunc("POST /api/update/restart", func(w http.ResponseWriter, r *http.Request) {
		if !fromThisMachine(r) {
			writeErr(w, http.StatusForbidden, notLocalReason)
			return
		}
		if u.Status().Installed == "" {
			writeErr(w, http.StatusConflict, "no update has been installed, so there is nothing to restart into")
			return
		}
		if restart == nil {
			writeErr(w, http.StatusConflict, "this program cannot restart itself; start it again by hand")
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]string{"status": "restarting"})
		go func() {
			time.Sleep(300 * time.Millisecond) // let the reply reach the browser first
			restart()
		}()
	})
}

const notLocalReason = "an update can only be installed from the machine the program runs on"

// localOnly withholds the ability to install from a request that is not from this machine.
func localOnly(s Status, r *http.Request) Status {
	if s.CanInstall && !fromThisMachine(r) {
		s.CanInstall, s.CannotInstallReason = false, notLocalReason
	}
	return s
}

// fromThisMachine is true for a direct connection from a loopback address. A request that carries
// proxy headers came from somewhere else, whatever address the proxy connects from.
func fromThisMachine(r *http.Request) bool {
	if r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("Forwarded") != "" || r.Header.Get("X-Real-Ip") != "" {
		return false
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func contextWithTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, d)
}
