package index

import (
	"encoding/binary"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// minNameBytes leaves out names such as i and T, which say nothing about what a file needs.
	minNameBytes = 3
	// maxReferences bounds what one file, such as generated data, adds to the cache.
	maxReferences = 2000

	hashBytes = 4
)

// references are the hashes of the names a file uses, sorted, with hashBytes bytes each.
// Two names with the same hash are rare enough to only blur the ranking a little, and the
// names themselves would make the cache several times as large.
type references []byte

func (r references) len() int { return len(r) / hashBytes }

func (r references) at(i int) uint32 { return binary.LittleEndian.Uint32(r[i*hashBytes:]) }

// extractReferences returns every name in content that looks like an identifier. It knows no
// keywords or comments: a word counts only if some file defines it. Documents are left out,
// because they mention many names in passing.
func extractReferences(rel, content string) references {
	if isProse(rel) {
		return nil
	}
	var hashes []uint32
	for line := range strings.Lines(content) {
		if len(line) > maxLineBytes {
			continue
		}
		eachIdentifier(line, func(name string) {
			if len(name) >= minNameBytes {
				hashes = append(hashes, hashName(name))
			}
		})
	}
	slices.Sort(hashes)
	hashes = slices.Compact(hashes)
	hashes = hashes[:min(len(hashes), maxReferences)]
	refs := make(references, 0, len(hashes)*hashBytes)
	for _, h := range hashes {
		refs = binary.LittleEndian.AppendUint32(refs, h)
	}
	return refs
}

// eachIdentifier visits the identifiers in text, and those joined by hyphens also as one, so
// that it finds "read-file" in languages that allow such names.
func eachIdentifier(text string, visit func(string)) {
	joined, parts := 0, 0
	for i := 0; i < len(text); {
		size, ok := identifierRune(text[i:])
		if !ok {
			i += size
			continue
		}
		start := i
		for i < len(text) {
			size, ok = identifierRune(text[i:])
			if !ok {
				break
			}
			i += size
		}
		if text[start] >= '0' && text[start] <= '9' {
			parts = 0
			continue
		}
		visit(text[start:i])
		if parts == 0 {
			joined = start
		}
		parts++
		if i+1 < len(text) && text[i] == '-' {
			if _, ok := identifierRune(text[i+1:]); ok {
				i++
				continue
			}
		}
		if parts > 1 {
			visit(text[joined:i])
		}
		parts = 0
	}
}

func identifierRune(s string) (size int, ok bool) {
	c := s[0]
	if c < utf8.RuneSelf {
		return 1, c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
	}
	r, size := utf8.DecodeRuneInString(s)
	return size, unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r)
}

// referredName is how other files use a symbol: "run" for "self.run" and "User" for
// "App::User".
func referredName(symbol string) string {
	last := ""
	eachIdentifier(symbol, func(name string) { last = name })
	return last
}

// hashName is FNV-1a.
func hashName(name string) uint32 {
	h := uint32(2166136261)
	for i := range len(name) {
		h = (h ^ uint32(name[i])) * 16777619
	}
	return h
}
