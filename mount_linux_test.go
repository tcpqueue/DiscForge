package main

import "testing"

func TestMountIdentity(t *testing.T) {
	data := "32 1 11:1 / /mnt/foo\\040a\\012b\\011c\\134d ro - udf /dev/sr1 ro\n33 1 11:0 / /mnt/bar ro - iso9660 /dev/sr0 ro"
	m := findMount(data, "/dev/sr1", true)
	if m.id != "32" || m.path != "/mnt/foo a\nb\tc\\d" || findMount(data, "/dev/sr0", true).id != "" || findMount(data, "/dev/sr0", false).id != "33" {
		t.Fatal(m)
	}
}
