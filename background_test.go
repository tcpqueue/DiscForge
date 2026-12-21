package main

import (
	"bytes"
	"discforge/disc"
	"discforge/mmc"
	"github.com/gen2brain/iup-go/iup"
	"strings"
	"testing"
)

func TestBackgroundOffer(t *testing.T) {
	for _, profile := range []int{0x12, 0x13, 0x1a, 0x2a, 0x43} {
		for state := mmc.BackgroundNone; state <= mmc.BackgroundComplete; state++ {
			s := mmc.Status{Profile: profile, Background: state, Key: [32]byte{1}}
			want := profile == 0x1a && state == mmc.BackgroundPaused
			if shouldOfferBackground(s, [32]byte{}, false) != want || shouldOfferBackground(s, s.Key, false) || shouldOfferBackground(s, [32]byte{}, true) || shouldOfferBackground(s, [32]byte{2}, false) != want {
				t.Fatal(profile, state)
			}
			s.ReadOnly = true
			if shouldOfferBackground(s, [32]byte{}, false) {
				t.Fatal("read-only prompt")
			}
		}
	}
}

// Native controls, no recorder I/O. Exercise both actions after "later".
func checkBackgroundUI(t *testing.T) {
	t.Helper()
	savedMode := mode
	defer func() { mode = savedMode; replace(blank(), nil, "", "", mmc.Status{}); setDrives(nil) }()
	mode = dataMode
	const p = "test-drive"
	replace(blank(), nil, "", "", mmc.Status{})
	setDrives([]string{p})
	drive.SetAttribute("VALUE", 1)
	if e := vol.Root.Folder("待刻录"); e != nil {
		t.Fatal(e)
	}
	changed = true
	s := mmc.Status{Profile: 0x1a, Background: mmc.BackgroundPaused, Key: [32]byte{18}, Total: 4096, Free: 4096, Valid: true}
	acceptDisc(p, nil, s, blank(), nil, 0, true)
	if maintenanceLabel(p) != resumeAction || primary.GetAttribute("TITLE") != resumeAction || primary.GetInt("ACTIVE") == 0 || strings.Contains(hint.GetAttribute("TITLE"), "擦除") {
		t.Fatal("resume action missing", pick(), primary.GetAttribute("TITLE"), hint.GetAttribute("TITLE"))
	}
	accepted := true
	dlg := backgroundDialog(p, &accepted)
	defer dlg.Destroy()
	later := iup.GetAttributeHandle(dlg, "DEFAULTENTER")
	if accepted || later == 0 || later.GetAttribute("TITLE") != "暂不继续" || iup.GetAttributeHandle(dlg, "DEFAULTESC") != later || iup.GetAttributeHandle(dlg, "STARTFOCUS") != later {
		t.Fatal("unsafe default")
	}
	medium.Background = mmc.BackgroundRunning
	refresh()
	if primary.GetInt("ACTIVE") == 0 || maintenanceLabel(p) != runningAction || strings.Contains(hint.GetAttribute("TITLE"), "擦除") {
		t.Fatal("running action")
	}
	medium.Background = mmc.BackgroundComplete
	refresh()
	if primary.GetAttribute("TITLE") == resumeAction || !dirtyProject() || vol.Root.Find("待刻录") == nil {
		t.Fatal("staged project lost")
	}
	t.Log("DVD+RW prompt defaults, ready state and pending project OK")
	var buf bytes.Buffer
	img := disc.New("ISO", "TEST")
	if e := img.Build(&buf, 0, 4096); e != nil {
		t.Fatal(e)
	}
	reopened, e := disc.OpenISO(bytes.NewReader(buf.Bytes()), 0)
	if e != nil {
		t.Fatal(e)
	}
	showFormats(reopened)
	if format.GetInt("COUNT") != 1 || format.GetInt("VALUE") != 1 || format.GetAttribute("1") != disc.ISORecordingFormat {
		t.Fatal("reopened format", format.GetAttribute("1"))
	}
	t.Log("reopened ISO selector", format.GetAttribute("1"))
}
