package domain

import (
	"errors"
	"strconv"
	"strings"
)

var (
	errNotInteger = errors.New("must be an integer")
	errOutOfRange = errors.New("out of range")
	errExponent   = errors.New("decimal exponent beyond ±1000000 (less fraction digits)")
)

// maxDecimalExponent is the largest decimal exponent, less the number of
// fraction digits, that the JSON Schema validator's number reader
// (math/big.Rat.SetString) accepts for a non-zero number. Beyond it the
// validator fails to read the number and rejects it, so ParseEvent does too.
const maxDecimalExponent = 1_000_000

// parseInteger reads a JSON number that JSON Schema counts as an integer:
// any number with no fractional part, so 2, 2.0 and 2e0 are all 2. It works
// on the decimal digits rather than with floating point or big.Rat, so a
// number such as 1e-999999 costs no more than its text. It rejects what
// big.Rat.SetString cannot read: an exponent outside int64, or for a
// non-zero number one beyond maxDecimalExponent. Integers outside int64
// return errOutOfRange; every caller's range is narrower.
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
	// value = digits × 10^exp5, as big.Rat computes it.
	exp5 := exp - int64(len(frac))
	if exp5 > exp || exp5 < -maxDecimalExponent || exp5 > maxDecimalExponent {
		return 0, errExponent // exp5 > exp: the subtraction overflowed
	}
	// value = trimmed × 10^shift, and trimmed ends in a non-zero digit.
	shift := exp5 + int64(len(digits)-len(trimmed))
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
// exponent. An exponent outside int64 is rejected whatever the mantissa, as
// big.Rat.SetString rejects it.
func splitExponent(s string) (string, int64, error) {
	i := strings.IndexAny(s, "eE")
	if i < 0 {
		return s, 0, nil
	}
	exp, err := strconv.ParseInt(s[i+1:], 10, 64)
	if err != nil {
		return "", 0, errExponent
	}
	return s[:i], exp, nil
}
