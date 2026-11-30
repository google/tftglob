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

package args

import (
	"reflect"
	"testing"
)

func TestParseEmptyShowsHelp(t *testing.T) {
	opts, err := Parse(nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !opts.ShowHelp {
		t.Fatalf("expected ShowHelp=true for empty args")
	}
}

func TestParseWrapperAndTerraformFlags(t *testing.T) {
	argv := []string{
		"--dry-run",
		"--bin=tofu",
		"--no-config-scan",
		"-chdir=envs/prod",
		"plan",
		"-var-file=prod.tfvars",
		"-target=aws*.staging*",
		"--target", "**.db*",
		"-out", "tfplan",
	}

	opts, err := Parse(argv)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !opts.DryRun || opts.Bin != "tofu" || !opts.NoConfigScan || opts.NoStateScan {
		t.Fatalf("unexpected wrapper opts: %+v", opts)
	}
	if opts.Chdir != "envs/prod" {
		t.Fatalf("expected chdir=envs/prod, got %q", opts.Chdir)
	}
	if !opts.HasTargets() {
		t.Fatalf("expected HasTargets=true")
	}

	wantTokens := []Token{
		{Kind: TokenArg, Value: "-chdir=envs/prod"},
		{Kind: TokenArg, Value: "plan"},
		{Kind: TokenArg, Value: "-var-file=prod.tfvars"},
		{Kind: TokenTarget, Value: "aws*.staging*", FlagPrefix: "-target"},
		{Kind: TokenTarget, Value: "**.db*", FlagPrefix: "--target"},
		{Kind: TokenArg, Value: "-out"},
		{Kind: TokenArg, Value: "tfplan"},
	}
	if !reflect.DeepEqual(opts.Tokens, wantTokens) {
		t.Fatalf("tokens mismatch:\ngot:  %#v\nwant: %#v", opts.Tokens, wantTokens)
	}
}

func TestParseHelpAfterSubcommandPassesThrough(t *testing.T) {
	opts, err := Parse([]string{"plan", "--help"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if opts.ShowHelp {
		t.Fatalf("expected ShowHelp=false when --help follows subcommand")
	}
	want := []Token{
		{Kind: TokenArg, Value: "plan"},
		{Kind: TokenArg, Value: "--help"},
	}
	if !reflect.DeepEqual(opts.Tokens, want) {
		t.Fatalf("tokens mismatch: got %#v, want %#v", opts.Tokens, want)
	}
}

func TestParseDoubleDashStopsFlagParsing(t *testing.T) {
	opts, err := Parse([]string{"plan", "--", "--dry-run", "-target=foo*"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if opts.DryRun || opts.HasTargets() {
		t.Fatalf("flags after -- must be passed through literally: %+v", opts)
	}
}

func TestParseErrors(t *testing.T) {
	cases := [][]string{
		{"--bin"},
		{"--bin="},
		{"plan", "-target"},
		{"plan", "-target="},
		{"plan", "--target="},
		{"-chdir"},
	}
	for _, tc := range cases {
		if _, err := Parse(tc); err == nil {
			t.Errorf("Parse(%v) expected error, got nil", tc)
		}
	}
}
