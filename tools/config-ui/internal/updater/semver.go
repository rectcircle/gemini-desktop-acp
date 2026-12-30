package updater

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var semverRe = regexp.MustCompile(`^v?([0-9]+)\.([0-9]+)\.([0-9]+)(?:-([0-9A-Za-z.-]+))?(?:\+[0-9A-Za-z.-]+)?$`)

type semver struct {
	major int
	minor int
	patch int
	pre   []string
}

func parseSemVer(raw string) (semver, error) {
	s := strings.TrimSpace(raw)
	m := semverRe.FindStringSubmatch(s)
	if m == nil {
		return semver{}, fmt.Errorf("invalid semver: %q", raw)
	}
	maj, _ := strconv.Atoi(m[1])
	min, _ := strconv.Atoi(m[2])
	pat, _ := strconv.Atoi(m[3])
	var pre []string
	if m[4] != "" {
		pre = strings.Split(m[4], ".")
	}
	return semver{major: maj, minor: min, patch: pat, pre: pre}, nil
}

// IsDevVersion reports whether v represents a development or non-SemVer build
// that should skip automatic update banners.
func IsDevVersion(v string) bool {
	s := strings.TrimSpace(strings.ToLower(v))
	if s == "" || s == "dev" || s == "unknown" || strings.Contains(s, "dev") {
		return true
	}
	_, err := parseSemVer(v)
	return err != nil
}

// CompareSemVer compares a and b according to SemVer 2.0 precedence.
// Returns -1 if a < b, 0 if a == b, +1 if a > b.
func CompareSemVer(a, b string) (int, error) {
	va, err := parseSemVer(a)
	if err != nil {
		return 0, err
	}
	vb, err := parseSemVer(b)
	if err != nil {
		return 0, err
	}
	if va.major != vb.major {
		return cmpInt(va.major, vb.major), nil
	}
	if va.minor != vb.minor {
		return cmpInt(va.minor, vb.minor), nil
	}
	if va.patch != vb.patch {
		return cmpInt(va.patch, vb.patch), nil
	}
	// Release > prerelease.
	if len(va.pre) == 0 && len(vb.pre) == 0 {
		return 0, nil
	}
	if len(va.pre) == 0 {
		return 1, nil
	}
	if len(vb.pre) == 0 {
		return -1, nil
	}
	n := len(va.pre)
	if len(vb.pre) < n {
		n = len(vb.pre)
	}
	for i := 0; i < n; i++ {
		pa, pb := va.pre[i], vb.pre[i]
		if pa == pb {
			continue
		}
		na, erra := strconv.Atoi(pa)
		nb, errb := strconv.Atoi(pb)
		switch {
		case erra == nil && errb == nil:
			return cmpInt(na, nb), nil
		case erra == nil && errb != nil:
			return -1, nil
		case erra != nil && errb == nil:
			return 1, nil
		default:
			if pa < pb {
				return -1, nil
			}
			return 1, nil
		}
	}
	return cmpInt(len(va.pre), len(vb.pre)), nil
}

func cmpInt(a, b int) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}
