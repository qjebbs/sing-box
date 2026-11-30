package clashapi

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/go-chi/render"
	"github.com/sagernet/sing-box/adapter"
)

// putGroupHealthHistory resizes the health history of the group: how many checks are kept
// behind the window the ranking reads.
//
// The extra checks are kept for measuring the window, see getGroupHealthWindows: a window
// can only be measured against the checks that follow it if the history holds more checks
// than the ranking reads, and the group keeps exactly the window until it is asked
// otherwise. The window itself is not resizable here: it follows from the interval, so it
// cannot be set to a value the ranking would be worse for.
//
// What was already collected stays.
func putGroupHealthHistory(server *Server) func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		resizer, isResizer := r.Context().Value(CtxKeyProxy).(adapter.HealthHistoryResizer)
		if !isResizer {
			render.Status(r, http.StatusNotFound)
			render.JSON(w, r, ErrNotFound)
			return
		}
		extra, err := parseHealthHistoryQuery(r)
		if err != nil {
			render.Status(r, http.StatusBadRequest)
			render.JSON(w, r, render.M{"message": err.Error()})
			return
		}
		render.JSON(w, r, resizer.ResizeHealthHistory(extra))
	}
}

// parseHealthHistoryQuery reads ?extra=60: how many checks are kept behind the window. It is
// optional; without it the history keeps the window alone, which is what it keeps by default.
func parseHealthHistoryQuery(r *http.Request) (uint, error) {
	return parseCheckCount(r.URL.Query().Get("extra"), "extra", 0)
}

// parseCheckCount reads a number of checks, absent meaning the caller has no opinion.
func parseCheckCount(value string, name string, least int) (uint, error) {
	if value == "" {
		return 0, nil
	}
	count, err := strconv.Atoi(value)
	if err != nil || count < least {
		return 0, fmt.Errorf("%s wants a number of checks, %d or more", name, least)
	}
	return uint(count), nil
}
