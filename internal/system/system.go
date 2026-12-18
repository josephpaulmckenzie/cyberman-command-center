// Package system collects real Mac system status for the dashboard.
package system

// Real Mac system status for the v1.5 dashboard (CPU/RAM/disk/uptime/
// LAN IP/Wi-Fi). Stdlib only: on darwin it shells out to top/vm_stat/
// sysctl/df/networksetup with short timeouts and parses their output;
// anywhere else (or on any failure) fields stay absent and the UI
// shows "—" instead of inventing numbers. Results are cached briefly
// because `top -l 1` takes about a second.

import (
	"context"
	"cyberman-command-center/internal/version"
	"net"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Status struct {
	Version       string  `json:"version"`
	OS            string  `json:"os"`
	Hostname      string  `json:"hostname,omitempty"`
	CPUPercent    float64 `json:"cpuPercent"`    // -1 = unknown
	RAMPercent    float64 `json:"ramPercent"`    // -1 = unknown
	DiskPercent   float64 `json:"diskPercent"`   // -1 = unknown
	UptimeSeconds int64   `json:"uptimeSeconds"` // -1 = unknown
	MacIP         string  `json:"macIp,omitempty"`
	WiFi          string  `json:"wifi,omitempty"`
}

var (
	sysMu     sync.Mutex
	sysCached Status
	sysAt     time.Time
)

func Collect() Status {
	sysMu.Lock()
	defer sysMu.Unlock()
	if time.Since(sysAt) < 12*time.Second && sysCached.Version != "" {
		return sysCached
	}
	st := Status{
		Version: version.Version, OS: runtime.GOOS,
		CPUPercent: -1, RAMPercent: -1, DiskPercent: -1, UptimeSeconds: -1,
		MacIP: lanIPv4(),
	}
	if h, err := exec.Command("hostname").Output(); err == nil {
		st.Hostname = strings.TrimSpace(string(h))
	}
	if runtime.GOOS == "darwin" {
		if out := runOut(4*time.Second, "top", "-l", "1", "-n", "0"); out != "" {
			if v, ok := parseTopCPU(out); ok {
				st.CPUPercent = v
			}
		}
		memTotal := int64(0)
		if out := runOut(2*time.Second, "sysctl", "-n", "hw.memsize"); out != "" {
			memTotal, _ = strconv.ParseInt(strings.TrimSpace(out), 10, 64)
		}
		if out := runOut(2*time.Second, "vm_stat"); out != "" && memTotal > 0 {
			if v, ok := parseVMStatRAM(out, memTotal); ok {
				st.RAMPercent = v
			}
		}
		if out := runOut(2*time.Second, "df", "-k", "/"); out != "" {
			if v, ok := parseDFPercent(out); ok {
				st.DiskPercent = v
			}
		}
		if out := runOut(2*time.Second, "sysctl", "-n", "kern.boottime"); out != "" {
			if boot, ok := parseBootTime(out); ok {
				st.UptimeSeconds = int64(time.Since(time.Unix(boot, 0)).Seconds())
			}
		}
		if out := runOut(2*time.Second, "networksetup", "-getairportnetwork", "en0"); out != "" {
			st.WiFi = parseWiFi(out)
		}
	}
	sysCached = st
	sysAt = time.Now()
	return st
}

func runOut(timeout time.Duration, name string, args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).Output()
	if err != nil {
		return ""
	}
	return string(out)
}

// lanIPv4 returns the first private non-loopback IPv4, else "".
func lanIPv4() string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return ""
	}
	for _, a := range addrs {
		ipnet, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip := ipnet.IP.To4()
		if ip != nil && ip.IsPrivate() && !ip.IsLoopback() {
			return ip.String()
		}
	}
	return ""
}

var topCPURe = regexp.MustCompile(`CPU usage:.*?([\d.]+)% idle`)

// parseTopCPU: "CPU usage: 12.3% user, 8.1% sys, 79.6% idle" -> 20.4
func parseTopCPU(out string) (float64, bool) {
	m := topCPURe.FindStringSubmatch(out)
	if m == nil {
		return 0, false
	}
	idle, err := strconv.ParseFloat(m[1], 64)
	if err != nil || idle < 0 || idle > 100 {
		return 0, false
	}
	return 100 - idle, true
}

// parseVMStatRAM approximates used RAM as
// (active + wired down + compressor-occupied) pages / total memory.
func parseVMStatRAM(out string, memTotal int64) (float64, bool) {
	pageSize := int64(4096)
	if m := regexp.MustCompile(`page size of (\d+) bytes`).FindStringSubmatch(out); m != nil {
		if v, err := strconv.ParseInt(m[1], 10, 64); err == nil && v > 0 {
			pageSize = v
		}
	}
	pages := func(label string) int64 {
		m := regexp.MustCompile(regexp.QuoteMeta(label) + `:\s+(\d+)\.`).FindStringSubmatch(out)
		if m == nil {
			return 0
		}
		v, _ := strconv.ParseInt(m[1], 10, 64)
		return v
	}
	used := (pages("Pages active") + pages("Pages wired down") +
		pages("Pages occupied by compressor")) * pageSize
	if used <= 0 || memTotal <= 0 {
		return 0, false
	}
	pct := 100 * float64(used) / float64(memTotal)
	if pct > 100 {
		pct = 100
	}
	return pct, true
}

// parseDFPercent reads the Capacity column of `df -k /` output.
func parseDFPercent(out string) (float64, bool) {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) < 2 {
		return 0, false
	}
	fields := strings.Fields(lines[len(lines)-1])
	for _, f := range fields {
		if strings.HasSuffix(f, "%") {
			v, err := strconv.ParseFloat(strings.TrimSuffix(f, "%"), 64)
			if err == nil && v >= 0 && v <= 100 {
				return v, true
			}
		}
	}
	return 0, false
}

var bootRe = regexp.MustCompile(`sec\s*=\s*(\d+)`)

// parseBootTime: "{ sec = 1765000000, usec = 123456 } ..." -> epoch
func parseBootTime(out string) (int64, bool) {
	m := bootRe.FindStringSubmatch(out)
	if m == nil {
		return 0, false
	}
	v, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil || v <= 0 {
		return 0, false
	}
	return v, true
}

// parseWiFi: "Current Wi-Fi Network: HomeNet" -> "HomeNet";
// the not-associated message yields "".
func parseWiFi(out string) string {
	s := strings.TrimSpace(out)
	if strings.HasPrefix(s, "Current Wi-Fi Network:") {
		return strings.TrimSpace(strings.TrimPrefix(s, "Current Wi-Fi Network:"))
	}
	return ""
}
