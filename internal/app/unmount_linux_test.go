package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/godbus/dbus/v5"
)

func TestOpticalMountSelection(t *testing.T) {
	const iso = "21 44 11:0 / /media/disk\\040one ro - iso9660 /dev/sr0 ro\n"
	const udf = "22 44 11:1 / /media/data ro - udf /dev/disk/by-label/data ro\n"
	for i := 0; i < 3; i++ {
		mounted, e := opticalMount(iso+udf, i)
		if e != nil || mounted != (i != 2) {
			t.Fatal(i, e)
		}
	}
	for _, data := range []string{iso + iso, strings.Replace(iso, "iso9660", "ext4", 1), strings.Replace(iso, " / ", " /sub ", 1), "21 44 11:0"} {
		if _, e := opticalMount(data, 0); e == nil {
			t.Fatal(data)
		}
	}
	for _, p := range []string{"/dev/sda", "/dev/sr01", "/dev/sr1/../sr0", "/dev/sr-1", "/dev/sr256"} {
		if UnmountOptical(context.Background(), p) == nil {
			t.Fatalf("accepted %s", p)
		}
	}
}

func TestOpticalUnmountBeforeWrite(t *testing.T) {
	for _, test := range []struct {
		name  string
		fail  bool
		calls int
	}{
		{"absent", false, 0}, {"released", false, 1}, {"race", false, 1}, {"busy", true, 1}, {"denied", true, 1}, {"remounted", true, 1}, {"cancelled", true, 0}, {"failed-check", true, 0}, {"during", true, 1}, {"no-service", true, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if test.name == "cancelled" {
				cancel()
			}
			calls := 0
			check := func() (bool, error) {
				if test.name == "failed-check" {
					return false, errors.New("mountinfo")
				}
				return test.name != "absent" && (calls == 0 || test.name == "remounted"), nil
			}
			err := unmountForWrite(ctx, "/dev/sr1", check, func(_ context.Context, p string) error {
				calls++
				if p != "/dev/sr1" {
					t.Fatal("wrong drive")
				}
				const prefix = "org.freedesktop.UDisks2.Error."
				switch test.name {
				case "busy":
					return dbus.Error{Name: prefix + "DeviceBusy"}
				case "denied":
					return dbus.Error{Name: prefix + "NotAuthorizedDismissed"}
				case "race":
					return dbus.Error{Name: prefix + "NotMounted"}
				case "during":
					cancel()
				case "no-service":
					return errors.New("unavailable")
				}
				return nil
			})
			if (err != nil) != test.fail || calls != test.calls {
				t.Fatal(err, calls)
			}
		})
	}
}
