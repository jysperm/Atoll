package app

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
)

// Languages are those of the interface, as in web/src/lib/languages.ts, which
// are also the ones the owner can say they read.
var Languages = []string{"en", "zh-CN", "zh-TW", "ja", "ko", "th", "es", "pt-BR", "fr", "de", "it", "ru"}

const (
	languagesKey = "languages"
	// The language chosen during setup, used until the owner has said which they read.
	languageKey = "language"
)

// ReadLanguages are the languages the owner reads.
type ReadLanguages struct {
	Languages []string `json:"languages" jsonschema:"the languages the owner can read. Posts in any other are translated into the first, which is also the language of the interface."`
	Confirmed bool     `json:"confirmed" jsonschema:"false while the owner has not said so: the list is only a default then"`
}

func (a *App) ReadLanguages(ctx context.Context) ReadLanguages {
	var tags []string
	json.Unmarshal([]byte(a.setting(ctx, languagesKey)), &tags)
	if len(tags) > 0 {
		return ReadLanguages{Languages: tags, Confirmed: true}
	}
	if tag := a.setting(ctx, languageKey); slices.Contains(Languages, tag) {
		return ReadLanguages{Languages: []string{tag}}
	}
	return ReadLanguages{Languages: []string{"en"}}
}

func (a *App) SetLanguages(ctx context.Context, tags []string) (ReadLanguages, error) {
	if len(tags) == 0 {
		return ReadLanguages{}, invalid("at least one language is needed")
	}
	var clean []string
	for _, tag := range tags {
		if !slices.Contains(Languages, tag) {
			return ReadLanguages{}, invalid("%q is not one of the languages: %s", tag, strings.Join(Languages, ", "))
		}
		if !slices.Contains(clean, tag) {
			clean = append(clean, tag)
		}
	}
	encoded, _ := json.Marshal(clean)
	if err := a.setSetting(ctx, languagesKey, string(encoded)); err != nil {
		return ReadLanguages{}, err
	}
	return a.ReadLanguages(ctx), nil
}

// SetLanguage sets the language of the interface where nothing says yet what
// the owner reads: whoever sets an instance up in Chinese may well read English.
func (a *App) SetLanguage(ctx context.Context, tag string) error {
	if !slices.Contains(Languages, tag) {
		return invalid("%q is not one of the languages", tag)
	}
	return a.setSetting(ctx, languageKey, tag)
}

// Language is the language of the interface.
func (a *App) Language(ctx context.Context) string { return a.ReadLanguages(ctx).Languages[0] }

var languageTag = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z0-9]{2,8})*$`)

// reads reports whether someone who reads the given languages reads another,
// too. Regions make no difference, except that the two ways to write Chinese
// are languages of their own here.
func reads(languages []string, tag string) bool {
	base := func(tag string) (string, bool) {
		parts := strings.Split(strings.ToLower(tag), "-")
		traditional := parts[0] == "zh" && slices.ContainsFunc(parts[1:], func(p string) bool {
			return p == "tw" || p == "hk" || p == "mo" || p == "hant"
		})
		return parts[0], traditional
	}
	wanted, traditional := base(tag)
	return slices.ContainsFunc(languages, func(l string) bool {
		b, t := base(l)
		return b == wanted && t == traditional
	})
}
