# ベンチマーク

[English](README.md)

このフォルダは、Issue #5 の高速化作業のためのベンチマークスイート（Issue #6 で作成）です。
よく知られた古典的なベンチマークアルゴリズムを、単体で動く決定的な JavaScript プログラムとして収録し、
それらを Go のベンチマークとして実行するハーネス（`benchmark_test.go`）を備えています。
各プログラムは現在の `jswani` で1回あたり **約 500 ms/op** 前後になるよう調整されています。

## プログラム一覧

| ファイル | アルゴリズム | 出典 |
| --- | --- | --- |
| `binary-trees.js` | 多数の二分木の生成と走査 | Computer Language Benchmarks Game |
| `fannkuch-redux.js` | 順列に対するパンケーキ反転 (n = 8) | Computer Language Benchmarks Game |
| `mandelbrot.js` | マンデルブロ集合（PBM 出力の代わりにバイトのチェックサム） | Computer Language Benchmarks Game |
| `n-body.js` | 木星型惑星の N 体シミュレーション | Computer Language Benchmarks Game |
| `nsieve.js` | エラトステネスの篩 | SunSpider (`access-nsieve`) |
| `partial-sums.js` | 9 種類の部分和級数 | SunSpider (`math-partial-sums`) |
| `recursive.js` | アッカーマン関数・フィボナッチ・竹内関数 | SunSpider (`controlflow-recursive`) |
| `spectral-norm.js` | 無限行列のスペクトルノルム (n = 260) | Computer Language Benchmarks Game |
| `string-concat.js` | 文字列の組み立て: `+=`、`join`、テンプレートリテラル、`repeat`、`concat` | オリジナル（このスイート） |
| `string-ops.js` | 文字列メソッド: split/join、replace、indexOf、slice、大文字小文字変換、trim、charCodeAt、startsWith | オリジナル（このスイート） |
| `string-regexp.js` | 5000 行のログに対する正規表現: test、exec、match、replace、split、search | オリジナル（このスイート） |
| `object-access.js` | プロパティアクセス、メソッド呼び出し、`in`/hasOwnProperty、追加と削除、keys/values/entries、for-in | オリジナル（このスイート） |
| `sorting.js` | クイック／マージ／ヒープ／挿入ソートと組み込みの `sort` | オリジナル（このスイート） |
| `array-ops.js` | 配列メソッド: push/pop、map/filter/reduce、slice/splice、concat、flat、join、reverse、fill | オリジナル（このスイート） |
| `string-large.js` | 約 700000 文字の巨大な文字列に対する操作: indexOf、includes、split、replace、match、slice | オリジナル（このスイート） |
| `json.js` | 5000 レコード（約 1 MB）の `JSON.stringify` / `JSON.parse` の往復 | オリジナル（このスイート） |
| `closure.js` | レキシカルスコープ（`let`/`const`）、クロージャ、Upvalue 読み書き、カリー化、コールバック | オリジナル（このスイート） |
| `map-set.js` | ES6 `Map`（整数・文字列・オブジェクトキー）と `Set` 操作 | オリジナル（このスイート） |
| `async-promise.js` | `async`/`await`、`Promise.resolve`/`.then` チェーン、`Promise.all`、`Promise.race` | オリジナル（このスイート） |

どのプログラムも IIFE で囲まれており、同じランタイム内で繰り返し実行できます。
結果は `globalThis.__result` に代入され、`console` が定義されていれば `console.log` で出力されます。
期待値が分かっている場合は、各ファイル先頭のコメントに記載しています。

## 実行方法

リポジトリのルートからすべてのベンチマークを実行します。

```sh
go test -bench . -benchmem -run '^$' ./benchmarks
# justfile を使う場合（jswani/goja/quickjs を -benchtime=1s で比較し、
# リアルタイム進捗・棒グラフ・表彰・サマリー表示と bench.csv / bench.md 出力を行う）:
just bench
# じっくり計測する場合（-benchtime=10s）:
just bench-long
# 出力ファイルや benchtime を変更する場合:
just bench bench.csv 5s
# 既存の bench.csv からグラフと表彰を再表示する場合:
just bench-show bench.csv
```

スモークテスト（全プログラムをエラーなく 1 回実行）:

```sh
go test ./benchmarks
```

CLI で 1 つのプログラムだけを実行する場合:

```sh
go run ./cmd/jswani benchmarks/n-body.js
```

## goja と go-quickjs との比較

`compare/` サブディレクトリは独立した Go モジュールで、同じプログラムを
jswani と goja（github.com/dop251/goja）と go-quickjs
（github.com/go-quickjs/go-quickjs、QuickJS-NG の純Go再実装）の
3エンジンで実行して比較できます。

```sh
cd benchmarks/compare
go test -bench . -benchmem -run '^$' .
```

本体のモジュールが goja にも go-quickjs にも依存しないよう、
別モジュールにしています。このモジュールのスモークテストでは、
3エンジンすべての `__result` が一致することも確認しています。

### エンジンの選択（Issue #29）

既定では3エンジンすべてが動きます。`-bench` の正規表現を書かずに
対象を絞るには、環境変数 `BENCH_ENGINES` か `-bench-engines` フラグ
（フラグが優先）を使います。指定できる名前は `jswani`、`goja`、
`quickjs`（`go-quickjs` は別名）、`quickjs-jit` で、未知の名前は
エラーになります。スモークテストも同じ選択に従います。

```sh
BENCH_ENGINES=jswani,goja go test -bench . -benchmem -run '^$' .
go test -bench . -benchmem -run '^$' . -bench-engines=jswani
```

`quickjs` は常に **JIT 最適化なし** のインタプリタです
（ランタイムを `WithJIT` なしで作ります）。そのため JIT なしの
状態だけを単独で測って確認でき、既定のエンジン集合にも含まれます。
`quickjs-jit` は任意選択で、go-quickjs の実験的 JIT を有効にします。
実際にネイティブへコンパイルされるのは対応プラットフォームで
`-tags quickjs_jit` を付けたビルドだけであり、それ以外では
インタプリタへフォールバックし、その旨の警告がログに出ます。

```sh
BENCH_ENGINES=quickjs,quickjs-jit go test -tags quickjs_jit -bench . -benchmem -run '^$' .
```

なお選択は実行時のもので、compare モジュール自体は全エンジンを
コンパイルします。compare モジュールをビルドせずに jswani 単体を
測りたい場合は、上記の `./benchmarks` パッケージを使ってください。

## CSV 出力（Issue #29）

`tools/benchcsv` は `go test -bench` のテキスト出力を CSV
（列: `benchmark,engine,iterations,ns_per_op,b_per_op,allocs_per_op,measured_at,git_revision`）
に変換します。結果を蓄積して時系列で比較できます。

```sh
# jswani 単体（compare モジュールのビルド不要）:
just bench-csv bench.csv
# 全エンジン／選択したエンジン:
just bench-compare-csv bench-compare.csv
BENCH_ENGINES=jswani,goja just bench-compare-csv bench-compare.csv
# 手動の場合:
go test -bench . -benchmem -run '^$' ./benchmarks | go run ./benchmarks/tools/benchcsv -o bench.csv
```

2つの CSV を比べると allocs の劣化を検出できます（`allocs/op` が
しきい値、既定5%、を超えて増えた行に印が付きます。
`-fail-on-regression` を付けると該当時に非ゼロで終了します）。

```sh
just bench-diff before.csv after.csv
go run ./benchmarks/tools/benchcsv diff -threshold 10 before.csv after.csv
```
