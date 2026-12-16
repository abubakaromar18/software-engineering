package lsm_test

import (
	"fmt"
	"log"
	"os"

	lsm "github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store"
)

func Example() {
	dir, err := os.MkdirTemp("", "lsm")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(dir)

	db, err := lsm.Open(dir, lsm.Options{})
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	var batch lsm.Batch
	batch.Put([]byte("user:1"), []byte("Ada"))
	batch.Put([]byte("user:2"), []byte("Grace"))
	if err := db.Write(&batch); err != nil { // atomic and durable
		log.Fatal(err)
	}

	snap, err := db.Snapshot()
	if err != nil {
		log.Fatal(err)
	}
	defer snap.Release()
	if err := db.Delete([]byte("user:1")); err != nil {
		log.Fatal(err)
	}

	old, err := snap.Get([]byte("user:1"))
	fmt.Printf("snapshot: %s %v\n", old, err)

	it, err := db.NewIterator(lsm.PrefixRange([]byte("user:")))
	if err != nil {
		log.Fatal(err)
	}
	defer it.Close()
	for it.First(); it.Valid(); it.Next() {
		fmt.Printf("now: %s = %s\n", it.Key(), it.Value())
	}
	if err := it.Err(); err != nil {
		log.Fatal(err)
	}
	// Output:
	// snapshot: Ada <nil>
	// now: user:2 = Grace
}
