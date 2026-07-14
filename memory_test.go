package memstate

import (
	"strings"
	"testing"
)

func TestSupersedesStaleValue(t *testing.T) {
	m := New()
	m.Add("I prefer aisle seats on flights", WithTimestamp(1))
	m.Add("Actually I now prefer window seats on flights", WithTimestamp(2))
	state := m.State()

	hasWindow := false
	hasAisle := false
	for _, s := range state {
		if strings.Contains(s, "window") {
			hasWindow = true
		}
		if strings.Contains(s, "aisle") {
			hasAisle = true
		}
	}
	if !hasWindow {
		t.Error("expected 'window' in state")
	}
	if hasAisle {
		t.Error("stale 'aisle' should not appear in state")
	}

	recall := m.Recall("which seat do I like?", 5)
	if len(recall) == 0 || !strings.Contains(strings.ToLower(recall[0]), "window") {
		t.Errorf("recall should return window fact, got: %v", recall)
	}
}

func TestUnrelatedFactsCoexist(t *testing.T) {
	m := New()
	m.Add("I prefer window seats", WithTimestamp(1))
	m.Add("I like quiet hotels near parks", WithTimestamp(2))
	state := m.State()

	hasWindow := false
	hasHotels := false
	for _, s := range state {
		if strings.Contains(s, "window") {
			hasWindow = true
		}
		if strings.Contains(s, "hotels") {
			hasHotels = true
		}
	}
	if !hasWindow || !hasHotels {
		t.Errorf("both facts should coexist, got: %v", state)
	}
	if m.Len() != 2 {
		t.Errorf("expected 2 current facts, got %d", m.Len())
	}
}

func TestPrivateFactsNeverSurface(t *testing.T) {
	m := New()
	m.Add("My favourite city is Lisbon", WithTimestamp(1))
	m.Add("My passport number is 123-45-6789", WithTimestamp(2), WithPrivate(true))

	state := m.State()
	for _, s := range state {
		if strings.Contains(strings.ToLower(s), "passport") {
			t.Error("private fact should not appear in state")
		}
	}

	recall := m.Recall("what is my passport number", 5)
	for _, s := range recall {
		if strings.Contains(strings.ToLower(s), "passport") {
			t.Error("private fact should not surface in recall")
		}
	}
}

func TestForgetRemovesFact(t *testing.T) {
	m := New()
	m.Add("I live in Rome", WithTimestamp(1))
	n := m.Forget("Rome")
	if n != 1 {
		t.Errorf("expected Forget to remove 1 fact, got %d", n)
	}
	state := m.State()
	if len(state) != 0 {
		t.Errorf("expected empty state after Forget, got %v", state)
	}
}

func TestReinforcementCountsUpdates(t *testing.T) {
	m := New()
	m.Add("I prefer tea", WithTimestamp(1))
	m.Add("I still prefer tea over coffee", WithTimestamp(2))

	facts := m.RecallFacts("drink", 5)
	for _, f := range facts {
		if strings.Contains(f.Text, "tea") {
			if f.Reinforce < 2 {
				t.Errorf("expected reinforce >= 2 for tea fact, got %d", f.Reinforce)
			}
			return
		}
	}
	t.Error("expected to find tea fact in recall")
}

func TestSemanticModeUsesEmbeddings(t *testing.T) {
	alphabet := "abcdefghijklmnopqrstuvwxyz "
	embed := func(text string) []float64 {
		vec := make([]float64, len(alphabet))
		for _, ch := range strings.ToLower(text) {
			idx := strings.IndexRune(alphabet, ch)
			if idx >= 0 {
				vec[idx] += 1.0
			}
		}
		return vec
	}

	m := New(Config{
		SupersedeThreshold: 0.9,
		Embed:              embed,
	})
	m.Add("hotel preference: quiet rooms", WithTimestamp(1))
	m.Add("hotel preference: quiet rooms away from elevators", WithTimestamp(2))

	if m.Len() != 1 {
		t.Errorf("expected 1 current fact after supersession, got %d", m.Len())
	}
	state := m.State()
	if len(state) == 0 || !strings.Contains(state[0], "elevators") {
		t.Errorf("expected elevators fact to survive, got %v", state)
	}
}

func TestBuiltinSemanticModeMatchesMorphology(t *testing.T) {
	m := New(Config{Semantic: true})
	m.Add("I go running every morning", WithTimestamp(1))
	m.Add("I sold my old bicycle", WithTimestamp(1))

	hits := m.Recall("how much do you run?", 1)
	if len(hits) == 0 || !strings.Contains(hits[0], "running") {
		t.Errorf("expected 'running' fact, got: %v", hits)
	}
}
