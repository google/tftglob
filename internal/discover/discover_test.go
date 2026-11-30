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

package discover

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestFromConfigParsesBlocksAndSkipsCommentsAndHeredocs(t *testing.T) {
	dir := t.TempDir()
	tf := `
# resource "aws_instance" "commented_hash" {}
// resource "aws_instance" "commented_slash" {}
/*
resource "aws_instance" "commented_block" {}
*/

resource "aws_vpc" "staging_main" {
  cidr_block = "10.0.0.0/16"
  tags = {
    note = <<-EOF
      resource "aws_instance" "inside_heredoc" {}
    EOF
  }
}

data "aws_ami" "staging_ubuntu" {
  most_recent = true
}

module "network" {
  source = "./modules/network"
}
`
	if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(tf), 0o600); err != nil {
		t.Fatal(err)
	}
	// Non-.tf file should be ignored.
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte(`resource "aws_s3_bucket" "ignored" {}`), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := FromConfig(dir)
	if err != nil {
		t.Fatalf("FromConfig error: %v", err)
	}
	want := []string{
		"aws_vpc.staging_main",
		"data.aws_ami.staging_ubuntu",
		"module.network",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("FromConfig mismatch:\ngot:  %#v\nwant: %#v", got, want)
	}
}

func TestCollectMergesAndDeduplicates(t *testing.T) {
	dir := t.TempDir()
	tf := `
resource "aws_vpc" "staging_main" {}
resource "aws_subnet" "staging_new" {}
`
	if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(tf), 0o600); err != nil {
		t.Fatal(err)
	}

	runner := func(ctx context.Context, bin, chdir string) ([]byte, error) {
		return []byte("aws_vpc.staging_main\nmodule.net.aws_subnet.staging_a\n"), nil
	}

	got, err := Collect(context.Background(), Config{
		Bin:         "terraform",
		Chdir:       dir,
		StateRunner: runner,
	})
	if err != nil {
		t.Fatalf("Collect error: %v", err)
	}
	want := []string{
		"aws_subnet.staging_new",
		"aws_vpc.staging_main",
		"module.net.aws_subnet.staging_a",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Collect mismatch:\ngot:  %#v\nwant: %#v", got, want)
	}
}

func TestCollectFallsBackToConfigWhenStateFails(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(`resource "aws_vpc" "staging_main" {}`), 0o600); err != nil {
		t.Fatal(err)
	}

	var stderr bytes.Buffer
	runner := func(ctx context.Context, bin, chdir string) ([]byte, error) {
		return nil, errors.New("no state file was found")
	}

	got, err := Collect(context.Background(), Config{
		Bin:         "terraform",
		Chdir:       dir,
		StateRunner: runner,
		Stderr:      &stderr,
	})
	if err != nil {
		t.Fatalf("expected fallback to config, got error: %v", err)
	}
	if !reflect.DeepEqual(got, []string{"aws_vpc.staging_main"}) {
		t.Fatalf("unexpected addresses: %#v", got)
	}
	if !strings.Contains(stderr.String(), "falling back") {
		t.Fatalf("expected fallback warning on stderr, got %q", stderr.String())
	}
}
