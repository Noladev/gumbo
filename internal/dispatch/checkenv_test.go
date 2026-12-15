package dispatch

import (
	"context"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Noladev/gumbo/internal/record"
)

// envMap reads KEY=VALUE lines (or entries) into a map keyed by upper-case name.
func envMap(lines []string) map[string]string {
	m := map[string]string{}
	for _, l := range lines {
		k, v, ok := strings.Cut(strings.TrimRight(l, "\r"), "=")
		if ok && k != "" {
			m[strings.ToUpper(k)] = v
		}
	}
	return m
}

// Covers REQ-CEN-001, REQ-CEN-002, REQ-CEN-003, REQ-CEN-007, REQ-CEN-008.
func TestIsolatedEnv(t *testing.T) {
	in := []string{
		"PATH=/bin", "HOME=/home/person", "TMP=/tmp",
		"SSH_AUTH_SOCK=/agent", "google_application_credentials=/key.json",
		"AWS_PROFILE=p", "AWS_SECRET_ACCESS_KEY=s", "Azure_Client_Id=c", "GH_TOKEN=t", "gh_host=h",
		"NPM_TOKEN=n", "GITHUB_TOKEN=g", "Db_Password=p", "APP_SECRET=s", "MY_API_KEY=k", "STORE_ACCESS_KEY=a",
		"CLAUDE_CODE_OAUTH_TOKEN=o", "ANTHROPIC_API_KEY=a",
		"XDG_CONFIG_HOME=/c", "xdg_data_home=/d", "XDG_STATE_HOME=/s", "KUBECONFIG=/k", "DOCKER_CONFIG=/dc",
		"GNUPGHOME=/g", "CLOUDSDK_CONFIG=/cs", "GIT_CONFIG_GLOBAL=/gc", "NETRC=/n", "npm_config_userconfig=/u",
		"GOCACHE=/old", "TOKENIZER=keep", "XDG_CACHE_HOME=/cache",
		"USERPROFILE=C:\\Users\\person", "AppData=C:\\Users\\person\\AppData\\Roaming", "HOMEDRIVE=C:", "HOMEPATH=\\Users\\person",
	}
	goEnv := map[string]string{"GOPATH": "/go", "GOCACHE": "/go-cache", "GOMODCACHE": "/go/pkg/mod"}

	lin := envMap(IsolatedEnv(in, "/tmp/gumbo-home-1", "linux", goEnv))
	for _, gone := range []string{
		"SSH_AUTH_SOCK", "GOOGLE_APPLICATION_CREDENTIALS", "AWS_PROFILE", "AWS_SECRET_ACCESS_KEY", "AZURE_CLIENT_ID",
		"GH_TOKEN", "GH_HOST", "NPM_TOKEN", "GITHUB_TOKEN", "DB_PASSWORD", "APP_SECRET", "MY_API_KEY", "STORE_ACCESS_KEY",
		"CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_API_KEY",
		"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "KUBECONFIG", "DOCKER_CONFIG", "GNUPGHOME",
		"CLOUDSDK_CONFIG", "GIT_CONFIG_GLOBAL", "NETRC", "NPM_CONFIG_USERCONFIG",
	} {
		if v, ok := lin[gone]; ok {
			t.Errorf("kept %s=%s", gone, v)
		}
	}
	for k, want := range map[string]string{
		"HOME": "/tmp/gumbo-home-1", "PATH": "/bin", "TMP": "/tmp", "TOKENIZER": "keep", "XDG_CACHE_HOME": "/cache",
		"GOPATH": "/go", "GOCACHE": "/go-cache", "GOMODCACHE": "/go/pkg/mod",
	} {
		if lin[k] != want {
			t.Errorf("linux %s = %q, want %q", k, lin[k], want)
		}
	}
	// Elsewhere than Windows the Windows variables are left as they are.
	if lin["USERPROFILE"] != `C:\Users\person` {
		t.Errorf("linux USERPROFILE = %q", lin["USERPROFILE"])
	}

	home := `C:\Users\person\AppData\Local\Temp\gumbo-home-1`
	win := IsolatedEnv(in, home, "windows", nil)
	wm := envMap(win)
	for k, want := range map[string]string{
		"HOME": home, "USERPROFILE": home, "APPDATA": home, "LOCALAPPDATA": home,
		"HOMEDRIVE": "C:", "HOMEPATH": `\Users\person\AppData\Local\Temp\gumbo-home-1`,
	} {
		if wm[k] != want {
			t.Errorf("windows %s = %q, want %q", k, wm[k], want)
		}
	}
	// Each variable once, whatever its case was: no leftover AppData beside APPDATA.
	n := 0
	for _, kv := range win {
		if k, _, _ := strings.Cut(kv, "="); strings.EqualFold(k, "APPDATA") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("APPDATA appears %d times: %q", n, win)
	}
	// A share's volume is the server and share.
	unc := envMap(IsolatedEnv(in, `\\host\share\tmp\gumbo-home-1`, "windows", nil))
	if unc["HOMEDRIVE"] != `\\host\share` || unc["HOMEPATH"] != `\tmp\gumbo-home-1` {
		t.Errorf("share: HOMEDRIVE %q HOMEPATH %q", unc["HOMEDRIVE"], unc["HOMEPATH"])
	}
	// Without Go, the person's Go variables aren't invented, and a stale one is left alone.
	if wm["GOCACHE"] != "/old" || wm["GOPATH"] != "" {
		t.Errorf("without go: GOCACHE %q, GOPATH %q", wm["GOCACHE"], wm["GOPATH"])
	}
}

// SPEC-gumbo-check-env-git SCN-001. Covers REQ-CEG-001, REQ-CEG-002.
func TestIsolatedEnvNoGitHelperNoPrompt(t *testing.T) {
	in := []string{"PATH=/bin", "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=core.autocrlf", "GIT_CONFIG_VALUE_0=false"}
	for _, goos := range []string{"linux", "windows"} {
		out := IsolatedEnv(in, "/tmp/gumbo-home-1", goos, nil)
		m := envMap(out)
		for k, want := range map[string]string{
			"GIT_CONFIG_COUNT": "2", "GIT_CONFIG_KEY_0": "core.autocrlf", "GIT_CONFIG_VALUE_0": "false",
			"GIT_CONFIG_KEY_1": "credential.helper", "GIT_CONFIG_VALUE_1": "",
			"GIT_TERMINAL_PROMPT": "0", "GCM_INTERACTIVE": "never",
		} {
			if v, ok := m[k]; !ok || v != want {
				t.Errorf("%s: %s = %q (set %v), want %q", goos, k, v, ok, want)
			}
		}
		if v, ok := m["GIT_CONFIG_NOSYSTEM"]; ok {
			t.Errorf("%s: GIT_CONFIG_NOSYSTEM=%s", goos, v)
		}
		n := 0
		for _, kv := range out {
			if k, _, _ := strings.Cut(kv, "="); strings.EqualFold(k, "GIT_CONFIG_COUNT") {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%s: GIT_CONFIG_COUNT appears %d times: %q", goos, n, out)
		}
	}
	// With no count in the environment, the entry is at index 0.
	m := envMap(IsolatedEnv([]string{"PATH=/bin"}, "/tmp/gumbo-home-1", "linux", nil))
	if m["GIT_CONFIG_COUNT"] != "1" || m["GIT_CONFIG_KEY_0"] != "credential.helper" || m["GIT_CONFIG_VALUE_0"] != "" {
		t.Errorf("no count: %v", m)
	}
}

// SPEC-gumbo-check-env-git SCN-002. Covers REQ-CEG-001.
func TestCheckGitFindsNoHelper(t *testing.T) {
	tempHere(t)
	dir := t.TempDir()
	run(t, dir, "git", "init", "-q")
	run(t, dir, "git", "config", "credential.helper", "store")
	res, out := runCheck(context.Background(), dir, "git config --get-all credential.helper && echo GUMBO-END", time.Minute, false)
	if res.ExitCode != 0 {
		t.Fatalf("exit %d: %s", res.ExitCode, out)
	}
	lines := strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n")
	if len(lines) < 2 || strings.TrimSpace(lines[len(lines)-1]) != "GUMBO-END" {
		t.Fatalf("output: %q", out)
	}
	if last := lines[len(lines)-2]; last != "" {
		t.Errorf("the last helper git found is %q, want the empty string; output %q", last, out)
	}
}

// tempHere points the temporary folder at a fresh directory, where Gumbo makes check homes.
func tempHere(t *testing.T) string {
	t.Helper()
	tmp := t.TempDir()
	for _, k := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(k, tmp)
	}
	return tmp
}

func homesLeft(t *testing.T, tmp string) []string {
	t.Helper()
	left, _ := filepath.Glob(filepath.Join(tmp, "gumbo-home-*"))
	return left
}

// shell picks the line for this platform's shell.
func shell(unix, windows string) string {
	if runtime.GOOS == "windows" {
		return windows
	}
	return unix
}

func authorRecord(t *testing.T, r *Result) *record.Record {
	t.Helper()
	for _, rec := range records(t, r) {
		if rec.Action == "author" {
			return rec
		}
	}
	t.Fatal("no author record")
	return nil
}

// SPEC-gumbo-check-env SCN-001. Covers REQ-CEN-001, REQ-CEN-002, REQ-CEN-006, REQ-CEN-007, REQ-CEN-008.
func TestDispatchChecksSeparateHome(t *testing.T) {
	dir := repo(t, "-")
	person := t.TempDir()
	write(t, filepath.Join(person, ".ssh", "id_ed25519"), "secret\n")
	t.Setenv("HOME", person)
	if runtime.GOOS == "windows" {
		t.Setenv("USERPROFILE", person)
	}
	for k, v := range map[string]string{
		"KUBECONFIG": filepath.Join(person, ".kube", "config"), "GH_TOKEN": "gh-secret",
		"AWS_SECRET_ACCESS_KEY": "aws-secret", "NPM_TOKEN": "npm-secret", "SSH_AUTH_SOCK": filepath.Join(person, "agent.sock"),
	} {
		t.Setenv(k, v)
	}
	tmp := tempHere(t)
	// Markers no variable name holds: runners have variables whose names contain LIST.
	check := shell("env; echo GUMBO-HOME-LIST; ls -A $HOME; echo GUMBO-HOME-END",
		"set & echo GUMBO-HOME-LIST & dir /b /a %USERPROFILE% 2>nul & echo GUMBO-HOME-END")
	write(t, filepath.Join(dir, ".gumbo", "checks"), check+"\n")
	run(t, dir, "git", "add", "-A")
	run(t, dir, "git", "commit", "-q", "-m", "checks")

	r := dispatch(t, dir, &fake{id: "a", do: writes("pass.txt")}, &fake{id: "b", verdict: approve}, 0)
	if len(r.Attempts) != 1 || len(r.Attempts[0].Outputs) != 1 {
		t.Fatalf("attempts %+v", r.Attempts)
	}
	out := r.Attempts[0].Outputs[0]
	list, end := strings.Index(out, "GUMBO-HOME-LIST"), strings.LastIndex(out, "GUMBO-HOME-END")
	if list < 0 || end < list {
		t.Fatalf("output:\n%s", out)
	}
	if listed := strings.TrimSpace(out[list+len("GUMBO-HOME-LIST") : end]); listed != "" {
		t.Errorf("the check's home folder isn't empty: %q", listed)
	}
	env := envMap(strings.Split(out[:list], "\n"))
	home := env["HOME"]
	if home == "" || filepath.Clean(home) == filepath.Clean(person) || !strings.HasPrefix(filepath.Base(home), "gumbo-home-") {
		t.Errorf("HOME = %q, person's %q", home, person)
	}
	if runtime.GOOS == "windows" {
		for _, k := range []string{"USERPROFILE", "APPDATA", "LOCALAPPDATA"} {
			if env[k] != home {
				t.Errorf("%s = %q, want %q", k, env[k], home)
			}
		}
		if env["HOMEDRIVE"]+env["HOMEPATH"] != home {
			t.Errorf("HOMEDRIVE %q HOMEPATH %q, home %q", env["HOMEDRIVE"], env["HOMEPATH"], home)
		}
	}
	for _, gone := range []string{"KUBECONFIG", "GH_TOKEN", "AWS_SECRET_ACCESS_KEY", "NPM_TOKEN", "SSH_AUTH_SOCK"} {
		if v, ok := env[gone]; ok {
			t.Errorf("the check saw %s=%s", gone, v)
		}
	}
	if env["PATH"] == "" {
		t.Error("the check lost PATH")
	}
	if left := homesLeft(t, tmp); len(left) != 0 {
		t.Errorf("home folders left: %q", left)
	}
	if rec := authorRecord(t, r); rec.Checks == nil || rec.Checks.Home != HomeSeparate {
		t.Errorf("record checks: %+v", rec.Checks)
	}
}

// SPEC-gumbo-check-env SCN-002. Covers REQ-CEN-003, REQ-CEN-004.
func TestChecksReuseGoCaches(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go isn't installed")
	}
	tmp := tempHere(t)
	want := personGoEnv(context.Background())
	if want["GOCACHE"] == "" || want["GOMODCACHE"] == "" {
		t.Fatalf("go env: %v", want)
	}
	dir := repo(t, "go env GOCACHE GOMODCACHE GOPATH\n")
	r := dispatch(t, dir, &fake{id: "a", do: writes("pass.txt")}, &fake{id: "b", verdict: approve}, 0)
	if len(r.Attempts) == 0 || len(r.Attempts[0].Checks) != 1 || r.Attempts[0].Checks[0].ExitCode != 0 {
		t.Fatalf("attempts %+v", r.Attempts)
	}
	got := strings.Split(strings.ReplaceAll(r.Attempts[0].Outputs[0], "\r\n", "\n"), "\n")
	if len(got) != 3 || got[0] != want["GOCACHE"] || got[1] != want["GOMODCACHE"] || got[2] != want["GOPATH"] {
		t.Errorf("the check's go env %q, the person's %v", got, want)
	}
	if left := homesLeft(t, tmp); len(left) != 0 {
		t.Errorf("home folders left: %q", left)
	}
}

// Covers REQ-CEN-004.
func TestCheckHomeRemovedHoweverItEnds(t *testing.T) {
	tmp := tempHere(t)
	dir := t.TempDir()
	for _, c := range []struct {
		line  string
		limit time.Duration
		exit  int
	}{
		{"git --version", time.Minute, 0},
		{failCheck, time.Minute, 1},
		// Short enough to end on its own before the test does: on Windows a killed shell's
		// child lives on, holding the directory it runs in.
		{shell("sleep 3", "ping -n 4 127.0.0.1"), 300 * time.Millisecond, -1},
	} {
		res, out := runCheck(context.Background(), dir, c.line, c.limit, false)
		if res.ExitCode != c.exit {
			t.Errorf("%s: exit %d, want %d: %s", c.line, res.ExitCode, c.exit, out)
		}
		if left := homesLeft(t, tmp); len(left) != 0 {
			t.Errorf("%s: home folders left: %q", c.line, left)
		}
	}
}

// SPEC-gumbo-check-env SCN-003. Covers REQ-CEN-005, REQ-CEN-006.
func TestDispatchChecksRealHome(t *testing.T) {
	person := t.TempDir()
	write(t, filepath.Join(person, ".npmrc"), "//registry/:_authToken=x\n")
	t.Setenv("HOME", person)
	homeVar := "HOME"
	if runtime.GOOS == "windows" {
		t.Setenv("USERPROFILE", person)
		homeVar = "USERPROFILE"
	}
	t.Setenv("GH_TOKEN", "gh-secret")
	t.Setenv("ANTHROPIC_API_KEY", "ai-secret")
	tmp := tempHere(t)
	dir := repo(t, shell("env", "set")+"\n")

	r, err := Run(context.Background(), Config{Repo: dir, SpecPath: "specs/a.md", RealHome: true,
		Author: &fake{id: "a", do: writes("pass.txt")}, Judge: &fake{id: "b", verdict: approve}})
	if err != nil {
		t.Fatal(err)
	}
	env := envMap(strings.Split(r.Attempts[0].Outputs[0], "\n"))
	if env[homeVar] != person || env["GH_TOKEN"] != "gh-secret" {
		t.Errorf("%s = %q (want %q), GH_TOKEN = %q", homeVar, env[homeVar], person, env["GH_TOKEN"])
	}
	if _, ok := env["ANTHROPIC_API_KEY"]; ok {
		t.Error("the check saw an AI API key")
	}
	if left := homesLeft(t, tmp); len(left) != 0 {
		t.Errorf("home folders made with --real-home: %q", left)
	}
	if rec := authorRecord(t, r); rec.Checks == nil || rec.Checks.Home != HomeOwn {
		t.Errorf("record checks: %+v", rec.Checks)
	}
}
