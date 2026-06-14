package translate

import "strings"

// Lang is a selectable language for the UI.
type Lang struct {
	Code string
	Name string
}

// CommonLangs are offered in the picker. Codes match LibreTranslate/ISO-639-1
// and are understood by LLM backends by name.
var CommonLangs = []Lang{
	{"auto", "Auto-detect (source only)"},
	{"en", "English"},
	{"pl", "Polish"},
	{"ja", "Japanese"},
	{"es", "Spanish"},
	{"de", "German"},
	{"fr", "French"},
	{"it", "Italian"},
	{"pt", "Portuguese"},
	{"ru", "Russian"},
	{"uk", "Ukrainian"},
	{"zh", "Chinese"},
	{"ko", "Korean"},
	{"ar", "Arabic"},
	{"tr", "Turkish"},
	{"nl", "Dutch"},
	{"cs", "Czech"},
}

var langNames = func() map[string]string {
	m := map[string]string{}
	for _, l := range CommonLangs {
		m[l.Code] = l.Name
	}
	return m
}()

// langName returns a human language name for a code, or the code itself.
func langName(code string) string {
	if n, ok := langNames[strings.ToLower(code)]; ok {
		return n
	}
	if code == "" {
		return "the target language"
	}
	return code
}
