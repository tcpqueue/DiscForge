package main

import (
	"fmt"
	"syscall"
	"unsafe"

	"github.com/gen2brain/iup-go/iup"
)

// SHOWIMAGE uses IUP's vertically centred item renderer even for text-only lists.
func formChoice(h H, width int) H {
	h.SetAttribute("SHOWIMAGE", "YES").SetAttribute("FGCOLOR", ink).SetAttribute("BGCOLOR", paper)
	return raster(h, width, fieldHeight)
}

// A native single-line EDIT always draws from the top of its client area.
// Centre the edit itself, keeping the original IME, caret and selection.
func formText(h H, width int) H {
	border := theme.border
	h.SetAttributes("BORDER=NO,EXPAND=HORIZONTAL,VISIBLECOLUMNS=1").SetAttribute("FGCOLOR", ink).SetAttribute("BGCOLOR", paper)
	inner := scaled(iup.Hbox(h, iup.Space().SetAttribute("EXPAND", "VERTICAL")), "MARGIN=8x0,GAP=0,ALIGNMENT=ACENTER,EXPAND=YES")
	frame := raster(iup.FlatFrame(inner).SetAttributes("CANFOCUS=NO,EXPAND=NO,FRAMEWIDTH=1,FRAMESPACE=0").SetAttribute("BGCOLOR", paper).SetAttribute("FRAMECOLOR", border), width, fieldHeight)
	focus := func(color string) int { frame.SetAttribute("FRAMECOLOR", color); iup.Update(frame); return iup.DEFAULT }
	h.SetCallback("GETFOCUS_CB", iup.GetFocusFunc(func(H) int { return focus(accent) }))
	h.SetCallback("KILLFOCUS_CB", iup.KillFocusFunc(func(H) int { return focus(border) }))
	frame.SetCallback("BUTTON_CB", iup.ButtonFunc(func(_ H, b, down, _, _ int, _ string) int {
		if b == iup.BUTTON1 && down == 1 {
			iup.SetFocus(h)
		}
		return iup.DEFAULT
	}))
	return frame
}

const (
	cbGetItemHeight = 0x154
	cbSetItemHeight = 0x153
	selectionBox    = ^uintptr(0)
)

var formUser32 = syscall.NewLazyDLL("user32.dll")
var formSend = formUser32.NewProc("SendMessageW")
var formRect = formUser32.NewProc("GetWindowRect")

func fitForm() {
	for _, h := range []H{label, imageName} {
		if _, _, ch := iup.GetInt2(h, "CHARSIZE"); ch > 0 {
			h.SetAttribute("RASTERSIZE", fmt.Sprintf("1x%d", ch))
		}
	}
	for _, h := range []H{drive, format, copyTo} {
		h.SetAttribute("DF_INSET", px(8)+1)
		hw := h.GetPtr("WID")
		if hw == 0 {
			continue
		}
		// Windows controls the non-client height. Measure the frame for the
		// current font and theme instead of assuming a fixed border size.
		var r [4]int32
		ok, _, _ := formRect.Call(hw, uintptr(unsafe.Pointer(&r[0])))
		item, _, _ := formSend.Call(hw, cbGetItemHeight, selectionBox, 0)
		newItem := px(fieldHeight) - int(r[3]-r[1]) + int(item)
		if ok != 0 && int(item) > 0 && newItem > 0 && newItem <= 255 && newItem != int(item) {
			formSend.Call(hw, cbSetItemHeight, selectionBox, uintptr(newItem))
		}
		// IUP reserves space in font rows, while each actual list item also
		// has vertical padding. Keep all seven formats reachable without clipping.
		count := h.GetInt("COUNT")
		if _, _, ch := iup.GetInt2(h, "CHARSIZE"); ch > 0 && count > 0 {
			shown := count
			if shown > 8 {
				shown = 8
			}
			h.SetAttribute("VISIBLEITEMS", (shown*px(28)+ch-1)/ch)
		}
		for i := 0; i < count; i++ {
			formSend.Call(hw, cbSetItemHeight, uintptr(i), uintptr(px(28)))
		}
	}
}
