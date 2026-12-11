# ベンチマーク

このフォルダは、Issue #5 の高速化作業のためのベンチマークスイート（Issue #6 で作成）です。
よく知られた古典的なベンチマークアルゴリズムを、単体で動く決定的な JavaScript プログラムとして収録し、
それらを Go のベンチマークとして実行するハーネス（`benchmark_test.go`）を備えています。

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
| `spectral-norm.js` | 無限行列のスペクトルノルム (n = 100) | Computer Language Benchmarks Game |
| `string-concat.js` | 文字列の組み立て: `+=`、`join`、テンプレートリテラル、`repeat`、`concat` | オリジナル（このスイート） |
| `string-ops.js` | 文字列メソッド: split/join、replace、indexOf、slice、大文字小文字変換、trim、charCodeAt、startsWith | オリジナル（このスイート） |
| `string-regexp.js` | 5000 行のログに対する正規表現: test、exec、match、replace、split、search | オリジナル（このスイート） |
| `object-access.js` | プロパティアクセス、メソッド呼び出し、`in`/hasOwnProperty、追加と削除、keys/values/entries、for-in | オリジナル（このスイート） |
| `sorting.js` | クイック／マージ／ヒープ／挿入ソートと組み込みの `sort` | オリジナル（このスイート） |
| `array-ops.js` | 配列メソッド: push/pop、map/filter/reduce、slice/splice、concat、flat、join、reverse、fill | オリジナル（このスイート） |
| `string-large.js` | 約 700000 文字の巨大な文字列に対する操作: indexOf、includes、split、replace、match、slice | オリジナル（このスイート） |
| `json.js` | 5000 レコード（約 1 MB）の `JSON.stringify` / `JSON.parse` の往復 | オリジナル（このスイート） |

どのプログラムも IIFE で囲まれており、同じランタイム内で繰り返し実行できます。
結果は `globalThis.__result` に代入され、`console` が定義されていれば `console.log` で出力されます。
期待値が分かっている場合は、各ファイル先頭のコメントに記載しています。

## 実行方法

リポジトリのルートからすべてのベンチマークを実行します。

```sh
go test -bench . -benchmem -run '^$' ./benchmarks
# justfile を使う場合:
just bench .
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
