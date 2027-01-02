package kv

import "testing"

func TestApplySequence(t *testing.T) {
	s := New()
	steps := []Command{Put("a", "1"), Put("b", "2"), Put("a", "3"), Delete("b")}
	if err := s.Apply(1, nil); err != nil { // leader no-op
		t.Fatal(err)
	}
	for i, c := range steps {
		data, err := c.Encode()
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Apply(uint64(i+2), data); err != nil {
			t.Fatal(err)
		}
	}
	if v, _ := s.Get("a"); v != "3" {
		t.Errorf("a = %q, want 3", v)
	}
	if _, ok := s.Get("b"); ok {
		t.Error("b should be deleted")
	}
	if s.Applied() != 5 {
		t.Errorf("applied = %d, want 5", s.Applied())
	}
}

func TestApplyRejectsOutOfOrderAndGarbage(t *testing.T) {
	s := New()
	if err := s.Apply(2, nil); err == nil {
		t.Error("expected an error for a skipped index")
	}
	if err := s.Apply(1, []byte("{not json")); err == nil {
		t.Error("expected a decode error")
	}
	if _, err := (Command{Op: "drop", Key: "k"}).Encode(); err == nil {
		t.Error("expected an unknown-op error")
	}
	if _, err := Put("", "v").Encode(); err == nil {
		t.Error("expected an empty-key error")
	}
}
