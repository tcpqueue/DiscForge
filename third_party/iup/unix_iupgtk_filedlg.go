//go:build ((aix || dragonfly || freebsd || linux || netbsd || openbsd || solaris || illumos) && !motif) || gtk

package iup

/*
// DiscForge: localized file chooser with default keyboard response.
#include "external/src/gtk/iupgtk_filedlg.c"
*/
import "C"
