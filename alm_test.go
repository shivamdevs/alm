package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func tempStore(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "aliases.json")
	t.Setenv("ALM_FILE", p)
	t.Setenv("ALM_WRAPPED", "1")
	return p
}

func TestStoreLifecycle(t *testing.T) {
	tempStore(t)
	for _, args := range [][]string{
		{"set", "brewup", "brew update && brew upgrade"},
		{"a", "gs", "git", "status"},
		{"s", "ll=ls -la"}, // shell already removed quotes
		{"disable", "brewup"},
	} {
		if err := run(args); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	s, err := loadStore()
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Get("gs").Command; got != "git status" {
		t.Errorf("gs = %q", got)
	}
	if got := s.Get("ll").Command; got != "ls -la" {
		t.Errorf("ll = %q", got)
	}
	if s.Get("brewup").Enabled {
		t.Error("brewup should be disabled")
	}
	active := s.Filter(isEnabled)
	if len(active) != 2 || active[0].Name != "gs" {
		t.Errorf("active = %+v", active)
	}
	if err := run([]string{"e", "brewup"}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"u", "gs", "ll"}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"rm", "nope"}); err == nil {
		t.Error("expected error removing missing alias")
	}
	s, _ = loadStore()
	if len(s.Aliases) != 1 || !s.Aliases[0].Enabled {
		t.Errorf("after rm: %+v", s.Aliases)
	}
	if err := run([]string{"mv", "brewup", "bu"}); err != nil {
		t.Fatal(err)
	}
	s, _ = loadStore()
	if s.Get("bu") == nil || s.Get("brewup") != nil {
		t.Error("rename failed")
	}
}

func TestValidateName(t *testing.T) {
	for _, ok := range []string{"ll", "g.s", "k8s", "docker-up", "_x", "a+b"} {
		if err := validateName(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "-x", "a b", "a=b", "a;b", "a'b", "$(x)", "alm", "a/b", "a:b"} {
		if validateName(bad) == nil {
			t.Errorf("%q should be invalid", bad)
		}
	}
}

func TestRenderRoundTripsThroughShell(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("posix shells covered by scripts/test-integration.sh")
	}
	cmds := map[string]string{
		"q1": `echo 'single' "double" $HOME \back`,
		"q2": "printf '%s\\n' it's",
		"nl": "echo one\necho two",
	}
	var aliases []Alias
	for n, c := range cmds {
		aliases = append(aliases, Alias{Name: n, Command: c, Enabled: true})
	}
	for _, sh := range []string{"zsh", "bash"} {
		if _, err := exec.LookPath(sh); err != nil {
			continue
		}
		script := renderAliases(sh, aliases)
		for n, c := range cmds {
			var out []byte
			var err error
			if sh == "bash" {
				// bash 3.2 (macOS) has no BASH_ALIASES; `type` prints the raw value.
				out, err = exec.Command(sh, "-c", "shopt -s expand_aliases\n"+script+"\ntype "+n).CombinedOutput()
				out = []byte(strings.TrimSuffix(strings.TrimPrefix(string(out), n+" is aliased to `"), "'\n"))
			} else {
				out, err = exec.Command(sh, "-c", script+"\nprintf '%s' \"${aliases["+n+"]}\"").CombinedOutput()
			}
			if err != nil {
				t.Fatalf("%s: %v\n%s", sh, err, out)
			}
			if string(out) != c {
				t.Errorf("%s %s: got %q want %q", sh, n, out, c)
			}
		}
	}
}

func TestInitScriptsParse(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("posix shells covered by scripts/test-integration.sh")
	}
	for _, sh := range []string{"zsh", "bash"} {
		if _, err := exec.LookPath(sh); err != nil {
			continue
		}
		f := filepath.Join(t.TempDir(), "init."+sh)
		if err := os.WriteFile(f, []byte(initScript(sh)), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(sh, "-n", f).CombinedOutput(); err != nil {
			t.Errorf("%s -n: %v\n%s", sh, err, out)
		}
		if strings.Contains(initScript(sh), "@") && strings.Contains(initScript(sh), "@set@") {
			t.Errorf("%s: unexpanded placeholder", sh)
		}
	}
	if strings.Contains(initScript("fish"), "@mutating@") {
		t.Error("fish: unexpanded placeholder")
	}
}

func TestParseAliasDefs(t *testing.T) {
	in := `ll='ls -la'
alias gs='git status'
alias -- brewup='brew update && brew upgrade'
q='echo '\''hi'\'''
dq="echo \"x\" # not a comment"
alias fishy 'git log --oneline'
nope
alias bad`
	got, skipped := parseAliasDefs(strings.NewReader(in))
	want := map[string]string{
		"ll": "ls -la", "gs": "git status", "brewup": "brew update && brew upgrade",
		"q": "echo 'hi'", "dq": `echo "x" # not a comment`, "fishy": "git log --oneline",
	}
	if len(got) != len(want) {
		t.Fatalf("got %d aliases: %+v (skipped %v)", len(got), got, skipped)
	}
	for _, p := range got {
		if want[p.Name] != p.Command {
			t.Errorf("%s: got %q want %q", p.Name, p.Command, want[p.Name])
		}
	}
	if len(skipped) != 2 {
		t.Errorf("skipped = %v", skipped)
	}
}

func TestPowerShellRender(t *testing.T) {
	out := renderAliases("powershell", []Alias{{Name: "gs", Command: "git status 'x'", Enabled: true}})
	if !strings.Contains(out, "__alm_define 'gs' 'git status ''x'' @args'") {
		t.Errorf("unexpected powershell export:\n%s", out)
	}
	if strings.Contains(initScript("powershell"), "@file@") || strings.Contains(initScript("powershell"), "@set@") {
		t.Error("powershell: unexpanded placeholder")
	}
}
