package app

import (
	"cyberman-command-center/internal/version"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// fakeOsa records every script and answers via handler.
type fakeOsa struct {
	scripts []string
	handler func(script string) (string, error)
}

func (f *fakeOsa) run(script string) (string, error) {
	f.scripts = append(f.scripts, script)
	return f.handler(script)
}

func (f *fakeOsa) saw(substr string) bool {
	for _, s := range f.scripts {
		if strings.Contains(s, substr) {
			return true
		}
	}
	return false
}

var setVolRe = regexp.MustCompile(`set volume output volume (\d+)`)

// stdFake: given frontmost app + volume, JS state reply (or error).
func stdFake(app string, vol int, jsOut string, jsErr error) *fakeOsa {
	f := &fakeOsa{}
	f.handler = func(script string) (string, error) {
		switch {
		case script == frontmostVolumeScript:
			return app + "\n" + strconv.Itoa(vol), nil
		case script == volumeOnlyScript:
			return strconv.Itoa(vol), nil
		case setVolRe.MatchString(script):
			return setVolRe.FindStringSubmatch(script)[1], nil
		case strings.Contains(script, "querySelectorAll"):
			return jsOut, jsErr
		case script == spaceKeystrokeScript:
			return "", nil
		}
		return "", errors.New("unexpected script: " + script)
	}
	return f
}

func videoServer(f *fakeOsa) *server {
	return &server{videoRun: f.run, videoGOOS: "darwin"}
}

func postVideo(t *testing.T, s *server, body string) (int, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	s.handleMacVideo(rec, httptest.NewRequest("POST", "/api/ui/video/mac",
		strings.NewReader(body)))
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("bad JSON %q: %v", rec.Body, err)
	}
	return rec.Code, out
}

func TestVideoBrowserDetection(t *testing.T) {
	for _, app := range []string{"Safari", "Google Chrome", "Firefox",
		"Brave Browser", "Arc", "Microsoft Edge", "Opera"} {
		if !isVideoBrowser(app) {
			t.Errorf("%q should be a browser", app)
		}
	}
	for _, app := range []string{"Finder", "Terminal", "Music", "",
		"safari", "Chrome", "Safari Technology Preview"} {
		if isVideoBrowser(app) {
			t.Errorf("%q should NOT be a browser", app)
		}
	}
	if browserKindOf("Firefox") != browserNoJS ||
		browserKindOf("Safari") != browserSafari ||
		browserKindOf("Google Chrome") != browserChromium {
		t.Fatal("browser kinds wrong")
	}
}

func TestVideoScriptGeneration(t *testing.T) {
	js := videoJS("toggle")
	if strings.Contains(js, `"`) {
		t.Fatalf("JS must not contain double quotes: %s", js)
	}
	for _, want := range []string{"querySelectorAll('video')",
		"act='toggle'", "v.play()", "v.pause()", "'novideo'"} {
		if !strings.Contains(js, want) {
			t.Errorf("JS missing %q", want)
		}
	}
	safari, ok := videoJSScript("Safari", "pause")
	if !ok || !strings.HasPrefix(safari,
		`tell application "Safari" to do JavaScript "`) ||
		!strings.HasSuffix(safari, `" in current tab of front window`) ||
		!strings.Contains(safari, "act='pause'") {
		t.Fatalf("safari script wrong: %s", safari)
	}
	chrome, ok := videoJSScript("Google Chrome", "play")
	if !ok || !strings.HasPrefix(chrome, `tell application "Google Chrome" `+
		`to execute front window's active tab javascript "`) ||
		!strings.HasSuffix(chrome, `"`) {
		t.Fatalf("chrome script wrong: %s", chrome)
	}
	for _, app := range []string{"Brave Browser", "Microsoft Edge", "Arc", "Opera"} {
		s, ok := videoJSScript(app, "toggle")
		if !ok || !strings.Contains(s, `tell application "`+app+`"`) {
			t.Errorf("%s script wrong: %s", app, s)
		}
	}
	if _, ok := videoJSScript("Firefox", "toggle"); ok {
		t.Fatal("Firefox must have no JS route (space fallback only)")
	}
	if _, ok := videoJSScript("Finder", "toggle"); ok {
		t.Fatal("non-browser must have no JS route")
	}
	if spaceKeystrokeScript !=
		`tell application "System Events" to keystroke space` {
		t.Fatalf("space script changed: %s", spaceKeystrokeScript)
	}
	if !strings.Contains(frontmostVolumeScript, "frontmost is true") ||
		!strings.Contains(frontmostVolumeScript, "get volume settings") {
		t.Fatal("status script wrong")
	}
}

func TestVideoValidation(t *testing.T) {
	lvl := 50
	for _, req := range []videoRequest{
		{Action: "play"}, {Action: "pause"}, {Action: "toggle"},
		{Action: "volumeUp"}, {Action: "volumeDown"},
		{Action: "setVolume", Level: &lvl},
	} {
		if err := validateVideoRequest(req); err != nil {
			t.Errorf("%+v should validate: %v", req, err)
		}
	}
	for _, req := range []videoRequest{
		{Action: ""}, {Action: "stop"}, {Action: "PLAY"},
		{Action: "setVolume"}, // level required
	} {
		if err := validateVideoRequest(req); err == nil {
			t.Errorf("%+v should NOT validate", req)
		}
	}
	if clampVolume(-5) != 0 || clampVolume(150) != 100 || clampVolume(42) != 42 {
		t.Fatal("clampVolume wrong")
	}
	if parseVolume("missing value") != -1 || parseVolume("37") != 37 {
		t.Fatal("parseVolume wrong")
	}
}

func TestMacVideoNotBrowserSendsNothing(t *testing.T) {
	f := stdFake("Finder", 40, "playing", nil)
	code, out := postVideo(t, videoServer(f), `{"action":"toggle"}`)
	if code != 200 || out["ok"] != false {
		t.Fatalf("got %d %+v", code, out)
	}
	errText, _ := out["error"].(string)
	if !strings.Contains(errText, "Bring Safari/Chrome to the front") ||
		!strings.Contains(errText, "Finder") {
		t.Fatalf("error should name frontmost app: %q", errText)
	}
	if f.saw("keystroke") || f.saw("querySelectorAll") {
		t.Fatalf("nothing may be sent to a non-browser: %v", f.scripts)
	}
}

func TestMacVideoJSSuccess(t *testing.T) {
	f := stdFake("Safari", 40, "playing", nil)
	code, out := postVideo(t, videoServer(f), `{"action":"play"}`)
	if code != 200 || out["ok"] != true || out["method"] != "javascript" ||
		out["frontmostApp"] != "Safari" || out["isBrowser"] != true ||
		out["volume"] != float64(40) || out["action"] != "play" {
		t.Fatalf("got %d %+v", code, out)
	}
	if f.saw("keystroke") {
		t.Fatal("space fallback must not run when JS works")
	}
}

func TestMacVideoSpaceFallback(t *testing.T) {
	// JS from Apple Events off -> error -> space toggle.
	f := stdFake("Google Chrome", 40, "",
		errors.New("execution error: JavaScript from Apple Events is turned off (-1743)"))
	_, out := postVideo(t, videoServer(f), `{"action":"pause"}`)
	if out["ok"] != true || out["method"] != "space-toggle" {
		t.Fatalf("got %+v", out)
	}
	if msg, _ := out["message"].(string); !strings.Contains(msg, "toggles") {
		t.Fatalf("message must be honest it toggled: %q", msg)
	}
	// No <video> on page -> also falls back.
	f = stdFake("Safari", 40, "novideo", nil)
	_, out = postVideo(t, videoServer(f), `{"action":"toggle"}`)
	if out["method"] != "space-toggle" || !f.saw("keystroke") {
		t.Fatalf("novideo should space-fallback: %+v", out)
	}
	// Firefox: space only, no JS attempted.
	f = stdFake("Firefox", 40, "playing", nil)
	_, out = postVideo(t, videoServer(f), `{"action":"toggle"}`)
	if out["method"] != "space-toggle" || f.saw("querySelectorAll") {
		t.Fatalf("firefox should space-only: %+v %v", out, f.scripts)
	}
}

func TestMacVideoAccessibilityMapping(t *testing.T) {
	f := stdFake("Safari", 40, "", errors.New("not authorized (-1743)"))
	orig := f.handler
	f.handler = func(script string) (string, error) {
		if script == spaceKeystrokeScript {
			return "", errors.New("System Events got an error: " +
				"osascript is not allowed assistive access. (-1719)")
		}
		return orig(script)
	}
	code, out := postVideo(t, videoServer(f), `{"action":"toggle"}`)
	errText, _ := out["error"].(string)
	if code != 200 || out["ok"] != false ||
		!strings.Contains(errText, "Accessibility") ||
		!strings.Contains(errText, "Privacy & Security") {
		t.Fatalf("got %d %q", code, errText)
	}
	for _, e := range []string{"(-1719)", "error 1002", "not allowed",
		"assistive access"} {
		if !isAccessibilityError(errors.New(e)) {
			t.Errorf("%q should map to accessibility", e)
		}
	}
}

func TestMacVideoVolumeClampAndNoFrontmost(t *testing.T) {
	// Finder frontmost: volume still works (no frontmost rule).
	f := stdFake("Finder", 95, "", nil)
	_, out := postVideo(t, videoServer(f), `{"action":"volumeUp"}`)
	if out["ok"] != true || out["volume"] != float64(100) ||
		out["method"] != "system-volume" || out["isBrowser"] != false {
		t.Fatalf("volumeUp clamp: %+v", out)
	}
	f = stdFake("Safari", 5, "", nil)
	_, out = postVideo(t, videoServer(f), `{"action":"volumeDown"}`)
	if out["volume"] != float64(0) {
		t.Fatalf("volumeDown clamp: %+v", out)
	}
	f = stdFake("Safari", 40, "", nil)
	_, out = postVideo(t, videoServer(f), `{"action":"setVolume","level":150}`)
	if out["volume"] != float64(100) {
		t.Fatalf("setVolume clamp high: %+v", out)
	}
	f = stdFake("Safari", 40, "", nil)
	_, out = postVideo(t, videoServer(f), `{"action":"setVolume","level":-20}`)
	if out["volume"] != float64(0) {
		t.Fatalf("setVolume clamp low: %+v", out)
	}
}

func TestMacVideoHandlerCodes(t *testing.T) {
	s := videoServer(stdFake("Safari", 40, "playing", nil))
	if code, out := postVideo(t, s, `{"action":"stop"}`); code != 400 || out["ok"] != false {
		t.Fatalf("bad action: %d %+v", code, out)
	}
	if code, _ := postVideo(t, s, `{"action":"setVolume"}`); code != 400 {
		t.Fatalf("setVolume no level: %d", code)
	}
	if code, _ := postVideo(t, s, `not json`); code != 400 {
		t.Fatalf("bad json: %d", code)
	}
	// POST-only action, GET-only status.
	rec := httptest.NewRecorder()
	s.handleMacVideo(rec, httptest.NewRequest("GET", "/api/ui/video/mac", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET action: %d want 405", rec.Code)
	}
	rec = httptest.NewRecorder()
	s.handleMacVideoStatus(rec, httptest.NewRequest("GET", "/api/ui/video/mac/status", nil))
	var st map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if rec.Code != 200 || st["ok"] != true || st["frontmostApp"] != "Safari" ||
		st["isBrowser"] != true || st["volume"] != float64(40) {
		t.Fatalf("status: %d %+v", rec.Code, st)
	}
	rec = httptest.NewRecorder()
	s.handleMacVideoStatus(rec, httptest.NewRequest("POST", "/api/ui/video/mac/status", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST status: %d want 405", rec.Code)
	}
	// Non-macOS: honest 501, no osascript attempted.
	f := stdFake("Safari", 40, "playing", nil)
	linux := &server{videoRun: f.run, videoGOOS: "linux"}
	if code, out := postVideo(t, linux, `{"action":"toggle"}`); code != 501 || out["ok"] != false {
		t.Fatalf("non-darwin: %d %+v", code, out)
	}
	if len(f.scripts) != 0 {
		t.Fatalf("non-darwin must not run osascript: %v", f.scripts)
	}
}

func TestLanVideoAuthAndRoutes(t *testing.T) {
	s := lanTestServer(t)
	f := stdFake("Safari", 40, "playing", nil)
	s.videoRun, s.videoGOOS = f.run, "darwin"
	mux := s.lanMux()

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/lan/video/mac",
		strings.NewReader(`{"action":"toggle"}`)))
	if rec.Code != 401 {
		t.Fatalf("no token: %d want 401", rec.Code)
	}
	rec = httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/lan/video/mac/status", nil)
	req.Header.Set("Authorization", "Bearer test-mac-token")
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"frontmostApp":"Safari"`) {
		t.Fatalf("lan status: %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("POST", "/api/lan/video/mac",
		strings.NewReader(`{"action":"toggle"}`))
	req.Header.Set("Authorization", "Bearer test-mac-token")
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"method":"javascript"`) {
		t.Fatalf("lan action: %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/api/lan/video/mac", nil)
	req.Header.Set("Authorization", "Bearer test-mac-token")
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("lan GET action: %d want 405", rec.Code)
	}
}

func TestPhoneVideoAllowlist(t *testing.T) {
	for _, p := range []string{"/api/video", "/api/video/nowplaying"} {
		if !phonePathAllowed(p) {
			t.Errorf("%s should be allowed", p)
		}
	}
	if phonePathAllowed("/api/videox") || phonePathAllowed("/api/shell") {
		t.Fatal("allowlist prefix must be exact-segment")
	}
}

func TestVideoUIStrings(t *testing.T) {
	ui := renderUI()
	for _, want := range []string{
		`id="videoStatus"`, "WEBSITE VIDEO",
		"phoneVideo('toggle')", "phoneVideo('volumeDown')",
		"phoneVideo('volumeUp')", "macVideo('toggle')",
		"macVideo('volumeDown')", "macVideo('volumeUp')",
		"/api/ui/video/mac", "/api/ui/video/mac/status",
		"path:'/api/video'", "pollMacVideo()", "renderVideoStatus()",
		"▶/❚❚", "Vol−", "Vol+",
	} {
		if !strings.Contains(ui, want) {
			t.Errorf("UI missing %q", want)
		}
	}
	if version.Version != "1.10.5" {
		t.Fatalf("version.Version = %q, want 1.10.5", version.Version)
	}
}

// pendingFake: play() returns 'pending', then the poll script
// reports settled state.
func pendingFake(app, settled string) *fakeOsa {
	f := &fakeOsa{}
	f.handler = func(script string) (string, error) {
		switch {
		case script == frontmostVolumeScript:
			return app + "\n40", nil
		case strings.Contains(script, "__ccVideoState") && !strings.Contains(script, "querySelectorAll"):
			return settled, nil
		case strings.Contains(script, "querySelectorAll"):
			return "pending", nil
		case script == spaceKeystrokeScript:
			return "", nil
		}
		return "", errors.New("unexpected script: " + script)
	}
	return f
}

func TestVideoPlayPromiseSettlesPlaying(t *testing.T) {
	f := pendingFake("Safari", "playing")
	s := videoServer(f)
	s.videoPollSleep = func() {}
	out, errMsg := s.doMacVideo(videoRequest{Action: "play"})
	if errMsg != "" || out["ok"] != true || out["method"] != "javascript" {
		t.Fatalf("settled playing: out=%+v err=%q", out, errMsg)
	}
	if f.saw("keystroke") {
		t.Fatal("space fallback must not run after successful play")
	}
}

func TestVideoPlayPromiseRejected(t *testing.T) {
	f := pendingFake("Google Chrome", "error:NotAllowedError")
	s := videoServer(f)
	s.videoPollSleep = func() {}
	out, errMsg := s.doMacVideo(videoRequest{Action: "play"})
	if out != nil || !strings.Contains(errMsg, "NotAllowedError") {
		t.Fatalf("rejected play must report failure: out=%+v err=%q", out, errMsg)
	}
	if f.saw("keystroke") {
		t.Fatal("rejected play must not spacebar-toggle")
	}
}

func TestVideoPlayStillPausedIsFailure(t *testing.T) {
	f := pendingFake("Safari", "paused")
	s := videoServer(f)
	s.videoPollSleep = func() {}
	out, errMsg := s.doMacVideo(videoRequest{Action: "play"})
	if out != nil || !strings.Contains(errMsg, "still paused") {
		t.Fatalf("paused after play must be failure: out=%+v err=%q", out, errMsg)
	}
}

func TestVideoJSRecordsPromiseOutcome(t *testing.T) {
	js := videoJS("play")
	for _, want := range []string{"v.play()", "p.then", "__ccVideoState='pending'",
		"error:", "'novideo'"} {
		if !strings.Contains(js, want) {
			t.Fatalf("videoJS missing %q: %s", want, js)
		}
	}
	if strings.Contains(js, "p.catch(function(){})") {
		t.Fatal("play() rejection must not be swallowed")
	}
}
