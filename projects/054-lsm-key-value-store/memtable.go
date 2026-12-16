package lsm

import (
	"bytes"

	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/base"
	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/skiplist"
)

// memtable holds recent writes in memory. Its contents are also in the
// write-ahead log logNum, which can be deleted once the memtable is flushed.
type memtable struct {
	list   *skiplist.List
	logNum uint64
	// maxSeq is written by the commit loop only, and read by others after the
	// memtable has become immutable.
	maxSeq uint64
}

func newMemtable(logNum uint64) *memtable {
	return &memtable{list: skiplist.New(), logNum: logNum}
}

// apply inserts the operations of a log record, which the memtable keeps.
func (m *memtable) apply(record []byte) (firstSeq uint64, count uint32, err error) {
	return decodeLogRecord(record, func(key base.Key, value []byte) {
		m.list.Insert(key, value)
		m.maxSeq = key.Seq()
	})
}

func (m *memtable) get(key base.Key) (value []byte, kind base.Kind, found bool) {
	it := m.list.NewIterator()
	it.SeekGE(key)
	if !it.Valid() || !bytes.Equal(it.Key().User, key.User) {
		return nil, 0, false
	}
	return it.Value(), it.Key().Kind(), true
}

func (m *memtable) size() int64 { return m.list.Size() }
