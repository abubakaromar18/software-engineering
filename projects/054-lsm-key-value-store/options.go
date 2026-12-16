package lsm

import (
	"errors"
	"log/slog"

	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/vfs"
)

// Options configure a database. The zero value of every field means its default,
// so Options{} is ready to use.
type Options struct {
	// MustExist makes Open fail instead of creating a missing database.
	MustExist bool
	// NoSync acknowledges writes before they are fsynced. A power failure can
	// then lose the most recent writes, but never reorders or tears them.
	NoSync bool

	// MemtableSize is the memtable size in bytes that triggers a flush. Default 4 MiB.
	MemtableSize int
	// MaxImmutable is how many full memtables may queue for flushing before
	// writers wait. Default 2.
	MaxImmutable int

	// BlockSize is the uncompressed size of a data block. Default 4 KiB.
	BlockSize int
	// BloomBitsPerKey sizes the Bloom filters. Default 10 (about 1% false
	// positives); negative disables them.
	BloomBitsPerKey int
	// CacheSize is the block cache capacity in bytes. Default 8 MiB; negative
	// disables it.
	CacheSize int

	// L0CompactionTrigger is the number of L0 tables that starts a compaction.
	// Default 4.
	L0CompactionTrigger int
	// L0StopTrigger is the number of L0 tables at which writers wait for
	// compaction to catch up. Default 12.
	L0StopTrigger int
	// BaseLevelSize is the target size of L1 in bytes. Default 10 MiB.
	BaseLevelSize int64
	// LevelMultiplier is how much larger each level is than the one above.
	// Default 10.
	LevelMultiplier int
	// TableSize is the target size of a table in L1 and below. Default 2 MiB.
	TableSize int64

	// Logger receives flush, compaction and recovery events. Default: discard.
	Logger *slog.Logger

	// fs replaces the operating system's file system in tests.
	fs vfs.FS
}

func (o Options) withDefaults() (Options, error) {
	setDefault(&o.MemtableSize, 4<<20)
	setDefault(&o.MaxImmutable, 2)
	setDefault(&o.BlockSize, 4<<10)
	setDefault(&o.BloomBitsPerKey, 10)
	setDefault(&o.CacheSize, 8<<20)
	setDefault(&o.L0CompactionTrigger, 4)
	setDefault(&o.L0StopTrigger, max(12, o.L0CompactionTrigger))
	setDefault(&o.BaseLevelSize, 10<<20)
	setDefault(&o.LevelMultiplier, 10)
	setDefault(&o.TableSize, 2<<20)
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.fs == nil {
		o.fs = vfs.OS{}
	}
	switch {
	case o.MemtableSize < 0, o.MaxImmutable < 0, o.BlockSize < 0, o.L0CompactionTrigger < 0,
		o.BaseLevelSize < 0, o.TableSize < 0:
		return o, errors.New("lsm: sizes and triggers must not be negative")
	case o.L0StopTrigger < o.L0CompactionTrigger:
		// Writers would wait for a compaction that nothing triggers.
		return o, errors.New("lsm: L0StopTrigger must be at least L0CompactionTrigger")
	case o.LevelMultiplier < 2:
		return o, errors.New("lsm: LevelMultiplier must be at least 2")
	}
	return o, nil
}

func setDefault[T int | int64](field *T, value T) {
	if *field == 0 {
		*field = value
	}
}
