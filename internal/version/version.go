package version

import (
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/mod/semver"
)

type Ecosystem string

const (
	Semver Ecosystem = "semver"
	Debian Ecosystem = "debian"
)

func Compare(a, b string, ecosystem Ecosystem) (int, error) {
	switch ecosystem {
	case Semver:
		return CompareSemver(a, b)
	case Debian:
		return CompareDebian(a, b), nil
	default:
		return 0, fmt.Errorf("unsupported ecosystem %q", ecosystem)
	}
}

func CompareSemver(a, b string) (int, error) {
	av, err := canonicalSemver(a)
	if err != nil {
		return 0, err
	}
	bv, err := canonicalSemver(b)
	if err != nil {
		return 0, err
	}
	return semver.Compare(av, bv), nil
}

func canonicalSemver(value string) (string, error) {
	value = strings.TrimSpace(value)
	value = strings.TrimPrefix(value, "refs/tags/")
	if !strings.HasPrefix(value, "v") {
		value = "v" + value
	}
	if !semver.IsValid(value) {
		return "", fmt.Errorf("invalid semantic version %q", value)
	}
	return value, nil
}

func NormalizeTag(tag string) string {
	tag = strings.TrimSpace(tag)
	tag = strings.TrimPrefix(tag, "refs/tags/")
	return tag
}

func CompareDebian(a, b string) int {
	aEpoch, aRest := splitEpoch(a)
	bEpoch, bRest := splitEpoch(b)
	if aEpoch < bEpoch {
		return -1
	}
	if aEpoch > bEpoch {
		return 1
	}
	aUpstream, aRevision := splitRevision(aRest)
	bUpstream, bRevision := splitRevision(bRest)
	if result := compareDebianPart(aUpstream, bUpstream); result != 0 {
		return result
	}
	return compareDebianPart(aRevision, bRevision)
}

func splitEpoch(value string) (int, string) {
	before, after, found := strings.Cut(value, ":")
	if !found {
		return 0, value
	}
	epoch, err := strconv.Atoi(before)
	if err != nil || epoch < 0 {
		return 0, value
	}
	return epoch, after
}

func splitRevision(value string) (string, string) {
	index := strings.LastIndex(value, "-")
	if index < 0 {
		return value, "0"
	}
	return value[:index], value[index+1:]
}

func compareDebianPart(a, b string) int {
	for len(a) > 0 || len(b) > 0 {
		for (len(a) > 0 && !isDigit(a[0])) || (len(b) > 0 && !isDigit(b[0])) {
			ac, bc := 0, 0
			if len(a) > 0 && !isDigit(a[0]) {
				ac = debianOrder(a[0])
				a = a[1:]
			}
			if len(b) > 0 && !isDigit(b[0]) {
				bc = debianOrder(b[0])
				b = b[1:]
			}
			if ac < bc {
				return -1
			}
			if ac > bc {
				return 1
			}
		}

		aDigits := leadingDigits(a)
		bDigits := leadingDigits(b)
		a = a[len(aDigits):]
		b = b[len(bDigits):]
		aNumbers := strings.TrimLeft(aDigits, "0")
		bNumbers := strings.TrimLeft(bDigits, "0")
		if len(aNumbers) < len(bNumbers) {
			return -1
		}
		if len(aNumbers) > len(bNumbers) {
			return 1
		}
		if aNumbers < bNumbers {
			return -1
		}
		if aNumbers > bNumbers {
			return 1
		}
	}
	return 0
}

func leadingDigits(value string) string {
	index := 0
	for index < len(value) && isDigit(value[index]) {
		index++
	}
	return value[:index]
}

func isDigit(value byte) bool {
	return value >= '0' && value <= '9'
}

func debianOrder(value byte) int {
	if value == '~' {
		return -1
	}
	if value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z' {
		return int(value)
	}
	if value == 0 {
		return 0
	}
	return int(value) + 256
}

func IsNewer(candidate, installed string, ecosystem Ecosystem) (bool, error) {
	result, err := Compare(candidate, installed, ecosystem)
	return result > 0, err
}

func MatchesRange(installed, expression string, ecosystem Ecosystem) (bool, error) {
	expression = strings.TrimSpace(expression)
	if expression == "" || expression == "*" {
		return true, nil
	}
	for _, alternative := range strings.Split(expression, "||") {
		matched := true
		for _, constraint := range strings.Split(alternative, ",") {
			constraint = strings.TrimSpace(constraint)
			if constraint == "" {
				continue
			}
			operator, expected := splitConstraint(constraint)
			result, err := Compare(installed, expected, ecosystem)
			if err != nil {
				return false, err
			}
			ok := result == 0
			switch operator {
			case ">":
				ok = result > 0
			case ">=":
				ok = result >= 0
			case "<":
				ok = result < 0
			case "<=":
				ok = result <= 0
			case "!=":
				ok = result != 0
			}
			if !ok {
				matched = false
				break
			}
		}
		if matched {
			return true, nil
		}
	}
	return false, nil
}

func splitConstraint(value string) (string, string) {
	for _, operator := range []string{">=", "<=", "!=", "==", ">", "<", "="} {
		if strings.HasPrefix(value, operator) {
			expected := strings.TrimSpace(strings.TrimPrefix(value, operator))
			if operator == "==" {
				operator = "="
			}
			return operator, expected
		}
	}
	return "=", strings.TrimSpace(value)
}

func IsAffected(installed, affectedRange, fixedVersion string, ecosystem Ecosystem) (bool, error) {
	fixedVersion = strings.TrimSpace(fixedVersion)
	if fixedVersion != "" && fixedVersion != "0" {
		result, err := Compare(installed, fixedVersion, ecosystem)
		if err != nil {
			return false, err
		}
		if result >= 0 {
			return false, nil
		}
	}
	return MatchesRange(installed, affectedRange, ecosystem)
}
