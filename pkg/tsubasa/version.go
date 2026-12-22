package tsubasa

import (
	"regexp"
	"strconv"
)

// After rc.3, Tsubasa switched to generation.build. Builds start at 01
// and are zero-padded to at least two digits in both tags and asset names.
var generationTag = regexp.MustCompile(`^v([1-9][0-9]{2,})\.(0[1-9]|[1-9][0-9]+)$`)

// Generation returns zero for legacy and unrecognized releases.
func Generation(tag string) int {
	match := generationTag.FindStringSubmatch(tag)
	if match == nil {
		return 0
	}
	generation, err := strconv.Atoi(match[1])
	if err != nil || generation < 300 {
		return 0
	}
	return generation
}

func IsGenerationTag(tag string) bool { return Generation(tag) != 0 }
