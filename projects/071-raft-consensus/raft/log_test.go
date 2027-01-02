package raft

import (
	"slices"
	"testing"
)

// ents builds entries with consecutive indexes starting at 1, one per term.
func ents(terms ...uint64) []Entry {
	out := make([]Entry, len(terms))
	for i, t := range terms {
		out[i] = Entry{Index: uint64(i + 1), Term: t}
	}
	return out
}

func termsOf(l *raftLog) []uint64 {
	var out []uint64
	for _, e := range l.entries[1:] {
		out = append(out, e.Term)
	}
	return out
}

func mustLog(t *testing.T, terms ...uint64) *raftLog {
	t.Helper()
	l, err := newLog(ents(terms...), 0)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestNewLogRejectsCorruptState(t *testing.T) {
	cases := map[string]struct {
		ents   []Entry
		commit uint64
	}{
		"gap":               {[]Entry{{Index: 1, Term: 1}, {Index: 3, Term: 1}}, 0},
		"term goes down":    {[]Entry{{Index: 1, Term: 2}, {Index: 2, Term: 1}}, 0},
		"commit past end":   {ents(1, 1), 3},
		"starts at index 2": {[]Entry{{Index: 2, Term: 1}}, 0},
	}
	for name, tc := range cases {
		if _, err := newLog(tc.ents, tc.commit); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestIsUpToDate(t *testing.T) {
	l := mustLog(t, 1, 2, 2) // last index 3, last term 2
	cases := []struct {
		index, term uint64
		want        bool
	}{
		{3, 2, true},  // identical
		{4, 2, true},  // same term, longer
		{2, 2, false}, // same term, shorter
		{1, 3, true},  // higher term wins even if shorter
		{9, 1, false}, // lower term loses even if longer
	}
	for _, tc := range cases {
		if got := l.isUpToDate(tc.index, tc.term); got != tc.want {
			t.Errorf("isUpToDate(%d, %d) = %v, want %v", tc.index, tc.term, got, tc.want)
		}
	}
}

func TestMaybeAppend(t *testing.T) {
	cases := []struct {
		name            string
		prevIdx, prevT  uint64
		incoming        []Entry
		leaderCommit    uint64
		wantOK          bool
		wantLastNew     uint64
		wantTerms       []uint64
		wantCommit      uint64
		wantUnstableMin uint64
	}{
		{
			name: "prev mismatch", prevIdx: 2, prevT: 3,
			wantOK: false, wantTerms: []uint64{1, 2, 2}, wantUnstableMin: 4,
		},
		{
			name: "prev beyond end", prevIdx: 5, prevT: 2,
			wantOK: false, wantTerms: []uint64{1, 2, 2}, wantUnstableMin: 4,
		},
		{
			name: "heartbeat advances commit", prevIdx: 3, prevT: 2, leaderCommit: 2,
			wantOK: true, wantLastNew: 3, wantTerms: []uint64{1, 2, 2}, wantCommit: 2, wantUnstableMin: 4,
		},
		{
			name: "commit limited to last new entry", prevIdx: 1, prevT: 1, leaderCommit: 9,
			wantOK: true, wantLastNew: 1, wantTerms: []uint64{1, 2, 2}, wantCommit: 1, wantUnstableMin: 4,
		},
		{
			name: "append at tail", prevIdx: 3, prevT: 2,
			incoming: []Entry{{Index: 4, Term: 3}, {Index: 5, Term: 3}},
			wantOK:   true, wantLastNew: 5, wantTerms: []uint64{1, 2, 2, 3, 3}, wantUnstableMin: 4,
		},
		{
			name: "duplicate is a no-op", prevIdx: 1, prevT: 1,
			incoming: []Entry{{Index: 2, Term: 2}},
			wantOK:   true, wantLastNew: 2, wantTerms: []uint64{1, 2, 2}, wantUnstableMin: 4,
		},
		{
			name: "conflict truncates", prevIdx: 1, prevT: 1,
			incoming: []Entry{{Index: 2, Term: 2}, {Index: 3, Term: 4}},
			wantOK:   true, wantLastNew: 3, wantTerms: []uint64{1, 2, 4}, wantUnstableMin: 3,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			l := mustLog(t, 1, 2, 2)
			lastNew, ok := l.maybeAppend(tc.prevIdx, tc.prevT, tc.leaderCommit, tc.incoming)
			if ok != tc.wantOK || lastNew != tc.wantLastNew {
				t.Fatalf("got (%d, %v), want (%d, %v)", lastNew, ok, tc.wantLastNew, tc.wantOK)
			}
			if got := termsOf(l); !slices.Equal(got, tc.wantTerms) {
				t.Errorf("terms = %v, want %v", got, tc.wantTerms)
			}
			if l.committed != tc.wantCommit {
				t.Errorf("commit = %d, want %d", l.committed, tc.wantCommit)
			}
			if l.unstable != tc.wantUnstableMin {
				t.Errorf("unstable = %d, want %d", l.unstable, tc.wantUnstableMin)
			}
		})
	}
}

func TestMaybeAppendRefusesToOverwriteCommitted(t *testing.T) {
	l := mustLog(t, 1, 1)
	l.commitTo(2)
	defer func() {
		if recover() == nil {
			t.Fatal("expected a panic when a committed entry would be overwritten")
		}
	}()
	l.maybeAppend(1, 1, 0, []Entry{{Index: 2, Term: 5}})
}

func TestConflictHint(t *testing.T) {
	l := mustLog(t, 1, 2, 2, 2, 3)
	cases := []struct{ prev, wantIdx, wantTerm uint64 }{
		{9, 6, 0}, // too short: retry after our last entry
		{4, 2, 2}, // first index of term 2
		{5, 5, 3},
		{1, 1, 1},
	}
	for _, tc := range cases {
		i, term := l.conflictHint(tc.prev)
		if i != tc.wantIdx || term != tc.wantTerm {
			t.Errorf("conflictHint(%d) = (%d, %d), want (%d, %d)", tc.prev, i, term, tc.wantIdx, tc.wantTerm)
		}
	}
}

func TestLastIndexOfTerm(t *testing.T) {
	l := mustLog(t, 1, 2, 2, 4, 4)
	cases := []struct{ term, max, want uint64 }{
		{2, 5, 3},
		{2, 2, 2},
		{3, 5, 0}, // term not present
		{4, 3, 0}, // present only above max
		{1, 9, 1},
	}
	for _, tc := range cases {
		if got := l.lastIndexOfTerm(tc.term, tc.max); got != tc.want {
			t.Errorf("lastIndexOfTerm(%d, %d) = %d, want %d", tc.term, tc.max, got, tc.want)
		}
	}
}

func TestSliceDoesNotAlias(t *testing.T) {
	l := mustLog(t, 1, 1, 1)
	s := l.slice(2, 4)
	l.maybeAppend(1, 1, 0, []Entry{{Index: 2, Term: 9}, {Index: 3, Term: 9}})
	if s[0].Term != 1 || s[1].Term != 1 {
		t.Fatalf("slice was modified by a later truncation: %+v", s)
	}
}

func TestMemoryStorageSaveTruncatesAndRejectsGaps(t *testing.T) {
	s := NewMemoryStorage()
	if err := s.Save(&HardState{Term: 1}, ents(1, 1, 1)); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(nil, []Entry{{Index: 2, Term: 2}}); err != nil {
		t.Fatal(err)
	}
	if got := s.Entries(); len(got) != 2 || got[1].Term != 2 {
		t.Fatalf("entries after overwrite = %+v", got)
	}
	if err := s.Save(nil, []Entry{{Index: 5, Term: 2}}); err == nil {
		t.Fatal("expected an error for a gap")
	}
	if s.HardState().Term != 1 {
		t.Fatal("hard state lost")
	}
}
