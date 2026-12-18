package system

import (
	"cyberman-command-center/internal/version"
	"math"
	"testing"
)

func TestParseTopCPU(t *testing.T) {
	out := "Processes: 412 total\nCPU usage: 12.34% user, 8.10% sys, 79.56% idle\n"
	v, ok := parseTopCPU(out)
	if !ok || math.Abs(v-20.44) > 0.01 {
		t.Fatalf("cpu = %v,%v want ~20.44", v, ok)
	}
	if _, ok := parseTopCPU("no cpu line"); ok {
		t.Fatal("expected failure on garbage")
	}
}

func TestParseVMStatRAM(t *testing.T) {
	out := "Mach Virtual Memory Statistics: (page size of 4096 bytes)\n" +
		"Pages free:                               100000.\n" +
		"Pages active:                             400000.\n" +
		"Pages wired down:                         100000.\n" +
		"Pages occupied by compressor:              50000.\n"
	// used = 550000*4096 = 2.2528e9 of 16 GiB -> ~13.1%
	v, ok := parseVMStatRAM(out, 16<<30)
	if !ok || v < 12 || v > 14 {
		t.Fatalf("ram = %v,%v want ~13", v, ok)
	}
	if _, ok := parseVMStatRAM("", 16<<30); ok {
		t.Fatal("expected failure on empty")
	}
	if _, ok := parseVMStatRAM(out, 0); ok {
		t.Fatal("expected failure on zero total")
	}
}

func TestParseDFPercent(t *testing.T) {
	out := "Filesystem   1024-blocks      Used Available Capacity  Mounted on\n" +
		"/dev/disk1s1   244810132 151234567  90000000    63%    /\n"
	v, ok := parseDFPercent(out)
	if !ok || v != 63 {
		t.Fatalf("disk = %v,%v want 63", v, ok)
	}
	if _, ok := parseDFPercent("only header"); ok {
		t.Fatal("expected failure")
	}
}

func TestParseBootTimeAndWiFi(t *testing.T) {
	boot, ok := parseBootTime("{ sec = 1765000000, usec = 123456 } Mon Dec  8 10:00:00 2026")
	if !ok || boot != 1765000000 {
		t.Fatalf("boot = %v,%v", boot, ok)
	}
	if _, ok := parseBootTime("garbage"); ok {
		t.Fatal("expected boot failure")
	}
	if got := parseWiFi("Current Wi-Fi Network: HomeNet\n"); got != "HomeNet" {
		t.Fatalf("wifi = %q", got)
	}
	if got := parseWiFi("You are not associated with an AirPort network.\n"); got != "" {
		t.Fatalf("wifi not-associated = %q want empty", got)
	}
}

func TestCollectSystemStatusShape(t *testing.T) {
	st := Collect()
	if st.Version != version.Version || st.OS == "" {
		t.Fatalf("bad shape: %+v", st)
	}
	// Unknown fields must be exactly -1, never a fabricated number.
	for _, v := range []float64{st.CPUPercent, st.RAMPercent, st.DiskPercent} {
		if v != -1 && (v < 0 || v > 100) {
			t.Fatalf("percent out of range: %+v", st)
		}
	}
}
