// Package lang provides a small curated set of languages supported by the
// transcribe command, with normalisation from user-facing inputs (ISO 639-1
// codes, English names, common aliases) to a canonical {Code, Name} pair.
package lang

import (
	"fmt"
	"sort"
	"strings"
)

// Language is a canonical representation of a supported language.
type Language struct {
	Code string // ISO 639-1, lowercase, e.g. "ja"
	Name string // English name, title case, e.g. "Japanese"
}

// canonical is the curated set. The order here does not matter; Supported
// returns entries sorted by Code.
var canonical = []Language{
	{Code: "ar", Name: "Arabic"},
	{Code: "de", Name: "German"},
	{Code: "en", Name: "English"},
	{Code: "es", Name: "Spanish"},
	{Code: "fr", Name: "French"},
	{Code: "hi", Name: "Hindi"},
	{Code: "id", Name: "Indonesian"},
	{Code: "it", Name: "Italian"},
	{Code: "ja", Name: "Japanese"},
	{Code: "ko", Name: "Korean"},
	{Code: "nl", Name: "Dutch"},
	{Code: "pl", Name: "Polish"},
	{Code: "pt", Name: "Portuguese"},
	{Code: "ru", Name: "Russian"},
	{Code: "sv", Name: "Swedish"},
	{Code: "th", Name: "Thai"},
	{Code: "tr", Name: "Turkish"},
	{Code: "uk", Name: "Ukrainian"},
	{Code: "vi", Name: "Vietnamese"},
	{Code: "zh", Name: "Chinese"},
}

// aliases maps lowercase user-supplied tokens to a canonical ISO 639-1 code.
// Includes the codes themselves, English names, and a few unambiguous
// alternative spellings.
var aliases = func() map[string]string {
	m := make(map[string]string, len(canonical)*2)
	for _, l := range canonical {
		m[l.Code] = l.Code
		m[strings.ToLower(l.Name)] = l.Code
	}
	// Extra unambiguous aliases.
	m["jp"] = "ja"
	m["chinese"] = "zh"
	m["mandarin"] = "zh"
	m["castilian"] = "es"
	return m
}()

// byCode lets us look up a canonical Language quickly by its ISO code.
var byCode = func() map[string]Language {
	m := make(map[string]Language, len(canonical))
	for _, l := range canonical {
		m[l.Code] = l
	}
	return m
}()

// Resolve maps a user-supplied string to a canonical Language. Empty input
// returns the zero value with no error. Unknown inputs return an error
// pointing the user at the `languages` subcommand.
func Resolve(input string) (Language, error) {
	key := strings.ToLower(strings.TrimSpace(input))
	if key == "" {
		return Language{}, nil
	}
	code, ok := aliases[key]
	if !ok {
		return Language{}, fmt.Errorf("unknown language %q; run the 'languages' subcommand to list supported languages", input)
	}
	return byCode[code], nil
}

// Supported returns all supported languages sorted by Code.
func Supported() []Language {
	out := make([]Language, len(canonical))
	copy(out, canonical)
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}
