// What the wiki hands the semantic index (go/internal/semantic): its
// pages on disk and their texts as embedded, its tasks, the settings'
// floor; the index that ZONE_SEMANTIC_SEARCH or --semantic-test asks for,
// and how content search works now, for the search dialog.

package wiki

import (
	"math"
	"os"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/semantic"
	"zonewiki/internal/tasksyntax"
)

// SemanticSource: what the semantic index is handed of the wiki. Each is
// asked when the index needs it, so a page saved, a task changed or a
// reload of the settings is seen.
func (wk *Wiki) SemanticSource() semantic.Source {
	return semantic.Source{Files: wk.semanticFiles, ReadText: pagefiles.ReadText, Text: wk.SemanticText,
		TaskRefs: tasksyntax.TaskRefRE.MatchString, Tasks: wk.semanticTasks, MinScore: wk.semanticMinScore}
}

// semanticMinScore: the settings file's semantic-min-score as the settings
// are now; nil when it isn't set (the model's floor holds).
func (wk *Wiki) semanticMinScore() *float64 {
	if s := wk.Settings(); s != nil {
		return s.SemanticMinScore
	}
	return nil
}

// semanticFiles: the wiki's pages that are on disk, by slug, and their
// slugs in the order IterPages gives them. It touches no index state.
func (wk *Wiki) semanticFiles() (map[string]semantic.File, []string) {
	current := map[string]semantic.File{}
	var order []string
	for _, p := range wk.IterPages() {
		st, err := os.Stat(p.Path)
		if err != nil {
			continue
		}
		current[p.Slug] = semantic.File{Path: p.Path, Mtime: semantic.MtimeSeconds(st.ModTime())}
		order = append(order, p.Slug)
	}
	return current, order
}

// semanticTasks: every task for the index, each embedded as its
// search text (title, notes and #tags).
func (wk *Wiki) semanticTasks() []semantic.Task {
	docs := wk.TaskSearchDocs()
	out := make([]semantic.Task, len(docs))
	for i, d := range docs {
		out[i] = semantic.Task{ID: d.TaskID(), Hash: d.Tk.sem, Text: func() string { text, _ := d.TaskText(); return text }}
	}
	return out
}

// SemanticFromEnv: the index ZONE_SEMANTIC_SEARCH asks for, its worker not
// started, or nil (keywords only). A bad setting is logged, not fatal; the
// model is loaded (and, where its files are missing, downloaded) when the
// index first embeds.
func (wk *Wiki) SemanticFromEnv(getenv func(string) string) *semantic.Index {
	model, err := semantic.ParseSpec(getenv("ZONE_SEMANTIC_SEARCH"))
	if err != nil {
		semantic.Logf("%v", err)
		return nil
	}
	if model == "" {
		return nil
	}
	emb := semantic.NewModelEmbedder(semantic.ModelDir(getenv))
	semantic.Logf("semantic search on, model %s", emb.Name())
	return semantic.NewIndex(emb, wk.StatePath("index", "embeddings.json"),
		wk.SemanticSource(), math.NaN(), math.NaN(), math.NaN(), semantic.RelatedMinChars)
}

// SemanticStatus: how content search works now, for the search dialog:
// "on" (by keywords and meaning), "indexing" (the wiki isn't embedded
// yet), "failed" (the model fails) or "off" (ZONE_SEMANTIC_SEARCH off).
// The last three search by keywords only.
func (wk *Wiki) SemanticStatus() string {
	switch {
	case wk.Semantic == nil:
		return "off"
	case wk.Semantic.Failing():
		return "failed"
	case wk.Semantic.Ready():
		return "on"
	}
	return "indexing"
}

// semanticForTest: the index --semantic-test's spec asks for
// (semantic.ForTest), its cache file the wiki's.
func (wk *Wiki) semanticForTest(spec string) (*semantic.Index, error) {
	return semantic.ForTest(spec, wk.StatePath("index", "embeddings.json"), wk.SemanticSource())
}
