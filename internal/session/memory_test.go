package session

import (
	"context"
	"os"
	"testing"
)

// The web version runs with no session folder: nothing may be written and
// every action must still work from memory.
func TestInMemorySessionWritesNothing(t *testing.T) {
	dir := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(old)
	var s *Session
	s, err = New("", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Current(); err != nil {
		t.Fatal(err)
	}
	if r, err := s.Say(context.Background(), "blast beat at 200"); err != nil || r.Take == nil {
		t.Fatalf("chat: %v %+v", err, r)
	}
	if _, err := s.EditHit(0, 0, "china", false, "toggle"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyInPlace([]byte(`{"tempo":180}`)); err != nil {
		t.Fatal(err)
	}
	if err := s.Rate(2, 1, "nice"); err != nil {
		t.Fatal(err)
	}
	snap, err := s.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.NewSession(); err != nil {
		t.Fatal(err)
	}
	if err := s.Restore(snap); err != nil {
		t.Fatal(err)
	}
	if tk, err := s.TakeByID(2); err != nil || tk.Result == nil {
		t.Fatalf("take 2 after restore: %v", err)
	}
	if ents, _ := os.ReadDir(dir); len(ents) > 0 {
		t.Fatalf("in-memory session wrote %d files, first %s", len(ents), ents[0].Name())
	}
}
