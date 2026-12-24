package sqlcheck

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/n-r-w/itestkit/v2"
)

// convertArgs maps fixture arguments to native database/sql parameter values.
func convertArgs(raw []jsontext.Value) ([]any, error) {
	args := make([]any, len(raw))
	for i, token := range raw {
		arg, err := convertArg(token)
		if err != nil {
			return nil, fmt.Errorf("SQL args[%d]: %w", i, err)
		}
		args[i] = arg
	}
	return args, nil
}

// convertArg accepts only JSON scalars; SQL drivers define their own composite conventions.
func convertArg(raw jsontext.Value) (any, error) {
	value, err := itestkit.DecodeExpectedJSON(raw)
	if err != nil {
		return nil, err
	}
	switch value := value.(type) {
	case nil, bool, string:
		return value, nil
	case itestkit.JSONNumber:
		return convertNumber(value)
	default:
		return nil, fmt.Errorf("expected a scalar SQL argument, got %T", value)
	}
}

// convertNumber uses floating point only for fractional inputs, never to round an integer ID.
func convertNumber(number itestkit.JSONNumber) (any, error) {
	text := string(number)
	integer, exact, err := exactInteger(text)
	if err != nil {
		return nil, fmt.Errorf("number %q does not fit int64: %w", text, err)
	}
	if exact {
		return integer, nil
	}
	v, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return nil, fmt.Errorf("number %q does not fit float64: %w", text, err)
	}
	if v == 0 {
		// exactInteger has already handled every spelling of zero.
		return nil, fmt.Errorf("nonzero number %q underflows float64", text)
	}
	return v, nil
}

// exactInteger classifies a valid JSON number without rounding and bounds zero padding before parsing.
func exactInteger(text string) (value int64, exact bool, err error) {
	const maxInt64Digits = 19
	mantissa, exponent := text, ""
	if i := strings.IndexAny(text, "eE"); i >= 0 {
		mantissa, exponent = text[:i], text[i+1:]
	}
	unsigned, negative := strings.CutPrefix(mantissa, "-")
	whole, frac, _ := strings.Cut(unsigned, ".")
	digits := strings.TrimLeft(whole+frac, "0")
	if digits == "" {
		return 0, true, nil
	}
	significant := strings.TrimRight(digits, "0")
	// The exponent must move every nonzero digit to the integer side of the point.
	minExponent := len(frac) - (len(digits) - len(significant))
	var exp int
	if exponent != "" {
		var expErr error
		exp, expErr = strconv.Atoi(exponent)
		if expErr != nil {
			if strings.HasPrefix(exponent, "-") {
				return 0, false, nil
			}
			return 0, true, expErr
		}
	}
	if exp < minExponent {
		return 0, false, nil
	}
	if exp > minExponent+maxInt64Digits-len(significant) {
		return 0, true, strconv.ErrRange
	}
	integer := significant + strings.Repeat("0", exp-minExponent)
	if negative {
		integer = "-" + integer
	}
	v, parseErr := strconv.ParseInt(integer, 10, 64)
	return v, true, parseErr
}

// normalizeCell maps documented driver values to the engine's lossless JSON scalars.
func normalizeCell(cell any) (any, error) {
	switch cell := cell.(type) {
	case nil, bool, string:
		return cell, nil
	case []byte:
		if !utf8.Valid(cell) {
			return nil, errors.New("invalid UTF-8 bytes; use SQL hex() or encode() to select binary data")
		}
		return string(cell), nil
	case int64:
		return itestkit.JSONNumber(strconv.FormatInt(cell, 10)), nil
	case uint64:
		return itestkit.JSONNumber(strconv.FormatUint(cell, 10)), nil
	case float32:
		return normalizeFloat(float64(cell), jsontext.Float32(cell))
	case float64:
		return normalizeFloat(cell, jsontext.Float(cell))
	case time.Time:
		return cell.Format(time.RFC3339Nano), nil
	default:
		return nil, fmt.Errorf("unsupported SQL value type %T", cell)
	}
}

// normalizeFloat rejects non-finite values and preserves the token's original float width.
func normalizeFloat(value float64, token jsontext.Token) (itestkit.JSONNumber, error) {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return "", errors.New("non-finite SQL number has no JSON representation")
	}
	return itestkit.JSONNumber(token.String()), nil
}
