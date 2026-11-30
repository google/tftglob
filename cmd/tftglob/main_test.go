// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// buildFakeTerraform compiles a tiny Go helper binary that simulates
// "terraform state list" and records invocations for other subcommands.
func buildFakeTerraform(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	src := `package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

func main() {
	args := os.Args[1:]
	// Skip optional -chdir=...
	cmdArgs := args
	if len(cmdArgs) > 0 && strings.HasPrefix(cmdArgs[0], "-chdir=") {
		cmdArgs = cmdArgs[1:]
	}
	if len(cmdArgs) >= 2 && cmdArgs[0] == "state" && cmdArgs[1] == "list" {
		if os.Getenv("FAKE_TF_STATE_FAIL") != "" {
			fmt.Fprintln(os.Stderr, "Error: No state file was found!")
			os.Exit(1)
		}
		fmt.Print(os.Getenv("FAKE_TF_STATE"))
		return
	}
	fmt.Println("INVOKED:" + strings.Join(args, "|"))
	if code := os.Getenv("FAKE_TF_EXIT"); code != "" {
		n, _ := strconv.Atoi(code)
		os.Exit(n)
	}
}
`
	srcPath := filepath.Join(dir, "main.go")
	if err := os.WriteFile(srcPath, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	binPath := filepath.Join(dir, "fake-terraform")
	cmd := exec.Command("go", "build", "-o", binPath, srcPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to build fake terraform: %v\n%s", err, out)
	}
	return binPath
}

func TestEndToEndStateAndConfigMergeWithFlagPassthrough(t *testing.T) {
	fakeTF := buildFakeTerraform(t)
	workDir := t.TempDir()
	tf := `
resource "aws_vpc" "staging_main" {}
resource "aws_subnet" "staging_new" {}
resource "aws_vpc" "prod_main" {}
`
	if err := os.WriteFile(filepath.Join(workDir, "main.tf"), []byte(tf), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("FAKE_TF_STATE", "aws_vpc.staging_main\nmodule.net.aws_subnet.staging_a\naws_instance.prod_app[0]\n")

	var stdout, stderr bytes.Buffer
	code := run(
		context.Background(),
		[]string{
			"--bin=" + fakeTF,
			"-chdir=" + workDir,
			"plan",
			"-var-file=staging.tfvars",
			"-target=**.staging*",
		},
		os.Getenv,
		strings.NewReader(""),
		&stdout,
		&stderr,
	)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr=%q)", code, stderr.String())
	}

	want := "INVOKED:-chdir=" + workDir + "|plan|-var-file=staging.tfvars|-target=aws_subnet.staging_new|-target=aws_vpc.staging_main|-target=module.net.aws_subnet.staging_a\n"
	if stdout.String() != want {
		t.Fatalf("invocation mismatch:\ngot:  %q\nwant: %q", stdout.String(), want)
	}
}

func TestEndToEndDryRunDoesNotExecuteTerraform(t *testing.T) {
	fakeTF := buildFakeTerraform(t)
	workDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "main.tf"), []byte(`resource "aws_vpc" "staging_main" {}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_TF_STATE", "")

	var stdout, stderr bytes.Buffer
	code := run(
		context.Background(),
		[]string{"--dry-run", "--bin=" + fakeTF, "-chdir=" + workDir, "apply", "-target=aws*.staging*"},
		os.Getenv,
		strings.NewReader(""),
		&stdout,
		&stderr,
	)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr=%q)", code, stderr.String())
	}
	out := stdout.String()
	if strings.Contains(out, "INVOKED:") {
		t.Fatalf("dry-run must not execute terraform: %q", out)
	}
	if !strings.Contains(out, "aws_vpc.staging_main") || !strings.Contains(out, "-target=aws_vpc.staging_main") {
		t.Fatalf("unexpected dry-run output: %q", out)
	}
}

func TestEndToEndZeroMatchAbortsWithExit1(t *testing.T) {
	fakeTF := buildFakeTerraform(t)
	workDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "main.tf"), []byte(`resource "aws_vpc" "prod_main" {}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_TF_STATE", "aws_vpc.prod_main\n")

	var stdout, stderr bytes.Buffer
	code := run(
		context.Background(),
		[]string{"--bin=" + fakeTF, "-chdir=" + workDir, "apply", "-target=**.staging*"},
		os.Getenv,
		strings.NewReader(""),
		&stdout,
		&stderr,
	)
	if code != 1 {
		t.Fatalf("expected exit 1 on zero match, got %d", code)
	}
	if strings.Contains(stdout.String(), "INVOKED:") {
		t.Fatalf("zero-match abort must never invoke terraform: %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "matched 0 addresses") {
		t.Fatalf("expected zero-match message on stderr, got %q", stderr.String())
	}
}

func TestEndToEndPropagatesChildExitCode(t *testing.T) {
	fakeTF := buildFakeTerraform(t)
	workDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "main.tf"), []byte(`resource "aws_vpc" "staging_main" {}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_TF_STATE", "aws_vpc.staging_main\n")
	t.Setenv("FAKE_TF_EXIT", "2")

	var stdout, stderr bytes.Buffer
	code := run(
		context.Background(),
		[]string{"--bin=" + fakeTF, "-chdir=" + workDir, "plan", "-detailed-exitcode", "-target=aws*.staging*"},
		os.Getenv,
		strings.NewReader(""),
		&stdout,
		&stderr,
	)
	if code != 2 {
		t.Fatalf("expected propagated exit code 2, got %d (stderr=%q)", code, stderr.String())
	}
}
