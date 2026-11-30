package clashapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/sagernet/sing-box/adapter"
)

type stubResizer struct {
	window uint
	extra  uint
}

func (s *stubResizer) ResizeHealthHistory(extra uint) adapter.HealthHistory {
	s.extra = extra
	// the window is not resizable, it follows from the interval
	s.window = 10
	return adapter.HealthHistory{Window: s.window, Extra: extra, Retained: s.window + extra}
}

func TestGroupHealthHistoryResizes(t *testing.T) {
	t.Parallel()
	resizer := &stubResizer{}
	recorder := servePrivate(t, http.MethodPut, "/private/health/stub/history?extra=60",
		adapter.HealthHistoryResizer(resizer), putGroupHealthHistory)
	if recorder.Code != http.StatusOK {
		t.Fatalf("want 200, got %d", recorder.Code)
	}
	if resizer.extra != 60 {
		t.Fatalf("want sixty extra checks, got %v", resizer)
	}
	var applied adapter.HealthHistory
	if err := json.Unmarshal(recorder.Body.Bytes(), &applied); err != nil {
		t.Fatalf("the answer is not json: %v", err)
	}
	if applied.Window != 10 || applied.Retained != 70 {
		t.Fatalf("want seventy checks retained, got %v", applied)
	}
}

func TestGroupHealthHistoryWithoutExtrasKeepsTheWindow(t *testing.T) {
	t.Parallel()
	// An absent extra keeps the window alone rather than the previous extras.
	resizer := &stubResizer{}
	recorder := servePrivate(t, http.MethodPut, "/private/health/stub/history",
		adapter.HealthHistoryResizer(resizer), putGroupHealthHistory)
	if recorder.Code != http.StatusOK {
		t.Fatalf("want 200, got %d", recorder.Code)
	}
	if resizer.extra != 0 {
		t.Fatalf("want no extras, got %v", resizer)
	}
}

func TestGroupHealthHistoryRejectsBadCount(t *testing.T) {
	t.Parallel()
	for _, target := range []string{
		"/private/health/stub/history?extra=-1",
		"/private/health/stub/history?extra=nine",
	} {
		recorder := servePrivate(t, http.MethodPut, target,
			adapter.HealthHistoryResizer(&stubResizer{}), putGroupHealthHistory)
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("%s: want 400, got %d", target, recorder.Code)
		}
	}
}

func TestGroupHealthHistoryWithoutHistory(t *testing.T) {
	t.Parallel()
	recorder := servePrivate(t, http.MethodPut, "/private/health/stub/history?extra=60",
		"a group that keeps no history", putGroupHealthHistory)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("want 404, got %d", recorder.Code)
	}
}
