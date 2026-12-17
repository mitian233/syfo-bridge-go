package version

import (
	"regexp"
	"strconv"
	"strings"
)

// Version is the current syfo-bridge version. Build scripts and release CI can
// override it via -ldflags "-X github.com/mitian233/syfo-bridge-go/internal/version.Version=...".
var Version = "0.3.0"

var (
	semverRe      = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?(?:\+[0-9A-Za-z.-]+)?$`)
	gitDescribeRe = regexp.MustCompile(`^(?:dirty|\d+-g[0-9a-fA-F]+(?:-dirty)?)$`)
)

// Current returns the normalized version string (without a leading "v").
func Current() string {
	v := strings.TrimSpace(Version)
	if v == "" {
		return "dev"
	}
	return strings.TrimPrefix(v, "v")
}

// Display returns a human-friendly version string (prefixed with "v" for semver tags).
func Display(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return "dev"
	}
	if semverRe.MatchString(v) {
		return "v" + strings.TrimPrefix(v, "v")
	}
	return v
}

type parsedVersion struct {
	major       int
	minor       int
	patch       int
	prerelease  string
	gitDescribe bool
}

func parse(raw string) (parsedVersion, bool) {
	m := semverRe.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return parsedVersion{}, false
	}
	maj, err1 := strconv.Atoi(m[1])
	min, err2 := strconv.Atoi(m[2])
	pat, err3 := strconv.Atoi(m[3])
	if err1 != nil || err2 != nil || err3 != nil {
		return parsedVersion{}, false
	}
	pre := m[4]
	isGitDesc := pre != "" && gitDescribeRe.MatchString(pre)
	return parsedVersion{
		major:       maj,
		minor:       min,
		patch:       pat,
		prerelease:  pre,
		gitDescribe: isGitDesc,
	}, true
}

// Compare compares two semantic version strings a and b.
// Returns (-1, true) if a < b, (0, true) if a == b, (1, true) if a > b.
// Git-describe suffixes (e.g. v0.2.1-3-gabcdef or v0.2.1-dirty) are treated as
// at least as new as their base release tag (v0.2.1) while still older than v0.2.2.
func Compare(a, b string) (int, bool) {
	pa, okA := parse(a)
	pb, okB := parse(b)
	if !okA || !okB {
		return 0, false
	}
	if pa.major != pb.major {
		return cmpInt(pa.major, pb.major), true
	}
	if pa.minor != pb.minor {
		return cmpInt(pa.minor, pb.minor), true
	}
	if pa.patch != pb.patch {
		return cmpInt(pa.patch, pb.patch), true
	}
	preA := pa.prerelease
	if pa.gitDescribe {
		preA = ""
	}
	preB := pb.prerelease
	if pb.gitDescribe {
		preB = ""
	}
	if preA == "" && preB == "" {
		return 0, true
	}
	if preA == "" {
		return 1, true
	}
	if preB == "" {
		return -1, true
	}
	return comparePrerelease(preA, preB), true
}

// IsNewer reports whether latest is strictly newer than current.
func IsNewer(current, latest string) bool {
	cmp, ok := Compare(current, latest)
	if !ok {
		return false
	}
	return cmp < 0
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

func comparePrerelease(a, b string) int {
	partsA := strings.Split(a, ".")
	partsB := strings.Split(b, ".")
	n := len(partsA)
	if len(partsB) < n {
		n = len(partsB)
	}
	for i := 0; i < n; i++ {
		if partsA[i] == partsB[i] {
			continue
		}
		numA, errA := strconv.Atoi(partsA[i])
		numB, errB := strconv.Atoi(partsB[i])
		switch {
		case errA == nil && errB == nil:
			return cmpInt(numA, numB)
		case errA == nil:
			return -1
		case errB == nil:
			return 1
		default:
			if partsA[i] < partsB[i] {
				return -1
			}
			return 1
		}
	}
	return cmpInt(len(partsA), len(partsB))
}
