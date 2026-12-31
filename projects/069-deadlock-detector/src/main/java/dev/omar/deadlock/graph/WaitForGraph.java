package dev.omar.deadlock.graph;

import java.util.ArrayDeque;
import java.util.ArrayList;
import java.util.Collections;
import java.util.Deque;
import java.util.HashMap;
import java.util.HashSet;
import java.util.LinkedHashMap;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Map;
import java.util.Objects;
import java.util.Set;

/**
 * A directed graph whose edge {@code a -> b} means "a is waiting for something b holds".
 *
 * <p>The graph is generic so the algorithms can be tested on plain values, and so it would keep
 * working if the lock model grew read/write locks (where one waiter can wait on several owners).
 * Iteration order follows insertion order, which keeps results deterministic for a given input.
 *
 * <p>Not thread-safe: build one per analysis from an immutable snapshot.
 */
public final class WaitForGraph<T> {

    private final Map<T, Set<T>> adjacency = new LinkedHashMap<>();

    /** Adds a node with no edges (a no-op if it already exists). */
    public void addNode(T node) {
        adjacency.computeIfAbsent(Objects.requireNonNull(node, "node"), n -> new LinkedHashSet<>());
    }

    /** Adds the edge {@code from -> to}, creating either node if needed. */
    public void addEdge(T from, T to) {
        addNode(from);
        addNode(to);
        adjacency.get(from).add(to);
    }

    public Set<T> nodes() {
        return Collections.unmodifiableSet(adjacency.keySet());
    }

    public Set<T> successors(T node) {
        Set<T> out = adjacency.get(node);
        return out == null ? Set.of() : Collections.unmodifiableSet(out);
    }

    /**
     * Tarjan's algorithm: every strongly connected component, in O(V + E).
     * A component with more than one node, or a node with a self-loop, contains a cycle;
     * in a wait-for graph that is exactly the set of deadlocked threads.
     */
    public List<Set<T>> stronglyConnectedComponents() {
        return new Tarjan().run();
    }

    /**
     * One simple cycle per cyclic strongly connected component, each listed in edge order
     * ({@code c[0] -> c[1] -> ... -> c[0]}). Nodes that merely wait <em>on</em> a cycle (a tail
     * leading into it) are not part of any returned cycle.
     */
    public List<List<T>> cycles() {
        List<List<T>> cycles = new ArrayList<>();
        for (Set<T> component : stronglyConnectedComponents()) {
            T start = component.iterator().next();
            boolean cyclic = component.size() > 1 || successors(start).contains(start);
            if (cyclic) {
                cycles.add(cycleThrough(start, component));
            }
        }
        return cycles;
    }

    /** Depth-first search for a path from {@code start} back to itself, staying inside the component. */
    private List<T> cycleThrough(T start, Set<T> component) {
        List<T> path = new ArrayList<>();
        Set<T> visited = new HashSet<>();
        visited.add(start);
        if (!pathBack(start, start, component, visited, path)) {
            // Unreachable for a genuine strongly connected component; guards against misuse.
            throw new IllegalStateException("component has no cycle through " + start);
        }
        return List.copyOf(path);
    }

    private boolean pathBack(T node, T start, Set<T> component, Set<T> visited, List<T> path) {
        path.add(node);
        for (T next : successors(node)) {
            if (next.equals(start)) {
                return true;
            }
            if (component.contains(next) && visited.add(next) && pathBack(next, start, component, visited, path)) {
                return true;
            }
        }
        path.remove(path.size() - 1);
        return false;
    }

    /**
     * Recursive Tarjan. Recursion depth is bounded by the number of threads in the graph,
     * which for a lock monitor is small, so clarity wins over an explicit-stack version.
     */
    private final class Tarjan {
        private final Map<T, Integer> index = new HashMap<>();
        private final Map<T, Integer> lowLink = new HashMap<>();
        private final Deque<T> stack = new ArrayDeque<>();
        private final Set<T> onStack = new HashSet<>();
        private final List<Set<T>> components = new ArrayList<>();
        private int counter;

        List<Set<T>> run() {
            for (T node : adjacency.keySet()) {
                if (!index.containsKey(node)) {
                    strongConnect(node);
                }
            }
            return components;
        }

        private void strongConnect(T node) {
            index.put(node, counter);
            lowLink.put(node, counter);
            counter++;
            stack.push(node);
            onStack.add(node);

            for (T next : successors(node)) {
                if (!index.containsKey(next)) {
                    strongConnect(next);
                    lowLink.put(node, Math.min(lowLink.get(node), lowLink.get(next)));
                } else if (onStack.contains(next)) {
                    lowLink.put(node, Math.min(lowLink.get(node), index.get(next)));
                }
            }

            if (lowLink.get(node).equals(index.get(node))) {
                List<T> popped = new ArrayList<>();
                T member;
                do {
                    member = stack.pop();
                    onStack.remove(member);
                    popped.add(member);
                } while (!member.equals(node));
                // Pop order is reverse discovery order; flip it so the root comes first.
                Collections.reverse(popped);
                components.add(Collections.unmodifiableSet(new LinkedHashSet<>(popped)));
            }
        }
    }
}
