package raft

import "fmt"

// raftLog is the in-memory replicated log plus the bookkeeping that tracks
// how far it has been persisted, committed and applied.
//
//	1 ........ applied ........ committed ........ lastIndex
//	                                  unstable ......^   (not yet persisted)
//
// There is no compaction, so the log position of an entry equals its index;
// entries[0] is a sentinel with index 0 and term 0 that makes "the entry
// before the first one" well defined.
type raftLog struct {
	entries   []Entry
	committed uint64
	applied   uint64
	// unstable is the first index not yet handed to storage via Ready.
	unstable uint64
}

// newLog rebuilds a log from what storage returned on start-up.
func newLog(stored []Entry, commit uint64) (*raftLog, error) {
	l := &raftLog{entries: make([]Entry, 1, len(stored)+1)}
	for i, e := range stored {
		want := uint64(i + 1)
		if e.Index != want {
			return nil, fmt.Errorf("raft: stored entry %d has index %d, want %d", i, e.Index, want)
		}
		if e.Term < l.lastTerm() {
			return nil, fmt.Errorf("raft: stored entry %d has term %d below its predecessor's %d", e.Index, e.Term, l.lastTerm())
		}
		l.entries = append(l.entries, e)
	}
	if commit > l.lastIndex() {
		return nil, fmt.Errorf("raft: stored commit %d is beyond last index %d", commit, l.lastIndex())
	}
	l.committed = commit
	l.unstable = l.lastIndex() + 1
	return l, nil
}

func (l *raftLog) lastIndex() uint64 { return uint64(len(l.entries) - 1) }

func (l *raftLog) lastTerm() uint64 { return l.entries[len(l.entries)-1].Term }

// term returns the term of the entry at i, and false if there is none.
func (l *raftLog) term(i uint64) (uint64, bool) {
	if i > l.lastIndex() {
		return 0, false
	}
	return l.entries[i].Term, true
}

func (l *raftLog) matchTerm(i, term uint64) bool {
	t, ok := l.term(i)
	return ok && t == term
}

// isUpToDate implements the election restriction (§5.4.1): a voter only
// grants its vote to a candidate whose log is at least as up to date.
func (l *raftLog) isUpToDate(lastIndex, lastTerm uint64) bool {
	return lastTerm > l.lastTerm() || (lastTerm == l.lastTerm() && lastIndex >= l.lastIndex())
}

// append adds entries at the tail. Only the leader uses it, so no entry is
// ever overwritten.
func (l *raftLog) append(ents ...Entry) {
	for _, e := range ents {
		if e.Index != l.lastIndex()+1 {
			panic(fmt.Sprintf("raft: appending index %d after %d", e.Index, l.lastIndex()))
		}
		l.entries = append(l.entries, e)
	}
}

// maybeAppend is the follower side of AppendEntries. If the log contains an
// entry at prevIndex with prevTerm, the new entries are merged in: matching
// ones are skipped (the message may be a duplicate or arrive out of order),
// and the first conflicting one truncates the log from that point. It
// returns the index of the last entry the message covers.
func (l *raftLog) maybeAppend(prevIndex, prevTerm, leaderCommit uint64, ents []Entry) (uint64, bool) {
	if !l.matchTerm(prevIndex, prevTerm) {
		return 0, false
	}
	lastNew := prevIndex + uint64(len(ents))
	if ci := l.findConflict(ents); ci != 0 {
		if ci <= l.committed {
			// Log Matching plus Leader Completeness make this impossible; if
			// it happens the implementation is broken and continuing would
			// corrupt the state machine.
			panic(fmt.Sprintf("raft: conflict at committed index %d (commit %d)", ci, l.committed))
		}
		l.entries = append(l.entries[:ci], ents[ci-prevIndex-1:]...)
		l.unstable = min(l.unstable, ci)
	}
	l.commitTo(min(leaderCommit, lastNew))
	return lastNew, true
}

// findConflict returns the index of the first entry in ents that is missing
// from the log or has a different term, or 0 if every entry is present.
func (l *raftLog) findConflict(ents []Entry) uint64 {
	for _, e := range ents {
		if !l.matchTerm(e.Index, e.Term) {
			return e.Index
		}
	}
	return 0
}

// conflictHint tells a leader where to retry after a rejected append at
// prevIndex: the follower's last index + 1 if its log is too short, or else
// the first index of the term it holds at prevIndex, together with that term.
func (l *raftLog) conflictHint(prevIndex uint64) (index, term uint64) {
	if prevIndex > l.lastIndex() {
		return l.lastIndex() + 1, 0
	}
	term = l.entries[prevIndex].Term
	index = prevIndex
	for index > 1 && l.entries[index-1].Term == term {
		index--
	}
	return index, term
}

// lastIndexOfTerm returns the highest index <= max whose entry has the
// given term, or 0 if the log holds no entry of that term at or below max.
func (l *raftLog) lastIndexOfTerm(term, max uint64) uint64 {
	for i := min(max, l.lastIndex()); i > 0; i-- {
		t := l.entries[i].Term
		if t == term {
			return i
		}
		if t < term {
			return 0
		}
	}
	return 0
}

// slice returns a copy of entries [lo, hi). Entries leave the log in
// messages and Readys, so they must not alias the backing array, which a
// later truncation would overwrite.
func (l *raftLog) slice(lo, hi uint64) []Entry {
	if lo >= hi {
		return nil
	}
	out := make([]Entry, hi-lo)
	copy(out, l.entries[lo:hi])
	return out
}

// commitTo advances the commit index. The commit index never moves back.
func (l *raftLog) commitTo(i uint64) {
	if i <= l.committed {
		return
	}
	if i > l.lastIndex() {
		panic(fmt.Sprintf("raft: commit %d is beyond last index %d", i, l.lastIndex()))
	}
	l.committed = i
}

func (l *raftLog) unstableEntries() []Entry { return l.slice(l.unstable, l.lastIndex()+1) }

func (l *raftLog) stableTo(i uint64) { l.unstable = i + 1 }

func (l *raftLog) nextCommitted() []Entry { return l.slice(l.applied+1, l.committed+1) }

func (l *raftLog) appliedTo(i uint64) {
	if i < l.applied || i > l.committed {
		panic(fmt.Sprintf("raft: applied %d outside [%d, %d]", i, l.applied, l.committed))
	}
	l.applied = i
}
