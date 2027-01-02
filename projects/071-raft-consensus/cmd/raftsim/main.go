// Command raftsim runs a Raft cluster on the simulated network and narrates
// what happens: elections, partitions, crashes and how the replicated
// key-value store converges afterwards.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"math/rand"
	"os"
	"slices"
	"strings"

	"github.com/abubakaromar18/software-engineering/projects/071-raft-consensus/kv"
	"github.com/abubakaromar18/software-engineering/projects/071-raft-consensus/raft"
	"github.com/abubakaromar18/software-engineering/projects/071-raft-consensus/sim"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "raftsim:", err)
		os.Exit(1)
	}
}

type config struct {
	scenario    string
	nodes       int
	seed        int64
	ticks       int
	drop        float64
	preVote     bool
	checkQuorum bool
	verbose     bool
}

func run(args []string, out io.Writer) error {
	var cfg config
	fs := flag.NewFlagSet("raftsim", flag.ContinueOnError)
	fs.SetOutput(out)
	fs.StringVar(&cfg.scenario, "scenario", "partition", "partition | chaos")
	fs.IntVar(&cfg.nodes, "nodes", 5, "cluster size")
	fs.Int64Var(&cfg.seed, "seed", 1, "random seed; the same seed replays the same run")
	fs.IntVar(&cfg.ticks, "ticks", 2000, "length of the chaos scenario")
	fs.Float64Var(&cfg.drop, "drop", 0.02, "message drop rate")
	fs.BoolVar(&cfg.preVote, "prevote", true, "enable Pre-Vote")
	fs.BoolVar(&cfg.checkQuorum, "checkquorum", true, "enable CheckQuorum")
	fs.BoolVar(&cfg.verbose, "v", false, "log raft protocol events")
	if err := fs.Parse(args); err != nil {
		return err
	}

	logger := slog.New(slog.DiscardHandler)
	if cfg.verbose {
		logger = slog.New(slog.NewTextHandler(out, &slog.HandlerOptions{
			Level: slog.LevelDebug,
			ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
				if a.Key == slog.TimeKey {
					return slog.Attr{} // logical time is printed by the narrator
				}
				return a
			},
		}))
	}
	c, err := sim.New(sim.Options{
		Nodes: cfg.nodes, Seed: cfg.seed, PreVote: cfg.preVote, CheckQuorum: cfg.checkQuorum,
		Network: sim.NetworkConfig{MinDelay: 1, MaxDelay: 3, DropRate: cfg.drop},
		Logger:  logger,
	})
	if err != nil {
		return err
	}
	n := &narrator{c: c, out: out}

	switch cfg.scenario {
	case "partition":
		err = partitionScenario(n)
	case "chaos":
		err = chaosScenario(n, cfg)
	default:
		return fmt.Errorf("unknown scenario %q", cfg.scenario)
	}
	if err != nil {
		return err
	}
	return n.summary()
}

// narrator runs the cluster and prints the events worth seeing.
type narrator struct {
	c        *sim.Cluster
	out      io.Writer
	leader   raft.NodeID
	leadTerm uint64
}

func (n *narrator) say(format string, args ...any) {
	fmt.Fprintf(n.out, "t=%4d  %s\n", n.c.Now(), fmt.Sprintf(format, args...))
}

func (n *narrator) tick(ticks int) error {
	for range ticks {
		if err := n.c.Tick(); err != nil {
			return err
		}
		if l := n.c.Leader(); l != raft.None {
			s, _ := n.c.Status(l)
			if l != n.leader || s.Term != n.leadTerm {
				n.say("node %d is leader for term %d", l, s.Term)
				n.leader, n.leadTerm = l, s.Term
			}
		}
	}
	return nil
}

func (n *narrator) until(max int, what string, cond func() bool) error {
	for range max {
		if cond() {
			return nil
		}
		if err := n.tick(1); err != nil {
			return err
		}
	}
	if cond() {
		return nil
	}
	return fmt.Errorf("timed out after %d ticks waiting for %s", max, what)
}

func (n *narrator) put(key, value string, via ...raft.NodeID) error {
	cmd := kv.Put(key, value)
	var idx uint64
	var err error
	if len(via) > 0 {
		idx, err = n.c.ProposeTo(via[0], cmd)
	} else {
		var lead raft.NodeID
		lead, idx, err = n.c.Propose(cmd)
		via = []raft.NodeID{lead}
	}
	if err != nil {
		return err
	}
	n.say("client: put %s=%s via node %d -> log index %d", key, value, via[0], idx)
	return nil
}

func partitionScenario(n *narrator) error {
	c := n.c
	if err := n.until(500, "a leader", func() bool { return c.Leader() != raft.None }); err != nil {
		return err
	}
	if err := n.put("color", "blue"); err != nil {
		return err
	}
	if err := n.tick(20); err != nil {
		return err
	}

	old := c.Leader()
	ids := c.IDs()
	rest := slices.DeleteFunc(slices.Clone(ids), func(id raft.NodeID) bool { return id == old })
	// The old leader keeps the largest group that is still short of a quorum.
	k := (len(ids)-1)/2 - 1
	minority := append([]raft.NodeID{old}, rest[:k]...)
	majority := rest[k:]
	c.Partition(minority, majority)
	n.say("PARTITION  %v | %v", minority, majority)

	if err := n.put("color", "red", old); err != nil {
		return err
	}
	n.say("(node %d cannot reach a majority, so that write can never commit)", old)

	if err := n.until(500, "a new leader", func() bool { return slices.Contains(majority, c.Leader()) }); err != nil {
		return err
	}
	if err := n.put("color", "green"); err != nil {
		return err
	}
	if err := n.until(500, "the old leader to step down", func() bool {
		s, _ := c.Status(old)
		return s.Role != raft.Leader
	}); err != nil {
		return err
	}
	n.say("node %d stepped down (CheckQuorum)", old)

	c.Heal()
	n.say("HEAL")
	return n.until(1000, "convergence", c.Converged)
}

func chaosScenario(n *narrator, cfg config) error {
	c := n.c
	r := rand.New(rand.NewSource(cfg.seed))
	ids := c.IDs()
	down := func() []raft.NodeID {
		return slices.DeleteFunc(slices.Clone(ids), c.IsUp)
	}
	for t := 0; t < cfg.ticks; t++ {
		if t%100 == 50 {
			switch r.Intn(4) {
			case 0:
				perm := r.Perm(len(ids))
				k := 1 + r.Intn(len(ids)-1)
				var a, b []raft.NodeID
				for i, p := range perm {
					if i < k {
						a = append(a, ids[p])
					} else {
						b = append(b, ids[p])
					}
				}
				slices.Sort(a)
				slices.Sort(b)
				c.Partition(a, b)
				n.say("PARTITION  %v | %v", a, b)
			case 1:
				c.Heal()
				n.say("HEAL")
			case 2:
				if id := ids[r.Intn(len(ids))]; c.IsUp(id) && len(down()) < len(ids)/2 {
					c.Crash(id)
					n.say("CRASH node %d", id)
				}
			case 3:
				if d := down(); len(d) > 0 {
					if err := c.Restart(d[0]); err != nil {
						return err
					}
					n.say("RESTART node %d", d[0])
				}
			}
		}
		if t%10 == 0 {
			if err := n.put(fmt.Sprintf("k%d", t%7), fmt.Sprint(t)); err != nil && !errors.Is(err, sim.ErrNoLeader) {
				return err
			}
		}
		if err := n.tick(1); err != nil {
			return err
		}
	}
	c.Heal()
	for _, id := range down() {
		if err := c.Restart(id); err != nil {
			return err
		}
	}
	n.say("HEAL and restart everyone")
	return n.until(2000, "convergence", c.Converged)
}

func (n *narrator) summary() error {
	c := n.c
	n.say("converged: every node applied the same log")
	fmt.Fprintln(n.out)
	fmt.Fprintf(n.out, "%-6s %-9s %5s %7s  %s\n", "node", "role", "term", "applied", "state")
	for _, id := range c.IDs() {
		s, _ := c.Status(id)
		fmt.Fprintf(n.out, "%-6d %-9s %5d %7d  %s\n", id, s.Role, s.Term, s.Applied, formatKV(c.KV(id)))
	}
	st := c.Network().Stats()
	fmt.Fprintf(n.out, "\nmessages: %d sent, %d delivered, %d dropped, %d blocked by partitions\n",
		st.Sent, st.Delivered, st.Dropped, st.Blocked)
	if !c.SameState() {
		return errors.New("replicas diverged")
	}
	fmt.Fprintln(n.out, "safety checks passed on every tick; all replicas identical")
	return nil
}

func formatKV(m map[string]string) string {
	keys := slices.Sorted(maps.Keys(m))
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + "=" + m[k]
	}
	return "{" + strings.Join(parts, " ") + "}"
}
