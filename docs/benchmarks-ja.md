# ベンチマーク

`benchmarks/` ディレクトリには、有名なベンチマーク用アルゴリズムを
単体の JavaScript プログラムとして実装したスイートと、それらを Go の
ベンチマークとして実行するハーネスが入っています。このスイートは、
Issue #5 の高速化作業にビフォー／アフターを測る安定した物差しを与える
ために作られました（Issue #6）。

## プログラム

| プログラム | 出典 | 主に効く負荷 |
| --- | --- | --- |
| `binary-trees.js` | Benchmarks Game | アロケーション、オブジェクト生成と破棄、GC 圧 |
| `fannkuch-redux.js` | Benchmarks Game | 配列アクセス、整数ループ |
| `mandelbrot.js` | Benchmarks Game | 浮動小数点ループ |
| `n-body.js` | Benchmarks Game | 浮動小数点演算、プロパティアクセス |
| `nsieve.js` | SunSpider | 配列のアロケーションと走査 |
| `partial-sums.js` | SunSpider | ループ内の `Math.*` 関数 |
| `recursive.js` | SunSpider | 関数呼び出しのオーバーヘッド（ackermann / fib / tak） |
| `spectral-norm.js` | Benchmarks Game | 浮動小数点ループ、関数呼び出し |

各プログラムは決定的で自己完結しています。結果は
`globalThis.__result` に格納され、`console` があれば出力もするので、
単体でも実行できます。

```
go run ./cmd/jswani benchmarks/n-body.js
```

8 本すべて、Node.js v24 と出力が完全一致することを確認済みです
（2026-12-11）。n-body の公開エネルギー値や、spectral-norm の
n = 100 での値 1.274219991 も含まれます。

## 実行方法

```
go test -bench . -benchmem -run '^$' ./benchmarks
# またはリポジトリのルートから:
just bench .
```

ハーネス（`benchmarks/benchmark_test.go`）は各プログラムを一度だけ
コンパイルし、no-op の `console.log` を持つランタイムを1つ作って
`RunProgram` を繰り返します。`TestBenchmarkProgramsRun` は全プログラムを
1回ずつ実行するスモークテストで、通常のテストスイートの一部です。

## ベースライン（2026-12-11）

開発 VM（AMD EPYC 9D25、linux/amd64、GOMAXPROCS=4）、Go 1.27.3、
ベンチマークスイートが main にマージされた後（PR #7）、
Issue #5 の最適化を行う前の測定値です。

| ベンチマーク | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| BinaryTrees | 198,679,352 | 73,937,833 | 953,658 |
| FannkuchRedux | 316,688,953 | 695,246 | 86,050 |
| Mandelbrot | 264,964,104 | 45,673,852 | 5,708,880 |
| NBody | 272,217,146 | 32,460,032 | 4,055,790 |
| NSieve | 224,871,760 | 49,466,897 | 2,095,425 |
| PartialSums | 95,578,613 | 10,566,538 | 1,319,750 |
| Recursive | 62,090,954 | 470,018 | 32,571 |
| SpectralNorm | 272,360,842 | 28,549,406 | 3,554,171 |

絶対値はマシンに依存します。Issue #5 で大事なのは、同じマシンでの
相対変化です。変更前に出力を保存し
（`go test -bench . -benchmem -run '^$' ./benchmarks > before.txt`）、
変更後に `benchstat before.txt after.txt` などで比較してください。

## 高速化の第一弾（2026-12-11、Issue #5）

第一弾では、Mandelbrot と N-Body の CPU プロファイルが示した変換の
オーバーヘッド（`floatToValue` 累計 約32%、`toNumeric` 累計 約22%）を
対象にしました。

1. `intToValue` の小さい整数のキャッシュは -256〜-1 しかカバーして
   おらず、最もよく使う 0 と正の整数が毎回アロケーションしていました
   （`runtime.convT64` 累計 約17%）。キャッシュを -256〜1023 に広げました。
2. `floatToInt` は整数かどうかの判定に `math.Trunc` を使っていました。
   先に範囲チェックを行い、`int64` への往復で検証する方式に変更しました。
   NaN と ±Inf は範囲チェックで弾かれ、-0 の除外も維持しています。

アロケーション回数（`-benchtime=1x`、同一 VM、変更前 → 変更後）が
決定的に測れる結果です。壁時計時間はこの共有 VM では実行ごとの
ぶれが大きいため、ここには載せません。

| ベンチマーク | allocs/op 変更前 | allocs/op 変更後 |
| --- | ---: | ---: |
| BinaryTrees | 953,732 | 952,561 |
| FannkuchRedux | 86,108 | 67,353 |
| Mandelbrot | 5,708,888 | 5,708,883 |
| NBody | 4,055,854 | 4,055,079 |
| NSieve | 2,095,496 | 2,060,555 |
| PartialSums | 1,319,896 | 1,304,357 |
| Recursive | 32,582 | 162 |
| SpectralNorm | 3,554,252 | 3,446,771 |

予想どおり、小さい整数の関数呼び出しが多い Recursive が最も
改善しました。Mandelbrot のアロケーションは浮動小数点が支配的で
ほぼ動きません。こちらは CPU 時間だけの改善です。

試して見送った案も1件あります。`vm.interrupted` のチェックを
全命令から約100命令に1回へ間引く案は、確立した割り込みの意味論を
壊しました。Go コールバックの中で発生した `Runtime.Interrupt` は
次の命令で効かなければならず、既存の割り込みテスト4件が失敗し、
キャプチャされるスタック位置も変わります。全命令チェックは維持します。

## goja との比較（2026-12-11）

`benchmarks/compare/` モジュールで、同じプログラムを goja
（github.com/dop251/goja、このフォークの大元）でも実行しました。
両エンジンは同じ実行の中でペアのサブベンチマークとして測定しています。

| ベンチマーク | jswani (ms) | goja (ms) |
| --- | ---: | ---: |
| BinaryTrees | 234 | 253 |
| FannkuchRedux | 309 | 296 |
| Mandelbrot | 351 | 440 |
| NBody | 361 | 348 |
| NSieve | 314 | 319 |
| PartialSums | 98 | 104 |
| Recursive | 65 | 67 |
| SpectralNorm | 276 | 270 |

現状の両エンジンはほぼ互角です。アロケーション数はほぼ完全に一致し
（同じ系統のため）、時間もどちらが速いか数%の範囲でしか違いません。
これはこの VM の実行ごとのばらつきの範囲内で、例外は Mandelbrot
くらいです。つまり、フォークはまだ goja から性能面で分岐しておらず、
Issue #5 はここが出発点になります。
## Node.js との比較（2026-12-11）

同じ8本のプログラムを Node.js v24.22.1（V8）で実行した結果です。
`vm` コンテキストで毎回新しいコンテキストを作り、ウォームアップ3回＋
10回の中央値で測定しました。jswani の数値は上記のベースラインです。

| ベンチマーク | jswani (ms) | Node.js (ms) | Node の速さ |
| --- | ---: | ---: | ---: |
| BinaryTrees | 199 | 4.7 | 約42倍 |
| FannkuchRedux | 317 | 8.5 | 約37倍 |
| Mandelbrot | 265 | 4.3 | 約62倍 |
| NBody | 272 | 15.8 | 約17倍 |
| NSieve | 225 | 8.2 | 約27倍 |
| PartialSums | 96 | 34.1 | 約2.8倍 |
| Recursive | 62 | 4.3 | 約14倍 |
| SpectralNorm | 272 | 5.3 | 約51倍 |

V8 は JIT エンジンなので大きな差がつくのは想定内です。表からは、差が
最も大きい場所（タイトな浮動小数点ループとアロケーションのループ）と、
最も小さい場所（`Math.*` 中心の partial-sums。両エンジンとも時間の
大半を同じ libm ルーチンで過ごす）が読み取れます。

ベースライン測定の生出力:

```
goos: linux
goarch: amd64
pkg: github.com/kujirahand/jswani-go/benchmarks
cpu: AMD EPYC 9D25 126-Core Processor
BenchmarkBinaryTrees-4           6   198679352 ns/op   73937833 B/op    953658 allocs/op
BenchmarkFannkuchRedux-4         4   316688953 ns/op     695246 B/op     86050 allocs/op
BenchmarkMandelbrot-4            4   264964104 ns/op   45673852 B/op   5708880 allocs/op
BenchmarkNBody-4                 4   272217146 ns/op   32460032 B/op   4055790 allocs/op
BenchmarkNSieve-4                5   224871760 ns/op   49466897 B/op   2095425 allocs/op
BenchmarkPartialSums-4          12    95578613 ns/op   10566538 B/op   1319750 allocs/op
BenchmarkRecursive-4            18    62090954 ns/op     470018 B/op     32571 allocs/op
BenchmarkSpectralNorm-4          4   272360842 ns/op   28549406 B/op   3554171 allocs/op
PASS
```
