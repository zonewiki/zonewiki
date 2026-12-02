// Package semantic is the semantic index: a wiki's page sections and tasks
// as vectors of an embedding model, kept fresh in the background and
// searched by meaning. It knows no wiki: what it needs of one comes in a
// Source, which the wiki makes (Wiki.SemanticSource), and the wiki's search
// fuses its hits with BM25's. Start at Index, NewIndex and SearchWhere, and
// at Source and Embedder (embed.go), whose opening comment says how it
// works.
package semantic
