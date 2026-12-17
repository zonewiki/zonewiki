package tasks

import (
	"bytes"
	"encoding/gob"
	"os"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/taskmodel"
)

// The records saved for a task archive before Owner was a struct (format
// "4", the owner a string) are not read: the archive is read again and its
// records saved anew. Seen failing while the version was still "4".
func TestArchiveDocsSavedBeforeTheOwnerStructAreReadAgain(t *testing.T) {
	tk := testTasks(t, nil)
	tk.WriteIndexFiles = true
	shared := taskmodel.SharedOwner()
	path := tk.TaskFiles.PathIn(shared, "work", "closed-2025-01.json")
	docs := []*TaskRecord{{Task: &access.Task{ID: "a1", Title: "Archived", Owner: shared}, Path: path, Sum: "s"}}
	tk.SaveArchiveDocs(path, "stamp", docs)
	if got, ok := tk.archiveDocs(path, shared, "stamp"); !ok || len(got) != 1 || got[0].Task.Owner != shared {
		t.Fatalf("the saved records aren't read back: %v %v", got, ok)
	}
	file := tk.ArchiveDocsPath(path)
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var saved savedTaskDocs
	if err := gob.NewDecoder(bytes.NewReader(b)).Decode(&saved); err != nil {
		t.Fatal(err)
	}
	saved.Version = "4"
	var old bytes.Buffer
	if err := gob.NewEncoder(&old).Encode(saved); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, old.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := tk.archiveDocs(path, shared, "stamp"); ok {
		t.Error("records saved in format 4, before Owner was a struct, are read")
	}
}
