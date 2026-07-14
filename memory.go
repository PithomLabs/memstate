package memstate

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
)

var tokenRe = regexp.MustCompile(`[a-z0-9]+`)

func tokenize(text string) []string {
	return tokenRe.FindAllString(strings.ToLower(text), -1)
}

func tokenizeSet(text string) map[string]struct{} {
	tokens := tokenize(text)
	s := make(map[string]struct{}, len(tokens))
	for _, t := range tokens {
		s[t] = struct{}{}
	}
	return s
}

func cosine(a, b []float64) float64 {
	var dot, na, nb float64
	for i := range a {
		dot += a[i] * b[i]
		na += a[i] * a[i]
		nb += b[i] * b[i]
	}
	den := math.Sqrt(na) * math.Sqrt(nb)
	if den == 0 {
		return 0
	}
	return dot / den
}

// Fact is a single remembered statement and its lifecycle state.
type Fact struct {
	Text         string
	Timestamp    float64
	Source       string
	Private      bool
	Reinforce    int
	Removed      bool
	SupersededBy *int
	Tokens       map[string]struct{}
}

// Current reports whether this fact represents the current truth:
// not private, not removed, and not superseded by a newer fact.
func (f *Fact) Current() bool {
	return !f.Private && !f.Removed && f.SupersededBy == nil
}

// Memory is an in-process, deterministic state memory.
type Memory struct {
	facts              []*Fact
	vectors            map[int][]float64
	docFreq            map[string]int
	docCount           int
	postings           map[string]map[int]struct{}
	candidateCap       int
	supersedeThreshold float64
	weights            [3]float64
	embed              func(string) []float64
	storePath          string
	autosave           bool
}

// New creates a new Memory. Pass zero or one Config for defaults.
func New(cfg ...Config) *Memory {
	c := Config{}
	if len(cfg) > 0 {
		c = cfg[0]
	}
	c = c.withDefaults()

	var emb func(string) []float64
	if c.Embed != nil {
		emb = c.Embed
	} else if c.Semantic {
		he := NewHashingEmbedder()
		emb = he.Embed
	}

	return &Memory{
		facts:              make([]*Fact, 0),
		vectors:            make(map[int][]float64),
		docFreq:            make(map[string]int),
		postings:           make(map[string]map[int]struct{}),
		candidateCap:       200,
		supersedeThreshold: c.SupersedeThreshold,
		weights:            c.Weights,
		embed:              emb,
	}
}

// Len returns the number of current (non-superseded, non-removed, non-private) facts.
func (m *Memory) Len() int {
	n := 0
	for _, f := range m.facts {
		if f.Current() {
			n++
		}
	}
	return n
}

// Add remembers text. Returns the fact's index, or nil if empty.
// A non-private statement whose topic matches an existing current fact supersedes it.
func (m *Memory) Add(text string, opts ...AddOption) *int {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return nil
	}

	o := defaultAddOpts()
	for _, fn := range opts {
		fn(&o)
	}

	ts := o.Timestamp
	if ts == 0 {
		ts = float64(time.Now().UnixMicro()) / 1e6
	}

	tokens := tokenizeSet(text)
	fact := &Fact{
		Text:      text,
		Timestamp: ts,
		Source:    o.Source,
		Private:   o.Private,
		Reinforce: 1,
		Tokens:    tokens,
	}
	idx := len(m.facts)
	m.facts = append(m.facts, fact)

	if m.embed != nil {
		m.vectors[idx] = m.embed(text)
	}

	if o.Private {
		m.maybeAutosave()
		return ptr(idx)
	}

	m.docCount++
	for token := range tokens {
		m.docFreq[token]++
	}

	if o.Reinforce {
		var candidates map[int]struct{}
		if m.embed == nil {
			candidates = make(map[int]struct{})
			for token := range tokens {
				bucket, ok := m.postings[token]
				if ok && len(bucket) <= m.candidateCap {
					for id := range bucket {
						candidates[id] = struct{}{}
					}
				}
			}
		} else {
			candidates = make(map[int]struct{})
			for j := 0; j < idx; j++ {
				if m.facts[j].Current() {
					candidates[j] = struct{}{}
				}
			}
		}

		best := -1
		bestSim := 0.0
		for otherIdx := range candidates {
			sim := m.topicSim(idx, otherIdx)
			if sim > bestSim {
				best = otherIdx
				bestSim = sim
			}
		}
		if best >= 0 && bestSim >= m.supersedeThreshold {
			m.facts[best].SupersededBy = ptr(idx)
			fact.Reinforce = m.facts[best].Reinforce + 1
			m.unindex(best)
		}
	}

	for token := range tokens {
		if m.postings[token] == nil {
			m.postings[token] = make(map[int]struct{})
		}
		m.postings[token][idx] = struct{}{}
	}

	m.maybeAutosave()
	return ptr(idx)
}

// Extend adds many statements in order. Returns indices (nil for empty texts).
func (m *Memory) Extend(texts []string, opts ...AddOption) []*int {
	result := make([]*int, len(texts))
	for i, t := range texts {
		result[i] = m.Add(t, opts...)
	}
	return result
}

// Forget removes every stored fact containing needle (case-insensitive).
// Returns the number of facts removed.
func (m *Memory) Forget(needle string) int {
	needle = strings.ToLower(needle)
	removed := 0
	for idx, fact := range m.facts {
		if !fact.Removed && strings.Contains(strings.ToLower(fact.Text), needle) {
			fact.Removed = true
			m.unindex(idx)
			removed++
		}
	}
	if removed > 0 {
		m.maybeAutosave()
	}
	return removed
}

// State returns the current facts (newest first), with stale values dropped.
func (m *Memory) State() []string {
	current := m.currentFacts()
	sort.Slice(current, func(i, j int) bool {
		return current[i].Timestamp > current[j].Timestamp
	})
	result := make([]string, len(current))
	for i, f := range current {
		result[i] = f.Text
	}
	return result
}

// Recall returns up to k current facts most relevant to query.
func (m *Memory) Recall(query string, k int) []string {
	facts := m.RecallFacts(query, k)
	result := make([]string, len(facts))
	for i, f := range facts {
		result[i] = f.Text
	}
	return result
}

// RecallFacts returns up to k current facts most relevant to query, as Fact pointers.
func (m *Memory) RecallFacts(query string, k int) []*Fact {
	type scoredFact struct {
		score   float64
		recency float64
		fact    *Fact
	}

	current := m.currentFacts()
	if len(current) == 0 {
		return nil
	}

	queryTokens := tokenizeSet(query)

	earliest := current[0].Timestamp
	latest := current[0].Timestamp
	for _, f := range current[1:] {
		if f.Timestamp < earliest {
			earliest = f.Timestamp
		}
		if f.Timestamp > latest {
			latest = f.Timestamp
		}
	}
	span := latest - earliest
	if span == 0 {
		span = 1
	}

	wRel, wRec, wRein := m.weights[0], m.weights[1], m.weights[2]

	items := make([]scoredFact, len(current))
	for i, fact := range current {
		relevance := m.relevance(fact, queryTokens)
		recency := (fact.Timestamp - earliest) / span
		reinforcement := float64(minInt(fact.Reinforce, 5)) / 5.0
		items[i] = scoredFact{
			score:   wRel*relevance + wRec*recency + wRein*reinforcement,
			recency: recency,
			fact:    fact,
		}
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].score != items[j].score {
			return items[i].score > items[j].score
		}
		return items[i].recency > items[j].recency
	})

	if k > len(items) {
		k = len(items)
	}
	result := make([]*Fact, k)
	for i := 0; i < k; i++ {
		result[i] = items[i].fact
	}
	return result
}

// Facts returns all stored facts (history included). Private ones hidden by default.
func (m *Memory) Facts(includePrivate bool) []*Fact {
	result := make([]*Fact, 0)
	for _, f := range m.facts {
		if includePrivate || !f.Private {
			result = append(result, f)
		}
	}
	return result
}

// Prompt compiles the current state into an LLM-ready block of ~budget tokens.
// With query the facts are ranked by relevance; without it, newest first.
// Token cost is estimated at ~4 characters per token.
func (m *Memory) Prompt(query string, budget int) string {
	if budget <= 0 {
		budget = 800
	}
	header := "Current facts (stale values already superseded):"

	var facts []*Fact
	if query != "" {
		facts = m.RecallFacts(query, len(m.facts))
	} else {
		facts = m.currentFacts()
		sort.Slice(facts, func(i, j int) bool {
			return facts[i].Timestamp > facts[j].Timestamp
		})
	}

	used := len(header) / 4
	lines := make([]string, 0)
	for _, fact := range facts {
		cost := len(fact.Text)/4 + 2
		if len(lines) > 0 && used+cost > budget {
			break
		}
		lines = append(lines, "- "+fact.Text)
		used += cost
	}
	if len(lines) == 0 {
		return ""
	}
	return header + "\n" + strings.Join(lines, "\n")
}

// Save writes the memory to its Markdown file (or path). Returns an error if any.
func (m *Memory) Save(path string, includePrivate bool) error {
	target := path
	if target == "" {
		target = m.storePath
	}
	if target == "" {
		return fmt.Errorf("this memory is not file-bound; pass a path to Save")
	}
	if err := dumpTo(m, target, includePrivate); err != nil {
		return err
	}
	if m.storePath == "" {
		m.storePath = target
	}
	return nil
}

// --- internals ---

func (m *Memory) currentFacts() []*Fact {
	result := make([]*Fact, 0)
	for _, f := range m.facts {
		if f.Current() {
			result = append(result, f)
		}
	}
	return result
}

func (m *Memory) idf(token string) float64 {
	return math.Log((1+float64(m.docCount))/(1+float64(m.docFreq[token]))) + 1.0
}

func (m *Memory) topicSim(i, j int) float64 {
	if m.embed != nil {
		return cosine(m.vectors[i], m.vectors[j])
	}
	left := m.facts[i].Tokens
	right := m.facts[j].Tokens

	shared := make(map[string]struct{})
	for t := range left {
		if _, ok := right[t]; ok {
			shared[t] = struct{}{}
		}
	}
	if len(shared) == 0 {
		return 0
	}

	num := 0.0
	for t := range shared {
		num += m.idf(t)
	}
	denL := 0.0
	for t := range left {
		denL += m.idf(t)
	}
	denR := 0.0
	for t := range right {
		denR += m.idf(t)
	}
	den := denL
	if denR < den {
		den = denR
	}
	if den == 0 {
		return 0
	}
	return num / den
}

func (m *Memory) relevance(fact *Fact, queryTokens map[string]struct{}) float64 {
	if m.embed != nil {
		factIdx := -1
		for i, f := range m.facts {
			if f == fact {
				factIdx = i
				break
			}
		}
		if factIdx < 0 {
			return 0
		}
		factVec := m.vectors[factIdx]
		// We need the query vector but we don't store it; compute on the fly.
		// This is a slight inefficiency vs Python but acceptable for the API.
		queryText := tokensToText(queryTokens)
		qVec := m.embed(queryText)
		sim := cosine(factVec, qVec)
		if sim < 0 {
			return 0
		}
		return sim
	}
	shared := make(map[string]struct{})
	for t := range fact.Tokens {
		if _, ok := queryTokens[t]; ok {
			shared[t] = struct{}{}
		}
	}
	if len(shared) == 0 {
		return 0
	}
	num := 0.0
	for t := range shared {
		num += m.idf(t)
	}
	den := 0.0
	for t := range queryTokens {
		den += m.idf(t)
	}
	if den == 0 {
		return 0
	}
	return num / den
}

func (m *Memory) unindex(idx int) {
	fact := m.facts[idx]
	for token := range fact.Tokens {
		bucket, ok := m.postings[token]
		if ok {
			delete(bucket, idx)
		}
	}
}

func (m *Memory) maybeAutosave() {
	if m.autosave && m.storePath != "" {
		m.Save("", false) //nolint:errcheck
	}
}

func ptr[T int](v T) *T { return &v }

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func tokensToText(tokens map[string]struct{}) string {
	parts := make([]string, 0, len(tokens))
	for t := range tokens {
		parts = append(parts, t)
	}
	return strings.Join(parts, " ")
}
