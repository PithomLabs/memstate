package memstate

// Config holds optional parameters for New().
type Config struct {
	// SupersedeThreshold is how much two statements must overlap in topic (0..1)
	// for the newer one to replace the older. Lower = more aggressive supersession.
	// Default: 0.55.
	SupersedeThreshold float64

	// Weights blends (relevance, recency, reinforcement) used to rank recall.
	// Default: [0.6, 0.25, 0.15].
	Weights [3]float64

	// Embed is an optional function that maps text to a unit vector.
	// When set, topic matching and relevance use cosine similarity of embeddings
	// instead of lexical IDF overlap.
	Embed func(string) []float64

	// Semantic enables the built-in zero-dependency HashingEmbedder.
	// Ignored if Embed is already set.
	Semantic bool
}

func (c Config) withDefaults() Config {
	if c.SupersedeThreshold == 0 {
		c.SupersedeThreshold = 0.55
	}
	if c.Weights == [3]float64{} {
		c.Weights = [3]float64{0.6, 0.25, 0.15}
	}
	return c
}

// AddOption configures a single call to Add.
type AddOption func(*addOpts)

type addOpts struct {
	Timestamp float64
	Source    string
	Private   bool
	Reinforce bool // default true
}

func defaultAddOpts() addOpts {
	return addOpts{Reinforce: true}
}

// WithTimestamp sets an explicit timestamp (Unix seconds) for the fact.
func WithTimestamp(t float64) AddOption {
	return func(o *addOpts) { o.Timestamp = t }
}

// WithSource attaches a source label (e.g. a dialogue turn ID) to the fact.
func WithSource(s string) AddOption {
	return func(o *addOpts) { o.Source = s }
}

// WithPrivate marks the fact as private: stored but never surfaced or written to disk.
func WithPrivate(p bool) AddOption {
	return func(o *addOpts) { o.Private = p }
}

// WithReinforce controls whether supersession should bump the reinforcement count.
// Default is true. Pass false when replaying history that should not trigger
// supersession scoring.
func WithReinforce(r bool) AddOption {
	return func(o *addOpts) { o.Reinforce = r }
}
