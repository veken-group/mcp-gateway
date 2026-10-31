package service

import (
	"math"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// BM25 Okapi baseline follows FastMCP's BM25SearchTransform (k1=1.5, b=0.75).
// Catalog hashing and lazy index replacement include the CURRENT visible tools,
// so changing a definition, description, published profile or scope invalidates it.
// Our tokenizer retains Han bigrams for Chinese; it has no translation dictionary.
type lexicalSearchIndex struct {
	hash    string
	counts  []map[string]int
	lengths []int
	df      map[string]int
	average float64
}

func (g *Gateway) lexicalIndex(scope string, docs []searchDocument) *lexicalSearchIndex {
	fingerprints := make([]string, len(docs))
	for i, d := range docs {
		fingerprints[i] = searchHash(searchJSON(d.Tool.Id), d.Tool.GatewayName, d.Text)
	}
	hash := searchHash(fingerprints...)
	g.searchIndexMu.Lock()
	defer g.searchIndexMu.Unlock()
	if index := g.searchIndexes[scope]; index != nil && index.hash == hash {
		return index
	}
	index := &lexicalSearchIndex{hash: hash, counts: make([]map[string]int, len(docs)), lengths: make([]int, len(docs)), df: map[string]int{}}
	total := 0
	for i, d := range docs {
		index.counts[i] = map[string]int{}
		for _, term := range searchTerms(d.Text) {
			index.counts[i][term]++
			index.lengths[i]++
			total++
		}
		for term := range index.counts[i] {
			index.df[term]++
		}
	}
	if len(docs) > 0 {
		index.average = float64(total) / float64(len(docs))
	}
	// Bound retained scopes; active requests hold immutable snapshots safely.
	if g.searchIndexes == nil || len(g.searchIndexes) >= 32 {
		g.searchIndexes = map[string]*lexicalSearchIndex{}
	}
	g.searchIndexes[scope] = index
	return index
}

func (index *lexicalSearchIndex) scores(query string) []float64 {
	scores := make([]float64, len(index.counts))
	if index.average == 0 {
		return scores
	}
	seen := map[string]bool{}
	for _, term := range searchTerms(query) {
		if seen[term] {
			continue
		}
		seen[term] = true
		frequency := index.df[term]
		if frequency == 0 {
			continue
		}
		idf := math.Log(1 + (float64(len(scores)-frequency)+0.5)/(float64(frequency)+0.5))
		for i, counts := range index.counts {
			tf := float64(counts[term])
			if tf == 0 {
				continue
			}
			scores[i] += idf * (tf * 2.5) / (tf + 1.5*(0.25+0.75*float64(index.lengths[i])/index.average))
		}
	}
	return scores
}

// Latin words and Han bigrams allow local Chinese queries without a tokenizer service.
func searchTerms(s string) []string {
	terms := []string{}
	word := []rune{}
	han := []rune{}
	flushWord := func() {
		if len(word) > 0 {
			terms = append(terms, string(word))
			word = nil
		}
	}
	flushHan := func() {
		if len(han) == 1 {
			terms = append(terms, string(han))
		}
		for i := 0; i+1 < len(han); i++ {
			terms = append(terms, string(han[i:i+2]))
		}
		han = nil
	}
	for _, r := range strings.ToLower(norm.NFKC.String(s)) {
		if unicode.Is(unicode.Han, r) {
			flushWord()
			han = append(han, r)
		} else if unicode.IsLetter(r) || unicode.IsDigit(r) {
			flushHan()
			word = append(word, r)
		} else {
			flushWord()
			flushHan()
		}
	}
	flushWord()
	flushHan()
	return terms
}
