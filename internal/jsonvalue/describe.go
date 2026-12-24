// Package jsonvalue formats decoded JSON values for diagnostics.
package jsonvalue

import (
	"fmt"
	"strconv"
)

// Describe distinguishes JSON strings, nulls and unquoted scalar tokens in diagnostics.
func Describe(value any) string {
	switch value := value.(type) {
	case nil:
		return "null"
	case string:
		return strconv.Quote(value)
	default:
		return fmt.Sprint(value)
	}
}
