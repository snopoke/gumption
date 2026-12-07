package domain

import (
	"errors"
	"strconv"
	"strings"
)

var (
	errNotInteger = errors.New("must be an integer")
	errOutOfRange = errors.New("out of range")
)

// parseInteger reads a JSON number that JSON Schema counts as an integer:
// any number with no fractional part, so 2, 2.0 and 2e0 are all 2. It works
// on the decimal digits rather than with floating point or big.Rat, so a
// number such as 1e-999999999 costs no more than its text. Integers outside
// int64 return errOutOfRange; every caller's range is narrower.
func parseInteger(s string) (int64, error) {
	if i, err := strconv.ParseInt(s, 10, 64); err == nil {
		return i, nil
	}
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	mant, exp, err := splitExponent(s)
	if err != nil {
		return 0, err
	}
	intPart, frac, _ := strings.Cut(mant, ".")
	digits := strings.TrimLeft(intPart+frac, "0")
	trimmed := strings.TrimRight(digits, "0")
	if trimmed == "" {
		return 0, nil // every digit is zero
	}
	// value = trimmed × 10^shift, and trimmed ends in a non-zero digit.
	shift := exp - int64(len(frac)) + int64(len(digits)-len(trimmed))
	if shift < 0 {
		return 0, errNotInteger
	}
	if int64(len(trimmed))+shift > 19 {
		return 0, errOutOfRange
	}
	text := trimmed + strings.Repeat("0", int(shift))
	if neg {
		text = "-" + text
	}
	i, perr := strconv.ParseInt(text, 10, 64)
	if perr != nil {
		return 0, errOutOfRange
	}
	return i, nil
}

// splitExponent splits a JSON number without its sign into mantissa and
// exponent. An exponent too large for int64 is clamped: its sign alone
// decides the result, because the mantissa has at most a few million digits.
func splitExponent(s string) (string, int64, error) {
	i := strings.IndexAny(s, "eE")
	if i < 0 {
		return s, 0, nil
	}
	mant, expText := s[:i], s[i+1:]
	exp, err := strconv.ParseInt(expText, 10, 64)
	if err != nil {
		var numErr *strconv.NumError
		if !errors.As(err, &numErr) || !errors.Is(numErr.Err, strconv.ErrRange) {
			return "", 0, errNotInteger
		}
		exp = 1 << 40
		if strings.HasPrefix(expText, "-") {
			exp = -exp
		}
	}
	return mant, exp, nil
}
