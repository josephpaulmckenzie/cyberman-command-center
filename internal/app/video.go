package app

// Website-video control on this Mac (v1.8.9): play/pause/volume for a
// <video> playing in the frontmost browser (YouTube in Safari/Chrome
// etc.), driven locally via osascript — Command Center runs on the
// Mac itself, so no CybermanMac agent involvement (its /api/media is
// Spotify/Music only).
//
// Mechanism, honestly:
//   - Play/pause/toggle first try exact JavaScript in the front tab
//     (Safari `do JavaScript`, Chromium browsers `execute ... tab
//     javascript`). That needs the browser's "Allow JavaScript from
//     Apple Events" setting on; without it the script errors.
//   - If JavaScript fails (setting off, no <video>, Firefox which has
//     no JS-from-AppleScript), fall back to a System Events spacebar
//     keystroke, which toggles most players. Space is ONLY ever sent
//     when a known browser is frontmost — never into another app,
//     where it could type into a text field.
//   - The spacebar path needs Accessibility permission for Command
//     Center; denials are mapped to a plain instruction.
//   - Volume is the Mac's system output volume (set volume output
//     volume), no frontmost requirement.
//
// Wire contract (UI + LAN, Android depends on it):
//   POST {action:play|pause|toggle|volumeUp|volumeDown|setVolume,
//         level}  (level only for setVolume, clamped 0-100)
//   success {ok:true,action,frontmostApp,isBrowser,volume,method,
//            message}   method: javascript|space-toggle|system-volume
//   status  {ok:true,frontmostApp,isBrowser,volume}
//   error   {ok:false,error} — 400 validation, 405 wrong method,
//           501 not macOS, 200 for operational failures (browser not
//           frontmost, Accessibility denied, osascript failure),
//           matching the other UI handlers.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// osaRunner runs one AppleScript and returns its stdout. Injectable
// for tests; production shells out to osascript with a timeout.
type osaRunner func(script string) (string, error)

func runOsascript(script string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "osascript", "-e", script).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		if ctx.Err() == context.DeadlineExceeded {
			msg = "osascript timed out"
		}
		return "", errors.New(msg)
	}
	return strings.TrimSpace(string(out)), nil
}

func (s *server) osa() osaRunner {
	if s.videoRun != nil {
		return s.videoRun
	}
	return runOsascript
}

func (s *server) videoGOOSName() string {
	if s.videoGOOS != "" {
		return s.videoGOOS
	}
	return runtime.GOOS
}

// browserKind: how (or whether) we can run JS in that browser.
type browserKind int

const (
	notBrowser browserKind = iota
	browserSafari
	browserChromium // Chrome/Brave/Edge/Arc/Opera: same AppleScript JS form
	browserNoJS     // Firefox: spacebar fallback only
)

var videoBrowsers = map[string]browserKind{
	"Safari":         browserSafari,
	"Google Chrome":  browserChromium,
	"Brave Browser":  browserChromium,
	"Microsoft Edge": browserChromium,
	"Arc":            browserChromium,
	"Opera":          browserChromium,
	"Firefox":        browserNoJS,
}

func browserKindOf(app string) browserKind {
	return videoBrowsers[strings.TrimSpace(app)]
}

func isVideoBrowser(app string) bool {
	return browserKindOf(app) != notBrowser
}

const frontmostVolumeScript = `set frontApp to ""
tell application "System Events" to set frontApp to name of first application process whose frontmost is true
set vol to output volume of (get volume settings)
return frontApp & linefeed & vol`

const volumeOnlyScript = `return output volume of (get volume settings)`

const spaceKeystrokeScript = `tell application "System Events" to keystroke space`

func setVolumeScript(level int) string {
	return fmt.Sprintf("set volume output volume %d\n"+
		"return output volume of (get volume settings)", level)
}

// videoJS picks the playing (else largest) <video> and applies the
// action. play() returns a promise that can reject (autoplay
// policy, interrupted load); AppleScript cannot await it, so the
// outcome is recorded on window.__ccVideoState and Go polls
// videoStateJS until it settles. Returns:
//
//	'novideo' | 'paused' | 'playing' | 'pending'
//
// 'pending' means the play() promise has not settled yet — success
// is never reported before playback actually starts. Single quotes
// only, so it embeds safely in an AppleScript double-quoted string.
func videoJS(action string) string {
	return "(function(){var vs=[].slice.call(document.querySelectorAll('video'));" +
		"if(!vs.length)return 'novideo';" +
		"vs.sort(function(a,b){return ((b.paused?0:1e12)+b.clientWidth*b.clientHeight)-((a.paused?0:1e12)+a.clientWidth*a.clientHeight)});" +
		"var v=vs[0],act='" + action + "';window.__ccVideo=v;" +
		"if(act==='play'||(act==='toggle'&&v.paused)){" +
		"window.__ccVideoState='pending';" +
		"var p;try{p=v.play()}catch(e){window.__ccVideoState='error:'+(e&&e.name?e.name:'play-failed');return window.__ccVideoState}" +
		"if(p&&p.then){p.then(function(){window.__ccVideoState=v.paused?'paused':'playing'}," +
		"function(e){window.__ccVideoState='error:'+(e&&e.name?e.name:'play-rejected')});return 'pending'}" +
		"window.__ccVideoState=v.paused?'paused':'playing';return window.__ccVideoState}" +
		"if(act==='pause'||(act==='toggle'&&!v.paused)){v.pause();window.__ccVideoState='paused';return 'paused'}" +
		"return v.paused?'paused':'playing';})()"
}

// videoStateJS reads back the settled play() outcome recorded by
// videoJS: 'pending' | 'playing' | 'paused' | 'error:<name>'.
const videoStateJS = "(function(){if(window.__ccVideoState)return window.__ccVideoState;" +
	"var v=window.__ccVideo;if(!v)return 'novideo';return v.paused?'paused':'playing'})()"

// videoJSScriptFor wraps arbitrary JS in the browser's AppleScript form.
func videoJSScriptFor(app, js string) (string, bool) {
	switch browserKindOf(app) {
	case browserSafari:
		return `tell application "Safari" to do JavaScript "` + js +
			`" in current tab of front window`, true
	case browserChromium:
		return `tell application "` + strings.TrimSpace(app) +
			`" to execute front window's active tab javascript "` + js + `"`, true
	}
	return "", false
}

// videoJSScript wraps videoJS in the frontmost browser's AppleScript
// form. ok=false for Firefox/unknown (no JS route).
func videoJSScript(app, action string) (string, bool) {
	return videoJSScriptFor(app, videoJS(action))
}

func clampVolume(v int) int {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

// parseVolume reads an osascript volume reply; "missing value" (no
// output device) and junk become -1 (unknown), never a fake number.
func parseVolume(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return -1
	}
	return clampVolume(n)
}

func parseFrontmostVolume(out string) (app string, volume int) {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) >= 1 {
		app = strings.TrimSpace(lines[0])
	}
	volume = -1
	if len(lines) >= 2 {
		volume = parseVolume(lines[1])
	}
	return app, volume
}

const accessibilityHint = "Command Center needs Accessibility permission " +
	"to send the spacebar to the browser: System Settings > Privacy & " +
	"Security > Accessibility — turn on Command Center (or the app " +
	"that launched it), then try again."

func isAccessibilityError(err error) bool {
	if err == nil {
		return false
	}
	m := strings.ToLower(err.Error())
	return strings.Contains(m, "-1719") ||
		strings.Contains(m, "1002") ||
		strings.Contains(m, "not allowed") ||
		strings.Contains(m, "assistive") ||
		strings.Contains(m, "accessibility")
}

// videoErrText maps an osascript failure to honest user text.
func videoErrText(err error) string {
	if isAccessibilityError(err) {
		return accessibilityHint
	}
	return "Mac video control failed: " + err.Error()
}

type videoStatus struct {
	FrontmostApp string
	IsBrowser    bool
	Volume       int
}

func (s *server) macVideoStatus() (videoStatus, error) {
	out, err := s.osa()(frontmostVolumeScript)
	if err != nil {
		return videoStatus{Volume: -1}, err
	}
	app, vol := parseFrontmostVolume(out)
	return videoStatus{FrontmostApp: app, IsBrowser: isVideoBrowser(app), Volume: vol}, nil
}

var videoActions = map[string]bool{
	"play": true, "pause": true, "toggle": true,
	"volumeUp": true, "volumeDown": true, "setVolume": true,
}

type videoRequest struct {
	Action string `json:"action"`
	Level  *int   `json:"level"`
}

// validateVideoRequest is strict about the action; level is required
// for setVolume and clamped to 0-100.
func validateVideoRequest(req videoRequest) error {
	if !videoActions[req.Action] {
		return fmt.Errorf("action must be play, pause, toggle, " +
			"volumeUp, volumeDown, or setVolume")
	}
	if req.Action == "setVolume" && req.Level == nil {
		return fmt.Errorf("setVolume needs a level (0-100)")
	}
	return nil
}

func videoResult(req videoRequest, st videoStatus, method, message string) map[string]any {
	return map[string]any{
		"ok": true, "action": req.Action,
		"frontmostApp": st.FrontmostApp, "isBrowser": st.IsBrowser,
		"volume": st.Volume, "method": method, "message": message,
	}
}

// doMacVideo runs one validated action. Operational failures come
// back as (nil, message) for a 200 ok:false reply.
func (s *server) doMacVideo(req videoRequest) (map[string]any, string) {
	switch req.Action {
	case "volumeUp", "volumeDown", "setVolume":
		return s.doMacVideoVolume(req)
	default: // play / pause / toggle
		return s.doMacVideoPlayPause(req)
	}
}

func (s *server) doMacVideoVolume(req videoRequest) (map[string]any, string) {
	// No frontmost requirement; status is best-effort context, the
	// volume itself is read directly if status fails.
	st, stErr := s.macVideoStatus()
	cur := st.Volume
	if stErr != nil || cur < 0 {
		out, err := s.osa()(volumeOnlyScript)
		if err != nil {
			return nil, videoErrText(err)
		}
		cur = parseVolume(out)
	}
	target := cur
	switch req.Action {
	case "volumeUp":
		target = clampVolume(cur + 10)
	case "volumeDown":
		target = clampVolume(cur - 10)
	case "setVolume":
		target = clampVolume(*req.Level)
	}
	out, err := s.osa()(setVolumeScript(target))
	if err != nil {
		return nil, videoErrText(err)
	}
	if v := parseVolume(out); v >= 0 {
		st.Volume = v
	} else {
		st.Volume = target
	}
	return videoResult(req, st, "system-volume",
		fmt.Sprintf("Mac volume %d%%", st.Volume)), ""
}

func (s *server) doMacVideoPlayPause(req videoRequest) (map[string]any, string) {
	st, err := s.macVideoStatus()
	if err != nil {
		return nil, videoErrText(err)
	}
	if !st.IsBrowser {
		front := st.FrontmostApp
		if front == "" {
			front = "another app"
		}
		// Never send space (or JS) to a non-browser: it could type
		// into a text field.
		return nil, "Bring Safari/Chrome to the front on the Mac " +
			"first — " + front + " is in front right now, so " +
			"nothing was sent."
	}
	if script, ok := videoJSScript(st.FrontmostApp, req.Action); ok {
		out, jerr := s.osa()(script)
		state := strings.TrimSpace(out)
		if jerr == nil && state == "pending" {
			// play() promise in flight: poll until it settles
			// (autoplay rejections land here) instead of guessing.
			state = s.pollVideoState(st.FrontmostApp)
		}
		if jerr == nil && strings.HasPrefix(state, "error:") {
			// Playback was actually attempted and rejected. Report
			// the failure; do NOT spacebar-toggle, which could
			// pause a video that started in the meantime.
			name := strings.TrimPrefix(state, "error:")
			return nil, "The browser refused to play in " + st.FrontmostApp +
				" (" + name + ") — autoplay may be blocked; " +
				"click play in the browser once, then try again."
		}
		if jerr == nil && (state == "playing" || state == "paused") {
			if req.Action == "play" && state == "paused" {
				return nil, "Tried to play in " + st.FrontmostApp +
					" but the video is still paused (the site may block it)"
			}
			if req.Action == "pause" && state == "playing" {
				return nil, "Tried to pause in " + st.FrontmostApp +
					" but the video is still playing"
			}
			return videoResult(req, st, "javascript",
				"Video "+state+" in "+st.FrontmostApp), ""
		}
		// JS unavailable (Allow JavaScript from Apple Events off)
		// or no <video> on the page: fall through to spacebar.
	}
	if _, err := s.osa()(spaceKeystrokeScript); err != nil {
		return nil, videoErrText(err)
	}
	return videoResult(req, st, "space-toggle",
		"Sent spacebar to "+st.FrontmostApp+", which toggles "+
			"play/pause (exact play/pause needs the browser's "+
			"\"Allow JavaScript from Apple Events\" setting on)"), ""
}

// pollVideoState waits for a pending play() promise to settle.
// Bounded (~2s); on timeout the last seen state is returned and
// 'pending' is reported by the caller as still-paused failure for
// play (never as success).
func (s *server) pollVideoState(app string) string {
	script, ok := videoJSScriptFor(app, videoStateJS)
	if !ok {
		return "paused"
	}
	state := "pending"
	for i := 0; i < 20; i++ {
		if s.videoPollSleep != nil {
			s.videoPollSleep()
		} else {
			time.Sleep(100 * time.Millisecond)
		}
		out, err := s.osa()(script)
		if err != nil {
			return "paused"
		}
		state = strings.TrimSpace(out)
		if state != "pending" && state != "" {
			return state
		}
	}
	return "paused"
}

func (s *server) handleMacVideoStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "GET only"})
		return
	}
	if s.videoGOOSName() != "darwin" {
		writeJSON(w, 501, map[string]any{"ok": false,
			"error": "Mac website-video control only runs on macOS"})
		return
	}
	st, err := s.macVideoStatus()
	if err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "error": videoErrText(err)})
		return
	}
	writeJSON(w, 200, map[string]any{
		"ok": true, "frontmostApp": st.FrontmostApp,
		"isBrowser": st.IsBrowser, "volume": st.Volume,
	})
}

func (s *server) handleMacVideo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	var req videoRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || !jsonEOF(dec) {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "bad JSON"})
		return
	}
	if err := validateVideoRequest(req); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if s.videoGOOSName() != "darwin" {
		writeJSON(w, 501, map[string]any{"ok": false,
			"error": "Mac website-video control only runs on macOS"})
		return
	}
	res, errMsg := s.doMacVideo(req)
	if errMsg != "" {
		writeJSON(w, 200, map[string]any{"ok": false, "error": errMsg})
		return
	}
	writeJSON(w, 200, res)
}
