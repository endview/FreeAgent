// Package corename validates a Core display label, never its routing identity.
package corename

import (
	"golang.org/x/text/unicode/norm"
	"regexp"
	"strings"
)

var pattern = regexp.MustCompile(`^[\p{L}\p{N}_-]{1,32}$`)

func Normalize(value string) (string, bool) {
	name := norm.NFC.String(strings.TrimSpace(value))
	return name, name == "" || pattern.MatchString(name)
}
