package main

// The web side of the peer timeout patch: the status the dashboard shows, the
// Patch/Revert buttons and the timeout field. Reading the state needs no root,
// so it is done in the daemon; changing the binary, yggdrasil.conf and the unit
// goes through the root helper.

import (
	"encoding/json"
	"errors"
	"net/http"
)

// handleYggPatchStatus answers with the same document "x-node ygg-patch status"
// prints, so the dashboard and the command line never disagree.
func (w *webServer) handleYggPatchStatus(rw http.ResponseWriter, r *http.Request) {
	writeJSON(rw, http.StatusOK, yggPatchStatusCached(yggBinaryPath()))
}

// handleYggPatchApply and handleYggPatchRevert run one helper action and pass
// its answer through.
func (w *webServer) handleYggPatch(rw http.ResponseWriter, r *http.Request, request helperRequest) {
	out, err := w.runYggHelper(request)
	if err != nil {
		writeJSON(rw, http.StatusInternalServerError, errorResponse{Error: "ygg_patch_failed", Message: err.Error()})
		return
	}
	writeJSON(rw, http.StatusOK, json.RawMessage(out))
}

func (w *webServer) handleYggTimeout(rw http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(rw, r.Body, 4<<10)
	var body struct {
		Timeout int `json:"timeout"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(rw, http.StatusBadRequest, errorResponse{Error: "bad_request"})
		return
	}
	if body.Timeout < yggPatchMin || body.Timeout > yggPatchMax {
		writeJSON(rw, http.StatusBadRequest, errorResponse{Error: "bad_peer_timeout", Message: "the peer timeout is 1..3600 seconds"})
		return
	}
	seconds := body.Timeout
	w.handleYggPatch(rw, r, helperRequest{Action: "ygg-timeout", Timeout: &seconds})
}

// runYggHelper explains a missing helper instead of returning a bare socket
// error: on a node installed before this version the helper unit may not be
// running yet, and the command line still works.
func (w *webServer) runYggHelper(request helperRequest) (string, error) {
	if !requestHelperInstalled() {
		return "", errors.New("the root helper is not running; run \"sudo x-node ygg-patch apply\" on the server instead")
	}
	return runHelperTimeout(request, helperLongTimeout)
}

// applyYggTimeout writes the timeout through the helper. It answers the request
// itself and returns false when the caller must stop.
func (w *webServer) applyYggTimeout(rw http.ResponseWriter, seconds int) bool {
	if seconds < yggPatchMin || seconds > yggPatchMax {
		writeJSON(rw, http.StatusBadRequest, errorResponse{Error: "bad_peer_timeout", Message: "the peer timeout is 1..3600 seconds"})
		return false
	}
	if _, err := w.runYggHelper(helperRequest{Action: "ygg-timeout", Timeout: &seconds}); err != nil {
		writeJSON(rw, http.StatusInternalServerError, errorResponse{Error: "ygg_timeout_failed", Message: err.Error()})
		return false
	}
	return true
}
