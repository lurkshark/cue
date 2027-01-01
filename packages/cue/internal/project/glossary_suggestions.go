package project

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

type TermSuggestion struct {
	Term string `json:"term"`
}

var suggestionWord = regexp.MustCompile(`[\p{L}\p{N}\p{M}\p{Pc}]+(?:['’\-][\p{L}\p{N}\p{M}\p{Pc}]+)*`)

func suggestTerms(text string) []string {
	words := suggestionWord.FindAllStringIndex(text, -1)
	var terms []string
	for i := 0; i < len(words); i++ {
		first, end := words[i][0], words[i][1]
		word := text[first:end]
		if (i == 0 || strings.ContainsAny(text[words[i-1][1]:first], ".!?")) && sentenceLeadIn(word) {
			continue
		}
		switch {
		case titleCandidate(word):
			// Keep adjacent name words and interior particles together.
			for j := i + 1; j < len(words) && onlySpace(text[words[j-1][1]:words[j][0]]); j++ {
				next := text[words[j][0]:words[j][1]]
				if titleCandidate(next) {
					end, i = words[j][1], j
				} else if !nameParticle(next) && !(next == "the" && text[words[j-1][0]:words[j-1][1]] == "of") {
					break
				}
			}
			terms = append(terms, text[first:end])
		case unusualWord(word):
			terms = append(terms, word)
		}
	}
	return terms
}

func sentenceLeadIn(word string) bool {
	switch word {
	case "Ask", "Bring", "Call", "Come", "Find", "Follow", "Get", "Give", "Go", "Hear", "Keep",
		"Leave", "Let", "Look", "Meet", "Please", "Put", "Remember", "See", "Take", "Tell", "Try",
		"Turn", "Use", "Wait", "Watch":
		return true
	}
	return false
}

func onlySpace(text string) bool { return text != "" && strings.TrimSpace(text) == "" }

func titleCandidate(word string) bool {
	first, _ := utf8.DecodeRuneInString(word)
	if !unicode.IsUpper(first) && !unicode.IsTitle(first) {
		return false
	}
	switch word {
	case "A", "An", "And", "As", "But", "For", "From", "He", "Her", "His", "I", "In", "It",
		"My", "Of", "On", "Or", "Our", "She", "That", "The", "Their", "Then", "They", "This", "To", "We", "With", "You", "Your":
		return false
	}
	return true
}

func nameParticle(word string) bool {
	switch word {
	case "al", "da", "de", "del", "della", "des", "di", "du", "la", "le", "of", "van", "von":
		return true
	}
	return false
}

func unusualWord(word string) bool {
	_, firstSize := utf8.DecodeRuneInString(word)
	return utf8.RuneCountInString(word) >= 10 || strings.ContainsFunc(word, func(r rune) bool {
		return r > unicode.MaxASCII && glossaryWordRune(r)
	}) || strings.ContainsFunc(word[firstSize:], unicode.IsUpper)
}
