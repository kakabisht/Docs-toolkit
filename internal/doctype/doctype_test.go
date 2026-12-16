package doctype

import (
	"testing"

	"github.com/kakabisht/Docs-toolkit/internal/model"
)

func TestPathTypeUsesWholeSegmentsDeepestFirst(t *testing.T) {
	for key, want := range map[string]string{
		"docs.example.com/api/api-guides-tutorials/dictate/how-to/batch": HowTo,
		"docs.example.com/api/api-guides-tutorials/dictate":              Tutorial,
		"/api-reference/boards/create":                                   Reference,
		"/guides/install":                                                HowTo,
		"/concepts/streaming":                                            Explanation,
		"/tutorialspoint/intro":                                          "",
		"/apiary/notes":                                                  "",
		"api.example.com/start":                                          "",
	} {
		if got := pathType(key); got != want {
			t.Errorf("pathType(%q) = %q, want %q", key, got, want)
		}
	}
	p := &model.Page{Key: "docs.example.com/api/api-guides-tutorials/dictate/how-to/batch", Title: "Batch transcription"}
	if got, inferred := Classify(p, nil, func(string, string) bool { return false }); got != HowTo || !inferred {
		t.Errorf("Classify = %s, %v", got, inferred)
	}
}
