package agent

import (
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var sizePattern = regexp.MustCompile(`(?i)^([0-9]+(?:\.[0-9]+)?)\s*(B|KB|MB|GB)?$`)

// ParseSize accepts byte counts with optional B/KB/MB/GB suffixes. Units use
// powers of 1024, and fractional values are accepted when they resolve to a
// whole number of bytes.
func ParseSize(value string) (int64, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, nil
	}
	matches := sizePattern.FindStringSubmatch(value)
	if matches == nil {
		return 0, fmt.Errorf("invalid size %q", value)
	}
	amount, ok := new(big.Rat).SetString(matches[1])
	if !ok {
		return 0, fmt.Errorf("invalid size %q", value)
	}
	multiplier := int64(1)
	switch strings.ToUpper(matches[2]) {
	case "", "B":
		multiplier = 1
	case "KB":
		multiplier = 1 << 10
	case "MB":
		multiplier = 1 << 20
	case "GB":
		multiplier = 1 << 30
	}
	amount.Mul(amount, new(big.Rat).SetInt64(multiplier))
	if !amount.IsInt() || !amount.Num().IsInt64() {
		return 0, fmt.Errorf("size %q is not a representable whole byte count", value)
	}
	return amount.Num().Int64(), nil
}

func parseOlderThan(value string, now time.Time) (time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, nil
	}
	if timestamp, err := time.Parse(time.RFC3339, value); err == nil {
		return timestamp, nil
	}
	lower := strings.ToLower(value)
	if strings.HasSuffix(lower, "d") || strings.HasSuffix(lower, "w") {
		multiplier := int64(24)
		if strings.HasSuffix(lower, "w") {
			multiplier = 24 * 7
		}
		number := strings.TrimSpace(lower[:len(lower)-1])
		days, err := strconv.ParseInt(number, 10, 64)
		if err != nil || days <= 0 || days > 36500 {
			return time.Time{}, fmt.Errorf("invalid older_than duration %q", value)
		}
		return now.Add(-time.Duration(days*multiplier) * time.Hour), nil
	}
	duration, err := time.ParseDuration(value)
	if err != nil || duration <= 0 {
		return time.Time{}, fmt.Errorf("invalid older_than duration %q", value)
	}
	return now.Add(-duration), nil
}
