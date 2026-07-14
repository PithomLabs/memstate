package memstate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func tmpPath(t *testing.T, name string) string {
	t.Helper()
	dir := t.TempDir()
	return filepath.Join(dir, name)
}

func TestRoundtripPreservesStateAndHistory(t *testing.T) {
	path := tmpPath(t, "memory.md")
	m, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	m.Add("I prefer aisle seats on flights", WithTimestamp(1))
	m.Add("Actually I now prefer window seats on flights", WithTimestamp(2))
	m.Add("I like quiet hotels near parks", WithTimestamp(3))

	data, _ := os.ReadFile(path)
	text := string(data)
	if !strings.Contains(text, "~~I prefer aisle seats on flights~~") {
		t.Error("expected strikethrough history in file")
	}

	m2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s1 := m.State()
	s2 := m2.State()
	if len(s1) != len(s2) {
		t.Errorf("state mismatch: %v vs %v", s1, s2)
	}
	for _, s := range s2 {
		if strings.Contains(strings.ToLower(s), "aisle") {
			t.Error("stale aisle fact should stay superseded after reload")
		}
	}
}

func TestHumanEditBecomesTheNewTruth(t *testing.T) {
	path := tmpPath(t, "memory.md")
	m, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	m.Add("I live in Rome", WithTimestamp(1))

	// Append a hand-written line (no timestamp comment)
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0644)
	f.WriteString("- I now live in Milan\n")
	f.Close()

	m2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	state := m2.State()
	hasMilan := false
	hasRome := false
	for _, s := range state {
		if strings.Contains(s, "Milan") {
			hasMilan = true
		}
		if strings.Contains(s, "Rome") {
			hasRome = true
		}
	}
	if !hasMilan {
		t.Error("Milan should be in state after human edit")
	}
	if hasRome {
		t.Error("Rome should be superseded by human edit")
	}
}

func TestDeletingAForget(t *testing.T) {
	path := tmpPath(t, "memory.md")
	m, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	m.Add("My favourite colour is green", WithTimestamp(1))
	m.Add("I play tennis on Sundays", WithTimestamp(2))

	// Remove the tennis line from the file
	data, _ := os.ReadFile(path)
	lines := strings.Split(string(data), "\n")
	kept := make([]string, 0)
	for _, line := range lines {
		if !strings.Contains(line, "tennis") {
			kept = append(kept, line)
		}
	}
	os.WriteFile(path, []byte(strings.Join(kept, "\n")+"\n"), 0644)

	m2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	state := m2.State()
	hasTennis := false
	hasGreen := false
	for _, s := range state {
		if strings.Contains(s, "tennis") {
			hasTennis = true
		}
		if strings.Contains(s, "green") {
			hasGreen = true
		}
	}
	if hasTennis {
		t.Error("tennis fact should be gone after deleting its line")
	}
	if !hasGreen {
		t.Error("green fact should remain")
	}
}

func TestPrivateFactsStayOutOfTheFile(t *testing.T) {
	path := tmpPath(t, "memory.md")
	m, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	m.Add("My passport number is 123-45-6789", WithPrivate(true))

	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), "passport") {
		t.Error("private fact should not be written to disk")
	}
}

func TestPromptRespectsBudget(t *testing.T) {
	m := New()
	for i := 0; i < 50; i++ {
		m.Add("distinct fact number "+string(rune('0'+i%10))+" about topic"+string(rune('A'+i%26)),
			WithTimestamp(float64(i)), WithReinforce(false))
	}
	block := m.Prompt("", 60)
	if !strings.HasPrefix(block, "Current facts") {
		t.Error("prompt should start with header")
	}
	count := strings.Count(block, "\n- ")
	if count == 0 || count >= 15 {
		t.Errorf("expected truncation, got %d lines", count)
	}
	fullBlock := m.Prompt("", 10000)
	fullCount := strings.Count(fullBlock, "\n- ")
	if fullCount != 50 {
		t.Errorf("expected 50 lines with large budget, got %d", fullCount)
	}
}
