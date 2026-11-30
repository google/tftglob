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

// Command tftglob wraps Terraform or OpenTofu to expand wildcard globs in
// -target flags against live state and local *.tf declarations.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"

	"github.com/google/tftglob/internal/args"
	"github.com/google/tftglob/internal/discover"
	"github.com/google/tftglob/internal/glob"
)

const version = "0.1.0"

const usageText = `tftglob (Terraform Target Glob) wraps terraform/tofu to expand wildcard -target flags.

Usage:
  tftglob [tftglob flags] <terraform subcommand> [terraform flags...]

Wrapper flags:
  --dry-run          Print matched targets and the expanded command without executing
  --bin=<path>       Underlying binary to invoke (default: TFTGLOB_BIN or "terraform")
  --no-config-scan   Skip scanning local *.tf files (match state only)
  --no-state-scan    Skip running "<bin> state list" (match local *.tf files only)
  --version          Print tftglob version and exit
  --help, -h         Print this help message and exit

Examples:
  tftglob plan -target='aws*.staging*' -var-file=prod.tfvars
  tftglob apply -target='**.staging*'
  tftglob --dry-run --bin=tofu plan -target='module.network.**'
`

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Getenv, os.Stdin, os.Stdout, os.Stderr))
}

func run(
	ctx context.Context,
	argv []string,
	getenv func(string) string,
	stdin io.Reader,
	stdout, stderr io.Writer,
) int {
	opts, err := args.Parse(argv)
	if err != nil {
		fmt.Fprintf(stderr, "tftglob: %v\n", err)
		return 1
	}

	if opts.ShowHelp {
		fmt.Fprint(stdout, usageText)
		return 0
	}
	if opts.ShowVersion {
		fmt.Fprintf(stdout, "tftglob %s\n", version)
		return 0
	}

	bin := resolveBin(opts.Bin, getenv)

	hasGlobTarget := false
	for _, tok := range opts.Tokens {
		if tok.Kind == args.TokenTarget && glob.HasGlob(tok.Value) {
			hasGlobTarget = true
			break
		}
	}

	var candidates []string
	if hasGlobTarget {
		candidates, err = discover.Collect(ctx, discover.Config{
			Bin:          bin,
			Chdir:        opts.Chdir,
			NoStateScan:  opts.NoStateScan,
			NoConfigScan: opts.NoConfigScan,
			Stderr:       stderr,
		})
		if err != nil {
			fmt.Fprintf(stderr, "tftglob: failed to discover targets: %v\n", err)
			return 1
		}
	}

	finalArgs, matchedTargets, err := buildFinalArgs(opts.Tokens, candidates)
	if err != nil {
		fmt.Fprintf(stderr, "tftglob: %v\n", err)
		return 1
	}

	if opts.DryRun {
		if len(matchedTargets) > 0 {
			fmt.Fprintln(stdout, "Matched targets:")
			for _, addr := range matchedTargets {
				fmt.Fprintf(stdout, "  %s\n", addr)
			}
		}
		fmt.Fprintf(stdout, "Command:\n  %s\n", formatCommand(bin, finalArgs))
		return 0
	}

	return execChild(ctx, bin, finalArgs, stdin, stdout, stderr)
}

func resolveBin(flagBin string, getenv func(string) string) string {
	if flagBin != "" {
		return flagBin
	}
	if envBin := strings.TrimSpace(getenv("TFTGLOB_BIN")); envBin != "" {
		return envBin
	}
	return "terraform"
}

func buildFinalArgs(tokens []args.Token, candidates []string) ([]string, []string, error) {
	finalArgs := make([]string, 0, len(tokens))
	seenTargets := make(map[string]struct{})
	var matchedTargets []string

	for _, tok := range tokens {
		if tok.Kind == args.TokenArg {
			finalArgs = append(finalArgs, tok.Value)
			continue
		}

		prefix := tok.FlagPrefix
		if prefix == "" {
			prefix = "-target"
		}

		if !glob.HasGlob(tok.Value) {
			if _, dup := seenTargets[tok.Value]; !dup {
				seenTargets[tok.Value] = struct{}{}
				matchedTargets = append(matchedTargets, tok.Value)
				finalArgs = append(finalArgs, prefix+"="+tok.Value)
			}
			continue
		}

		matches := 0
		for _, addr := range candidates {
			if glob.Match(tok.Value, addr) {
				matches++
				if _, dup := seenTargets[addr]; !dup {
					seenTargets[addr] = struct{}{}
					matchedTargets = append(matchedTargets, addr)
					finalArgs = append(finalArgs, prefix+"="+addr)
				}
			}
		}
		if matches == 0 {
			return nil, nil, fmt.Errorf("target glob %q matched 0 addresses (aborting to avoid running untargeted)", tok.Value)
		}
	}

	return finalArgs, matchedTargets, nil
}

func execChild(ctx context.Context, bin string, childArgs []string, stdin io.Reader, stdout, stderr io.Writer) int {
	cmd := exec.CommandContext(ctx, bin, childArgs...)
	cmd.Stdin = stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	if err := cmd.Start(); err != nil {
		fmt.Fprintf(stderr, "tftglob: failed to start %q: %v\n", bin, err)
		return 1
	}

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		for {
			select {
			case sig := <-sigCh:
				if cmd.Process != nil {
					_ = cmd.Process.Signal(sig)
				}
			case <-done:
				return
			}
		}
	}()

	err := cmd.Wait()
	close(done)
	signal.Stop(sigCh)

	if err == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	fmt.Fprintf(stderr, "tftglob: %v\n", err)
	return 1
}

func formatCommand(bin string, args []string) string {
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, shellQuote(bin))
	for _, a := range args {
		parts = append(parts, shellQuote(a))
	}
	return strings.Join(parts, " ")
}

func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	safe := true
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			c == '_' || c == '-' || c == '.' || c == '/' || c == ':' || c == '=' || c == '@') {
			safe = false
			break
		}
	}
	if safe {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
