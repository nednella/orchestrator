package agent

import (
	"slices"
	"strconv"
	"strings"
)

// Older reports whether an agent's version, as 1.5.26, comes before v. A version it cannot read does not.
func Older(version string, v [3]int) bool {
	parts := strings.SplitN(version, ".", 3)
	if len(parts) != 3 {
		return false
	}
	parts[2], _, _ = strings.Cut(parts[2], "-")
	var got [3]int
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil {
			return false
		}
		got[i] = n
	}
	return slices.Compare(got[:], v[:]) < 0
}
