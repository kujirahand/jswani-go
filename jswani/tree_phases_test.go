package jswani

import "testing"

func BenchmarkTreePhases(b *testing.B) {
	for _, tc := range []struct{ name, setup, body string }{
		{"Allocate", "", "for(let i=0;i<32767;i++) nodes[i]=new Node()"},
		{"FirstWrite", "for(let i=0;i<32767;i++) nodes[i]=new Node()", "for(let i=0;i<32767;i++){nodes[i].left=nodes[2*i+1]||null;nodes[i].right=nodes[2*i+2]||null}"},
		{"Traverse", "nodes[0]=tree(14)", "if(check(nodes[0])!==32767)throw Error()"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			r := New()
			_, err := r.RunString(`function Node(){}
 function tree(d){return d?{left:tree(d-1),right:tree(d-1)}:{left:null,right:null}}
 function check(n){return n.left===null?1:1+check(n.left)+check(n.right)}
 var nodes=new Array(32767);`)
			if err != nil {
				b.Fatal(err)
			}
			compile := func(s string) *Program {
				p, err := Compile("", "(function(){"+s+"})()", false)
				if err != nil {
					b.Fatal(err)
				}
				return p
			}
			setup, body := compile(tc.setup), compile(tc.body)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				if _, err := r.RunProgram(setup); err != nil {
					b.Fatal(err)
				}
				b.StartTimer()
				if _, err := r.RunProgram(body); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
