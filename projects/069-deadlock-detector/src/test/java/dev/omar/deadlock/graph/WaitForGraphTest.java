package dev.omar.deadlock.graph;

import org.junit.jupiter.api.Test;

import java.util.List;
import java.util.Set;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

class WaitForGraphTest {

    private static WaitForGraph<String> graph(String... edges) {
        WaitForGraph<String> g = new WaitForGraph<>();
        for (String edge : edges) {
            String[] ends = edge.split("->");
            g.addEdge(ends[0], ends[1]);
        }
        return g;
    }

    @Test
    void acyclicGraphHasNoCycles() {
        assertEquals(List.of(), graph("a->b", "b->c", "a->c").cycles());
    }

    @Test
    void findsTwoNodeCycle() {
        assertEquals(List.of(List.of("a", "b")), graph("a->b", "b->a").cycles());
    }

    @Test
    void reportsCycleInEdgeOrder() {
        List<String> cycle = graph("a->b", "b->c", "c->a").cycles().get(0);
        assertEquals(List.of("a", "b", "c"), cycle);
    }

    @Test
    void selfLoopIsACycle() {
        assertEquals(List.of(List.of("a")), graph("a->a").cycles());
    }

    @Test
    void tailLeadingIntoCycleIsNotPartOfIt() {
        // "tail" waits behind the deadlock but is not in it.
        assertEquals(List.of(List.of("a", "b")), graph("tail->a", "a->b", "b->a").cycles());
    }

    @Test
    void findsEveryDisjointCycle() {
        List<List<String>> cycles = graph("a->b", "b->a", "x->y", "y->z", "z->x", "lonely->a").cycles();
        assertEquals(2, cycles.size());
        assertTrue(cycles.contains(List.of("a", "b")));
        assertTrue(cycles.stream().anyMatch(c -> Set.copyOf(c).equals(Set.of("x", "y", "z"))));
    }

    @Test
    void stronglyConnectedComponentsPartitionTheNodes() {
        List<Set<String>> components = graph("a->b", "b->a", "b->c", "c->d", "d->c", "e->e").stronglyConnectedComponents();
        assertEquals(Set.of(Set.of("a", "b"), Set.of("c", "d"), Set.of("e")), Set.copyOf(components));
    }

    @Test
    void cycleInsideComponentWithExtraEdgesIsSimple() {
        // One SCC with two overlapping cycles; the returned cycle must not repeat a node.
        List<String> cycle = graph("a->b", "b->c", "c->a", "b->a").cycles().get(0);
        assertEquals(cycle.size(), Set.copyOf(cycle).size());
        assertEquals("a", cycle.get(0));
    }

    @Test
    void handlesLongChainsWithoutError() {
        WaitForGraph<Integer> g = new WaitForGraph<>();
        for (int i = 0; i < 2_000; i++) {
            g.addEdge(i, i + 1);
        }
        g.addEdge(2_000, 0);
        assertEquals(2_001, g.cycles().get(0).size());
    }

    @Test
    void isolatedNodesAndUnknownNodes() {
        WaitForGraph<String> g = new WaitForGraph<>();
        g.addNode("solo");
        assertEquals(Set.of("solo"), g.nodes());
        assertEquals(Set.of(), g.successors("missing"));
        assertEquals(List.of(), g.cycles());
        assertThrows(NullPointerException.class, () -> g.addNode(null));
    }
}
