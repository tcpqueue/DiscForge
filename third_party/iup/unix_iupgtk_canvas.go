//go:build ((aix || dragonfly || freebsd || linux || netbsd || openbsd || solaris || illumos) && !motif) || gtk

package iup

/*
// DiscForge: let GTK drag sources receive canvas pointer events.
#include "external/src/gtk/iupgtk_canvas.c"
*/
import "C"
