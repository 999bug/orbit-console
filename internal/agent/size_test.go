package agent

import (
	"math"
	"testing"
	"time"
)

func TestParseSize(t *testing.T) {
	tests := []struct {
		input string
		want  int64
	}{
		{input: "", want: 0},
		{input: "0", want: 0},
		{input: "42", want: 42},
		{input: "42B", want: 42},
		{input: "1KB", want: 1 << 10},
		{input: "1.5 KB", want: 1536},
		{input: "0.5MB", want: 1 << 19},
		{input: "2 mb", want: 2 << 20},
		{input: "1GB", want: 1 << 30},
		{input: " 3 b ", want: 3},
		{input: "9223372036854775807B", want: math.MaxInt64},
	}
	for _, test := range tests {
		t.Run(test.input, func(t *testing.T) {
			got, err := ParseSize(test.input)
			if err != nil {
				t.Fatal(err)
			}
			if got != test.want {
				t.Fatalf("ParseSize(%q) = %d, want %d", test.input, got, test.want)
			}
		})
	}

	for _, input := range []string{"-1", "1TB", "abc", "0.1B", "1.2.3MB", "NaN", "9223372036854775808B"} {
		t.Run("invalid_"+input, func(t *testing.T) {
			if _, err := ParseSize(input); err == nil {
				t.Fatalf("ParseSize(%q) should fail", input)
			}
		})
	}
}

func TestParseOlderThan(t *testing.T) {
	now := time.Date(2026, time.November, 26, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		input string
		want  time.Time
	}{
		{input: "", want: time.Time{}},
		{input: "7d", want: now.Add(-7 * 24 * time.Hour)},
		{input: "2w", want: now.Add(-14 * 24 * time.Hour)},
		{input: "90m", want: now.Add(-90 * time.Minute)},
		{input: "2026-11-20T00:00:00Z", want: time.Date(2026, time.November, 20, 0, 0, 0, 0, time.UTC)},
	}
	for _, test := range tests {
		got, err := parseOlderThan(test.input, now)
		if err != nil {
			t.Fatalf("parseOlderThan(%q): %v", test.input, err)
		}
		if !got.Equal(test.want) {
			t.Fatalf("parseOlderThan(%q) = %v, want %v", test.input, got, test.want)
		}
	}
	for _, input := range []string{"0d", "-1h", "forever", "1x"} {
		if _, err := parseOlderThan(input, now); err == nil {
			t.Fatalf("parseOlderThan(%q) should fail", input)
		}
	}
}

func TestMultiplySize(t *testing.T) {
	if got, err := multiplySize(3, 4); err != nil || got != 12 {
		t.Fatalf("multiplySize(3, 4) = %d, %v", got, err)
	}
	if _, err := multiplySize(math.MaxInt64, 2); err == nil {
		t.Fatal("expected overflow to fail")
	}
	if _, err := multiplySize(-1, 2); err == nil {
		t.Fatal("expected negative size to fail")
	}
}
