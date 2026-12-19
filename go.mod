module discforge

go 1.26.0

require (
	github.com/gen2brain/iup-go/iup v0.32.0
	github.com/godbus/dbus/v5 v5.1.0
)

require (
	github.com/google/uuid v1.6.0 // indirect
	golang.org/x/sys v0.51.0
)

replace github.com/gen2brain/iup-go/iup => ./third_party/iup
