package compare

import (
	"fmt"
	"testing"

	"github.com/dop251/goja"
	"github.com/go-quickjs/go-quickjs"
	"github.com/kujirahand/jswani-go/jswani"
)

// issue91Runner compiles each snippet once and keeps a single runtime alive.
func issue91Runner(tb testing.TB, engine string) func(string) func() string {
	tb.Helper()
	switch engine {
	case "jswani":
		r := newJswani(tb)
		return func(src string) func() string {
			p, err := jswani.Compile("issue91.js", src, false)
			if err != nil {
				tb.Fatal(err)
			}
			return func() string {
				v, err := r.RunProgram(p)
				if err != nil {
					tb.Fatal(err)
				}
				return v.String()
			}
		}
	case "goja":
		r := newGoja(tb)
		return func(src string) func() string {
			p, err := goja.Compile("issue91.js", src, false)
			if err != nil {
				tb.Fatal(err)
			}
			return func() string {
				v, err := r.RunProgram(p)
				if err != nil {
					tb.Fatal(err)
				}
				return v.String()
			}
		}
	case "quickjs", "quickjs-jit":
		r := newQuickJS(tb, engine == "quickjs-jit")
		tb.Cleanup(func() {
			if err := r.Close(); err != nil {
				tb.Error(err)
			}
		})
		return func(src string) func() string {
			p, err := quickjs.Compile("issue91.js", src)
			if err != nil {
				tb.Fatal(err)
			}
			return func() string {
				v, err := r.RunProgram(p)
				if err != nil {
					tb.Fatal(err)
				}
				if r.HasPendingJobs() {
					if err := r.RunJobs(); err != nil {
						tb.Fatal(err)
					}
				}
				return v.String()
			}
		}
	}
	tb.Fatalf("unsupported engine: %s", engine)
	return nil
}

const issue91TreeSetup = `
var N = 32767, nodes, root;
function Empty() {}
function Node(left,right) { this.left=left; this.right=right; }
function emptyBatch() { nodes=new Array(N); for(var i=0;i<N;i++) nodes[i]=new Empty(); }
function seededBatch() { nodes=new Array(N); for(var i=0;i<N;i++) nodes[i]=new Node(null,null); }
function tree(d) { return d>0 ? new Node(tree(d-1),tree(d-1)) : new Node(null,null); }
function check(n) { return n.left===null ? 1 : 1+check(n.left)+check(n.right); }
function writes() { for(var i=0;i<N;i++) {nodes[i].left=i;nodes[i].right=null;} return nodes[N-1].left+1; }
`

var issue91Phases = []struct{ name, prepare, body string }{
	{"EmptyConstruct", "", "emptyBatch(); nodes.length"},
	{"ConstructTwoFields", "", "seededBatch(); nodes.length"},
	{"FirstWrites", "emptyBatch()", "writes()"},
	{"Overwrite", "seededBatch()", "writes()"},
	{"BuildOnly", "", "root=tree(14); 32767"},
	{"TraverseOnly", "root=tree(14)", "check(root)"},
	{"BuildAndTraverse", "", "root=tree(14); check(root)"},
}

func TestIssue91KnownResults(t *testing.T) {
	cases := map[string]string{
		"binary-trees.js":  "stretch tree of depth 14 check: 32767\n8192 trees of depth 4 check: 253952\n2048 trees of depth 6 check: 260096\n512 trees of depth 8 check: 261632\n128 trees of depth 10 check: 262016\n32 trees of depth 12 check: 262112\nlong lived tree of depth 13 check: 16383",
		"async-promise.js": "9180000:22480994:162490265:11113382",
	}
	for _, engine := range mustEngines(t) {
		for file, want := range cases {
			t.Run(engine+"/"+file, func(t *testing.T) {
				compile := issue91Runner(t, engine)
				compile(readSource(t, file))()
				if got := compile("__result")(); got != want {
					t.Fatalf("got %q want %q", got, want)
				}
			})
		}
	}
}

func TestIssue91TreePhases(t *testing.T) {
	for _, engine := range mustEngines(t) {
		for _, phase := range issue91Phases {
			t.Run(engine+"/"+phase.name, func(t *testing.T) {
				compile := issue91Runner(t, engine)
				compile(issue91TreeSetup)()
				prepare, run := compile(phase.prepare), compile(phase.body)
				for i := 0; i < 2; i++ {
					prepare()
					if got := run(); got != "32767" {
						t.Fatalf("got %s", got)
					}
					if phase.name == "BuildOnly" {
						if got := compile("check(root)")(); got != "32767" {
							t.Fatalf("built tree has %s nodes", got)
						}
					}
				}
			})
		}
	}
}

func BenchmarkIssue91Tree(b *testing.B) {
	for _, phase := range issue91Phases {
		b.Run(phase.name, func(b *testing.B) {
			for _, engine := range mustEngines(b) {
				b.Run(engine, func(b *testing.B) {
					compile := issue91Runner(b, engine)
					compile(issue91TreeSetup)()
					prepare, run := compile(phase.prepare), compile(phase.body)
					b.ReportAllocs()
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						if phase.prepare != "" {
							b.StopTimer()
							prepare()
							b.StartTimer()
						}
						if got := run(); got != "32767" {
							b.Fatalf("got %s", got)
						}
					}
				})
			}
		})
	}
}

func BenchmarkIssue91Compile(b *testing.B) {
	for _, engine := range mustEngines(b) {
		b.Run(engine, func(b *testing.B) {
			sources := make([]string, len(programFiles))
			for i, f := range programFiles {
				sources[i] = readSource(b, f)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				for j, src := range sources {
					var err error
					switch engine {
					case "jswani":
						_, err = jswani.Compile(programFiles[j], src, false)
					case "goja":
						_, err = goja.Compile(programFiles[j], src, false)
					case "quickjs", "quickjs-jit":
						_, err = quickjs.Compile(programFiles[j], src)
					default:
						err = fmt.Errorf("unsupported engine %s", engine)
					}
					if err != nil {
						b.Fatal(err)
					}
				}
			}
		})
	}
}
