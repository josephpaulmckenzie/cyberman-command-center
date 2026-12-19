package app

import (
	"cyberman-command-center/internal/music"
	"cyberman-command-center/internal/version"
	"strings"
	"testing"
)

func TestKeyValueRenderingEscapesRemoteValues(t *testing.T) {
	if !strings.Contains(uiHTML, "function kv(rows)") ||
		!strings.Contains(uiHTML, "(r[2]?r[1]:esc(r[1]))") {
		t.Fatal("key-value rendering must escape untrusted values by default")
	}
	if !strings.Contains(uiHTML, "'<span class=\"bad\">Not connected</span>',true") {
		t.Fatal("intentional status markup must be explicitly marked as trusted")
	}
}

func TestPhotoButtonsChooseCamera(t *testing.T) {
	for _, want := range []string{
		`onclick="phonePhoto(false)"`,
		`onclick="phonePhoto(true)"`,
		`Rear photo`,
		`Front photo`,
		`body:{format:'json',front:!!front}`,
		`+'.jpg'`,
		`download="'+name+'"`,
		`Save photo (.jpg)`,
	} {
		if !strings.Contains(uiHTML, want) {
			t.Fatalf("uiHTML missing %q", want)
		}
	}
}

// v1.8.2 dashboard layout (strict 3-column equal grid, mockup rows) matching Joseph's mockup: sidebar nav with
// anchors, top bar, status strip, card grid, activity + system cards.
func TestDashboardLayoutV160(t *testing.T) {
	for _, want := range []string{
		`class="sidebar"`, `id="sideNav"`,
		`href="#dashboard"`, `href="#card-phone"`, `href="#card-cameras"`,
		`href="#card-lights"`, `href="#card-music"`, `href="#card-texts"`,
		`href="#card-clipboard"`, `href="#card-spark"`, `href="#card-mac"`,
		`href="#card-settings"`,
		`Connected Services`, `src="/icon.jpg"`, `href="/favicon.png"`, `Command Center <span id="ccVer">v__CC_VERSION__</span>`, `id="ccVerHeader"`, `v__CC_VERSION__</span>`,
		`CYBERMAN`, `COMMAND CENTER`,
		`Phone · Watch · Lights · Cameras · Mac — One Place`,
		`id="sysPill"`, `SYSTEM ONLINE`, `id="clock"`,
		`id="stripPhone"`, `id="stripWatch"`, `id="stripLights"`, `id="stripMac"`,
		`Mercury`,
		`id="card-phone"`, `id="card-cameras"`, `id="card-lights"`,
		`id="card-music"`, `id="card-texts"`, `id="card-clipboard"`,
		`id="card-spark"`, `id="card-mac"`, `id="card-settings"`,
		`id="card-activity"`, `LIVE ACTIVITY`, `id="activity"`,
		`id="card-system"`, `SYSTEM STATUS`,
		`id="card-serverfiles"`, `.filerow{display:grid;grid-template-columns:auto minmax(0,1fr) auto`, `.filelist{max-height:300px;overflow-y:auto;overflow-x:hidden`, `class="chooselabel"`, `id="serverUploadName"`,
		`id="gCpu"`, `id="gRam"`, `id="gDisk"`, `id="gWifi"`, `id="gWifiSsid"`,
		`class="grid3"`, `.grid3{display:grid;grid-template-columns:repeat(3`,
		`@media(max-width:1100px){.grid3{grid-template-columns:repeat(2`,
		`@media(max-width:720px){.grid3{grid-template-columns:minmax(0,1fr)}`,
		`class="scenic"`, `class="moon"`,
		`class="musiccols"`, `@media(max-width:1020px){.strip`,
		`IP (Phone)`, `IP (Mac)`, `Mac uptime`,
		`PHONE SECURITY CAMERA`, `MAC CAMERA`,
		`livebadge`, `LIVE`,
		`id="bright"`, `lightsPercent`,
		`Movie`, `Night`, `Focus`, `Sunrise`, `Party`,
		`Reconnect`,
		// shuffle/repeat + agent Start exist only disabled with reasons
		`Shuffle isn't wired`,
		`Repeat isn't wired`,
		`can't launch the agent`,
		// no fake data markers from the mockup
	} {
		if !strings.Contains(uiHTML, want) {
			t.Fatalf("uiHTML missing %q", want)
		}
	}
	// strict mockup row order in the grid
	order := []string{`id="card-phone"`, `id="card-cameras"`, `id="card-maccamera"`, `id="card-music"`, `id="card-lights"`, `id="card-texts"`, `id="card-clipboard"`, `id="card-spark"`, `id="card-mac"`, `id="card-settings"`, `id="card-activity"`, `id="card-system"`}
	pos := -1
	for _, id := range order {
		next := strings.Index(uiHTML[pos+1:], id)
		if next < 0 {
			t.Fatalf("card %q out of mockup order", id)
		}
		pos += 1 + next
	}
	for _, banned := range []string{
		"49%", "192.168.254.80", "Like a Rolling Stone",
		"Text from Mom", "Kelvin A19", ">12%<", ">48%<", ">62%<", "v1.4.0", "v1.5.0", "v1.5.1",
		`class="herorow"`, `class="masonry"`, `class="camrow"`,
	} {
		if strings.Contains(uiHTML, banned) {
			t.Fatalf("uiHTML contains fake mockup data %q", banned)
		}
	}
}

// All v1.3 controls must still be wired.
func TestAllControlsWiredV160(t *testing.T) {
	for _, want := range []string{
		`act('/api/ring')`, `act('/api/battery')`,
		`phoneCamArm(false)`, `phoneCamArm(true)`, `phoneCamDisarm()`,
		`phoneLiveStart(false)`, `phoneLiveStart(true)`, `phoneLiveStop()`, `Live rear`, `Live front`, `Motion paused`,
		`macCamArm(true)`, `macCamArm(false)`,
		`macPreview(true)`, `macPreview(false)`, `macSnapshot()`,
		`music('replay')`, `music('playpause')`, `music('next')`,
		`setVolume(this.value)`, `playArtist()`,
		`lights('on')`, `lights('off')`, `lights('movie')`,
		`readTexts()`, `sendText()`, `confirmed:true`,
		`fetchMacClip()`, `setMacClip()`, `sendPhoneClip()`, `fetchPhoneClips()`,
		`askSpark()`, `/api/spark/reply`,
		`saveSettings()`, `id="phoneToken"`, `id="macToken"`,
		`Save snapshot (.jpg)`,
	} {
		if !strings.Contains(uiHTML, want) {
			t.Fatalf("uiHTML missing control %q", want)
		}
	}
}

func TestRenderUIStampsSingleVersionEverywhere(t *testing.T) {
	html := renderUI()
	if strings.Contains(html, "__CC_VERSION__") {
		t.Fatal("renderUI left a version placeholder unstamped")
	}
	for _, want := range []string{
		`id="ccVerHeader" title="Command Center version">v` + version.Version + `</span>`,
		`Command Center <span id="ccVer">v` + version.Version + `</span>`,
		`About: Command Center v` + version.Version,
		`sys.version||'` + version.Version + `'`,
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("rendered UI missing %q", want)
		}
	}
	if version.Version != "1.10.4" {
		t.Fatalf("version.Version = %q, want 1.10.4", version.Version)
	}
	if !strings.Contains(music.UserAgent, "CybermanCommandCenter/"+version.Version) {
		t.Fatalf("music.UserAgent %q does not derive from version.Version", music.UserAgent)
	}
}

// v1.8.4 adjustment: no explanatory paragraph in either camera
// card, and the Mac card uses the same Live view / Stop live
// naming as the phone card. Recent-alerts strips stay.
func TestCameraCardsNoExplanatoryTextLiveViewNaming(t *testing.T) {
	for _, want := range []string{
		`Live view off — press Live view`,
		`macPreview(true)"><svg class="ic fill"><use href="#i-play"/></svg>Live view</button>`,
		`macPreview(false)"><svg class="ic fill"><use href="#i-stop"/></svg>Stop live</button>`,
		`Mac camera live view started`,
		`img.alt='Mac camera live view'`,
		`parts.push('Live view')`,
		// integrated Recent alerts strips / View all kept
		`id="phoneRecentAlerts"`, `id="macRecentAlerts"`,
		`Recent alerts`, `>View all</button>`,
		`id="alertLightbox"`,
	} {
		if !strings.Contains(uiHTML, want) {
			t.Fatalf("uiHTML missing %q", want)
		}
	}
	for _, banned := range []string{
		// old Mac naming
		`Preview off — press Preview`,
		`>Preview</button>`, `Stop preview`,
		`Mac camera preview started`, `Mac camera preview'`,
		// explanatory paragraphs removed entirely from both cards
		`Armed = motion buzzes your watch`,
		`Keep the phone plugged in; Android shows the camera dot`,
		`Live view is home-Wi-Fi only`,
		`Mac webcam motion buzzes your watch`,
		`Green camera light stays on while armed/previewing`,
		`sudo port install ffmpeg`,
		`First use may ask Camera permission`,
	} {
		if strings.Contains(uiHTML, banned) {
			t.Fatalf("uiHTML still contains %q", banned)
		}
	}
	// No .note paragraph between either camera card start and the
	// next card (other cards keep their notes).
	idx := func(needle string) int {
		i := strings.Index(uiHTML, needle)
		if i < 0 {
			t.Fatalf("uiHTML missing %q", needle)
		}
		return i
	}
	cameras := uiHTML[idx(`id="card-cameras"`):idx(`id="card-music"`)]
	if strings.Contains(cameras, `class="note"`) {
		t.Fatal("camera cards still contain an explanatory .note paragraph")
	}
	if version.Version != "1.10.4" {
		t.Fatalf("version.Version = %q, want 1.10.4", version.Version)
	}
}

// v1.8.4 adjustment: camera status is one human line; full
// path/server/watch/error detail sits behind a real Details
// button only. Recent alerts / View all / Live view are real
// in-flow buttons, not labels or overlay text.
func TestCameraStatusOneLinerDetailsRealButtons(t *testing.T) {
	for _, want := range []string{
		// one-liner builders + example shape
		`function phoneCamSummary(c)`, `function macCamSummary(c)`,
		`parts.push('Alerts '+(c.alertCount||0))`,
		`parts.push('Last motion '+fmtClock(c.lastMotionAtMs))`,
		`parts.push('Saved on Mac')`, `parts.push('Saved to server')`,
		`return parts.join(' • ')`,
		`.camstatus{flex:1;min-width:0;font-size:14px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}`,
		// Details toggle: real button, hidden panel, state kept
		// across the 15s refresh / live-frame re-renders
		`<button type="button" class="camdetailsbtn" id="phonecamDetailsBtn" aria-expanded="false" aria-controls="phonecamDetails" onclick="toggleCamDetails('phone')">Details</button>`,
		`<button type="button" class="camdetailsbtn" id="maccamDetailsBtn" aria-expanded="false" aria-controls="maccamDetails" onclick="toggleCamDetails('mac')">Details</button>`,
		`<div id="phonecamDetails" class="camdetails" hidden></div>`,
		`<div id="maccamDetails" class="camdetails" hidden></div>`,
		`const camDetailsOpen={phone:false,mac:false}`,
		`function toggleCamDetails(kind)`, `function setCamDetails(kind,rows)`,
		// full detail only in Details rows
		`['Last alert',c.lastNote||'']`, `['Last alert',c.lastAlertNote||'']`,
		`['Error',c.lastError||'']`, `['ffmpeg',c.ffmpegPath||'']`,
		`['Reason',s.phone.reason||'Phone not connected']`,
		// Recent alerts / View all / Live view are real buttons
		`<button type="button" class="raheadbtn" onclick="openAlertHistory('phone')">Recent alerts</button>`,
		`<button type="button" class="raheadbtn" onclick="openAlertHistory('mac')">Recent alerts</button>`,
		`<button type="button" class="raviewall" onclick="openAlertHistory('phone')">View all</button>`,
		`<button type="button" class="raviewall" onclick="openAlertHistory('mac')">View all</button>`,
		`<button type="button" onclick="macPreview(true)">`,
		`<button type="button" onclick="phoneLiveStart(false)">`,
		`<button type="button" onclick="phoneLiveStart(true)">`,
		// buttons are in normal flow (no overlay positioning)
		`button.raheadbtn{margin:0;`, `button.camdetailsbtn{margin:0;`,
		`.camstatusrow{display:flex;`,
		// integrated strips kept
		`id="phoneRecentAlerts"`, `id="macRecentAlerts"`,
		`id="phoneAlertStrip"`, `id="macAlertStrip"`,
	} {
		if !strings.Contains(uiHTML, want) {
			t.Fatalf("uiHTML missing %q", want)
		}
	}
	for _, banned := range []string{
		// old long status line / error dumped under the card
		`function camStatusText(c)`,
		`t+=' · alerts '`, `t+=' · last motion '`,
		`if(c.awakeHeld)t+=`, `if(c.lastNote)t+=`,
		`c.lastError)t+=' · ⚠ '`,
		`'<div class="bad">'+esc(c.lastError)+'</div>'`,
		`log('Saved on Mac: '+r.savedTo)`,
		// labels instead of buttons
		`<span>Recent alerts</span>`, `.rahead>span`,
	} {
		if strings.Contains(uiHTML, banned) {
			t.Fatalf("uiHTML still contains %q", banned)
		}
	}
	// Live view / Recent alerts buttons sit after (outside) the
	// preview box, not overlaid on it.
	idx := func(needle string) int {
		i := strings.Index(uiHTML, needle)
		if i < 0 {
			t.Fatalf("uiHTML missing %q", needle)
		}
		return i
	}
	if !(idx(`id="maccamPreview"`) < idx(`id="maccamDetails"`) &&
		idx(`id="maccamDetails"`) < idx(`onclick="macPreview(true)"`) &&
		idx(`onclick="macPreview(true)"`) < idx(`id="macRecentAlerts"`)) {
		t.Fatal("Mac Live view button / Recent alerts strip placement wrong")
	}
	if version.Version != "1.10.4" {
		t.Fatalf("version.Version = %q, want 1.10.4", version.Version)
	}
}

// v1.8.5: Reply button on each Texts message; exact sender
// address held apart from displayed masked/name label, explicit
// confirmation before send, Clear drops the reply target.
func TestTextsReplyPerMessage(t *testing.T) {
	for _, want := range []string{
		`class="replybtn"`, `onclick="replyTo('+i+')"`, `>Reply</button>`,
		`function replyTo(i)`, `replyTarget={address:m.address,label:m.from}`,
		`$('textMsg').placeholder='Reply to '+m.from`,
		`scrollIntoView`, `$('textMsg').focus()`,
		`id="replyBar"`, `onclick="clearReply()"`, `function clearReply()`,
		`oninput="replyToEdited()"`, `function replyToEdited()`,
		`m.replyDisabledReason`, `disabled title=`,
		`confirm('Send text to '+label+'?`,
		`act('/api/texts/send',{to:to,message:$('textMsg').value,confirmed:true})`,
	} {
		if !strings.Contains(uiHTML, want) {
			t.Fatalf("uiHTML missing %q", want)
		}
	}
	if strings.Contains(uiHTML, "addActivity('text','Text sent to '") {
		t.Fatal("activity log must not record recipient")
	}
	if version.Version != "1.10.4" {
		t.Fatalf("version.Version = %q, want 1.10.4", version.Version)
	}
}

// v1.8.6: enlarged alert lightbox Previous/Next navigation with
// counter, disabled ends (no wrap), keyboard arrows, and
// Download/caption following the current image.
func TestAlertLightboxPrevNext(t *testing.T) {
	for _, want := range []string{
		`id="alertLbPrev" onclick="cameraAlertNav(-1)">← Previous</button>`,
		`id="alertLbNext" onclick="cameraAlertNav(1)">Next →</button>`,
		`id="alertLbCount"`,
		`alertLbList=(kind==='mac'||kind==='phone')?alertsFor(kind):[a]`,
		`$('alertLbCount').textContent=(alertLbIndex+1)+' of '+alertLbList.length`,
		`$('alertLbPrev').disabled=alertLbIndex<=0`,
		`$('alertLbNext').disabled=alertLbIndex>=alertLbList.length-1`,
		`if(n<0||n>=alertLbList.length)return`,
		`e.key==='ArrowLeft')cameraAlertNav(-1)`,
		`e.key==='ArrowRight')cameraAlertNav(1)`,
		`dl.href=alertSrc(a)+'&download=1';dl.setAttribute('download',a.name)`,
	} {
		if !strings.Contains(uiHTML, want) {
			t.Fatalf("uiHTML missing %q", want)
		}
	}
	if version.Version != "1.10.4" {
		t.Fatalf("version.Version = %q, want 1.10.4", version.Version)
	}
}

// v1.8.7: visible Low/Medium/High segmented sensitivity controls
// in BOTH camera cards (not only Details), highlighted from
// status, wired to phone proxy + local Mac endpoint.
func TestSensitivitySegmentedControlsV187(t *testing.T) {
	for _, want := range []string{
		`aria-label="Phone camera sensitivity"`,
		`aria-label="Mac camera sensitivity"`,
		`id="phoneSens-low"`, `id="phoneSens-medium"`,
		`id="phoneSens-high"`,
		`id="macSens-low"`, `id="macSens-medium"`,
		`id="macSens-high"`,
		`onclick="phoneCamSensitivity('low')"`,
		`onclick="phoneCamSensitivity('medium')"`,
		`onclick="phoneCamSensitivity('high')"`,
		`onclick="macCamSensitivity('low')"`,
		`onclick="macCamSensitivity('medium')"`,
		`onclick="macCamSensitivity('high')"`,
		`>Low</button>`, `>Medium</button>`, `>High</button>`,
		`<span class="seglabel">Sensitivity</span>`,
		`phoneCam('/api/camera/sensitivity',{sensitivity:v})`,
		`macCam('/api/ui/maccamera/sensitivity',{sensitivity:v})`,
		`setSeg('phone',c.sensitivity,true)`,
		`setSeg('mac',c.sensitivity,true)`,
		`setSeg('phone',null,false)`,
		`button.segbtn.on{`,
		`aria-pressed`,
	} {
		if !strings.Contains(uiHTML, want) {
			t.Fatalf("uiHTML missing %q", want)
		}
	}
	if version.Version != "1.10.4" {
		t.Fatalf("version.Version = %q, want 1.10.4", version.Version)
	}
	// Segmented rows live inside the camera cards, before the
	// Recent alerts strips.
	phoneSeg := strings.Index(uiHTML, `id="phoneSens-low"`)
	phoneAlerts := strings.Index(uiHTML, `id="phoneRecentAlerts"`)
	macSeg := strings.Index(uiHTML, `id="macSens-low"`)
	macAlerts := strings.Index(uiHTML, `id="macRecentAlerts"`)
	if !(0 < phoneSeg && phoneSeg < phoneAlerts &&
		0 < macSeg && macSeg < macAlerts) {
		t.Fatalf("segmented rows misplaced: phone %d/%d mac %d/%d",
			phoneSeg, phoneAlerts, macSeg, macAlerts)
	}
}
