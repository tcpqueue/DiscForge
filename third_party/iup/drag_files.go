// DiscForge extension: expose IUP's native drag source callbacks.
package iup

/*
#include "iup.h"
extern int dfBegin(void*,int,int);
extern int dfSize(void*,char*);
extern int dfData(void*,char*,void*,int);
static void dfBind(Ihandle *h) {
 IupSetCallback(h,"DRAGBEGIN_CB",(Icallback)dfBegin);
 IupSetCallback(h,"DRAGDATASIZE_CB",(Icallback)dfSize);
 IupSetCallback(h,"DRAGDATA_CB",(Icallback)dfData);
}
*/
import "C"
import (
	"runtime"
	"unsafe"
)

var dragRead func() []byte
var dragBytes []byte

func BindFileDrag(h Ihandle, fn func() []byte) {
	dragRead = fn
	typ := "text/uri-list"
	if runtime.GOOS == "windows" {
		typ = "HDROP"
	} else if runtime.GOOS == "linux" {
		// Peony on UKUI accepts external file copies via its copy marker.
		typ += ",text/ukui_idm"
	}
	h.SetAttribute("DRAGTYPES", typ)
	C.dfBind(h.ptr())
	h.SetAttribute("DRAGSOURCE", "YES")
}

//export dfBegin
func dfBegin(ih unsafe.Pointer, x, y C.int) C.int { dragBytes = nil; return -2 }

func dragPayload(t *C.char) []byte {
	if runtime.GOOS == "linux" && C.GoString(t) == "text/ukui_idm" {
		return []byte("ukui_idm")
	}
	if dragBytes == nil {
		dragBytes = dragRead()
	}
	return dragBytes
}

//export dfSize
func dfSize(ih unsafe.Pointer, t *C.char) C.int {
	return C.int(len(dragPayload(t)))
}

//export dfData
func dfData(ih unsafe.Pointer, t *C.char, p unsafe.Pointer, n C.int) C.int {
	payload := dragPayload(t)
	if int(n) != len(payload) || p == nil {
		return -1
	}
	copy(unsafe.Slice((*byte)(p), int(n)), payload)
	return -2
}
