package tsubasa

import (
	"regexp"
	"strconv"
)

// After rc.3, Tsubasa switched to generation.build. Builds start at 01
// and are zero-padded to at least two digits in both tags and asset names.
var generationTag = regexp.MustCompile(`^v([1-9][0-9]{2,})\.(0[1-9]|[1-9][0-9]+)$`)

func IsGenerationTag(tag string) bool {
	match := generationTag.FindStringSubmatch(tag)
	if match == nil {
		return false
	}
	generation, err := strconv.Atoi(match[1])
	return err == nil && generation >= 300
}
