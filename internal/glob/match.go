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

// Package glob implements Terraform-address-aware wildcard matching supporting
// *, ?, and ** across dot-separated segments while preserving bracketed keys.
package glob

import "strings"

// HasGlob reports whether pattern contains wildcard characters (* or ?).
func HasGlob(pattern string) bool {
	return strings.ContainsAny(pattern, "*?")
}

// SplitSegments splits a Terraform address or pattern on '.' outside of
// bracketed index expressions ([...]) and quoted strings.
func SplitSegments(s string) []string {
	if s == "" {
		return nil
	}
	var segs []string
	var cur strings.Builder
	bracketDepth := 0
	inQuote := false
	escaped := false

	for i := 0; i < len(s); i++ {
		ch := s[i]
		if escaped {
			cur.WriteByte(ch)
			escaped = false
			continue
		}
		if inQuote {
			cur.WriteByte(ch)
			if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inQuote = false
			}
			continue
		}
		switch ch {
		case '"':
			inQuote = true
			cur.WriteByte(ch)
		case '[':
			bracketDepth++
			cur.WriteByte(ch)
		case ']':
			if bracketDepth > 0 {
				bracketDepth--
			}
			cur.WriteByte(ch)
		case '.':
			if bracketDepth == 0 {
				segs = append(segs, cur.String())
				cur.Reset()
			} else {
				cur.WriteByte(ch)
			}
		default:
			cur.WriteByte(ch)
		}
	}
	segs = append(segs, cur.String())
	return segs
}

// Match reports whether Terraform address addr matches glob pattern.
//
// Supported wildcards:
//   - '*': matches zero or more characters within a single segment.
//   - '?': matches any single character within a single segment.
//   - '**': matches zero or more full dot-separated segments.
//
// If a pattern segment contains no '[', it also matches the base name of an
// indexed address segment (for example, "web*" matches "web[0]" and `web["eu"]`).
func Match(pattern, addr string) bool {
	patSegs := SplitSegments(pattern)
	addrSegs := SplitSegments(addr)
	if len(patSegs) == 0 || len(addrSegs) == 0 {
		return false
	}
	return matchSegments(patSegs, addrSegs)
}

func matchSegments(pat, addr []string) bool {
	m, n := len(pat), len(addr)
	// dp[i][j] reports whether pat[i:] matches addr[j:].
	dp := make([][]bool, m+1)
	for i := range dp {
		dp[i] = make([]bool, n+1)
	}
	dp[m][n] = true

	// Trailing "**" segments can match empty suffix.
	for i := m - 1; i >= 0; i-- {
		if pat[i] == "**" {
			dp[i][n] = dp[i+1][n]
		}
	}

	for i := m - 1; i >= 0; i-- {
		for j := n - 1; j >= 0; j-- {
			if pat[i] == "**" {
				// "**" matches 0 segments (dp[i+1][j]) or 1+ segments (dp[i][j+1]).
				dp[i][j] = dp[i+1][j] || dp[i][j+1]
			} else if matchSegment(pat[i], addr[j]) {
				dp[i][j] = dp[i+1][j+1]
			}
		}
	}
	return dp[0][0]
}

func matchSegment(pat, seg string) bool {
	if wildcardMatch(pat, seg) {
		return true
	}
	// If pattern does not specify an index, also match against the unindexed
	// base name so patterns like aws_instance.web* match aws_instance.web[0].
	if !strings.ContainsRune(pat, '[') {
		if idx := strings.IndexRune(seg, '['); idx > 0 {
			return wildcardMatch(pat, seg[:idx])
		}
	}
	return false
}

// wildcardMatch matches s against pat where '*' matches any rune sequence and
// '?' matches any single rune.
func wildcardMatch(pat, s string) bool {
	pr := []rune(pat)
	sr := []rune(s)
	pi, si := 0, 0
	starIdx, matchIdx := -1, 0

	for si < len(sr) {
		if pi < len(pr) && (pr[pi] == '?' || pr[pi] == sr[si]) {
			pi++
			si++
		} else if pi < len(pr) && pr[pi] == '*' {
			starIdx = pi
			matchIdx = si
			pi++
		} else if starIdx != -1 {
			pi = starIdx + 1
			matchIdx++
			si = matchIdx
		} else {
			return false
		}
	}

	for pi < len(pr) && pr[pi] == '*' {
		pi++
	}
	return pi == len(pr)
}
