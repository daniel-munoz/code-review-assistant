package reporter

import (
	"fmt"
	"html/template"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/suggest"
)

// maxRelated is how many of the related functions a suggestion lists.
const maxRelated = 3

// issueFuncs are for the issues in the HTML template.
var issueFuncs = template.FuncMap{
	"SuggestionTitle": SuggestionTitle, "SuggestionDetails": SuggestionDetails, "issueNumbers": compareWithThreshold,
}

// SuggestionTitle names a suggestion and the lines that it is about.
func SuggestionTitle(s *analyzer.Suggestion) string {
	var lines []string
	for _, r := range s.Regions {
		lines = append(lines, strings.TrimPrefix(suggest.Lines(r), "lines "))
	}
	noun := "lines "
	if len(s.Regions) == 1 && s.Regions[0].Line == s.Regions[0].EndLine {
		noun = ""
	}
	return s.Name + ", " + noun + strings.Join(lines, " and ")
}

// SuggestionDetails returns the lines of text that belong under the title.
func SuggestionDetails(s *analyzer.Suggestion) []string {
	details := []string{s.Message, "Why: " + strings.ToLower(s.Reason[:1]) + s.Reason[1:]}
	if len(s.Related) > 0 {
		details = append(details, "See: "+relatedPlaces(s.Related))
	}
	return details
}

func relatedPlaces(places []analyzer.Place) string {
	var shown []string
	for _, p := range places[:min(len(places), maxRelated)] {
		shown = append(shown, fmt.Sprintf("%s:%d", p.File, p.Line))
	}
	text := strings.Join(shown, ", ")
	if more := len(places) - maxRelated; more > 0 {
		text += fmt.Sprintf(" and %d more", more)
	}
	return text
}

func (cr *ConsoleReporter) printSuggestions(issue *analyzer.Issue) {
	for _, s := range issue.Suggestions {
		fmt.Fprintf(cr.output, "  Suggestion: %s\n", SuggestionTitle(s))
		for _, line := range SuggestionDetails(s) {
			fmt.Fprintf(cr.output, "    %s\n", line)
		}
	}
}

func (mr *MarkdownReporter) writeSuggestions(issue *analyzer.Issue) {
	for _, s := range issue.Suggestions {
		fmt.Fprintf(mr.output, "  - **Suggestion:** %s\n", SuggestionTitle(s))
		for _, line := range SuggestionDetails(s) {
			fmt.Fprintf(mr.output, "    - %s\n", escapeMarkdown(line))
		}
	}
}

// addSuggestions adds the suggestions to the message of a result, and their
// regions to its related locations.
func (r *sarifResult) addSuggestions(issue *analyzer.Issue, base string) {
	add := func(place analyzer.Place, message string) {
		location := newSARIFLocation(place.File, base, place.Line, place.EndLine)
		location.ID, location.Message = len(r.RelatedLocations)+1, &sarifMessage{Text: message}
		r.RelatedLocations = append(r.RelatedLocations, location)
	}
	for _, s := range issue.Suggestions {
		r.Message.Text += fmt.Sprintf(". Suggestion: %s. %s %s", SuggestionTitle(s), s.Message, s.Reason)
		for _, region := range s.Regions {
			add(analyzer.Place{File: issue.File, Line: region.Line, EndLine: region.EndLine}, s.Name)
		}
		for _, place := range s.Related {
			add(place, "Takes the same parameters")
		}
	}
}
