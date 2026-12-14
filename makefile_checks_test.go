// SPDX-License-Identifier: Apache-2.0

package gemara

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestMakefileQualityCheckFailures(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Makefile checks require a POSIX shell")
	}
	makeCommand, err := exec.LookPath("make")
	if err != nil {
		t.Skip("make is not installed")
	}
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name        string
		target      string
		makeVar     string
		failureEnv  string
		wantOutput  string
		coverResult string
		coverFile   bool
		wantFailure bool
	}{
		{name: "test package discovery", target: "test", failureEnv: "FAKE_GO_LIST_FAIL=1", wantOutput: "fixture list failure", wantFailure: true},
		{name: "test command", target: "test", failureEnv: "FAKE_GO_TEST_FAIL=1", wantOutput: "fixture test failure", wantFailure: true},
		{name: "testcov package discovery", target: "testcov", failureEnv: "FAKE_GO_LIST_FAIL=1", wantOutput: "fixture list failure", wantFailure: true},
		{name: "vet command", target: "vet", failureEnv: "FAKE_GO_VET_FAIL=1", wantOutput: "fixture vet failure", wantFailure: true},
		{name: "lint command", target: "lint", makeVar: "GOLANGCI_LINT=false", wantFailure: true},
		{name: "missing coverage profile", target: "coverage-check", makeVar: "COVERFILE=missing.out", wantOutput: "not found", wantFailure: true},
		{name: "coverage above threshold", target: "coverage-check", coverFile: true, coverResult: "above", wantOutput: "82.5% meets threshold"},
		{name: "coverage at threshold", target: "coverage-check", coverFile: true, coverResult: "equal", wantOutput: "71.0% meets threshold"},
		{name: "coverage below threshold", target: "coverage-check", coverFile: true, coverResult: "below", wantOutput: "70.9% is below threshold", wantFailure: true},
		{name: "malformed coverage total", target: "coverage-check", coverFile: true, coverResult: "malformed", wantOutput: "Unable to parse coverage total", wantFailure: true},
		{name: "unreadable coverage profile", target: "coverage-check", coverFile: true, coverResult: "failed", wantOutput: "Unable to read coverage profile", wantFailure: true},
		{name: "test succeeds", target: "test"},
		{name: "lint succeeds", target: "lint", makeVar: "GOLANGCI_LINT=true"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/makefilecheck\n\ngo 1.26\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			fakeGo := `#!/bin/sh
case "$1" in
  list) if [ "${FAKE_GO_LIST_FAIL:-0}" = 1 ]; then echo "fixture list failure" >&2; exit 17; fi ;;
  test) if [ "${FAKE_GO_TEST_FAIL:-0}" = 1 ]; then echo "fixture test failure" >&2; exit 19; fi ;;
  vet) if [ "${FAKE_GO_VET_FAIL:-0}" = 1 ]; then echo "fixture vet failure" >&2; exit 23; fi ;;
  tool) if [ "$2" = cover ]; then
    case "${FAKE_GO_COVER_RESULT:-}" in
      above) printf 'total:\t(statements)\t82.5%%\n' ;;
      equal) printf 'total:\t(statements)\t71.0%%\n' ;;
      below) printf 'total:\t(statements)\t70.9%%\n' ;;
      malformed) printf 'total:\t(statements)\tunknown\n' ;;
      failed) echo "fixture cover failure" >&2; exit 29 ;;
    esac
  fi ;;
esac
exit 0
`
			if err := os.WriteFile(filepath.Join(dir, "go"), []byte(fakeGo), 0o755); err != nil {
				t.Fatal(err)
			}
			if tc.coverFile {
				if err := os.WriteFile(filepath.Join(dir, "coverage.out"), []byte("mode: set\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			args := []string{"-f", filepath.Join(root, "Makefile"), "REPO_ROOT=" + dir, tc.target}
			if tc.makeVar != "" {
				args = append(args, tc.makeVar)
			}
			cmd := exec.Command(makeCommand, args...)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"))
			if tc.failureEnv != "" {
				cmd.Env = append(cmd.Env, tc.failureEnv)
			}
			if tc.coverResult != "" {
				cmd.Env = append(cmd.Env, "FAKE_GO_COVER_RESULT="+tc.coverResult)
			}
			output, err := cmd.CombinedOutput()
			if tc.wantOutput != "" && !strings.Contains(string(output), tc.wantOutput) {
				t.Fatalf("%s output = %q, want %q", tc.target, output, tc.wantOutput)
			}
			if tc.wantFailure && err == nil {
				t.Fatalf("%s succeeded after a failed check:\n%s", tc.target, output)
			}
			if !tc.wantFailure && err != nil {
				t.Fatalf("%s failed: %v\n%s", tc.target, err, output)
			}
		})
	}
}
