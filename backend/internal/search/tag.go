package search

import (
	"encoding/json"
	"strings"
	"unicode"
)

func compact(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '-' || r == '_' {
			return -1
		}
		return unicode.ToLower(r)
	}, s)
}

func MatchesTag(name, term string) bool {
	term = strings.TrimSpace(term)
	if strings.Contains(strings.ToLower(name), strings.ToLower(term)) {
		return true
	}
	key, q := compact(name), compact(term)
	return q != "" && (strings.Contains(key, q) || pluralAlias(key) == q)
}

func pluralAlias(key string) string {
	if len([]rune(key)) >= 3 && !strings.HasSuffix(key, "s") {
		return key + "s"
	}
	return ""
}

// search_scenes.tags excludes private names. Keep aliases out of facets and ACLs.
func withTagAliases(doc []byte) ([]byte, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(doc, &fields); err != nil {
		return nil, err
	}
	var tags []string
	if err := json.Unmarshal(fields["tags"], &tags); err != nil {
		return nil, err
	}
	aliases := []string{}
	for _, name := range tags {
		key := compact(name)
		if key == "" {
			continue
		}
		if key != strings.ToLower(name) {
			aliases = append(aliases, key)
		}
		if plural := pluralAlias(key); plural != "" {
			aliases = append(aliases, plural)
		}
	}
	encoded, err := json.Marshal(aliases)
	if err != nil {
		return nil, err
	}
	fields["tag_aliases"] = encoded
	return json.Marshal(fields)
}
