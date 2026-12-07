package main

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func words(cs []candidate) []string {
	out := []string{}
	for _, c := range cs {
		out = append(out, c.Word)
	}
	return out
}

func TestDirectives(t *testing.T) {
	src := `#!/bin/sh
# alm:complete: start[Start the server] stop "two words" --verbose @files
# alm:complete start: fast slow --port
# alm:complete --port: 3000 8080
# alm:complete logs *: @dirs
# alm:complete --region: @cmd printf 'us\teast\neu\n'
`
	s := specFor(src)
	if s.Inferred || len(s.Rules) != 5 {
		t.Fatalf("rules = %+v", s.Rules)
	}
	if s.Rules[0].Cands[0] != (candidate{"start", "Start the server"}) || s.Rules[0].Cands[2].Word != "two words" || !s.Rules[0].Files {
		t.Errorf("root rule = %+v", s.Rules[0])
	}
	cases := []struct {
		prior []string
		cur   string
		want  []string
		files bool
		dirs  bool
	}{
		{nil, "", []string{"start", "stop", "two words"}, true, false},
		{nil, "-", []string{"--verbose"}, false, false},
		{[]string{"start"}, "", []string{"fast", "slow"}, false, false},
		{[]string{"start"}, "--", []string{"--port", "--verbose"}, false, false},
		{[]string{"start", "--port"}, "", []string{"3000", "8080"}, false, false},
		{[]string{"--verbose", "start"}, "", []string{"fast", "slow"}, false, false},
		{[]string{"logs", "x"}, "", []string{}, false, true},
		{[]string{"other"}, "", []string{}, true, false},
	}
	for _, c := range cases {
		got := s.complete(c.prior, c.cur, nil)
		if !reflect.DeepEqual(words(got.Cands), c.want) || got.Files != c.files || got.Dirs != c.dirs {
			t.Errorf("complete(%q, %q) = %v files=%v dirs=%v; want %v files=%v dirs=%v",
				c.prior, c.cur, words(got.Cands), got.Files, got.Dirs, c.want, c.files, c.dirs)
		}
	}
	if runtime.GOOS != "windows" {
		got := s.complete([]string{"--region"}, "", nil)
		if len(got.Cands) != 2 || got.Cands[0] != (candidate{"us", "east"}) || got.Cands[1].Word != "eu" {
			t.Errorf("@cmd = %+v", got.Cands)
		}
	}
}

func TestInferSpec(t *testing.T) {
	src := `#!/usr/bin/env bash
while getopts "hvo:" opt; do :; done
while [[ $# -gt 0 ]]; do
  case "$1" in
    -q|--quiet) Q=1; shift ;;   # less output
    *) break ;;
  esac
done
case "${1:-}" in
  deploy)  # Ship it
    shift
    case "$1" in
      staging|prod) echo "$1" ;;
    esac
    echo "done)"
    ;;
  status) echo ok ;;
  "logs") tail ;;
  *) usage ;;
esac
`
	s := specFor(src)
	if !s.Inferred {
		t.Fatal("expected inferred spec")
	}
	root := s.complete(nil, "", nil)
	if got := words(root.Cands); !reflect.DeepEqual(got, []string{"deploy", "status", "logs"}) {
		t.Errorf("root words = %v", got)
	}
	if root.Cands[0].Desc != "Ship it" {
		t.Errorf("desc = %q", root.Cands[0].Desc)
	}
	if got := words(s.complete(nil, "-", nil).Cands); !reflect.DeepEqual(got, []string{"-h", "-v", "-o", "-q", "--quiet"}) {
		t.Errorf("flags = %v", got)
	}
	if got := words(s.complete([]string{"deploy"}, "", nil).Cands); !reflect.DeepEqual(got, []string{"staging", "prod"}) {
		t.Errorf("deploy = %v", got)
	}
	if got := s.complete([]string{"status"}, "", nil); len(got.Cands) != 0 || !got.Files {
		t.Errorf("status → %+v", got)
	}
	if empty := specFor("#!/bin/sh\necho hi\n"); len(empty.Rules) != 0 || !empty.complete(nil, "", nil).Files {
		t.Error("plain script should fall back to files")
	}
}

func TestScriptCwd(t *testing.T) {
	if got := scriptCwd("#!/bin/sh\n# alm:cwd: home\necho\n"); got != "home" {
		t.Errorf("cwd = %q", got)
	}
	if got := scriptCwd("#!/bin/sh\necho\n"); got != "caller" {
		t.Errorf("default cwd = %q", got)
	}
}

func TestShebang(t *testing.T) {
	cases := map[string][]string{
		"#!/bin/bash\n":               {"/bin/bash"},
		"#!/usr/bin/env -S bash -e\n": {"/usr/bin/env", "-S", "bash", "-e"},
		"#! python3 -u":               {"python3", "-u"},
		"echo hi":                     nil,
	}
	if runtime.GOOS == "windows" {
		cases = map[string][]string{
			"#!/bin/bash\n":               {"bash"},
			"#!/usr/bin/env -S bash -e\n": {"bash", "-e"},
		}
	}
	for in, want := range cases {
		if got := shebang(in); !reflect.DeepEqual(got, want) {
			t.Errorf("shebang(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestScriptLifecycle(t *testing.T) {
	tempStore(t)
	dir, _ := scriptsDir()
	src := filepath.Join(t.TempDir(), "deploy.sh")
	os.WriteFile(src, []byte("#!/bin/sh\necho deployed \"$@\"\n"), 0o644)

	if err := run([]string{"script", src}); err != nil {
		t.Fatal(err)
	}
	s, _ := loadStore()
	a := s.Get("deploy")
	if a == nil || a.Script == nil || a.Script.Linked || a.Script.Path != "deploy.sh" {
		t.Fatalf("alias = %+v", a)
	}
	if a.shellCommand() != "alm run deploy" {
		t.Errorf("shellCommand = %q", a.shellCommand())
	}
	copyPath := filepath.Join(dir, "deploy.sh")
	if _, err := os.Stat(copyPath); err != nil {
		t.Fatal("script was not copied")
	}
	if runtime.GOOS != "windows" {
		argv, err := scriptArgv(*a, []string{"prod"})
		if err != nil || argv[0] != "/bin/sh" || argv[len(argv)-2] != copyPath || argv[len(argv)-1] != "prod" {
			t.Errorf("argv = %q, %v", argv, err)
		}
	}

	if err := run([]string{"mv", "deploy", "ship"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "ship.sh")); err != nil {
		t.Error("rename did not move the script")
	}
	// Turning it into a plain alias drops the private copy.
	if err := run([]string{"set", "ship", "echo", "plain"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "ship.sh")); !os.IsNotExist(err) {
		t.Error("copy should be removed after set")
	}

	// Linked scripts point at the original and are never deleted.
	if err := run([]string{"script", "--link", "--shell", "sh", "lnk", src}); err != nil {
		t.Fatal(err)
	}
	s, _ = loadStore()
	if l := s.Get("lnk"); !l.Script.Linked || l.scriptFile() != src || l.Script.Shell != "sh" {
		t.Errorf("linked = %+v", l.Script)
	}
	if err := run([]string{"rm", "lnk"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(src); err != nil {
		t.Error("rm must not delete a linked script")
	}

	out := renderAliases("bash", []Alias{{Name: "a", Command: "x", Enabled: true}, {Name: "b", Script: &Script{Path: "b.sh"}, Enabled: true}})
	for _, want := range []string{"alias -- b='alm run b'", "_alm_script_names=('b')", "complete -F _alm_script_alias -- 'b'"} {
		if !strings.Contains(out, want) {
			t.Errorf("bash export missing %q:\n%s", want, out)
		}
	}
	fish := renderAliases("fish", []Alias{{Name: "b", Script: &Script{Path: "b.sh"}, Enabled: true}})
	if !strings.Contains(fish, "function 'b'; alm run 'b' $argv; end") || !strings.Contains(fish, "complete -c 'b' -f -a '(__alm_script_complete)'") {
		t.Errorf("fish export:\n%s", fish)
	}
}
