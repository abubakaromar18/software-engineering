package record

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/base"
	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/vfs"
)

const fileNum = 7

// writeLog writes n records, syncing after each one if sync is set. It returns
// the file's contents, the payloads and the end offset of each record.
func writeLog(t testing.TB, n int, sync bool) (data []byte, payloads [][]byte, ends []int) {
	t.Helper()
	fsys := vfs.NewMem()
	f, err := fsys.Create("log")
	if err != nil {
		t.Fatal(err)
	}
	w := NewWriter(f, fileNum)
	for i := range n {
		p := bytes.Repeat([]byte{byte(i)}, i*5)
		if err := w.Append(p); err != nil {
			t.Fatal(err)
		}
		if sync {
			if err := w.Sync(); err != nil {
				t.Fatal(err)
			}
		}
		payloads = append(payloads, p)
		ends = append(ends, int(w.Size()))
	}
	data, err = vfs.ReadFile(fsys, "log")
	if err != nil {
		t.Fatal(err)
	}
	return data, payloads, ends
}

func replay(data []byte, num uint64) (got [][]byte, torn int, err error) {
	torn, err = Replay(data, num, func(p []byte) error {
		got = append(got, slices.Clone(p))
		return nil
	})
	return got, torn, err
}

func TestRoundTrip(t *testing.T) {
	data, want, _ := writeLog(t, 10, true)
	got, torn, err := replay(data, fileNum)
	if err != nil || torn != 0 || !slices.EqualFunc(got, want, bytes.Equal) {
		t.Fatalf("got %d records, %d torn bytes, %v", len(got), torn, err)
	}
}

func TestTruncationAnywhereIsATornTail(t *testing.T) {
	data, _, ends := writeLog(t, 6, true)
	for size := range len(data) {
		whole, start := 0, 0
		for whole < len(ends) && ends[whole] <= size {
			start = ends[whole]
			whole++
		}
		got, torn, err := replay(data[:size], fileNum)
		if err != nil || len(got) != whole || torn != size-start {
			t.Fatalf("cut at %d: %d records, %d torn, %v; want %d records, %d torn", size, len(got), torn, err, whole, size-start)
		}
	}
}

func TestDamageToSyncedRecordsIsCorruption(t *testing.T) {
	data, _, ends := writeLog(t, 6, true)
	lastStart := ends[len(ends)-2]
	for offset := range data {
		damaged := slices.Clone(data)
		damaged[offset] ^= 0x10
		got, torn, err := replay(damaged, fileNum)
		if offset < lastStart {
			if !errors.Is(err, base.ErrCorrupt) {
				t.Fatalf("damage at %d: err = %v", offset, err)
			}
		} else if err != nil || len(got) != 5 || torn == 0 {
			// Nothing follows the last record, so it may just be torn.
			t.Fatalf("damage at %d: %d records, %d torn, %v", offset, len(got), torn, err)
		}
	}
}

// Without syncs the kernel may write a later page before an earlier one, so a
// hole in the middle is a legitimate result of a crash.
func TestDamageToUnsyncedRecordsIsATornTail(t *testing.T) {
	data, _, ends := writeLog(t, 6, false)
	data[ends[2]+3] ^= 1
	got, torn, err := replay(data, fileNum)
	if err != nil || len(got) != 3 || torn != len(data)-ends[2] {
		t.Fatalf("%d records, %d torn, %v", len(got), torn, err)
	}
}

func TestRecordsAreBoundToTheirPlace(t *testing.T) {
	data, _, _ := writeLog(t, 3, true)
	if got, _, _ := replay(data, fileNum+1); len(got) != 0 {
		t.Error("records of another file were accepted")
	}

	// A torn record whose payload is itself a log must not look like corruption.
	fsys := vfs.NewMem()
	f, _ := fsys.Create("log")
	w := NewWriter(f, fileNum)
	if err := errors.Join(w.Append([]byte("x")), w.Sync(), w.Append(append(data, "tail"...))); err != nil {
		t.Fatal(err)
	}
	outer, err := vfs.ReadFile(fsys, "log")
	if err != nil {
		t.Fatal(err)
	}
	got, torn, err := replay(outer[:len(outer)-2], fileNum)
	if err != nil || len(got) != 1 || torn == 0 {
		t.Errorf("%d records, %d torn, %v", len(got), torn, err)
	}
}

func TestReplayStopsOnCallbackError(t *testing.T) {
	data, _, _ := writeLog(t, 3, true)
	stop := fmt.Errorf("stop")
	if _, err := Replay(data, fileNum, func([]byte) error { return stop }); err != stop {
		t.Errorf("err = %v", err)
	}
}

func FuzzReplay(f *testing.F) {
	data, _, _ := writeLog(f, 4, true)
	f.Add(data)
	f.Add(data[:len(data)-3])
	f.Fuzz(func(t *testing.T, data []byte) {
		used := 0
		torn, err := Replay(data, fileNum, func(p []byte) error {
			used += headerSize + len(p)
			return nil
		})
		if err == nil && used+torn != len(data) {
			t.Errorf("%d bytes used and %d torn, of %d", used, torn, len(data))
		}
	})
}
