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

// Package args parses tftglob wrapper flags and -target flags while preserving
// all native Terraform and OpenTofu arguments in order.
package args

import (
	"fmt"
	"strings"
)

// TokenKind identifies whether a parsed CLI token is a passthrough argument
// or a -target / --target flag value.
type TokenKind int

const (
	TokenArg TokenKind = iota
	TokenTarget
)

// Token represents one element of the forwarded command line.
type Token struct {
	Kind       TokenKind
	Value      string
	FlagPrefix string // "-target" or "--target" for TokenTarget
}

// Options holds parsed wrapper settings and ordered tokens for forwarding.
type Options struct {
	Bin          string
	DryRun       bool
	NoConfigScan bool
	NoStateScan  bool
	ShowVersion  bool
	ShowHelp     bool
	Chdir        string
	Tokens       []Token
}

// HasTargets reports whether at least one -target flag was supplied.
func (o Options) HasTargets() bool {
	for _, t := range o.Tokens {
		if t.Kind == TokenTarget {
			return true
		}
	}
	return false
}

// Parse splits argv into tftglob wrapper options and ordered tokens for the
// underlying Terraform/OpenTofu binary.
func Parse(argv []string) (Options, error) {
	var opts Options
	if len(argv) == 0 {
		opts.ShowHelp = true
		return opts, nil
	}

	seenSubcommand := false
	afterDoubleDash := false

	for i := 0; i < len(argv); i++ {
		a := argv[i]

		if afterDoubleDash {
			opts.Tokens = append(opts.Tokens, Token{Kind: TokenArg, Value: a})
			continue
		}

		if a == "--" {
			afterDoubleDash = true
			opts.Tokens = append(opts.Tokens, Token{Kind: TokenArg, Value: a})
			continue
		}

		// Wrapper-only flags.
		switch {
		case a == "--dry-run":
			opts.DryRun = true
			continue
		case a == "--no-config-scan":
			opts.NoConfigScan = true
			continue
		case a == "--no-state-scan":
			opts.NoStateScan = true
			continue
		case a == "--version" && !seenSubcommand:
			opts.ShowVersion = true
			continue
		case (a == "--help" || a == "-h") && !seenSubcommand:
			opts.ShowHelp = true
			continue
		case a == "--bin":
			if i+1 >= len(argv) {
				return Options{}, fmt.Errorf("flag --bin requires a value")
			}
			i++
			opts.Bin = argv[i]
			continue
		case strings.HasPrefix(a, "--bin="):
			val := strings.TrimPrefix(a, "--bin=")
			if val == "" {
				return Options{}, fmt.Errorf("flag --bin requires a non-empty value")
			}
			opts.Bin = val
			continue
		}

		// Track -chdir for discovery while also forwarding it unchanged.
		if strings.HasPrefix(a, "-chdir=") {
			opts.Chdir = strings.TrimPrefix(a, "-chdir=")
			opts.Tokens = append(opts.Tokens, Token{Kind: TokenArg, Value: a})
			continue
		}
		if a == "-chdir" {
			if i+1 >= len(argv) {
				return Options{}, fmt.Errorf("flag -chdir requires a value")
			}
			opts.Chdir = argv[i+1]
			opts.Tokens = append(opts.Tokens,
				Token{Kind: TokenArg, Value: a},
				Token{Kind: TokenArg, Value: argv[i+1]},
			)
			i++
			continue
		}

		// Capture -target / --target flags.
		if strings.HasPrefix(a, "-target=") {
			val := strings.TrimPrefix(a, "-target=")
			if val == "" {
				return Options{}, fmt.Errorf("flag -target requires a non-empty value")
			}
			opts.Tokens = append(opts.Tokens, Token{Kind: TokenTarget, Value: val, FlagPrefix: "-target"})
			continue
		}
		if strings.HasPrefix(a, "--target=") {
			val := strings.TrimPrefix(a, "--target=")
			if val == "" {
				return Options{}, fmt.Errorf("flag --target requires a non-empty value")
			}
			opts.Tokens = append(opts.Tokens, Token{Kind: TokenTarget, Value: val, FlagPrefix: "--target"})
			continue
		}
		if a == "-target" || a == "--target" {
			if i+1 >= len(argv) {
				return Options{}, fmt.Errorf("flag %s requires a value", a)
			}
			i++
			if argv[i] == "" {
				return Options{}, fmt.Errorf("flag %s requires a non-empty value", a)
			}
			opts.Tokens = append(opts.Tokens, Token{Kind: TokenTarget, Value: argv[i], FlagPrefix: a})
			continue
		}

		if !strings.HasPrefix(a, "-") {
			seenSubcommand = true
		}
		opts.Tokens = append(opts.Tokens, Token{Kind: TokenArg, Value: a})
	}

	return opts, nil
}
