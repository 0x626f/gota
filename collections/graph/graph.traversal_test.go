package graph

import (
	"fmt"
	"slices"
	"testing"
)

// ─── helpers ──────────────────────────────────────────────────────────────────

type visitEdge[Key comparable] struct{ from, to Key }

type relaxEvent[Key comparable] struct {
	from, to Key
	cost     float64
}

// recorder captures every callback so tests can inspect results.
type recorder[Key comparable] struct {
	visits        []visitEdge[Key]
	cycles        [][]Key
	relaxes       []relaxEvent[Key]
	shouldVisitFn func(Key, Key) bool
	onVisitFn     func(Key, Key) bool
	onCycleFn     func([]Key) bool
	edgeWeightFn  func(Key, Key) float64
	heuristicFn   func(Key, Key) float64
}

func (recording *recorder[Key]) ShouldVisit(from, to Key) bool {
	if recording.shouldVisitFn != nil {
		return recording.shouldVisitFn(from, to)
	}
	return true
}
func (recording *recorder[Key]) OnVisit(from, to Key) bool {
	recording.visits = append(recording.visits, visitEdge[Key]{from, to})
	if recording.onVisitFn != nil {
		return recording.onVisitFn(from, to)
	}
	return true
}
func (recording *recorder[Key]) OnCycle(cycle []Key) bool {
	cp := make([]Key, len(cycle))
	copy(cp, cycle)
	recording.cycles = append(recording.cycles, cp)
	if recording.onCycleFn != nil {
		return recording.onCycleFn(cycle)
	}
	return true
}
func (recording *recorder[Key]) EdgeWeight(from, to Key) float64 {
	if recording.edgeWeightFn != nil {
		return recording.edgeWeightFn(from, to)
	}
	return 1
}
func (recording *recorder[Key]) Heuristic(current, goal Key) float64 {
	if recording.heuristicFn != nil {
		return recording.heuristicFn(current, goal)
	}
	return 0
}
func (recording *recorder[Key]) OnRelax(from, to Key, cost float64) {
	recording.relaxes = append(recording.relaxes, relaxEvent[Key]{from, to, cost})
}
func (recording *recorder[Key]) hasVisit(from, to Key) bool {
	for _, v := range recording.visits {
		if v.from == from && v.to == to {
			return true
		}
	}
	return false
}
func (recording *recorder[Key]) visitedDestinations() []Key {
	out := make([]Key, len(recording.visits))
	for i, v := range recording.visits {
		out[i] = v.to
	}
	return out
}
func (recording *recorder[Key]) lastCostTo(to Key) (float64, bool) {
	for i := len(recording.relaxes) - 1; i >= 0; i-- {
		if recording.relaxes[i].to == to {
			return recording.relaxes[i].cost, true
		}
	}
	return 0, false
}

// noopTraversal always continues — used in benchmarks to eliminate callback overhead.
type noopTraversal[Key comparable] struct{}

func (noopTraversal[Key]) ShouldVisit(Key, Key) bool   { return true }
func (noopTraversal[Key]) OnVisit(Key, Key) bool       { return true }
func (noopTraversal[Key]) OnCycle([]Key) bool          { return true }
func (noopTraversal[Key]) EdgeWeight(Key, Key) float64 { return 1 }
func (noopTraversal[Key]) Heuristic(Key, Key) float64  { return 0 }
func (noopTraversal[Key]) OnRelax(Key, Key, float64)   {}

// impls and directedImpls (already defined in bench_test.go) provide the three
// topology constructors. We declare local typed aliases to work with ITopology.

type topoFactory struct {
	name string
	new  func() ITopology[int]
}

var undirectedFactories = []topoFactory{
	{"AdjacencyMatrix", func() ITopology[int] { return NewAdjacencyMatrix[int]() }},
	{"BitMatrix", func() ITopology[int] { return NewBitMatrix[int]() }},
	{"CSR", func() ITopology[int] { return NewCSR[int]() }},
}

var directedFactories = []topoFactory{
	{"AdjacencyMatrix", func() ITopology[int] {
		return NewAdjacencyMatrix[int](TopologyParams{Features: []Feature{Directed}})
	}},
	{"BitMatrix", func() ITopology[int] {
		return NewBitMatrix[int](TopologyParams{Features: []Feature{Directed}})
	}},
	{"CSR", func() ITopology[int] {
		return NewCSR[int](TopologyParams{Features: []Feature{Directed}})
	}},
}

// ─── DFS tests ────────────────────────────────────────────────────────────────

func TestDFS_AbsentStart_NoCallbacks(t *testing.T) {
	for _, f := range undirectedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			r := &recorder[int]{}
			DFS(g, 99, r)
			if len(r.visits) != 0 || len(r.cycles) != 0 {
				t.Error("expected no callbacks for absent start vertex")
			}
		})
	}
}

func TestDFS_IsolatedVertex_NoVisits(t *testing.T) {
	for _, f := range undirectedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Add(0)
			r := &recorder[int]{}
			DFS(g, 0, r)
			if len(r.visits) != 0 {
				t.Errorf("expected 0 visits, got %d", len(r.visits))
			}
		})
	}
}

func TestDFS_LinearChain_VisitOrder(t *testing.T) {
	// directed chain 0→1→2→3: each node has exactly one outgoing edge,
	// so DFS order is fully deterministic across all implementations.
	for _, f := range directedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			for i := range 3 {
				g.Set(i, i+1)
			}
			r := &recorder[int]{}
			DFS(g, 0, r)
			want := []visitEdge[int]{{0, 1}, {1, 2}, {2, 3}}
			if len(r.visits) != len(want) {
				t.Fatalf("want %d visits, got %d", len(want), len(r.visits))
			}
			for i, w := range want {
				if r.visits[i] != w {
					t.Errorf("visit[%d]: want %v, got %v", i, w, r.visits[i])
				}
			}
			if len(r.cycles) != 0 {
				t.Errorf("expected no cycles, got %d", len(r.cycles))
			}
		})
	}
}

func TestDFS_UndirectedEdge_ParentNotReportedAsCycle(t *testing.T) {
	// A-B undirected: DFS from A should visit (A,B) but the reverse edge
	// B→A is the parent edge and must NOT trigger OnCycle.
	for _, f := range undirectedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			r := &recorder[int]{}
			DFS(g, 0, r)
			if len(r.visits) != 1 || !r.hasVisit(0, 1) {
				t.Errorf("expected exactly visit (0,1), got %v", r.visits)
			}
			if len(r.cycles) != 0 {
				t.Errorf("parent edge must not be reported as cycle, got %v", r.cycles)
			}
		})
	}
}

func TestDFS_UndirectedTriangle_CycleReported(t *testing.T) {
	for _, f := range undirectedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			g.Set(1, 2)
			g.Set(2, 0)
			r := &recorder[int]{}
			DFS(g, 0, r)
			if len(r.cycles) != 1 {
				t.Fatalf("expected 1 cycle, got %d: %v", len(r.cycles), r.cycles)
			}
			cycle := r.cycles[0]
			for _, v := range []int{0, 1, 2} {
				if !slices.Contains(cycle, v) {
					t.Errorf("cycle missing vertex %d: %v", v, cycle)
				}
			}
		})
	}
}

func TestDFS_DirectedCycle_CycleReported(t *testing.T) {
	// 0→1→2→0: a directed 3-cycle (anti-parallel guard only blocks direct
	// reverse edges, not longer cycles).
	for _, f := range directedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			g.Set(1, 2)
			g.Set(2, 0)
			r := &recorder[int]{}
			DFS(g, 0, r)
			if len(r.cycles) == 0 {
				t.Fatal("expected a cycle to be reported")
			}
			cycle := r.cycles[0]
			if cycle[0] != cycle[len(cycle)-1] {
				t.Errorf("cycle path must start and end with the same vertex: %v", cycle)
			}
		})
	}
}

func TestDFS_DAG_NoCycleReported(t *testing.T) {
	// Diamond DAG: 0→1, 0→2, 1→3, 2→3.
	// Vertex 3 is reachable via two paths but that is not a cycle.
	// DFS visits 3 only once (as a tree edge); the second path to 3 is a
	// cross edge that is skipped because 3 is already fully explored.
	for _, f := range directedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			g.Set(0, 2)
			g.Set(1, 3)
			g.Set(2, 3)
			r := &recorder[int]{}
			DFS(g, 0, r)
			if len(r.cycles) != 0 {
				t.Errorf("DAG must not produce cycles, got %v", r.cycles)
			}
			// All four vertices must be reachable (appear as destinations).
			for _, v := range []int{1, 2, 3} {
				if !slices.Contains(r.visitedDestinations(), v) {
					t.Errorf("vertex %d unreachable from 0", v)
				}
			}
		})
	}
}

func TestDFS_SelfLoop_CycleReported(t *testing.T) {
	for _, f := range directedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 0)
			r := &recorder[int]{}
			DFS(g, 0, r)
			if len(r.cycles) != 1 {
				t.Fatalf("expected 1 cycle for self-loop, got %d", len(r.cycles))
			}
			if r.cycles[0][0] != 0 || r.cycles[0][len(r.cycles[0])-1] != 0 {
				t.Errorf("self-loop cycle should be [0 0], got %v", r.cycles[0])
			}
		})
	}
}

func TestDFS_Disconnected_OnlyReachableVerticesVisited(t *testing.T) {
	for _, f := range directedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			g.Set(1, 2) // component A: 0→1→2
			g.Set(3, 4) // component B: 3→4 (unreachable from 0)
			r := &recorder[int]{}
			DFS(g, 0, r)
			destinations := r.visitedDestinations()
			if slices.Contains(destinations, 3) || slices.Contains(destinations, 4) {
				t.Error("DFS from 0 must not visit disconnected component 3→4")
			}
			if !r.hasVisit(0, 1) || !r.hasVisit(1, 2) {
				t.Error("DFS must visit the reachable component 0→1→2")
			}
		})
	}
}

func TestDFS_ShouldVisit_FiltersEdge(t *testing.T) {
	// 0→1→2 and 0→3: filter out the edge (0,3).
	for _, f := range directedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			g.Set(1, 2)
			g.Set(0, 3)
			r := &recorder[int]{
				shouldVisitFn: func(from, to int) bool { return !(from == 0 && to == 3) },
			}
			DFS(g, 0, r)
			if r.hasVisit(0, 3) {
				t.Error("filtered edge (0,3) must not appear in visits")
			}
			if !r.hasVisit(0, 1) || !r.hasVisit(1, 2) {
				t.Error("non-filtered edges must be visited")
			}
		})
	}
}

func TestDFS_OnVisit_EarlyStop(t *testing.T) {
	// OnVisit returns false after the first edge → traversal must stop immediately.
	for _, f := range directedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			for i := range 4 {
				g.Set(i, i+1)
			}
			r := &recorder[int]{
				onVisitFn: func(int, int) bool { return false },
			}
			DFS(g, 0, r)
			if len(r.visits) != 1 {
				t.Errorf("expected stop after first visit, got %d visits", len(r.visits))
			}
		})
	}
}

func TestDFS_OnCycle_EarlyStop(t *testing.T) {
	// OnCycle returns false → traversal must stop when the first cycle is found.
	for _, f := range undirectedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			g.Set(1, 2)
			g.Set(2, 0) // closes the triangle
			stopped := false
			r := &recorder[int]{
				onCycleFn: func([]int) bool {
					stopped = true
					return false
				},
			}
			DFS(g, 0, r)
			if !stopped {
				t.Error("OnCycle must have been called")
			}
			if len(r.cycles) != 1 {
				t.Errorf("expected exactly 1 cycle before stop, got %d", len(r.cycles))
			}
		})
	}
}

// ─── BFS tests ────────────────────────────────────────────────────────────────

func TestBFS_AbsentStart_NoCallbacks(t *testing.T) {
	for _, f := range undirectedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			r := &recorder[int]{}
			BFS(g, 99, r)
			if len(r.visits) != 0 || len(r.cycles) != 0 {
				t.Error("expected no callbacks for absent start vertex")
			}
		})
	}
}

func TestBFS_IsolatedVertex_NoVisits(t *testing.T) {
	for _, f := range undirectedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Add(0)
			r := &recorder[int]{}
			BFS(g, 0, r)
			if len(r.visits) != 0 {
				t.Errorf("expected 0 visits, got %d", len(r.visits))
			}
		})
	}
}

func TestBFS_LinearChain_LevelOrder(t *testing.T) {
	// directed chain 0→1→2→3: BFS order is fully deterministic
	// (each level has exactly one node).
	for _, f := range directedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			for i := range 3 {
				g.Set(i, i+1)
			}
			r := &recorder[int]{}
			BFS(g, 0, r)
			want := []visitEdge[int]{{0, 1}, {1, 2}, {2, 3}}
			if len(r.visits) != len(want) {
				t.Fatalf("want %d visits, got %d", len(want), len(r.visits))
			}
			for i, w := range want {
				if r.visits[i] != w {
					t.Errorf("visit[%d]: want %v, got %v", i, w, r.visits[i])
				}
			}
			if len(r.cycles) != 0 {
				t.Errorf("expected no cycles, got %d", len(r.cycles))
			}
		})
	}
}

func TestBFS_UndirectedEdge_ParentNotReportedAsCycle(t *testing.T) {
	for _, f := range undirectedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			r := &recorder[int]{}
			BFS(g, 0, r)
			if len(r.visits) != 1 || !r.hasVisit(0, 1) {
				t.Errorf("expected exactly visit (0,1), got %v", r.visits)
			}
			if len(r.cycles) != 0 {
				t.Errorf("parent edge must not be reported as cycle, got %v", r.cycles)
			}
		})
	}
}

func TestBFS_UndirectedTriangle_CycleReported(t *testing.T) {
	for _, f := range undirectedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			g.Set(1, 2)
			g.Set(2, 0)
			r := &recorder[int]{}
			BFS(g, 0, r)
			if len(r.cycles) == 0 {
				t.Fatal("expected at least one cycle to be reported")
			}
			// each reported cycle entry is [from, to] where to is already visited
			for _, c := range r.cycles {
				if len(c) != 2 {
					t.Errorf("BFS cycle report must be [from, to], got %v", c)
				}
			}
		})
	}
}

func TestBFS_DirectedCycle_CycleReported(t *testing.T) {
	for _, f := range directedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			g.Set(1, 2)
			g.Set(2, 0)
			r := &recorder[int]{}
			BFS(g, 0, r)
			if len(r.cycles) == 0 {
				t.Fatal("expected a cycle to be reported")
			}
		})
	}
}

func TestBFS_DirectedTree_NoCycleReported(t *testing.T) {
	// A directed tree has no cross edges, so BFS reports no cycles.
	// (BFS reports OnCycle for any already-visited destination, which
	// includes cross edges in directed DAGs — use a tree to avoid that.)
	for _, f := range directedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			// tree: 0→1, 0→2, 1→3, 1→4
			g.Set(0, 1)
			g.Set(0, 2)
			g.Set(1, 3)
			g.Set(1, 4)
			r := &recorder[int]{}
			BFS(g, 0, r)
			if len(r.cycles) != 0 {
				t.Errorf("directed tree must not produce cycle reports, got %v", r.cycles)
			}
			for _, v := range []int{1, 2, 3, 4} {
				if !slices.Contains(r.visitedDestinations(), v) {
					t.Errorf("vertex %d unreachable from 0", v)
				}
			}
		})
	}
}

func TestBFS_SelfLoop_CycleReported(t *testing.T) {
	for _, f := range directedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 0)
			r := &recorder[int]{}
			BFS(g, 0, r)
			if len(r.cycles) != 1 {
				t.Fatalf("expected 1 cycle for self-loop, got %d", len(r.cycles))
			}
			c := r.cycles[0]
			if c[0] != 0 || c[1] != 0 {
				t.Errorf("self-loop cycle should be [0 0], got %v", c)
			}
		})
	}
}

func TestBFS_Disconnected_OnlyReachableVerticesVisited(t *testing.T) {
	for _, f := range directedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			g.Set(1, 2)
			g.Set(3, 4)
			r := &recorder[int]{}
			BFS(g, 0, r)
			destinations := r.visitedDestinations()
			if slices.Contains(destinations, 3) || slices.Contains(destinations, 4) {
				t.Error("BFS from 0 must not visit disconnected component 3→4")
			}
			if !r.hasVisit(0, 1) || !r.hasVisit(1, 2) {
				t.Error("BFS must visit the reachable component 0→1→2")
			}
		})
	}
}

func TestBFS_ShouldVisit_FiltersEdge(t *testing.T) {
	for _, f := range directedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			g.Set(1, 2)
			g.Set(0, 3)
			r := &recorder[int]{
				shouldVisitFn: func(from, to int) bool { return !(from == 0 && to == 3) },
			}
			BFS(g, 0, r)
			if r.hasVisit(0, 3) {
				t.Error("filtered edge (0,3) must not appear in visits")
			}
			if !r.hasVisit(0, 1) || !r.hasVisit(1, 2) {
				t.Error("non-filtered edges must be visited")
			}
		})
	}
}

func TestBFS_OnVisit_EarlyStop(t *testing.T) {
	for _, f := range directedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			for i := range 4 {
				g.Set(i, i+1)
			}
			r := &recorder[int]{
				onVisitFn: func(int, int) bool { return false },
			}
			BFS(g, 0, r)
			if len(r.visits) != 1 {
				t.Errorf("expected stop after first visit, got %d visits", len(r.visits))
			}
		})
	}
}

func TestBFS_OnCycle_EarlyStop(t *testing.T) {
	for _, f := range undirectedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			g.Set(1, 2)
			g.Set(2, 0)
			stopped := false
			r := &recorder[int]{
				onCycleFn: func([]int) bool {
					stopped = true
					return false
				},
			}
			BFS(g, 0, r)
			if !stopped {
				t.Error("OnCycle must have been called")
			}
			if len(r.cycles) != 1 {
				t.Errorf("expected exactly 1 cycle before stop, got %d", len(r.cycles))
			}
		})
	}
}

// ─── benchmarks ───────────────────────────────────────────────────────────────

var traversalBenchSizes = []int{64, 512, 4096}

type benchFactory struct {
	name string
	new  func(...TopologyParams) ITopology[int]
}

var benchFactories = []benchFactory{
	{"AdjacencyMatrix", func(p ...TopologyParams) ITopology[int] { return NewAdjacencyMatrix[int](p...) }},
	{"BitMatrix", func(p ...TopologyParams) ITopology[int] { return NewBitMatrix[int](p...) }},
	{"CSR", func(p ...TopologyParams) ITopology[int] { return NewCSR[int](p...) }},
}

func BenchmarkDFS_LinearChain(b *testing.B) {
	for _, n := range traversalBenchSizes {
		for _, f := range benchFactories {
			g := f.new(TopologyParams{Features: []Feature{Directed}, Scale: n})
			for i := range n - 1 {
				g.Set(i, i+1)
			}
			tr := noopTraversal[int]{}
			b.Run(fmt.Sprintf("n=%d/%s", n, f.name), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					DFS(g, 0, tr)
				}
			})
		}
	}
}

func BenchmarkDFS_Tree(b *testing.B) {
	// binary tree: parent i has children 2i+1 and 2i+2
	for _, n := range traversalBenchSizes {
		for _, f := range benchFactories {
			g := f.new(TopologyParams{Features: []Feature{Directed}, Scale: n})
			for i := range n {
				if l := 2*i + 1; l < n {
					g.Set(i, l)
				}
				if r := 2*i + 2; r < n {
					g.Set(i, r)
				}
			}
			tr := noopTraversal[int]{}
			b.Run(fmt.Sprintf("n=%d/%s", n, f.name), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					DFS(g, 0, tr)
				}
			})
		}
	}
}

func BenchmarkDFS_Dense(b *testing.B) {
	sizes := []int{32, 128, 512}
	for _, n := range sizes {
		for _, f := range benchFactories {
			g := f.new(TopologyParams{Scale: n}) // undirected
			for i := range n {
				for j := i + 1; j < n; j++ {
					g.Set(i, j)
				}
			}
			tr := noopTraversal[int]{}
			b.Run(fmt.Sprintf("n=%d/%s", n, f.name), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					DFS(g, 0, tr)
				}
			})
		}
	}
}

func BenchmarkBFS_LinearChain(b *testing.B) {
	for _, n := range traversalBenchSizes {
		for _, f := range benchFactories {
			g := f.new(TopologyParams{Features: []Feature{Directed}, Scale: n})
			for i := range n - 1 {
				g.Set(i, i+1)
			}
			tr := noopTraversal[int]{}
			b.Run(fmt.Sprintf("n=%d/%s", n, f.name), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					BFS(g, 0, tr)
				}
			})
		}
	}
}

func BenchmarkBFS_Tree(b *testing.B) {
	for _, n := range traversalBenchSizes {
		for _, f := range benchFactories {
			g := f.new(TopologyParams{Features: []Feature{Directed}, Scale: n})
			for i := range n {
				if l := 2*i + 1; l < n {
					g.Set(i, l)
				}
				if r := 2*i + 2; r < n {
					g.Set(i, r)
				}
			}
			tr := noopTraversal[int]{}
			b.Run(fmt.Sprintf("n=%d/%s", n, f.name), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					BFS(g, 0, tr)
				}
			})
		}
	}
}

func BenchmarkBFS_Dense(b *testing.B) {
	sizes := []int{32, 128, 512}
	for _, n := range sizes {
		for _, f := range benchFactories {
			g := f.new(TopologyParams{Scale: n}) // undirected
			for i := range n {
				for j := i + 1; j < n; j++ {
					g.Set(i, j)
				}
			}
			tr := noopTraversal[int]{}
			b.Run(fmt.Sprintf("n=%d/%s", n, f.name), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					BFS(g, 0, tr)
				}
			})
		}
	}
}

// ─── Dijkstra tests ───────────────────────────────────────────────────────────

// weights returns an edgeWeightFn that looks up w[from][to]; missing edges default to 1.
func weights[Key comparable](w map[Key]map[Key]float64) func(Key, Key) float64 {
	return func(from, to Key) float64 {
		if row, ok := w[from]; ok {
			if c, ok := row[to]; ok {
				return c
			}
		}
		return 1
	}
}

func TestDijkstra_LinearChain_Costs(t *testing.T) {
	// 0 -2-> 1 -3-> 2: shortest costs should be 2 and 5.
	for _, f := range directedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			g.Set(1, 2)
			r := &recorder[int]{
				edgeWeightFn: weights(map[int]map[int]float64{
					0: {1: 2},
					1: {2: 3},
				}),
			}
			Dijkstra(g, 0, r)
			if cost, ok := r.lastCostTo(1); !ok || cost != 2 {
				t.Errorf("dist[1]: want 2, got %v (ok=%v)", cost, ok)
			}
			if cost, ok := r.lastCostTo(2); !ok || cost != 5 {
				t.Errorf("dist[2]: want 5, got %v (ok=%v)", cost, ok)
			}
			if !r.hasVisit(0, 1) || !r.hasVisit(1, 2) {
				t.Errorf("expected OnVisit(0,1) and OnVisit(1,2), got %v", r.visits)
			}
		})
	}
}

func TestDijkstra_TwoRoutes_ShorterChosen(t *testing.T) {
	// 0 -10-> 2 (direct, expensive)
	// 0 -1-> 1 -1-> 2 (via 1, cost 2)
	// Dijkstra must settle 2 via 1 with cost 2, not via 0 with cost 10.
	for _, f := range directedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 2)
			g.Set(0, 1)
			g.Set(1, 2)
			r := &recorder[int]{
				edgeWeightFn: weights(map[int]map[int]float64{
					0: {2: 10, 1: 1},
					1: {2: 1},
				}),
			}
			Dijkstra(g, 0, r)
			cost, ok := r.lastCostTo(2)
			if !ok || cost != 2 {
				t.Errorf("dist[2]: want 2 (via 1), got %v (ok=%v)", cost, ok)
			}
			// OnVisit for 2 must come from parent 1
			if !r.hasVisit(1, 2) {
				t.Errorf("expected OnVisit(1,2) for shortest path, got %v", r.visits)
			}
		})
	}
}

func TestDijkstra_Disconnected_UnreachableNotVisited(t *testing.T) {
	for _, f := range directedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			g.Set(2, 3) // isolated component
			r := &recorder[int]{}
			Dijkstra(g, 0, r)
			for _, e := range r.visits {
				if e.to == 2 || e.to == 3 {
					t.Errorf("unreachable vertex %d must not be visited", e.to)
				}
			}
			if !r.hasVisit(0, 1) {
				t.Error("reachable vertex 1 must be visited")
			}
		})
	}
}

func TestDijkstra_ShouldVisit_FiltersEdge(t *testing.T) {
	// 0 -1-> 1 -1-> 2, also 0 -1-> 2 (filtered).
	// Without filtering, 2 is reached via 0 directly (cost 1).
	// With filtering of edge (0,2), it must be reached via 1 (cost 2).
	for _, f := range directedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			g.Set(1, 2)
			g.Set(0, 2)
			r := &recorder[int]{
				shouldVisitFn: func(from, to int) bool { return !(from == 0 && to == 2) },
			}
			Dijkstra(g, 0, r)
			cost, ok := r.lastCostTo(2)
			if !ok || cost != 2 {
				t.Errorf("dist[2] should be 2 (via 1 after filtering direct edge), got %v", cost)
			}
		})
	}
}

func TestDijkstra_OnVisit_EarlyStop(t *testing.T) {
	for _, f := range directedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			for i := range 4 {
				g.Set(i, i+1)
			}
			r := &recorder[int]{
				onVisitFn: func(int, int) bool { return false },
			}
			Dijkstra(g, 0, r)
			if len(r.visits) != 1 {
				t.Errorf("expected stop after first settled vertex, got %d visits", len(r.visits))
			}
		})
	}
}

func TestDijkstra_AbsentStart_NoCallbacks(t *testing.T) {
	for _, f := range directedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			r := &recorder[int]{}
			Dijkstra(g, 99, r)
			if len(r.visits) != 0 || len(r.relaxes) != 0 {
				t.Error("absent start must produce no callbacks")
			}
		})
	}
}

// ─── A* tests ─────────────────────────────────────────────────────────────────

func TestAStar_FindsGoal(t *testing.T) {
	for _, f := range directedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			g.Set(1, 2)
			g.Set(2, 3)
			r := &recorder[int]{}
			AStar(g, 0, 3, r)
			if !slices.Contains(r.visitedDestinations(), 3) {
				t.Errorf("goal 3 must be settled, visits: %v", r.visits)
			}
			cost, ok := r.lastCostTo(3)
			if !ok || cost != 3 {
				t.Errorf("dist[3]: want 3, got %v (ok=%v)", cost, ok)
			}
		})
	}
}

func TestAStar_StopsAtGoal_NodesAfterNotSettled(t *testing.T) {
	// Chain 0→1→2→3→4: goal is 2. Nodes 3 and 4 must not be settled.
	for _, f := range directedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			for i := range 4 {
				g.Set(i, i+1)
			}
			r := &recorder[int]{}
			AStar(g, 0, 2, r)
			for _, e := range r.visits {
				if e.to == 3 || e.to == 4 {
					t.Errorf("vertex %d beyond goal must not be settled", e.to)
				}
			}
			if !slices.Contains(r.visitedDestinations(), 2) {
				t.Error("goal 2 must be settled")
			}
		})
	}
}

func TestAStar_ZeroHeuristic_SameResultAsDijkstra(t *testing.T) {
	// With a zero heuristic A* must settle the same vertices as Dijkstra
	// and produce the same final distances.
	for _, f := range directedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			g.Set(0, 2)
			g.Set(1, 3)
			g.Set(2, 3)
			w := weights[int](map[int]map[int]float64{
				0: {1: 1, 2: 4},
				1: {3: 1},
				2: {3: 1},
			})
			dijk := &recorder[int]{edgeWeightFn: w}
			Dijkstra(g, 0, dijk)

			astar := &recorder[int]{edgeWeightFn: w} // heuristicFn nil → 0
			AStar(g, 0, 3, astar)

			// Both must agree on the cost to reach goal 3
			dCost, _ := dijk.lastCostTo(3)
			aCost, _ := astar.lastCostTo(3)
			if dCost != aCost {
				t.Errorf("Dijkstra dist[3]=%v, A* dist[3]=%v — must agree", dCost, aCost)
			}
		})
	}
}

func TestAStar_Heuristic_PrioritisesGoalDirection(t *testing.T) {
	// Linear chain 0→1→2→3→4, goal=4.
	// A monotone heuristic h(n)=goal-n pushes the search straight toward the goal.
	// Verify the goal is found with correct cost.
	for _, f := range directedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			for i := range 4 {
				g.Set(i, i+1)
			}
			r := &recorder[int]{
				heuristicFn: func(current, goal int) float64 {
					if goal >= current {
						return float64(goal - current)
					}
					return 0
				},
			}
			AStar(g, 0, 4, r)
			cost, ok := r.lastCostTo(4)
			if !ok || cost != 4 {
				t.Errorf("dist[4]: want 4, got %v (ok=%v)", cost, ok)
			}
		})
	}
}

// ─── weighted benchmarks ──────────────────────────────────────────────────────

func BenchmarkDijkstra_LinearChain(b *testing.B) {
	for _, n := range traversalBenchSizes {
		for _, f := range benchFactories {
			g := f.new(TopologyParams{Features: []Feature{Directed}, Scale: n})
			for i := range n - 1 {
				g.Set(i, i+1)
			}
			tr := noopTraversal[int]{}
			b.Run(fmt.Sprintf("n=%d/%s", n, f.name), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					Dijkstra(g, 0, tr)
				}
			})
		}
	}
}

func BenchmarkDijkstra_Tree(b *testing.B) {
	for _, n := range traversalBenchSizes {
		for _, f := range benchFactories {
			g := f.new(TopologyParams{Features: []Feature{Directed}, Scale: n})
			for i := range n {
				if l := 2*i + 1; l < n {
					g.Set(i, l)
				}
				if r := 2*i + 2; r < n {
					g.Set(i, r)
				}
			}
			tr := noopTraversal[int]{}
			b.Run(fmt.Sprintf("n=%d/%s", n, f.name), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					Dijkstra(g, 0, tr)
				}
			})
		}
	}
}

func BenchmarkAStar_LinearChain(b *testing.B) {
	for _, n := range traversalBenchSizes {
		for _, f := range benchFactories {
			g := f.new(TopologyParams{Features: []Feature{Directed}, Scale: n})
			for i := range n - 1 {
				g.Set(i, i+1)
			}
			goal := n - 1
			tr := noopTraversal[int]{}
			b.Run(fmt.Sprintf("n=%d/%s", n, f.name), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					AStar(g, 0, goal, tr)
				}
			})
		}
	}
}

func BenchmarkAStar_Tree(b *testing.B) {
	for _, n := range traversalBenchSizes {
		for _, f := range benchFactories {
			g := f.new(TopologyParams{Features: []Feature{Directed}, Scale: n})
			for i := range n {
				if l := 2*i + 1; l < n {
					g.Set(i, l)
				}
				if r := 2*i + 2; r < n {
					g.Set(i, r)
				}
			}
			goal := n - 1
			tr := noopTraversal[int]{}
			b.Run(fmt.Sprintf("n=%d/%s", n, f.name), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					AStar(g, 0, goal, tr)
				}
			})
		}
	}
}

func BenchmarkDijkstra_Dense(b *testing.B) {
	sizes := []int{32, 128, 512}
	for _, n := range sizes {
		for _, f := range benchFactories {
			g := f.new(TopologyParams{Scale: n}) // undirected complete graph
			for i := range n {
				for j := i + 1; j < n; j++ {
					g.Set(i, j)
				}
			}
			tr := noopTraversal[int]{}
			b.Run(fmt.Sprintf("n=%d/%s", n, f.name), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					Dijkstra(g, 0, tr)
				}
			})
		}
	}
}

func BenchmarkAStar_Dense(b *testing.B) {
	sizes := []int{32, 128, 512}
	for _, n := range sizes {
		for _, f := range benchFactories {
			g := f.new(TopologyParams{Scale: n}) // undirected complete graph
			for i := range n {
				for j := i + 1; j < n; j++ {
					g.Set(i, j)
				}
			}
			goal := n - 1
			tr := noopTraversal[int]{}
			b.Run(fmt.Sprintf("n=%d/%s", n, f.name), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					AStar(g, 0, goal, tr)
				}
			})
		}
	}
}

// ─── helpers ──────────────────────────────────────────────────────────────────

// containsPath reports whether got contains a path equal to want.
func containsPath[Key comparable](got []Path[Key], want []Key) bool {
	for _, p := range got {
		if slices.Equal(p, want) {
			return true
		}
	}
	return false
}

// pathModes runs a sub-test for both DFSSearch and BFSSearch.
func pathModes(t *testing.T, name string, fn func(t *testing.T, mode SearchMode)) {
	t.Helper()
	t.Run(name+"/DFS", func(t *testing.T) { fn(t, DFSSearch) })
	t.Run(name+"/BFS", func(t *testing.T) { fn(t, BFSSearch) })
}

// pathsFactories is the same three implementations used everywhere.
var pathsFactories = []topoFactory{
	{"AdjacencyMatrix", func() ITopology[int] { return NewAdjacencyMatrix[int]() }},
	{"BitMatrix", func() ITopology[int] { return NewBitMatrix[int]() }},
	{"CSR", func() ITopology[int] { return NewCSR[int]() }},
}

var pathsDirectedFactories = []topoFactory{
	{"AdjacencyMatrix", func() ITopology[int] {
		return NewAdjacencyMatrix[int](TopologyParams{Features: []Feature{Directed}})
	}},
	{"BitMatrix", func() ITopology[int] {
		return NewBitMatrix[int](TopologyParams{Features: []Feature{Directed}})
	}},
	{"CSR", func() ITopology[int] {
		return NewCSR[int](TopologyParams{Features: []Feature{Directed}})
	}},
}

// ─── tests ────────────────────────────────────────────────────────────────────

func TestPaths_AbsentStart_Nil(t *testing.T) {
	for _, f := range pathsDirectedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			pathModes(t, "", func(t *testing.T, mode SearchMode) {
				if got := Paths(g, 99, false, mode); got != nil {
					t.Errorf("absent start: want nil, got %v", got)
				}
			})
		})
	}
}

func TestPaths_IsolatedVertex_Nil(t *testing.T) {
	for _, f := range pathsDirectedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Add(0)
			pathModes(t, "", func(t *testing.T, mode SearchMode) {
				if got := Paths(g, 0, false, mode); got != nil {
					t.Errorf("isolated vertex: want nil, got %v", got)
				}
			})
		})
	}
}

func TestPaths_ExcludedStart_Nil(t *testing.T) {
	for _, f := range pathsDirectedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			pathModes(t, "", func(t *testing.T, mode SearchMode) {
				if got := Paths(g, 0, false, mode, 0); got != nil {
					t.Errorf("excluded start: want nil, got %v", got)
				}
			})
		})
	}
}

func TestPaths_LinearChain_SinglePath(t *testing.T) {
	// 0→1→2→3: only one simple path from 0.
	for _, f := range pathsDirectedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			for i := range 3 {
				g.Set(i, i+1)
			}
			pathModes(t, "", func(t *testing.T, mode SearchMode) {
				got := Paths(g, 0, false, mode)
				if len(got) != 1 {
					t.Fatalf("want 1 path, got %d: %v", len(got), got)
				}
				if !containsPath(got, []int{0, 1, 2, 3}) {
					t.Errorf("expected path [0 1 2 3], got %v", got)
				}
			})
		})
	}
}

func TestPaths_BranchingTree_AllLeafPaths(t *testing.T) {
	// 0→1, 0→2, 1→3, 1→4: two leaf paths from 0.
	for _, f := range pathsDirectedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			g.Set(0, 2)
			g.Set(1, 3)
			g.Set(1, 4)
			pathModes(t, "", func(t *testing.T, mode SearchMode) {
				got := Paths(g, 0, false, mode)
				if len(got) != 3 {
					t.Fatalf("want 3 paths, got %d: %v", len(got), got)
				}
				for _, want := range [][]int{{0, 1, 3}, {0, 1, 4}, {0, 2}} {
					if !containsPath(got, want) {
						t.Errorf("missing path %v in %v", want, got)
					}
				}
			})
		})
	}
}

func TestPaths_DiamondDAG_TwoPaths(t *testing.T) {
	// 0→1→3 and 0→2→3: two distinct simple paths to the same sink.
	for _, f := range pathsDirectedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			g.Set(0, 2)
			g.Set(1, 3)
			g.Set(2, 3)
			pathModes(t, "", func(t *testing.T, mode SearchMode) {
				got := Paths(g, 0, false, mode)
				if len(got) != 2 {
					t.Fatalf("want 2 paths, got %d: %v", len(got), got)
				}
				for _, want := range [][]int{{0, 1, 3}, {0, 2, 3}} {
					if !containsPath(got, want) {
						t.Errorf("missing path %v in %v", want, got)
					}
				}
			})
		})
	}
}

func TestPaths_Undirected_BothDirections(t *testing.T) {
	// A-B undirected: paths from A are [A,B]; B's only remaining
	// neighbour is A (in path) so B is a leaf.
	for _, f := range pathsFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			pathModes(t, "", func(t *testing.T, mode SearchMode) {
				got := Paths(g, 0, false, mode)
				if len(got) != 1 || !containsPath(got, []int{0, 1}) {
					t.Errorf("want [[0 1]], got %v", got)
				}
			})
		})
	}
}

func TestPaths_Disconnected_OnlyReachable(t *testing.T) {
	for _, f := range pathsDirectedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1) // reachable component
			g.Set(2, 3) // unreachable component
			pathModes(t, "", func(t *testing.T, mode SearchMode) {
				got := Paths(g, 0, false, mode)
				for _, p := range got {
					for _, v := range p {
						if v == 2 || v == 3 {
							t.Errorf("unreachable vertex %d found in path %v", v, p)
						}
					}
				}
				if !containsPath(got, []int{0, 1}) {
					t.Errorf("missing reachable path [0 1] in %v", got)
				}
			})
		})
	}
}

func TestPaths_ExcludeVertex_PathAvoidsIt(t *testing.T) {
	// 0→1→2 and 0→3: exclude 1; only path via 3 should remain.
	for _, f := range pathsDirectedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			g.Set(1, 2)
			g.Set(0, 3)
			pathModes(t, "", func(t *testing.T, mode SearchMode) {
				got := Paths(g, 0, false, mode, 1)
				for _, p := range got {
					if slices.Contains(p, 1) {
						t.Errorf("excluded vertex 1 found in path %v", p)
					}
				}
				if !containsPath(got, []int{0, 3}) {
					t.Errorf("expected path [0 3] after excluding 1, got %v", got)
				}
			})
		})
	}
}

func TestPaths_ExcludeMultiple_AllAvoided(t *testing.T) {
	// 0→1, 0→2, 0→3: exclude 1 and 2; only [0,3] survives.
	for _, f := range pathsDirectedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			g.Set(0, 2)
			g.Set(0, 3)
			pathModes(t, "", func(t *testing.T, mode SearchMode) {
				got := Paths(g, 0, false, mode, 1, 2)
				if len(got) != 1 || !containsPath(got, []int{0, 3}) {
					t.Errorf("want [[0 3]], got %v", got)
				}
			})
		})
	}
}

// ─── cycled=true tests ────────────────────────────────────────────────────────

func TestPaths_Cycled_DirectedCycle_IncludesCyclePath(t *testing.T) {
	// 0→1→2→0: the DFS leaf [0,1,2] (all of 2's neighbours are in-path)
	// and the cycle closure [0,1,2,0] must both appear.
	for _, f := range pathsDirectedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			g.Set(1, 2)
			g.Set(2, 0)
			pathModes(t, "", func(t *testing.T, mode SearchMode) {
				got := Paths(g, 0, true, mode)
				if !containsPath(got, []int{0, 1, 2, 0}) {
					t.Errorf("cycle path [0 1 2 0] missing from %v", got)
				}
			})
		})
	}
}

func TestPaths_Cycled_SelfLoop(t *testing.T) {
	// 0→0: self-loop should produce cycle path [0,0].
	for _, f := range pathsDirectedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 0)
			pathModes(t, "", func(t *testing.T, mode SearchMode) {
				got := Paths(g, 0, true, mode)
				if !containsPath(got, []int{0, 0}) {
					t.Errorf("self-loop cycle [0 0] missing from %v", got)
				}
			})
		})
	}
}

func TestPaths_NotCycled_CyclePathAbsent(t *testing.T) {
	// With cycled=false, cycle-closing paths must never appear.
	for _, f := range pathsDirectedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			g.Set(1, 2)
			g.Set(2, 0)
			pathModes(t, "", func(t *testing.T, mode SearchMode) {
				got := Paths(g, 0, false, mode)
				for _, p := range got {
					if p[0] == p[len(p)-1] {
						t.Errorf("cycled=false must not return a cycle path, got %v", p)
					}
				}
			})
		})
	}
}

func TestPaths_Cycled_UndirectedTriangle(t *testing.T) {
	// Triangle 0-1-2: with cycled=true cycle closure paths appear.
	for _, f := range pathsFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			g.Set(1, 2)
			g.Set(2, 0)
			pathModes(t, "", func(t *testing.T, mode SearchMode) {
				got := Paths(g, 0, true, mode)
				hasCycle := false
				for _, p := range got {
					if len(p) >= 2 && p[0] == p[len(p)-1] {
						hasCycle = true
						break
					}
				}
				if !hasCycle {
					t.Errorf("expected at least one cycle-closure path, got %v", got)
				}
			})
		})
	}
}

// ─── Routes ───────────────────────────────────────────────────────────────────

func TestRoutes_SameVertex_TrivialPath(t *testing.T) {
	for _, f := range pathsDirectedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Add(0)
			pathModes(t, "", func(t *testing.T, mode SearchMode) {
				got := Routes(g, 0, 0, mode)
				if len(got) != 1 || !containsPath(got, []int{0}) {
					t.Errorf("want [[0]], got %v", got)
				}
			})
		})
	}
}

func TestRoutes_ExcludedStart_Nil(t *testing.T) {
	for _, f := range pathsDirectedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			pathModes(t, "", func(t *testing.T, mode SearchMode) {
				if got := Routes(g, 0, 1, mode, 0); got != nil {
					t.Errorf("excluded start: want nil, got %v", got)
				}
			})
		})
	}
}

func TestRoutes_ExcludedTarget_Nil(t *testing.T) {
	for _, f := range pathsDirectedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			pathModes(t, "", func(t *testing.T, mode SearchMode) {
				if got := Routes(g, 0, 1, mode, 1); got != nil {
					t.Errorf("excluded target: want nil, got %v", got)
				}
			})
		})
	}
}

func TestRoutes_Unreachable_Nil(t *testing.T) {
	for _, f := range pathsDirectedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			g.Add(2)
			pathModes(t, "", func(t *testing.T, mode SearchMode) {
				if got := Routes(g, 0, 2, mode); got != nil {
					t.Errorf("unreachable target: want nil, got %v", got)
				}
			})
		})
	}
}

func TestRoutes_LinearChain_SinglePath(t *testing.T) {
	// 0→1→2→3: only one route from 0 to 3.
	for _, f := range pathsDirectedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			for i := range 3 {
				g.Set(i, i+1)
			}
			pathModes(t, "", func(t *testing.T, mode SearchMode) {
				got := Routes(g, 0, 3, mode)
				if len(got) != 1 || !containsPath(got, []int{0, 1, 2, 3}) {
					t.Errorf("want [[0 1 2 3]], got %v", got)
				}
			})
		})
	}
}

func TestRoutes_DiamondDAG_TwoPaths(t *testing.T) {
	// 0→1→3 and 0→2→3: two routes from 0 to 3.
	for _, f := range pathsDirectedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			g.Set(0, 2)
			g.Set(1, 3)
			g.Set(2, 3)
			pathModes(t, "", func(t *testing.T, mode SearchMode) {
				got := Routes(g, 0, 3, mode)
				if len(got) != 2 {
					t.Fatalf("want 2 routes, got %d: %v", len(got), got)
				}
				for _, want := range [][]int{{0, 1, 3}, {0, 2, 3}} {
					if !containsPath(got, want) {
						t.Errorf("missing route %v in %v", want, got)
					}
				}
			})
		})
	}
}

func TestRoutes_OnlyTargetPaths_NoExtras(t *testing.T) {
	// 0→1, 0→2, 1→3: routes from 0 to 1 must not include [0,1,3].
	for _, f := range pathsDirectedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			g.Set(0, 2)
			g.Set(1, 3)
			pathModes(t, "", func(t *testing.T, mode SearchMode) {
				got := Routes(g, 0, 1, mode)
				if len(got) != 1 || !containsPath(got, []int{0, 1}) {
					t.Errorf("want [[0 1]], got %v", got)
				}
			})
		})
	}
}

func TestRoutes_BFS_ShortestFirst(t *testing.T) {
	// 0→1→2→3 with shortcut 0→3: BFS records [0,3] before [0,1,2,3].
	for _, f := range pathsDirectedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			g.Set(1, 2)
			g.Set(2, 3)
			g.Set(0, 3)
			got := Routes(g, 0, 3, BFSSearch)
			if !containsPath(got, []int{0, 3}) || !containsPath(got, []int{0, 1, 2, 3}) {
				t.Fatalf("expected both routes, got %v", got)
			}
			idx := func(want []int) int {
				for i, p := range got {
					if slices.Equal(p, want) {
						return i
					}
				}
				return -1
			}
			if idx([]int{0, 3}) > idx([]int{0, 1, 2, 3}) {
				t.Errorf("BFS must record shorter route [0 3] before longer [0 1 2 3], got %v", got)
			}
		})
	}
}

// ─── DFS vs BFS ordering ──────────────────────────────────────────────────────

func TestPaths_BFS_ShortestPathsFirst(t *testing.T) {
	// 0→1→2→3 with 0→3 shortcut: BFS records [0,3] before [0,1,2,3].
	for _, f := range pathsDirectedFactories {
		t.Run(f.name, func(t *testing.T) {
			g := f.new()
			g.Set(0, 1)
			g.Set(1, 2)
			g.Set(2, 3)
			g.Set(0, 3)
			got := Paths(g, 0, false, BFSSearch)
			// Both paths must be present.
			if !containsPath(got, []int{0, 3}) || !containsPath(got, []int{0, 1, 2, 3}) {
				t.Fatalf("expected both paths, got %v", got)
			}
			// [0,3] (length 2) must appear before [0,1,2,3] (length 4).
			idx := func(want []int) int {
				for i, p := range got {
					if slices.Equal(p, want) {
						return i
					}
				}
				return -1
			}
			if idx([]int{0, 3}) > idx([]int{0, 1, 2, 3}) {
				t.Errorf("BFS must record shorter path [0 3] before longer [0 1 2 3], got %v", got)
			}
		})
	}
}
