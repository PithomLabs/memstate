package memstate

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var headerLines = []string{
	"# mnem",
	"",
	"<!-- mnem:v1 · this file IS the memory. Add a line to teach it, delete a line",
	"     to forget, edit a line to correct it: mnem reloads your changes as the",
	"     new truth. Nested ~~struck~~ lines are superseded history. -->",
	"",
}

var currentRe = regexp.MustCompile(`^- (?:\[(private)\]\s*)?(.+?)(?:\s*<!--\s*t=([0-9.eE+]+)\s*-->)?\s*$`)
var historyRe = regexp.MustCompile(`^(?:\s{2,}|\t)- ~~(.+?)~~(?:\s*<!--\s*t=([0-9.eE+]+)[^>]*-->)?\s*$`)

func parseTimestamp(raw string) *float64 {
	if raw == "" {
		return nil
	}
	f, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return nil
	}
	return &f
}

type block struct {
	private bool
	text    string
	ts      *float64
	history []historyItem
}

type historyItem struct {
	text string
	ts   *float64
}

// loadInto replays a memory file into memory. Returns the number of facts loaded.
func loadInto(memory *Memory, path string) (int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}

	blocks := make([]block, 0)
	var current *block

	for _, line := range strings.Split(string(data), "\n") {
		if histMatch := historyRe.FindStringSubmatch(line); histMatch != nil && current != nil {
			ts := parseTimestamp(histMatch[2])
			current.history = append(current.history, historyItem{
				text: strings.TrimSpace(histMatch[1]),
				ts:   ts,
			})
			continue
		}
		if curMatch := currentRe.FindStringSubmatch(line); curMatch != nil {
			ts := parseTimestamp(curMatch[3])
			current = &block{
				private: curMatch[1] != "",
				text:    strings.TrimSpace(curMatch[2]),
				ts:      ts,
				history: make([]historyItem, 0),
			}
			blocks = append(blocks, *current)
		}
	}

	// Collect all known timestamps to auto-assign timestamps to hand-added lines.
	known := make([]float64, 0)
	for _, b := range blocks {
		if b.ts != nil {
			known = append(known, *b.ts)
		}
		for _, h := range b.history {
			if h.ts != nil {
				known = append(known, *h.ts)
			}
		}
	}
	auto := 0.0
	for _, k := range known {
		if k > auto {
			auto = k
		}
	}
	nextAuto := func() float64 {
		auto += 1.0
		return auto
	}

	loaded := 0
	for i := range blocks {
		b := &blocks[i]
		historyIDs := make([]int, 0)
		for _, item := range b.history {
			ts := float64(0)
			if item.ts != nil {
				ts = *item.ts
			} else {
				ts = nextAuto()
			}
			idx := memory.Add(item.text, WithTimestamp(ts), WithReinforce(false))
			if idx != nil {
				historyIDs = append(historyIDs, *idx)
				loaded++
			}
		}

		ts := float64(0)
		if b.ts != nil {
			ts = *b.ts
		} else {
			ts = nextAuto()
		}
		opts := []AddOption{WithTimestamp(ts), WithReinforce(true)}
		if b.private {
			opts = append(opts, WithPrivate(true))
		}
		idx := memory.Add(b.text, opts...)
		if idx == nil {
			continue
		}
		loaded++

		// Nesting in the file is an explicit supersession statement — honor it
		// even where lexical overlap alone would not have triggered it.
		for _, hid := range historyIDs {
			fact := memory.facts[hid]
			if fact.SupersededBy == nil {
				fact.SupersededBy = idx
				memory.unindex(hid)
			}
		}
	}

	return loaded, nil
}

// dumpTo writes memory to path in the mnem:v1 Markdown format.
func dumpTo(memory *Memory, path string, includePrivate bool) error {
	facts := memory.facts

	// Group superseded facts under the current fact that ended their chain.
	chains := make(map[int][]int)
	for idx, fact := range facts {
		if fact.Removed || fact.SupersededBy == nil {
			continue
		}
		terminal := idx
		for facts[terminal].SupersededBy != nil {
			terminal = *facts[terminal].SupersededBy
		}
		if !facts[terminal].Removed {
			chains[terminal] = append(chains[terminal], idx)
		}
	}

	// Build output lines.
	lines := make([]string, len(headerLines))
	copy(lines, headerLines)

	// Sort indices by timestamp for stable output.
	indices := make([]int, len(facts))
	for i := range indices {
		indices[i] = i
	}
	sort.Slice(indices, func(i, j int) bool {
		return facts[indices[i]].Timestamp < facts[indices[j]].Timestamp
	})

	for _, idx := range indices {
		fact := facts[idx]
		if fact.Removed || fact.SupersededBy != nil {
			continue
		}
		if fact.Private && !includePrivate {
			continue
		}
		marker := ""
		if fact.Private {
			marker = "[private] "
		}
		lines = append(lines, fmt.Sprintf("- %s%s <!-- t=%.6f -->", marker, fact.Text, fact.Timestamp))

		// Write superseded history.
		historyIndices := chains[idx]
		sort.Slice(historyIndices, func(i, j int) bool {
			return facts[historyIndices[i]].Timestamp < facts[historyIndices[j]].Timestamp
		})
		for _, hid := range historyIndices {
			older := facts[hid]
			if older.Removed || (older.Private && !includePrivate) {
				continue
			}
			lines = append(lines, fmt.Sprintf("  - ~~%s~~ <!-- t=%.6f superseded -->", older.Text, older.Timestamp))
		}
	}

	output := strings.Join(lines, "\n") + "\n"
	return os.WriteFile(path, []byte(output), 0644)
}

// Open creates or opens a Markdown-backed memory: the file IS the database.
// Loads existing facts, then keeps the file in sync after every Add and Forget
// (unless autosave is false). Edit the file by hand and re-open it: your edits
// are the new truth.
func Open(path string, cfg ...Config) (*Memory, error) {
	memory := New(cfg...)
	memory.storePath = path

	if _, err := os.Stat(path); err == nil {
		if _, err := loadInto(memory, path); err != nil {
			return nil, fmt.Errorf("loading memory from %s: %w", path, err)
		}
	}

	memory.autosave = true
	if err := memory.Save("", false); err != nil {
		return nil, fmt.Errorf("initial save of %s: %w", path, err)
	}
	return memory, nil
}
