// Command lsmkv works with a database from the shell.
package main

import (
	"bufio"
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"text/tabwriter"

	lsm "github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store"
)

const usage = `usage: lsmkv COMMAND [flags] DIR [args]

  put     DIR KEY VALUE   set a key, creating the database if needed
  get     DIR KEY         print a value; exit status 1 if there is none
  del     DIR KEY         delete a key
  load    DIR             read KEY<tab>VALUE lines from standard input
  scan    DIR             print entries in key order
            -prefix P, -from KEY, -to KEY (exclusive), -limit N, -keys
  compact DIR             merge everything and reclaim space
  stats   DIR             show the shape of the tree
  verify  DIR             read and check every table
`

var (
	errUsage  = errors.New("usage")
	errSilent = errors.New("no output, just a failing exit status")
)

// Exit statuses, following grep: 1 means "not found", 2 means trouble.
const (
	exitOK       = 0
	exitNotFound = 1
	exitError    = 2
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	out := bufio.NewWriter(stdout)
	err := dispatch(args, stdin, out, stderr)
	if err == nil || errors.Is(err, errSilent) {
		err = errors.Join(err, out.Flush())
	}
	switch {
	case err == nil:
		return exitOK
	case errors.Is(err, errSilent):
		return exitNotFound
	case errors.Is(err, errUsage):
		fmt.Fprint(stderr, usage)
	default:
		fmt.Fprintln(stderr, "lsmkv:", err)
	}
	return exitError
}

type command struct {
	args   int // positional arguments after DIR
	create bool
	run    func(db *lsm.DB, args []string, in io.Reader, out io.Writer) error
}

func dispatch(args []string, stdin io.Reader, stdout, stderr io.Writer) (err error) {
	if len(args) == 0 {
		return errUsage
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {} // run prints the usage text
	var scan scanFlags
	if args[0] == "scan" {
		scan.register(flags)
	}
	commands := map[string]command{
		"put":     {args: 2, create: true, run: put},
		"get":     {args: 1, run: get},
		"del":     {args: 1, run: del},
		"load":    {create: true, run: load},
		"scan":    {run: scan.run},
		"compact": {run: func(db *lsm.DB, _ []string, _ io.Reader, _ io.Writer) error { return db.Compact() }},
		"stats":   {run: stats},
		"verify":  {run: verify},
	}
	cmd, ok := commands[args[0]]
	if !ok || flags.Parse(args[1:]) != nil || flags.NArg() != 1+cmd.args {
		return errUsage
	}
	db, err := lsm.Open(flags.Arg(0), lsm.Options{MustExist: !cmd.create})
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	return cmd.run(db, flags.Args()[1:], stdin, stdout)
}

func put(db *lsm.DB, args []string, _ io.Reader, _ io.Writer) error {
	return db.Put([]byte(args[0]), []byte(args[1]))
}

func get(db *lsm.DB, args []string, _ io.Reader, out io.Writer) error {
	value, err := db.Get([]byte(args[0]))
	if errors.Is(err, lsm.ErrNotFound) {
		return errSilent
	} else if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "%s\n", value)
	return err
}

func del(db *lsm.DB, args []string, _ io.Reader, _ io.Writer) error {
	return db.Delete([]byte(args[0]))
}

// loadBatchSize trades atomicity per line for one fsync per thousand lines.
const loadBatchSize = 1000

func load(db *lsm.DB, _ []string, in io.Reader, out io.Writer) error {
	lines := bufio.NewReader(in)
	var batch lsm.Batch
	for n := 1; ; n++ {
		line, err := lines.ReadBytes('\n')
		if err != nil && err != io.EOF {
			return err
		}
		atEnd := err == io.EOF
		if atEnd && len(line) == 0 {
			n--
		} else {
			key, value, ok := bytes.Cut(bytes.TrimSuffix(line, []byte("\n")), []byte("\t"))
			if !ok {
				return fmt.Errorf("line %d has no tab", n)
			}
			batch.Put(key, value)
		}
		if atEnd || batch.Len() == loadBatchSize {
			if err := db.Write(&batch); err != nil {
				return err
			}
			batch.Reset()
		}
		if atEnd {
			_, err := fmt.Fprintf(out, "loaded %d lines\n", n)
			return err
		}
	}
}

type scanFlags struct {
	prefix, from, to string
	limit            int
	keysOnly         bool
}

func (f *scanFlags) register(flags *flag.FlagSet) {
	flags.StringVar(&f.prefix, "prefix", "", "only keys with this prefix")
	flags.StringVar(&f.from, "from", "", "first key")
	flags.StringVar(&f.to, "to", "", "stop before this key")
	flags.IntVar(&f.limit, "limit", 0, "maximum number of entries")
	flags.BoolVar(&f.keysOnly, "keys", false, "print keys only")
}

func (f *scanFlags) run(db *lsm.DB, _ []string, _ io.Reader, out io.Writer) error {
	opts := lsm.IterOptions{Lower: []byte(f.from)}
	if f.to != "" {
		opts.Upper = []byte(f.to)
	}
	if f.prefix != "" {
		if f.from != "" || f.to != "" {
			return errors.New("-prefix cannot be combined with -from or -to")
		}
		opts = lsm.PrefixRange([]byte(f.prefix))
	}
	it, err := db.NewIterator(opts)
	if err != nil {
		return err
	}
	defer it.Close()
	n := 0
	for it.First(); it.Valid() && (f.limit <= 0 || n < f.limit); it.Next() {
		if f.keysOnly {
			_, err = fmt.Fprintf(out, "%s\n", it.Key())
		} else {
			_, err = fmt.Fprintf(out, "%s\t%s\n", it.Key(), it.Value())
		}
		if err != nil {
			return err
		}
		n++
	}
	return it.Err()
}

func stats(db *lsm.DB, _ []string, _ io.Reader, out io.Writer) error {
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintln(w, "level\ttables\tKiB\tentries\ttombstones\t")
	s := db.Stats()
	var total lsm.LevelStats
	row := func(name string, l lsm.LevelStats) {
		fmt.Fprintf(w, "%s\t%d\t%.1f\t%d\t%d\t\n", name, l.Tables, float64(l.Bytes)/1024, l.Entries, l.Tombstones)
	}
	for i, l := range s.Levels {
		if l.Tables > 0 {
			row(fmt.Sprintf("L%d", i), l)
		}
		total.Tables += l.Tables
		total.Bytes += l.Bytes
		total.Entries += l.Entries
		total.Tombstones += l.Tombstones
	}
	row("total", total)
	return w.Flush()
}

func verify(db *lsm.DB, _ []string, _ io.Reader, out io.Writer) error {
	if err := db.Verify(); err != nil {
		return err
	}
	_, err := fmt.Fprintln(out, "ok")
	return err
}
