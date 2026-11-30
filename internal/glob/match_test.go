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

package glob

import (
	"reflect"
	"testing"
)

func TestSplitSegments(t *testing.T) {
	got := SplitSegments(`module.net["eu.west"].aws_subnet.priv["10.0.0.0/24"]`)
	want := []string{"module", `net["eu.west"]`, "aws_subnet", `priv["10.0.0.0/24"]`}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("SplitSegments mismatch:\ngot:  %#v\nwant: %#v", got, want)
	}
}

func TestHasGlob(t *testing.T) {
	if !HasGlob("aws*.staging*") || !HasGlob("aws_subnet.az?") || !HasGlob("**.staging*") {
		t.Fatal("expected HasGlob=true for wildcard patterns")
	}
	if HasGlob(`module.net["eu.west"].aws_subnet.priv[0]`) {
		t.Fatal("expected HasGlob=false for literal address")
	}
}

func TestMatch(t *testing.T) {
	tests := []struct {
		pattern string
		addr    string
		want    bool
	}{
		// Examples from hashicorp/terraform#2182
		{"aws*.staging*", "aws_instance.staging_web", true},
		{"aws*.staging*", "aws_vpc.prod_main", false},
		{"aws*.staging*", "module.net.aws_instance.staging_web", false},
		{"*.*.staging*", "data.aws_ami.staging_ubuntu", true},
		{"*.*.staging*", "aws_instance.staging_web", false},
		{"**.staging*", "aws_instance.staging_web", true},
		{"**.staging*", "module.net.aws_subnet.staging_a", true},
		{"**.staging*", "module.a.module.b.aws_vpc.staging_1", true},
		{"**.staging*", "module.a.aws_vpc.prod_1", false},

		// Nested modules and trailing **
		{"module.network.**", "module.network.aws_vpc.main", true},
		{"module.network.**", "module.network.module.sub.aws_subnet.a", true},
		{"module.network.**", "module.compute.aws_instance.web", false},
		{"module.network.**", "module.network", true},

		// Single-character ?
		{"aws_subnet.az?", "aws_subnet.az1", true},
		{"aws_subnet.az?", "aws_subnet.az12", false},

		// Indexed resources and map keys containing dots
		{"aws_instance.web*", "aws_instance.web[0]", true},
		{"aws_instance.web*", `aws_instance.web["eu.west"]`, true},
		{"aws_*.web", "aws_instance.web[0]", true},
		{`aws_instance.web["eu.*"]`, `aws_instance.web["eu.west"]`, true},
		{`aws_instance.web["us.*"]`, `aws_instance.web["eu.west"]`, false},
		{`module.net["eu.west"].aws_subnet.*`, `module.net["eu.west"].aws_subnet.priv`, true},
		{`module.net*.aws_subnet.*`, `module.net["eu.west"].aws_subnet.priv`, true},
	}

	for _, tc := range tests {
		got := Match(tc.pattern, tc.addr)
		if got != tc.want {
			t.Errorf("Match(%q, %q) = %v, want %v", tc.pattern, tc.addr, got, tc.want)
		}
	}
}
