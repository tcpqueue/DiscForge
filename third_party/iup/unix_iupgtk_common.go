//go:build ((aix || dragonfly || freebsd || linux || netbsd || openbsd || solaris || illumos) && !motif) || gtk

package iup

/*
// Runtime GTK 3.18/3.20 CSS selection and per-widget provider reuse.
#include "external/src/gtk/iupgtk_common.c"
*/
import "C"
