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

// Package discover collects candidate Terraform addresses from both live state
// (<bin> state list) and local *.tf configuration files.
package discover

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// StateRunner executes "<bin> [-chdir=...] state list" and returns its stdout.
type StateRunner func(ctx context.Context, bin, chdir string) ([]byte, error)

// DefaultStateRunner runs the underlying Terraform/OpenTofu binary to list state.
func DefaultStateRunner(ctx context.Context, bin, chdir string) ([]byte, error) {
	var cmdArgs []string
	if chdir != "" {
		cmdArgs = append(cmdArgs, "-chdir="+chdir)
	}
	cmdArgs = append(cmdArgs, "state", "list")

	cmd := exec.CommandContext(ctx, bin, cmdArgs...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return nil, fmt.Errorf("%s state list failed: %w (%s)", bin, err, msg)
		}
		return nil, fmt.Errorf("%s state list failed: %w", bin, err)
	}
	return stdout.Bytes(), nil
}

// Config controls how Collect discovers addresses.
type Config struct {
	Bin          string
	Chdir        string
	NoStateScan  bool
	NoConfigScan bool
	StateRunner  StateRunner
	Stderr       io.Writer
}

// Collect merges candidate addresses from state and local *.tf files, returning
// a sorted, deduplicated slice.
func Collect(ctx context.Context, cfg Config) ([]string, error) {
	if cfg.NoStateScan && cfg.NoConfigScan {
		return nil, fmt.Errorf("cannot disable both state scan and config scan")
	}

	runner := cfg.StateRunner
	if runner == nil {
		runner = DefaultStateRunner
	}

	dir := cfg.Chdir
	if dir == "" {
		dir = "."
	}

	seen := make(map[string]struct{})
	addAll := func(items []string) {
		for _, item := range items {
			if item != "" {
				seen[item] = struct{}{}
			}
		}
	}

	var stateErr, configErr error

	if !cfg.NoStateScan {
		addrs, err := FromState(ctx, cfg.Bin, cfg.Chdir, runner)
		if err != nil {
			stateErr = err
			if !cfg.NoConfigScan && cfg.Stderr != nil {
				fmt.Fprintf(cfg.Stderr, "tftglob: warning: %v; falling back to local *.tf scan\n", err)
			}
		} else {
			addAll(addrs)
		}
	}

	if !cfg.NoConfigScan {
		addrs, err := FromConfig(dir)
		if err != nil {
			configErr = err
		} else {
			addAll(addrs)
		}
	}

	if cfg.NoConfigScan && stateErr != nil {
		return nil, stateErr
	}
	if cfg.NoStateScan && configErr != nil {
		return nil, configErr
	}
	if stateErr != nil && configErr != nil {
		return nil, fmt.Errorf("state and config discovery both failed: state=%v; config=%v", stateErr, configErr)
	}

	out := make([]string, 0, len(seen))
	for addr := range seen {
		out = append(out, addr)
	}
	sort.Strings(out)
	return out, nil
}

// FromState parses resource addresses from "<bin> state list".
func FromState(ctx context.Context, bin, chdir string, runner StateRunner) ([]string, error) {
	raw, err := runner(ctx, bin, chdir)
	if err != nil {
		return nil, err
	}
	var out []string
	sc := bufio.NewScanner(bytes.NewReader(raw))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line != "" {
			out = append(out, line)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// FromConfig scans top-level *.tf files in dir for resource, data, and module
// block declarations.
func FromConfig(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("reading directory %q: %w", dir, err)
	}

	seen := make(map[string]struct{})
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".tf") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, fmt.Errorf("reading %q: %w", entry.Name(), err)
		}
		for _, addr := range parseHCLAddresses(string(data)) {
			seen[addr] = struct{}{}
		}
	}

	out := make([]string, 0, len(seen))
	for addr := range seen {
		out = append(out, addr)
	}
	sort.Strings(out)
	return out, nil
}

type hclTokKind int

const (
	tokIdent hclTokKind = iota
	tokString
	tokLBrace
	tokRBrace
	tokOther
)

type hclTok struct {
	kind hclTokKind
	val  string
}

// parseHCLAddresses extracts top-level resource, data, and module addresses
// from HCL text while ignoring comments, string literals, and heredocs.
func parseHCLAddresses(src string) []string {
	toks := lexHCL(src)
	var addrs []string
	depth := 0

	for i := 0; i < len(toks); i++ {
		tk := toks[i]
		if tk.kind == tokLBrace {
			depth++
			continue
		}
		if tk.kind == tokRBrace {
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth != 0 || tk.kind != tokIdent {
			continue
		}

		switch tk.val {
		case "resource":
			if i+3 < len(toks) && toks[i+1].kind == tokString && toks[i+2].kind == tokString && toks[i+3].kind == tokLBrace {
				addrs = append(addrs, toks[i+1].val+"."+toks[i+2].val)
				i += 2
			}
		case "data":
			if i+3 < len(toks) && toks[i+1].kind == tokString && toks[i+2].kind == tokString && toks[i+3].kind == tokLBrace {
				addrs = append(addrs, "data."+toks[i+1].val+"."+toks[i+2].val)
				i += 2
			}
		case "module":
			if i+2 < len(toks) && toks[i+1].kind == tokString && toks[i+2].kind == tokLBrace {
				addrs = append(addrs, "module."+toks[i+1].val)
				i++
			}
		}
	}
	return addrs
}

func lexHCL(src string) []hclTok {
	var toks []hclTok
	n := len(src)

	for i := 0; i < n; {
		ch := src[i]

		// Whitespace.
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' {
			i++
			continue
		}

		// Line comments: # or //
		if ch == '#' || (ch == '/' && i+1 < n && src[i+1] == '/') {
			for i < n && src[i] != '\n' {
				i++
			}
			continue
		}

		// Block comments: /* ... */
		if ch == '/' && i+1 < n && src[i+1] == '*' {
			i += 2
			for i+1 < n && !(src[i] == '*' && src[i+1] == '/') {
				i++
			}
			if i+1 < n {
				i += 2
			} else {
				i = n
			}
			continue
		}

		// Heredocs: <<EOF or <<-EOF
		if ch == '<' && i+1 < n && src[i+1] == '<' {
			j := i + 2
			if j < n && src[j] == '-' {
				j++
			}
			start := j
			for j < n && isIdentPart(src[j]) {
				j++
			}
			marker := src[start:j]
			if marker != "" {
				// Advance to end of opening line.
				for j < n && src[j] != '\n' {
					j++
				}
				if j < n {
					j++
				}
				// Consume lines until marker appears on its own line.
				for j < n {
					lineStart := j
					for j < n && src[j] != '\n' {
						j++
					}
					line := strings.TrimSpace(src[lineStart:j])
					if j < n {
						j++
					}
					if line == marker {
						break
					}
				}
				i = j
				toks = append(toks, hclTok{kind: tokOther})
				continue
			}
		}

		// Quoted string literal.
		if ch == '"' {
			i++
			var sb strings.Builder
			for i < n {
				if src[i] == '\\' && i+1 < n {
					sb.WriteByte(src[i+1])
					i += 2
					continue
				}
				if src[i] == '"' {
					i++
					break
				}
				sb.WriteByte(src[i])
				i++
			}
			toks = append(toks, hclTok{kind: tokString, val: sb.String()})
			continue
		}

		if ch == '{' {
			toks = append(toks, hclTok{kind: tokLBrace, val: "{"})
			i++
			continue
		}
		if ch == '}' {
			toks = append(toks, hclTok{kind: tokRBrace, val: "}"})
			i++
			continue
		}

		if isIdentStart(ch) {
			start := i
			i++
			for i < n && isIdentPart(src[i]) {
				i++
			}
			toks = append(toks, hclTok{kind: tokIdent, val: src[start:i]})
			continue
		}

		toks = append(toks, hclTok{kind: tokOther})
		i++
	}
	return toks
}

func isIdentStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_'
}

func isIdentPart(c byte) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9') || c == '-'
}
