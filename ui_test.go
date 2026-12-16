package main

import (
	"strings"
	"testing"
)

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

// v1.8.0 dashboard layout (strict 3-column equal grid, mockup rows) matching Joseph's mockup: sidebar nav with
// anchors, top bar, status strip, card grid, activity + system cards.
func TestDashboardLayoutV160(t *testing.T) {
	for _, want := range []string{
		`class="sidebar"`, `id="sideNav"`,
		`href="#dashboard"`, `href="#card-phone"`, `href="#card-cameras"`,
		`href="#card-lights"`, `href="#card-music"`, `href="#card-texts"`,
		`href="#card-clipboard"`, `href="#card-spark"`, `href="#card-mac"`,
		`href="#card-settings"`,
		`Connected Services`, `src="/icon.jpg"`, `href="/favicon.png"`, `Command Center <span id="ccVer">v1.8.0</span>`,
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
		`phoneLiveStart(false)`, `phoneLiveStart(true)`, `phoneLiveStop()`, `Live rear`, `Live front`, `motion paused`,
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
