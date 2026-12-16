// Package changemap builds a hierarchical, collapsed-by-default map of a
// change (base..target) or of one revision: areas, projects, files and
// symbols, bundled edges between them, the runtime wiring between services,
// clusters of related changed code, folds for edits a reviewer can skip
// (relabels, moves, renames, formatting), and the unchanged files that
// reference a changed name (≈). It is deterministic, read-only and writes no
// prose: every label is a path, a name or a count.
package changemap

// Schema identifies the map format.
const Schema = "codeeval.map/v1"

// Lenses.
const (
	LensChange  = "change"
	LensExplore = "explore"
)

// Node kinds, from the top of the hierarchy down.
const (
	KindGroup   = "group"
	KindArea    = "area"
	KindProject = "project"
	KindFile    = "file"
	KindSymbol  = "symbol"
)

// Map is the whole map.
type Map struct {
	Schema     string    `json:"schema"`
	Tool       string    `json:"tool"`
	Repository string    `json:"repository"`
	Lens       string    `json:"lens"`
	Base       *Rev      `json:"base,omitempty"`
	Target     Rev       `json:"target"`
	Nodes      []*Node   `json:"nodes"`
	Edges      []*Edge   `json:"edges"`
	Hunks      []*Hunk   `json:"hunks,omitempty"`
	Clusters   []*Group  `json:"clusters,omitempty"`
	Folds      []*Group  `json:"folds,omitempty"`
	Uncharted  []string  `json:"uncharted"` // hunk ids no cluster or fold claimed
	Wiring     []*Wire   `json:"wiring,omitempty"`
	Callers    []*Caller `json:"unchangedCallers,omitempty"`
	Views      *Views    `json:"views,omitempty"`
	Stats      Stats     `json:"stats"`
	Notes      []string  `json:"notes"` // fidelity statements, fixed text
}

// Rev is a resolved revision.
type Rev struct {
	Ref    string `json:"ref"`
	Commit string `json:"commit"`
}

// Node is one box in the hierarchy. Parent is "" for a top-level node.
type Node struct {
	ID       string   `json:"id"`
	Kind     string   `json:"kind"`
	Parent   string   `json:"parent,omitempty"`
	Label    string   `json:"label"`
	Path     string   `json:"path,omitempty"`
	Lang     string   `json:"lang,omitempty"`
	Class    string   `json:"class,omitempty"`
	Status   string   `json:"status,omitempty"` // file or symbol status in the change
	Line     int      `json:"line,omitempty"`   // a symbol's (or first hunk's) line at the target
	Added    int      `json:"added,omitempty"`
	Deleted  int      `json:"deleted,omitempty"`
	Changed  bool     `json:"changed"`
	Context  bool     `json:"context,omitempty"` // unchanged, drawn only on request
	Clusters []string `json:"clusters,omitempty"`
	Folds    []string `json:"folds,omitempty"`
	Size     int      `json:"size,omitempty"` // lines (files) or files (groups), for the explore lens
}

// Edge statuses.
const (
	EdgeAdded   = "added"
	EdgeRemoved = "removed"
	EdgeSame    = "same"
)

// Edge kinds.
const (
	EdgeRef   = "ref"   // a file uses a name another file declares, within the unit graph
	EdgeEvent = "event" // a publisher constructs an event a subscriber's function receives
	EdgeHTTP  = "http"  // a client hook names an HTTP function
	EdgeTest  = "test"  // a test hunk attached to its subject
)

// Edge is a directed edge between two nodes at the lowest level known (file
// or symbol). The page bundles edges between whatever is visible.
type Edge struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Kind   string `json:"kind"`
	Status string `json:"status"`
	Label  string `json:"label,omitempty"` // the name behind it
	Count  int    `json:"count"`
}

// Hunk is one paired edit in one file. Old and New are inclusive line
// ranges; an empty side has End < Start.
type Hunk struct {
	ID      string   `json:"id"`
	File    string   `json:"file"` // target path, or the base path for a deleted file
	Old     [2]int   `json:"old"`
	New     [2]int   `json:"new"`
	Added   int      `json:"added"`
	Deleted int      `json:"deleted"`
	Symbols []string `json:"symbols,omitempty"` // symbol node ids it touches (innermost)
	Owner   string   `json:"owner"`             // cluster or fold id; "" = uncharted
	Pairs   []string `json:"pairs,omitempty"`   // substitution pairs, for a relabel hunk

	file    *fileInfo
	oldToks []string
	newToks []string
	idents  map[string]bool // identifier tokens on its changed lines, both sides
}

// Group is a cluster or a fold: a set of hunks a reviewer reads (cluster)
// or skims (fold) together.
type Group struct {
	ID      string   `json:"id"`
	Kind    string   `json:"kind"` // cluster | relabel | moved | renamed | formatting | docs
	Label   string   `json:"label"`
	Hunks   []string `json:"hunks"`
	Files   []string `json:"files"`
	Symbols []string `json:"symbols,omitempty"`
	Tests   []string `json:"tests,omitempty"` // test hunks attached to this cluster
	Areas   []string `json:"areas,omitempty"`
	Pairs   []string `json:"pairs,omitempty"` // relabel: "old → new"
	Added   int      `json:"added"`
	Deleted int      `json:"deleted"`
	Pure    *bool    `json:"pure,omitempty"` // relabel: every hunk re-verified as pairs only
}

// Wire is one runtime link: an event and its publishers and subscribers, or
// an HTTP function and the client hooks that name it.
type Wire struct {
	Kind        string `json:"kind"` // event | http
	Name        string `json:"name"`
	Status      string `json:"status"` // added | removed | same (per link, see Links)
	Links       []Link `json:"links"`
	Publishers  []Site `json:"publishers,omitempty"`
	Subscribers []Site `json:"subscribers,omitempty"`
}

// Link is one publisher → subscriber (or client → function) pair.
type Link struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Status string `json:"status"`
}

// Site is a file position.
type Site struct {
	File string `json:"file"`
	Line int    `json:"line,omitempty"`
}

// Caller lists the unchanged files at the target that use a changed name
// (≈: name-based, no type resolution).
type Caller struct {
	Name    string `json:"name"`
	Symbol  string `json:"symbol,omitempty"`  // symbol node id, when the name is a changed symbol
	Asked   bool   `json:"asked,omitempty"`   // named with --refs
	Count   int    `json:"count"`             // files using the name
	Bounded *int   `json:"bounded,omitempty"` // of those, files whose unit is the declaring unit or has a graph edge to it
	// Qualified, for a member: of those, files that also use its type's name.
	Qualified *int   `json:"qualified,omitempty"`
	Sample    []Site `json:"sample"`
}

// Stats are the map's headline numbers.
type Stats struct {
	Files           int            `json:"files"`
	Hunks           int            `json:"hunks"`
	LinesAdded      int            `json:"linesAdded"`
	LinesDeleted    int            `json:"linesDeleted"`
	Clusters        int            `json:"clusters"`
	Folds           int            `json:"folds"`
	FoldedHunks     int            `json:"foldedHunks"`
	Uncharted       int            `json:"uncharted"`
	ImpureFoldHunks int            `json:"impureFoldHunks"`
	FirstScreen     int            `json:"firstScreenBoxes"`
	MaxDepth        int            `json:"maxDepth"` // expansions from the first screen to the deepest changed symbol
	Wiring          map[string]int `json:"wiring,omitempty"`
	Nodes           int            `json:"nodes"`
	Edges           int            `json:"edges"`
}
