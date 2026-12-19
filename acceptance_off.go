//go:build !acceptance

package main

import "time"

func runAcceptance(time.Time) bool { return false }

func acceptanceRequested() bool { return false }
