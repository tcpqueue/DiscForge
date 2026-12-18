package mmc

import (
	"os"
	"testing"
)

func TestOpticalNames(t *testing.T) {
	for _, p := range []string{"/dev/sr", "/dev/sr0x", "/dev/sr0/../sda", "/dev/sr256", "/dev/sr-1", "/dev/sr00", "sr1"} {
		if _, ok := opticalDevice(p); ok {
			t.Fatal(p)
		}
	}
	for _, p := range []string{"/dev/sr0", "/dev/sr13", "/dev/sr255"} {
		if _, ok := opticalDevice(p); !ok {
			t.Fatal(p)
		}
	}
	f, err := os.CreateTemp(t.TempDir(), "file")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err = checkedDrive(f, "/dev/sr0", true); err == nil {
		t.Fatal("regular file accepted as optical device")
	}
}
