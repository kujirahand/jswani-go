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
Issue #5 の最適化を行う前の測定値です。

| ベンチマーク | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| BinaryTrees | 176,379,216 | 73,937,660 | 953,656 |
| FannkuchRedux | 300,955,741 | 695,246 | 86,050 |
| Mandelbrot | 259,053,356 | 45,673,836 | 5,708,880 |
| NBody | 278,167,738 | 32,460,040 | 4,055,790 |
| NSieve | 220,351,991 | 49,466,865 | 2,095,425 |
| PartialSums | 92,521,490 | 10,566,524 | 1,319,750 |
| Recursive | 71,313,341 | 469,739 | 32,571 |
| SpectralNorm | 273,783,342 | 28,549,414 | 3,554,171 |

絶対値はマシンに依存します。Issue #5 で大事なのは、同じマシンでの
相対変化です。変更前に出力を保存し
（`go test -bench . -benchmem -run '^$' ./benchmarks > before.txt`）、
変更後に `benchstat before.txt after.txt` などで比較してください。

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
