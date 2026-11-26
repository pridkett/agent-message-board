package main

import (
	"strings"
	"unicode/utf8"
)

// This is an inspectable lexical rule, not a semantic relevance model. Keep its
// version fixed across a held-out run rather than tuning it from that run.
type contextRelevance struct {
	Selection    string   `json:"selection"`
	MatchedTerms []string `json:"matched_terms"`
	TermCount    int      `json:"intent_term_count"`
	Coverage     float64  `json:"term_coverage"`
}

type contextSelection struct {
	Policy             string   `json:"policy"`
	GateApplied        bool     `json:"gate_applied"`
	IntentTerms        []string `json:"intent_terms"`
	MinimumMatched     int      `json:"minimum_matched_terms"`
	MinimumCoverage    float64  `json:"minimum_term_coverage"`
	ExaminedCandidates int      `json:"examined_candidates"`
	RejectedCandidates int      `json:"rejected_candidates"`
	Calibrated         bool     `json:"calibrated"`
}

var contextGenericTerms = func() map[string]bool {
	m := map[string]bool{}
	for _, word := range strings.Fields("find prior relevant related context evidence constraint discovery document documentation design diagnose investigate report implement implementation task project source useful share sharing") {
		m[word] = true
	}
	return m
}()

func contextLexeme(word string) string {
	word = strings.ToLower(word)
	if len(word) > 4 && strings.HasSuffix(word, "ies") {
		return strings.TrimSuffix(word, "ies") + "y"
	}
	if len(word) > 4 && strings.HasSuffix(word, "s") && !strings.HasSuffix(word, "ss") && !strings.HasSuffix(word, "us") && !strings.HasSuffix(word, "is") {
		return strings.TrimSuffix(word, "s")
	}
	return word
}

func contextRelevanceTerms(intent string) []string {
	terms, seen := []string{}, map[string]bool{}
	// Unlike seed query generation, retain late qualifiers in a long intent.
	for _, word := range contextWords.FindAllString(strings.ToLower(intent), -1) {
		token := contextLexeme(word)
		if utf8.RuneCountInString(token) < 3 || contextStops[word] || contextStops[token] || contextGenericTerms[token] || seen[token] {
			continue
		}
		seen[token] = true
		terms = append(terms, token)
	}
	return terms
}

func contextAssess(terms []string, title, excerpt string) contextRelevance {
	words := map[string]bool{}
	for _, word := range contextWords.FindAllString(title+" "+excerpt, -1) {
		words[contextLexeme(word)] = true
	}
	r := contextRelevance{MatchedTerms: []string{}, TermCount: len(terms)}
	for _, term := range terms {
		if words[term] {
			r.MatchedTerms = append(r.MatchedTerms, term)
		}
	}
	if len(terms) > 0 {
		r.Coverage = float64(len(r.MatchedTerms)) / float64(len(terms))
	}
	return r
}

func (r contextRelevance) passes() bool {
	return len(r.MatchedTerms) >= 2 && r.Coverage >= 0.6
}

func contextSourceText(kind string, r contextWire) (string, string) {
	if kind == "task" {
		if r.CompletionSummary != "" {
			return "completion_summary", r.CompletionSummary
		}
		if r.Description != "" {
			return "description", r.Description
		}
		return "title", r.Title
	}
	if kind == "artifact" {
		if r.Content != "" {
			return "content", r.Content
		}
		if r.Ref != "" {
			return "ref", r.Ref
		}
		return "title", r.Title
	}
	return "body", r.Body
}
