package db

import (
	"path/filepath"
	"testing"
	"time"
)

func TestStoreOperations(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "ids.sqlite"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	rec := IDRecord{
		GUID:     "abc123",
		IMDB:     "tt0133093",
		TMDB:     "603",
		TVDB:     "",
		Title:    "The Matrix",
		Year:     1999,
		Type:     "movie",
		Complete: false,
	}
	action, err := st.UpsertID(rec)
	if err != nil || action != "new" {
		t.Fatalf("UpsertID new: action=%q err=%v", action, err)
	}

	rec.TVDB = "999"
	rec.Complete = true
	action, err = st.UpsertID(rec)
	if err != nil || action != "updated" {
		t.Fatalf("UpsertID updated: action=%q err=%v", action, err)
	}

	completed, err := st.CompletedGUIDs()
	if err != nil || !completed["abc123"] {
		t.Fatalf("CompletedGUIDs: %v err=%v", completed, err)
	}

	if err := st.AddURL("https://example.com/a.jpg"); err != nil {
		t.Fatalf("AddURL: %v", err)
	}
	ok, err := st.HasURL("https://example.com/a.jpg")
	if err != nil || !ok {
		t.Fatalf("HasURL: ok=%v err=%v", ok, err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	if err := st.SetLastRun("lib-1", now); err != nil {
		t.Fatalf("SetLastRun: %v", err)
	}
	got, found, err := st.GetLastRun("lib-1")
	if err != nil || !found || !got.Equal(now) {
		t.Fatalf("GetLastRun: got=%v found=%v err=%v", got, found, err)
	}
}
