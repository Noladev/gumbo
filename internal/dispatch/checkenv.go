package dispatch

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/Noladev/gumbo/internal/engine"
)

// How a run record says its checks ran (REQ-CEN-006).
const (
	HomeSeparate = "separate" // a home folder of their own, without credential variables
	HomeOwn      = "own"      // the person's own home folder and environment (--real-home)
)

// homeName says which way checks run with or without realHome.
func homeName(realHome bool) string {
	if realHome {
		return HomeOwn
	}
	return HomeSeparate
}

// dropExact are variables a check never gets without --real-home: where credentials and the
// tools' own settings live (REQ-CEN-002, REQ-CEN-007).
var dropExact = map[string]bool{
	"SSH_AUTH_SOCK": true, "GOOGLE_APPLICATION_CREDENTIALS": true,
	"XDG_CONFIG_HOME": true, "XDG_DATA_HOME": true, "XDG_STATE_HOME": true,
	"KUBECONFIG": true, "DOCKER_CONFIG": true, "GNUPGHOME": true, "CLOUDSDK_CONFIG": true,
	"GIT_CONFIG_GLOBAL": true, "NETRC": true, "NPM_CONFIG_USERCONFIG": true,
}

var (
	dropPrefixes = []string{"AWS_", "AZURE_", "GH_"}
	dropSuffixes = []string{"_TOKEN", "_SECRET", "_PASSWORD", "_API_KEY", "_ACCESS_KEY"}
)

// credential reports whether a variable named k is kept from a check (in any letter case).
func credential(k string) bool {
	ku := strings.ToUpper(k)
	if dropExact[ku] {
		return true
	}
	for _, p := range dropPrefixes {
		if strings.HasPrefix(ku, p) {
			return true
		}
	}
	for _, s := range dropSuffixes {
		if strings.HasSuffix(ku, s) {
			return true
		}
	}
	return false
}

// goVars are the Go locations a check keeps, so its builds reuse the person's caches (REQ-CEN-003).
var goVars = []string{"GOPATH", "GOCACHE", "GOMODCACHE"}

// IsolatedEnv is env for a check with home as its home folder: without AI API keys (as
// engine.CleanEnv), without credential variables, with home in the home variables of goos, and
// with the given Go locations. It works on any KEY=VALUE list, so it is testable on any platform.
func IsolatedEnv(env []string, home, goos string, goEnv map[string]string) []string {
	set := map[string]string{"HOME": home} // REQ-CEN-001
	if goos == "windows" {
		set["USERPROFILE"], set["APPDATA"], set["LOCALAPPDATA"] = home, home, home
		vol := windowsVolume(home)
		set["HOMEDRIVE"], set["HOMEPATH"] = vol, strings.TrimPrefix(home, vol) // REQ-CEN-008
	}
	for _, k := range goVars {
		if v := goEnv[k]; v != "" {
			set[k] = v
		}
	}
	var out []string
	for _, kv := range engine.CleanEnv(env) {
		k, _, _ := strings.Cut(kv, "=")
		if _, replaced := set[strings.ToUpper(k)]; replaced || credential(k) {
			continue
		}
		out = append(out, kv)
	}
	for _, k := range []string{"HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "HOMEDRIVE", "HOMEPATH", "GOPATH", "GOCACHE", "GOMODCACHE"} {
		if v, ok := set[k]; ok {
			out = append(out, k+"="+v)
		}
	}
	return noGitCredentials(out)
}

// noGitCredentials switches off git's general credential helper in env, and git's prompts.
// The helper is cleared by one more entry in git's environment config, which git reads after every
// config file, so system settings (such as Git for Windows' line endings) stay as they are and
// GIT_CONFIG_NOSYSTEM is left alone (REQ-CEG-001). Prompts are turned off so that no check waits
// for credentials (REQ-CEG-002).
func noGitCredentials(env []string) []string {
	n := 0
	for _, kv := range env {
		if k, v, _ := strings.Cut(kv, "="); strings.EqualFold(k, "GIT_CONFIG_COUNT") {
			if c, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && c > 0 {
				n = c
			}
		}
	}
	idx := strconv.Itoa(n)
	replaced := map[string]bool{
		"GIT_CONFIG_COUNT": true, "GIT_TERMINAL_PROMPT": true, "GCM_INTERACTIVE": true,
		"GIT_CONFIG_KEY_" + idx: true, "GIT_CONFIG_VALUE_" + idx: true,
	}
	var out []string
	for _, kv := range env {
		if k, _, _ := strings.Cut(kv, "="); !replaced[strings.ToUpper(k)] {
			out = append(out, kv)
		}
	}
	return append(out,
		"GIT_CONFIG_KEY_"+idx+"=credential.helper",
		"GIT_CONFIG_VALUE_"+idx+"=",
		"GIT_CONFIG_COUNT="+strconv.Itoa(n+1),
		"GIT_TERMINAL_PROMPT=0",
		"GCM_INTERACTIVE=never",
	)
}

// windowsVolume is the drive (C:) or share (\\server\share) a Windows path starts with. Unlike
// filepath.VolumeName it reads Windows paths on any platform, so IsolatedEnv stays testable.
func windowsVolume(p string) string {
	if len(p) >= 2 && p[1] == ':' && ('a' <= p[0]|0x20 && p[0]|0x20 <= 'z') {
		return p[:2]
	}
	sep := func(c byte) bool { return c == '\\' || c == '/' }
	if len(p) < 3 || !sep(p[0]) || !sep(p[1]) {
		return ""
	}
	// \\server\share: the volume runs to the separator after the share.
	seps := 0
	for i := 2; i < len(p); i++ {
		if sep(p[i]) {
			if seps++; seps == 2 {
				return p[:i]
			}
		}
	}
	return p
}

// personGoEnv is what `go env` reports for the person, or nothing when Go isn't installed.
func personGoEnv(ctx context.Context) map[string]string {
	if _, err := exec.LookPath("go"); err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", append([]string{"env"}, goVars...)...)
	cmd.Env = engine.CleanEnv(os.Environ())
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	lines := strings.Split(strings.ReplaceAll(string(bytes.TrimRight(out, "\r\n")), "\r\n", "\n"), "\n")
	if len(lines) != len(goVars) {
		return nil
	}
	m := map[string]string{}
	for i, k := range goVars {
		m[k] = strings.TrimSpace(lines[i])
	}
	return m
}

// checkEnv is the environment for one check, and a cleanup that removes the home folder made
// for it (REQ-CEN-004). With realHome the check gets the person's environment, less AI API
// keys (REQ-CEN-005).
func checkEnv(ctx context.Context, realHome bool) ([]string, func(), error) {
	if realHome {
		return engine.CleanEnv(os.Environ()), func() {}, nil
	}
	home, err := os.MkdirTemp("", "gumbo-home-")
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() { removeHome(home, 15*time.Second) }
	return IsolatedEnv(os.Environ(), home, runtime.GOOS, personGoEnv(ctx)), cleanup, nil
}

// removeHome removes a check's home folder. On Windows a file a process still holds open can't be
// removed, and a tool a check ran may leave a helper behind for a moment that writes into the home
// folder after the check ends (Go's telemetry does), making it again. So when the check left
// anything in the folder, removeHome watches for it to come back for a while after removing it,
// and removes it again, until patience runs out.
func removeHome(home string, patience time.Duration) {
	deadline := time.Now().Add(patience)
	entries, _ := os.ReadDir(home)
	settle := time.Duration(0)
	if len(entries) > 0 {
		settle = 2 * time.Second
	}
	for wait := 50 * time.Millisecond; ; wait *= 2 {
		if os.RemoveAll(home) == nil && gone(home, min(settle, time.Until(deadline))) {
			return
		}
		if time.Now().After(deadline) {
			return
		}
		time.Sleep(min(wait, time.Second))
	}
}

// gone reports whether home stays absent for the settle time.
func gone(home string, settle time.Duration) bool {
	end := time.Now().Add(settle)
	for {
		if _, err := os.Lstat(home); err == nil {
			return false
		}
		if !time.Now().Before(end) {
			return true
		}
		time.Sleep(min(100*time.Millisecond, time.Until(end)))
	}
}
