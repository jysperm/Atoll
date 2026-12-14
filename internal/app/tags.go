package app

import (
	"encoding/json"
	"strings"
)

const maxTags = 10

// cleanTags brings tags, the owner's or someone else's, into the form they are
// kept in: without the #, and each only once.
func cleanTags(tags []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, tag := range tags {
		tag = clip(strings.Join(strings.Fields(strings.TrimLeft(strings.TrimSpace(tag), "#")), " "), 60)
		if key := strings.ToLower(tag); tag != "" && !seen[key] {
			seen[key] = true
			out = append(out, tag)
		}
	}
	return out
}

func encodeTags(tags []string) string {
	if len(tags) == 0 {
		return "[]"
	}
	encoded, _ := json.Marshal(tags)
	return string(encoded)
}

func decodeTags(encoded string) []string {
	var tags []string
	json.Unmarshal([]byte(encoded), &tags)
	if len(tags) == 0 {
		return nil
	}
	return tags
}
