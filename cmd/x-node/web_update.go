package main

import (
	"context"
	"net/http"
	"time"
)

// updateCacheTTL keeps the dashboard from spending the anonymous GitHub rate
// limit on every reload. "Check again" passes ?refresh=1 to bypass it.
const updateCacheTTL = 30 * time.Minute

// updateCheckTimeout is shorter than the browser's own deadline (20 s), so the
// page gets a real answer instead of an aborted request that it has to retry.
const updateCheckTimeout = 15 * time.Second

// currentUpdate returns the cached release check or asks GitHub. A failed
// refresh keeps the last successful answer and reports the error next to it,
// so a temporary network problem does not hide a known update.
func (w *webServer) currentUpdate(force bool) (*updateInfo, error) {
	w.updateMu.Lock()
	if !force && w.updateCache != nil && time.Since(w.updateCheckedAt) < updateCacheTTL {
		info := *w.updateCache
		w.updateMu.Unlock()
		return &info, nil
	}
	w.updateMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), updateCheckTimeout)
	defer cancel()
	info, err := checkForUpdate(ctx, daemonVersion)
	if err != nil {
		w.updateMu.Lock()
		cached := w.updateCache
		w.updateMu.Unlock()
		if cached != nil {
			stale := *cached
			stale.Error = err.Error()
			return &stale, nil
		}
		return nil, err
	}
	w.updateMu.Lock()
	w.updateCache = info
	w.updateCheckedAt = time.Now()
	w.updateMu.Unlock()
	copy := *info
	return &copy, nil
}

func (w *webServer) handleUpdateGet(rw http.ResponseWriter, r *http.Request) {
	info, err := w.currentUpdate(r.URL.Query().Get("refresh") != "")
	if err != nil {
		writeJSON(rw, http.StatusBadGateway, errorResponse{Error: "update_failed", Message: err.Error()})
		return
	}
	w.updateMu.Lock()
	info.Helper = requestHelperInstalled()
	info.Running = w.updateRunning
	info.YggRunning = w.yggRunning
	if info.Error == "" {
		info.Error = w.updateError
	}
	if info.YggError == "" {
		info.YggError = w.yggError
	}
	w.updateMu.Unlock()
	// The Yggdrasil state is local and changes right after the upgrade, so it
	// is read fresh on every request instead of riding the cached GitHub answer.
	info.YggVersion, info.YggTarget, info.YggOutdated, info.YggBlocked = yggUpdateState()
	writeJSON(rw, http.StatusOK, info)
}

// handleUpdateYggPost upgrades the Yggdrasil package to the release this
// X-Node build expects. It covers a node whose X-Node is already the latest
// release but whose Yggdrasil is still the older package: an upgrade from a
// release whose updater replaced only the X-Node binaries, or a Yggdrasil
// step that failed and is being repeated.
func (w *webServer) handleUpdateYggPost(rw http.ResponseWriter, r *http.Request) {
	if !requestHelperInstalled() {
		writeJSON(rw, http.StatusConflict, errorResponse{
			Error:   "helper_missing",
			Message: "The root helper is not installed; run \"sudo x-node update ygg\" on the server",
		})
		return
	}
	installed, target, outdated, blocked := yggUpdateState()
	if !outdated {
		message := "Yggdrasil is already up to date"
		if installed != "" {
			message = "Yggdrasil " + installed + " is already the expected release"
		}
		writeJSON(rw, http.StatusBadRequest, errorResponse{Error: "already_latest", Message: message})
		return
	}
	if blocked != "" {
		writeJSON(rw, http.StatusConflict, errorResponse{Error: "ygg_unsupported", Message: blocked})
		return
	}
	w.updateMu.Lock()
	if w.yggRunning || w.updateRunning {
		w.updateMu.Unlock()
		writeJSON(rw, http.StatusConflict, errorResponse{Error: "already_running", Message: "An upgrade is already running"})
		return
	}
	w.yggRunning = true
	w.yggError = ""
	w.updateMu.Unlock()
	w.log.info("web: upgrading yggdrasil %s to %s", installed, target)
	writeJSON(rw, http.StatusAccepted, map[string]any{
		"ok": true, "upgrading": true, "from": installed, "to": target,
	})

	go func() {
		out, err := runHelper(helperRequest{Action: "ygg-upgrade"})
		w.updateMu.Lock()
		w.yggRunning = false
		if err != nil {
			w.yggError = err.Error()
			w.updateMu.Unlock()
			w.log.warn("web: yggdrasil upgrade failed: %v", err)
			return
		}
		w.yggError = ""
		w.updateMu.Unlock()
		w.log.info("web: yggdrasil upgrade finished: %s", out)
	}()
}

// handleUpdatePost starts an upgrade through the root helper. The answer is
// sent before the helper replaces the binary and restarts the service, so the
// browser sees "started" instead of a dropped connection.
func (w *webServer) handleUpdatePost(rw http.ResponseWriter, r *http.Request) {
	if !requestHelperInstalled() {
		writeJSON(rw, http.StatusConflict, errorResponse{
			Error:   "helper_missing",
			Message: "The root helper is not installed; run \"sudo x-node update upgrade\" on the server",
		})
		return
	}
	w.updateMu.Lock()
	if w.updateRunning || w.yggRunning {
		w.updateMu.Unlock()
		writeJSON(rw, http.StatusConflict, errorResponse{Error: "already_running", Message: "An upgrade is already running"})
		return
	}
	w.updateMu.Unlock()

	info, err := w.currentUpdate(false)
	if err != nil {
		writeJSON(rw, http.StatusBadGateway, errorResponse{Error: "update_failed", Message: err.Error()})
		return
	}
	if !info.Available {
		writeJSON(rw, http.StatusBadRequest, errorResponse{Error: "already_latest", Message: "x-node is already the latest release"})
		return
	}
	if !info.CanUpgrade {
		writeJSON(rw, http.StatusBadRequest, errorResponse{
			Error:   "no_asset",
			Message: "The release has no archive for this platform; update from the release page",
		})
		return
	}

	w.updateMu.Lock()
	if w.updateRunning || w.yggRunning {
		w.updateMu.Unlock()
		writeJSON(rw, http.StatusConflict, errorResponse{Error: "already_running", Message: "An upgrade is already running"})
		return
	}
	w.updateRunning = true
	w.updateError = ""
	w.updateMu.Unlock()
	w.log.info("web: upgrading x-node %s to %s", info.Current, info.Latest)
	writeJSON(rw, http.StatusAccepted, map[string]any{
		"ok": true, "upgrading": true, "from": info.Current, "to": info.Latest,
	})

	go func() {
		out, err := runHelper(helperRequest{Action: "upgrade"})
		w.updateMu.Lock()
		w.updateRunning = false
		if err != nil {
			w.updateError = err.Error()
			w.updateMu.Unlock()
			w.log.warn("web: upgrade failed: %v", err)
			return
		}
		w.updateError = ""
		w.updateMu.Unlock()
		w.log.info("web: upgrade finished: %s", out)
	}()
}
