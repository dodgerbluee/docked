package runner

import (
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/mod/semver"
)

var numericVersion = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)*)(.*)$`)

// NewerVersion matches the Apps page comparison: compare every numeric component before suffixes.
// A runner reporting an older release must never trigger a downgrade.
func NewerVersion(current, latest string) bool {
	clean := func(v string) string { return strings.TrimLeft(strings.TrimSpace(v), "vV") }
	a, b := clean(current), clean(latest)
	if a == "" || b == "" || a == b {
		return false
	}
	x, y := numericVersion.FindStringSubmatch(a), numericVersion.FindStringSubmatch(b)
	if x == nil || y == nil {
		return true
	}
	left, right := strings.Split(x[1], "."), strings.Split(y[1], ".")
	part := func(xs []string, i int) uint64 {
		if i >= len(xs) {
			return 0
		}
		n, _ := strconv.ParseUint(xs[i], 10, 64)
		return n
	}
	for i := 0; i < max(len(left), len(right)); i++ {
		if v, w := part(left, i), part(right, i); v != w {
			return w > v
		}
	}
	pre, post := "v0.0.0"+x[2], "v0.0.0"+y[2]
	if semver.IsValid(pre) && semver.IsValid(post) {
		return semver.Compare(post, pre) > 0
	}
	return a != b
}
