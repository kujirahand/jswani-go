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
| `string-concat.js` | オリジナル | 文字列の組み立て: `+=`、`join`、テンプレートリテラル、`repeat`、`concat` |
| `string-ops.js` | オリジナル | 約 20000 文字のテキストと 2000 語に対する String.prototype メソッド |
| `string-regexp.js` | オリジナル | 5000 行のログに対する正規表現の test/exec/match/replace/split/search |
| `object-access.js` | オリジナル | プロパティアクセス、メソッド呼び出し、`in`/hasOwnProperty、追加と削除、列挙 |
| `sorting.js` | オリジナル | 配列アクセスと比較: 手書きソートと組み込み `sort` |
| `array-ops.js` | オリジナル | 組み込み Array メソッド: push/pop、map/filter/reduce、slice/splice、flat、fill |
| `string-large.js` | オリジナル | 約 700000 文字の巨大な文字列に対する String/RegExp 操作 |
| `json.js` | オリジナル | 5000 レコード（約 1 MB）の `JSON.stringify` / `JSON.parse` |

各プログラムは決定的で自己完結しています。結果は
`globalThis.__result` に格納され、`console` があれば出力もするので、
単体でも実行できます。

```
go run ./cmd/jswani benchmarks/n-body.js
```

16 本すべて、Node.js v24 と __result が完全一致することを確認済みです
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
## 高速化の第二弾（2026-12-11、Issue #5）

ArrayOps のアロケーション・プロファイルで `generic_push` が上位の
割り当て元として出てきました。`Array.prototype.push` は、よく使う
配列メソッドの中で唯一 fast path を持たないメソッドでした（pop には
既にあります）。push のたびに文字列キーの `length` 往復、つまり
`getStr("length")`（`getLengthProp`／`intToValue` 経由で長さを
ボックス化）と `setOwnStr("length", …)` のコストがかかっていました。

`arrayproto_push` は、length が書き込み可能な実物の `*arrayObject`
を直接処理するようになりました。`a.length` を読み、要素の書き込みは
通常の `obj.self.setOwnIdx` 経由（プロトタイプの setter、拡張可否の
チェック、ループ途中での疎配列への変換が `generic_push` とまったく
同じ挙動になります）で行い、最後に `setLengthInt` で長さを合わせます。
`math.MaxUint32` 以上の長さと、配列でないレシーバは引き続き
`generic_push` を使います。

結果（allocs/op、`-benchtime=1x`、同一 VM）: ArrayOps が
3,752,888 → 3,311,285（-11.8%）。他のベンチマークはノイズの範囲で
不変でした。`jswani/tests/array_push_test.go` に、プロトタイプの
setter、凍結配列、配列風オブジェクト、疎配列への変換、例外を投げる
setter のケースを含む7件のテストを追加しました。

## 高速化の第三弾（2026-12-11、Issue #5）

float 中心のループを狙った2つの変更です（詳細は
[docs/speedup-ja.md](speedup-ja.md)）。`_add`／`_sub`／`_mul`／
`_div` の数値 fast path で `toNumeric`（演算のたびに `valueFloat`
オペランドを再ボックス化していた）を省略することと、汎用の
評価・変換順序を完全に保ったまま中間の積をアクティベーション
ごとの tmp スロットに非ボックスで保持する融合 multiply-add
命令対です。

結果（allocs/op、`-benchtime=1x`、同一 VM）:

| Benchmark | Before | After |
| --- | ---: | ---: |
| Mandelbrot | 5,708,878 | 1,461,749 |
| NBody | 4,055,026 | 1,504,515 |
| SpectralNorm | 3,446,700 | 2,656,415 |
| PartialSums | 1,304,250 | 1,019,025 |

他のベンチマークはノイズの範囲で不変です。

## 高速化の第四弾（2026-12-11、Issue #21）

Issue #21 に投稿した設計に基づく数値式モードです。PR-0 で
タグ付き数値命令（`_toNum`、`_nAdd`/`_nSub`/`_nMul`/`_nDiv`、
`_nNeg`/`_nPlus`、`_nCmp`、`_nBox`）を追加し、値をアクティベーション
ごとの `fusedTmp` スロットに非ボックスの float またはタグ付き
Value として保持できるようにしました。PR-1 でコンパイラが、
算術演算子を2つ以上含む式ツリーと、算術を含む関係比較に対して
これらの命令を出すようになりました。中間結果は非ボックスのまま
で、ボックス化は最終結果の1回だけです。文字列リテラルを含む
ツリーは従来の汎用経路のままです。評価・変換順序は汎用シーケンス
と完全に同一（各演算子が同じ位置でオペランドを変換する）ため、
`valueOf` の副作用、BigInt の混在、文字列連結の挙動は従来どおり
です。

結果（allocs/op、`-benchtime=1x`、同じ VM）:

| ベンチマーク | 変更前 | 変更後 |
| --- | ---: | ---: |
| Mandelbrot | 1,461,752 | 495,493 |
| NBody | 1,504,539 | 1,054,445 |
| SpectralNorm | 2,656,409 | 1,200,968 |
| PartialSums | 1,019,026 | 775,456 |

StringConcat、Recursive、ObjectAccess は誤差範囲で不変です。
テスト: `jswani/tests/numeric_expr_test.go`（意味論と変換順序）、
`jswani/numeric_expr_internal_test.go`（命令の出力）、
`jswani/numeric_ops_internal_test.go`（命令自体）。Test262 は
全件合格を維持しています。

## 高速化の第五弾（2026-12-11、Issue #21 PR-2）

Issue #21 の設計に基づく数値ローカルスロットです。対象となる
var binding（関数スコープ、アクセスポイントがすべて単純な形、
数値モードでの利用が汎用ロード以上）は、Value スタックではなく
fusedTmp フレーム内の数値一時領域の上に置かれたタグ付きスロット
に住むため、ローカルの数値読み書きではボックス化が一切起きなく
なりました。スロットの初期化はアクティベーション世代（epoch）
方式です: fusedTmp と並行する世代配列が「そのスロットを書いた
アクティベーション」を記録し、未書き込みのスロットは undefined
として読めるため、スロットのスライスが呼び出し間で再利用されて
も入口での初期化は不要です。対象 binding の汎用ロード／ストアは
スロット版に書き換えられ、その境界でのみボックス化します。

結果（allocs/op、`-benchtime=1x`、同じ VM）:

| ベンチマーク | 変更前 | 変更後 |
| --- | ---: | ---: |
| Mandelbrot | 495,493 | 2,634 |
| NBody | 1,054,445 | 854,390 |
| SpectralNorm | 1,200,968 | 1,201,129 |
| PartialSums | 775,456 | 775,516 |

テスト: `jswani/tests/numeric_slots_test.go`（意味論: 再帰、
兄弟呼び出し、ジェネレータ、async、例外、クロージャ）と
`jswani/numeric_slots_internal_test.go`（命令の出力と対象判定）。
Test262 は全件合格を維持しています。

## 追加プログラムのベースライン（2026-12-11）

従来の8本の再確認と同じ実行で測定しました。同じ開発 VM
（AMD EPYC 9D25、linux/amd64、GOMAXPROCS=4）、Go 1.27.3 です。
この VM は共有のため、絶対時間は実行ごとに大きく変動します
（同じ実行で従来の8本も上記ベースラインの 0.5 倍〜5 倍になりました）。
B/op と allocs/op は安定しており、こちらの方が信頼できる数値です。

| ベンチマーク | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| StringConcat | 485,753,854 | 69,045,453 | 2,545,468 |
| StringOps | 281,939,843 | 39,621,718 | 1,928,637 |
| StringRegexp | 329,134,289 | 59,942,494 | 1,010,868 |
| ObjectAccess | 305,108,826 | 33,915,358 | 1,400,483 |
| Sorting | 266,203,513 | 18,336,152 | 1,396,527 |
| ArrayOps | 412,366,916 | 144,507,965 | 3,801,021 |
| StringLarge | 154,456,497 | 53,896,336 | 998,200 |
| JSON | 280,437,719 | 112,952,156 | 2,533,723 |

Sorting は当初、100,000 要素の数値配列に対する組み込み sort を含むため
新規プログラムの中で最も重く（約1.8秒）、規模を縮小しました（クイックソート
4,000 件、マージ／ヒープソート各 2,500 件、挿入ソート 600 件、組み込み数値
sort 10,000 件、組み込み文字列 sort 2,000 件）。大きな配列は ArrayOps
（100,000 要素）、StringLarge、JSON で引き続きカバーします。StringLarge は 695,650 文字
（12,000 行）の単一の大きな文字列を対象にします。JSON プログラムは
5,000 レコードを往復させ、レコード配列の `JSON.stringify` 1 回分は
979,796 文字（ラッパー付きは 989,819 文字）です。

16 本すべて、Node.js v24 と `__result` が完全一致することを確認済み
です（2026-12-11）。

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
## go-quickjs との比較（2026-12-11）

`benchmarks/compare/` モジュールは、全プログラムを go-quickjs
（github.com/go-quickjs/go-quickjs v0.46.0、QuickJS-NG の純Go再実装）
でも実行し、3つ目のサブベンチマークとして比較できるようになりました。
16本すべてで `__result` が jswani・goja と一致します（compare
モジュールのスモークテストが3エンジンとも確認するようになりました）。

開発 VM での1回の測定（`-benchtime=2x`。共有 VM のため jswani／goja
の列はぶれが大きく参考値ですが、go-quickjs との差はノイズより
はるかに大きいです）:

| ベンチマーク | jswani (ms) | goja (ms) | go-quickjs (ms) | go-quickjs の速さ（対 jswani） |
| --- | ---: | ---: | ---: | ---: |
| BinaryTrees | 345 | 195 | 47 | 約7倍 |
| FannkuchRedux | 297 | 308 | 32 | 約9倍 |
| Mandelbrot | 323 | 268 | 11 | 約29倍 |
| NBody | 336 | 705 | 14 | 約25倍 |
| NSieve | 329 | 264 | 21 | 約16倍 |
| PartialSums | 90 | 110 | 16 | 約5.5倍 |
| Recursive | 64 | 72 | 19 | 約3.3倍 |
| SpectralNorm | 385 | 290 | 39 | 約10倍 |
| StringConcat | 298 | 510 | 53 | 約5.6倍 |
| StringOps | 212 | 260 | 51 | 約4.2倍 |
| StringRegexp | 164 | 160 | 46 | 約3.6倍 |
| ObjectAccess | 150 | 247 | 61 | 約2.5倍 |
| Sorting | 195 | 179 | 28 | 約7倍 |
| ArrayOps | 475 | 601 | 140 | 約3.4倍 |
| StringLarge | 124 | 120 | 68 | 約1.8倍 |
| JSON | 501 | 413 | 78 | 約6.5倍 |

注意が2点あります。第一に、これは go-quickjs のインタプリタのみの
結果です。実験的な JIT にはビルドタグと明示的なオプションが必要で、
この計測ではどちらも使っていません（現在は任意選択の
`quickjs-jit` エンジンとして別途測れるようになりました。
本文末尾を参照）。第二に、`B/op` と `allocs/op` は
go-quickjs では比較になりません。値は自前のヒープで管理されるため、
Go 側のアロケーションは構造的に小さくなります。意味があるのは
時間だけで、レジスタベース＋ネイティブハンドラの設計が、現在の
jswani／goja の値のツリーウォークに対してどれだけの伸びしろを
持つかを示しています。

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


## 高速化 第六弾: 複合代入の数値化（Issue #21, PR-3）

- 識別子への複合代入（`+=`、`-=`、`*=`、`/=`)が数値アクセスポイント
  経由でコンパイルされるようになった。対象を tmp レジスタへ読み、
  右辺を次のレジスタへ評価し（数値ツリーならツリーとして）、
  数値演算子で結合して書き戻す。評価順序と変換順序は汎用経路と
  完全一致する（対象を先に読み、変換は演算子の中で行う）。
- これにより累積変数が数値アクセスポイントを持つようになり、
  数値ローカルスロットの対象になった: PartialSums の allocs は
  53%減（775,516 → 364,185）、SpectralNorm は 66%減
  （1,201,129 → 404,776）。Mandelbrot（2,633）と N-Body（854,311）
  は不変で、StringConcat も改善した（2,137,837 → 1,968,494）。
- 右辺の中の入れ子の複合代入（`a += (b += 2)`)が保存した対象
  レジスタを上書きする問題が当初あったため、コンパイラは右辺の
  発行全体にわたって両方のテンポラリを予約する。レビューで発見し、
  回帰テストとミューテーションで担保した。
- 融合 multiply-add 命令の扱いの判断: 残す。数値式モードは純粋な
  算術ツリーでは融合を包含するが、融合命令は文字列リテラルを含む
  ツリーの高速経路と、数値モード無効時のフォールバックとして
  残る。
- 残りのフォローアップ（今回の範囲外）: `%=` などの他の複合演算子、
  `let`/`const` のスロット化、3番地形式。

## ベンチマーク基盤: CSV出力とエンジン選択（2026-12-11、Issue #29）

- 新ツール `benchmarks/tools/benchcsv` が `go test -bench` の
  テキスト出力（標準入力またはファイル）を CSV に変換する。
  列は `benchmark,engine,iterations,ns_per_op,b_per_op,allocs_per_op,measured_at,git_revision`。
  `measured_at` の既定は変換時刻（RFC3339）、`git_revision` の
  既定は `git rev-parse HEAD` で、いずれも `-time` / `-rev` で
  上書きできる。ベンチマーク行以外（`goos:`、`PASS` 等）は無視し、
  サブベンチマーク名（`BenchmarkX/jswani-4`）はベンチマーク名と
  エンジンに分割する。トップレベルのベンチマークには `-engine`
  の値（既定 `jswani`）が付く。
- 同ツールで2つの CSV を比較できる:
  `benchcsv diff [-threshold 5] [-fail-on-regression] before.csv after.csv`
  はベンチマーク／エンジンごとに allocs と ns の変化率を一覧し、
  allocs がしきい値を超えて増えた行に印を付ける。
- compare ハーネスは `-bench` の正規表現なしでエンジンを選べる
  ようになった: `benchmarks/compare` の環境変数 `BENCH_ENGINES`
  か `-bench-engines` フラグ（フラグが優先）。指定できる名前は
  `jswani`、`goja`、`quickjs`（別名 `go-quickjs`）で、未知の
  名前はエラー、重複は除かれ、スモークテストも同じ選択に従う。
  選択は実行時のものなので、compare モジュールをビルドせずに
  jswani を測る役割は引き続き `./benchmarks` パッケージが担う。
- `just bench [file]` は比較結果を既定で `bench.csv` に出力し、
  プロジェクトルートに `bench.md` を生成する。表は ms/op と
  jswani に対する倍率を示し、total は各項目の ms/op の合計。
  既存の CSV からは `go run ./benchmarks/tools/benchmd bench.csv bench.md` で生成できる。
- その他のレシピには `just bench-csv [file]`、`just bench-compare-csv [file]`、
  `just bench-diff <before.csv> <after.csv> [threshold]`。
- このVMでエンドツーエンドに検証済み: jswani 単体の CSV は
  全16ベンチを含み、`BENCH_ENGINES=jswani,goja` は quickjs 行
  なしで32行を出し、`-bench-engines=quickjs` は quickjs だけを
  実行し、自己比較の diff は全行 0.0% になる。ミューテーション
  チェック（劣化判定の反転、パーサでの B/op と allocs/op の
  入れ替え、エンジン絞り込みの無効化）はいずれも新しいテスト
  で検出できた。
- Sol レビューで指摘された3点も修正した: 使い方の例でファイル
  引数の後にフラグを置くと Go の flag パッケージがそこで解析を
  終える問題、CSV 読み込みで数値でない値や欠けた値を 0 として
  扱わず行番号付きエラーにする変更、B/op や allocs/op が無い
  場合（`-benchmem` なしの実行）に未測定を 0 と書かず変換を
  失敗させる変更。

## quickjs の JIT あり／なし（2026-12-11、Issue #29 のフォローアップ）

compare ハーネスの `quickjs` エンジンは、JIT 最適化なしの状態を
明示したものになった: ランタイムは `quickjs.New()` をオプション
なしで作り、go-quickjs v0.46.0 ではこれはビルドタグによらず
インタプリタのみになる。既定のエンジン集合に残るため、JIT なしの
数値はいつでも取得でき、テキスト出力でも CSV（`engine=quickjs`）
でもそのように区別される。

比較用に、任意選択の `quickjs-jit` エンジン（既定集合には含まない）
も追加した。こちらは `quickjs.WithJIT()` と
`WithJITBackground(false)`（その場でコンパイルし、計測が決定的に
なる）でランタイムを作る。実際にネイティブへコンパイルされるのは
`-tags quickjs_jit` 付きで linux/amd64、windows/amd64、
darwin/arm64、linux/arm64 のビルドだけであり、それ以外では
go-quickjs が黙ってインタプリタへフォールバックするため、
ハーネス側でも同じビルド条件を写した定数
（`jit_supported.go` / `jit_unsupported.go`）で判定し、
非対応ビルドで `quickjs-jit` が選ばれたら警告をログに出す。

```
cd benchmarks/compare
BENCH_ENGINES=quickjs,quickjs-jit go test -tags quickjs_jit -bench . -benchmem -run '^$' .
```

このVMでの実測（タグあり、`-benchtime=10x`）: Mandelbrot は
10.2 ms/op（quickjs）に対して 2.8 ms/op（quickjs-jit）、
NBody は 13.7 に対して 5.4 ms/op。タグなしでは `-v` 出力に警告が
出て、両エンジンの結果が一致することをスモーク／一致テストが
両ビルド形態で確認している。benchcsv でも `quickjs` と
`quickjs-jit` は別の engine 値として保持される。

## 高速化 第七弾: BinaryTrees と NSieve の劣化の修正（Issue #21 フォローアップ）

Issue #21 に投稿した全比較で、着手前基準に対して2件の劣化が
見つかった。両方を修正し、他のベンチマークは動いていない。

- BinaryTrees: 1,082,996 → 951,258 allocs/op（基準 952,563）。
  原因: `setFusedTmp` が tmp スライスを正確なサイズで伸ばして
  いたため、新しいアクティベーションのたびに複数の割り当てが
  発生していた（プロファイルでは setFusedTmp が全割り当ての
  12%）。さらに単一のスペアスライスでは深い再帰に対応でき
  なかった。伸長を幾何級数化し、終了したアクティベーションの
  スライスを VM 内プール（スタック）へ戻すことで、呼び出しの
  多い数値コードがウォームアップ後に tmp スライスを割り当て
  なくなった。
- NSieve: 2,551,949 → 2,060,549 allocs/op（基準 2,060,547）。
  原因: `k += i`（PR-3）でループカウンタが数値スロット対象に
  なり、配列インデックスとしての汎用読み（`flags[k]`）が毎回
  ボックス化されるようになっていた。ブラケットのインデックス
  として使われる binding は数値スロット対象から外した。

レビュー指摘: 世代（epoch）のラップアラウンド処理が、プール
された世代スライスもクリアするようになった。

## 高速化 第8弾: シェイプ・スロットと読み取りインラインキャッシュ（Issue #33）

プロパティのストレージを、オブジェクト毎の map から、共有される
不変の名前レイアウト（シェイプ）＋オブジェクト毎のスロット配列へ
移し、名前付きプロパティ読み取り命令4つに（シェイプ, スロット）を
キーとする単相インラインキャッシュを付けた。

- ストレージ移行のみ（PR-1）: BinaryTrees 951,254 → 679,532
  allocs/op（-28.6%、オブジェクト毎の map が消えた）、JSON
  -11.2%、ObjectAccess は allocs -3.8%・時間 -9.4%。末尾以外の
  削除、整数キー、65個以上、テンプレート由来などでは従来の辞書
  モードへ降格するため、意味論は変わらない。
- 読み取りキャッシュ（PR-2）: NBody 155.0ms → 135.8ms
  （-12.4%、3回実行の中央値）。ドット読み取りだけのマイクロ
  ベンチでは -4.1%。ObjectAccess は全体では不変で、時間の
  大半が動的キー、プロトタイプのメソッド呼び出し、追加・削除、
  500キーの辞書オブジェクトの列挙に使われており、いずれも
  キャッシュの v1 対象（通常オブジェクトの own データ
  プロパティ）の外にある。
- 書き込みキャッシュ（PR-3）: setProp 系8命令も同じ
  （シェイプ, スロット）のエントリを確認し、スロットが生の
  Value のとき直接書き込む。NBody は 135.8ms → 133.3ms
  （読み取りキャッシュ時点の数字と誤差の範囲。PR-1 以降、
  汎用の書き込み自体がシェイプ検索＋スロット書き込みだけに
  なっていたため）。
- キャッシュ自体は allocs を変えず、参照の仕事を減らす。
  全テストと Test262 は全段階で合格。

## 高速化 第9弾（巻き戻し済み）: opcode ディスパッチ（Issue #34）

opcode switch ディスパッチを実装して計測した結果、否定的な
結果となり、PR #45・#47・#48 は巻き戻した。残したのは PR-0 の
計測基盤のみ。この実験を盲目的に繰り返さないよう、記録を残す。

作ったもの: コンパイラは従来どおり命令オブジェクトを生成し、
確定時に各 Program へ `code` と同じ添字の並列配列
`ops []opWord`（8バイト固定長）を追加した。ジャンプ、スタック
load/store、loadVal、数値・融合命令、汎用算術を実 opcode 化し、
pc をローカル化し割り込みチェックを128命令ごとに間引いた
switch ループで実行した。それ以外は exec へフォールバックした。

計測で分かったこと:

- 入口 Program でのゲート（`hasNativeOps`）のため、ベンチマーク
  は新ループをほぼ通らなかった。トップレベル Program には
  変換対象の命令が少なく、JS 同士の呼び出しは同じ `run()` で
  続くためである。変換 PR について先に報告した「中立」の結果は、
  従来ループ同士の比較だった。
- ループを強制的に有効にした場合（交互4ラウンド、
  -benchtime=10x）: main 比で NBody +14.8%、Recursive +4.4%、
  ObjectAccess +2.8%、BinaryTrees +2.3%、Mandelbrot -3%。
- 切り分け実験として、全命令を汎用のままにした switch ループ
  だけでも Mandelbrot +42%、NBody +35%、Recursive +31% の
  固定費があった。ループの固定費（ops の読み取り、switch の
  ディスパッチ、委譲 exec 前後の pc 同期、Program 切り替え
  確認）は、実 opcode 化で取り返せる分をはるかに上回る。
  ネイティブケースが節約できるのは本体（exec とほぼ同じ
  コード）に対する間接呼び出し1回だけで、Go の ABI
  （callee-saved レジスタなし）では pc をローカル化しても
  呼び出しのたびに退避・復元が走る。

結論: このエンジンの命令粒度と呼び出し構造では、部分的な
opcode 化は汎用境界の固定費を回収できない。今後の性能改善は
ディスパッチ方式ではなく、実行する命令の数（さらなる融合）と
重い命令自体のコスト（呼び出し、プロパティアクセス）を減らす
方向がよい。PR-0 のビルドタグ付き命令カウンタ
（`jswani_opcount`）はその作業のために残してある。

## 高速化 第10弾: プロトタイプ側インラインキャッシュ（Issue #42）

第8弾の読み取りインラインキャッシュを、プロトタイプチェーン
上のプロパティにも広げた。エントリはオブジェクト同一性を
持たず、レシーバの shape と、ホルダまでの各リンクの shape
（`protos [4]*shape`、深さ上限4）を記録する。ヒット時は
生きている prototype ポインタを辿り直し、各リンクが
shape モードの baseObject で記録どおりの shape であること
（＝それより前のリンクにその名前がまだ無いことの証明）を
確認してから、ホルダのスロットを通常のアクセサ検査付きで
生読みする。無効化の簿記は存在しない。シャドーイング、
削除、アクセサ化、辞書モード降格、setPrototypeOf はすべて
ヒット時の shape／モード不一致として現れる。同 shape への
プロトタイプ差し替えでも、現在のホルダのスロットを読む
ため正しい。辞書モードのリンク（Object.prototype を含む）は
キャッシュ対象外で、`hasOwnProperty` などは設計どおり
遅い経路を通る。

main との比較（交互ラウンド、-benchtime=10x。この共有VMは
壁時計ノイズが大きいため、長めの実行の中央値も併記する）:

- ObjectAccess: 最も静かなバッチで約 -8%（3ラウンドすべて
  ブランチが速く、平均 133.8ms 対 146.1ms）。-benchtime=2s
  の中央値では約 -3.5%。アロケーションは不変。
- メソッド呼び出しのマイクロベンチ（100インスタンスに
  対して反復ごとにプロトタイプメソッドを2回呼び出し）:
  静かなバッチで約 -4%、負荷時は中央値で互角。こちらは
  呼び出し自体が支配的で、ロードの比率が小さい。
- 他のベンチにノイズを超える回帰はない。

正しさの担保: ウォーム→変更→再読込の意味論ケース約40件、
登録される深さを固定する内部テスト（0/1/2/4 は登録、
5 は不可。アクセサ・辞書リンク・Proxy リンクは登録
されない。nil shape のリンクは登録され、降格後はミスする）、
複数 Runtime の並行 race テスト、ミューテーションチェック
（リンクの shape 検査や辞書モード検査を落とすとテストが
落ちる）。Test262 は PASS 39,243／FAIL 0 を維持。

## 高速化 第11弾・その1: toPropertyKey の fast path（Issue #36、PR-1）

`toPropertyKey` は従来、無条件に `key.ToString()` を呼んでいた。
`ToString()` がレシーバ自身をそのまま返すプリミティブ型
（`valueInt`、`valueFloat`、`valueBool`、`valueNull`、
`valueUndefined`、`*valueBigInt`、`*Symbol`、`asciiString`、
`unicodeString`、`*importedString`）では、その呼び出しが
interface 化済みの `Value` を捨てて具体型から interface へ
再変換するため、Go の interface キャッシュ範囲（-256..1023）
外の整数のたびに新しいボックスを確保していた。プロファイル
では NSieve のアロケーションの 51.4% がこの経路だった。
現在はこれらの型では引数をそのまま返し、それ以外は従来
どおり `ToString()` にフォールバックする。対象には
`*Object`（toPrimitive を通る）と `*concatString`（その
`ToString()` は自身ではなく左オペランドを返す場合がある
ため意図的に除外）も含まれない。意味論は変わらない: 結果は
従来と同じ値であり、プロパティアクセサ群（get/set/setOwn/
getOwnProp/defineOwnProperty）はもともとその値を型で分岐
している（`valueInt` は添字経路、`*Symbol` はシンボル経路、
それ以外は `.string()` 経由）。全呼び出し元（VM 命令、
`builtin_object.go`、`builtin_reflect.go`、`groupBy`）を
監査し、返り値が従来の `ToString()` の結果と異なる値である
ことに依存する箇所は無かった。

main（fedadee）との比較、`-benchmem -benchtime=5x`、各2
ラウンド（アロケーションは決定的でラウンド間で同一。
壁時計はこの共有VMではノイズが大きい）:

- NSieve: 2,060,459 → 1,139,453 allocs/op（-44.7%）、
  49,184,976 → 41,783,936 B/op（-15.0%）。残りの
  アロケーションは値の生成側（`intToValue`）が支配的で、
  そちらは別の経路。
- ArrayOps: 2,959,899 → 2,948,114 allocs/op（-0.4%）。
  このスイートのキーは大半が別の経路を通るため PR-1 では
  ほぼ動かない。ArrayOps を狙うのは append ガード（PR-2）
  の方。

正しさの担保: `jswani/tests/topropertykey_test.go` に
意味論テスト11グループ（キャッシュ範囲外の大きい添字、
2^32-1 の配列添字境界、1.0 / -0 / 1.5 の浮動小数キー、
Symbol キーと BigInt キー、従来経路を通るオブジェクト
キー、Reflect / defineProperty / 計算済みキー）。
ミューテーションチェック: fast path を外すと NSieve の
アロケーションが 2,060,472 に戻る（アロケーション計測で
検出。意味論テストはどちらの状態でも合格する――意味論が
本当に不変ならそうあるべき）、`valueInt` だけを落としても
ベースライン全体が戻る、`*Object` を fast path に加える
mutant はオブジェクトキーのテストで検出される。
`*concatString` を加える mutant はテストを生き残ったが、
その `ToString()` は無条件の自己返しではないため、除外は
維持する（除外のコストは無視できる）。Test262 は
PASS 39,243／FAIL 0 を維持。

## 高速化 第11弾・その2: append ガード（Issue #36、PR-2）

`templatedObject.setForeignIdx` は添字を無条件に文字列化
（`name.string()`＋文字列マップ参照）しており、
`baseObject.setForeignIdx` が既に持っていた fast path を
潰していた。これを同型の fast path に直した: own の
添字風プロパティが無ければ、nil プロパティで
`_setForeignIdx` へ直接入る。テンプレート由来のプロパティは
`propNames` に載らないため `idxPropCount` では見えず、
新設の `objectTemplate.hasIdxProp` フラグ（`putStr` で立てる）
で捕捉し、`hasNoIdxProps()` が両方を合わせる。判定は毎回
再計算するので、プロトタイプの変更・アクセサ・辞書モード
降格・`setPrototypeOf` のいずれにも無効化の簿記は要らない。
設計は Issue #36 のコメント（#issuecomment-7624504775）。
sparse 配列の append も同じ呼び出しを共有し、変更なしで
恩恵を受ける。

main（6bbf792）との交互計測、`-benchmem -benchtime=5x`
（allocs は決定的。時間は共有VMのノイズが大きいため3ラウンド
の中央値）:

- NSieve: allocs 1,139,453 → 930,345（-18.3%）、時間は
  約 -6%。再プロファイルでは `templatedObject.setForeignStr`
  と `FormatInt` が上位から消え、`_setElemP` の cum は
  24.5% → 15.7%。foreign チェックの残コストは約1.5%しか
  ないため、チェーン丸ごとスキップ案は追加しなかった。
  `_setOwnIdx` 内の最大項目は `expand`（約9%）になり、
  ここでは対象外のまま。
- ArrayOps: allocs 2,948,114 → 2,565,414（-13.0%）、
  時間は約 -10%。

正しさの担保: `jswani/tests/append_guard_test.go` に
意味論テスト16件（Array.prototype／Object.prototype／
中間プロトタイプへの文字列キー添字 setter、書込不可・
getter のみのプロトタイププロパティ、穴の読み取り、
ウォームアップ後の変更、Proxy・配列・typed array の
プロトタイプ、凍結配列、sparse 化、length 縮小、
辞書モードのプロトタイプ、Program の Runtime 間共有）と、
`hasNoIdxProps()` 自体を固定する内部テスト。
ミューテーションチェック: `hasNoIdxProps()` の常時 true 化、
`hasIdxProp` 検査の除去、`ensurePropOrder()` の除去、
`materialiseProto()` の除去はすべてテストで検出され、
fast path 自体の除去は NSieve allocs が 1,139,464 に
戻ることで計測検出された。Test262 は PASS 39,243／
FAIL 0 を維持。

## 高速化 第11弾・その3: expand の増分確保（Issue #36、PR-3）

`arrayObject.expand` の再確保を `make`＋`copy` から
append（ランタイムの growslice）経由に変えた。従来は
`make([]Value, tl, growCap(...))` が新しいスライス全体を
ゼロ埋めし、そのうち旧要素分は直後の `copy` で上書き
されていた。再プロファイル（PR-2 マージ後の main）では
`expand` の cum は NSieve で 8.35%（うち copy 74%、
makeslice 23%）、ArrayOps で 10.06% だった。growslice は
旧要素のコピーを1回だけ行い、ゼロ埋めは新しく露出する
分だけになる。あわせて、sparse 移行の判定を容量分岐より
前に出した（移行するかどうかは容量の空きではなく添字と
密度で決まるべきで、append 成長が容量を切り上げるため、
再確保分岐の中に置いたままでは従来起きていた移行が
起きなくなるため）ことと、容量分岐の境界を `<` から
`<=` に直した（`targetLen == cap` でも再確保しない）。

main（5acfa05）との交互計測（`-benchmem -benchtime=20x`、
B/op と allocs は決定的。時間は共有VMのノイズが ±2倍
規模で支配的だったため参考値）:

- NSieve: B/op 40,149,492 → 24,493,468（-39.0%）、
  allocs 930,335 → 930,208（ほぼ不変）。再プロファイルで
  `expand` の cum は 8.35% → 4.18% に半減。時間は専用
  ラウンドの中央値で約 -1.5%（ノイズの範囲）。
- ArrayOps: B/op 131,661,770 → 97,837,393（-25.7%）、
  allocs 2,565,374 → 2,565,192（ほぼ不変）。
- Mac（Apple Silicon、Go 1.27.3）での裏付け計測でも
  B/op は VM と同一値になり、時間は NSieve 約 -2.1%、
  ArrayOps 約 -1.2% と、安定した環境では小さくても
  一貫した改善になった。

確保バイト数が大きく減るのは、成長カーブとサイズクラス
への丸めがランタイム側の最適化に乗るため。allocs 回数が
ほぼ変わらないことからも、再確保の回数ではなく1回あたり
の無駄（全体ゼロ埋め＋上書き）が消えたことが分かる。

正しさの担保: `jswani/tests/expand_growth_test.go` に
意味論テスト6件（大量 push、容量境界と縮小後の再成長、
sparse 閾値前後、length 先行設定、凍結配列、ジャンプ
成長）。これらはベースラインでも合格し、挙動が変わって
いないことを固定する。内部テスト
`TestExpandInternalExactLength` が `len(values)` が
ちょうど targetLen になることを固定する。
ミューテーションチェック: sparse 判定の無効化は
`TestSparseArraySwitch` が検出、多要素 append の長さ
超過（`tl` のまま確保）は内部テストが検出、make+copy への
差し戻しは B/op が元に戻ることで計測検出された。
Sol レビューの指摘（32bit で容量分岐が overflow panic を
回避しうる）は、検査を容量分岐の前へ移して対応した。
Test262 は PASS 39,243／FAIL 0 を維持。これで Issue #36
の PR-1〜PR-3 はすべて完了。
## 高速化 第12弾: 数値演算の命令融合（Issue #52、段階1）

[English version](benchmarks.md)

命令融合の段階1。ディスパッチ方式は変えず（第9弾で Go では
割に合わないと判明）、実行命令数そのものを減らす。ピープ
ホールパス（`Program.fuseNumericOps`、`finaliseVarAlloc` の
後に実行）が、数値式コンパイラの出す `loadNumSlot` / `_n*` /
`storeNumSlot` の並びを、オペランドを数値スロットから直接
読む単一の3番地命令（`_nOp3`、`_nCmp3`）へ書き換え、結果の
スロットへの書き戻しも融合する。融合命令は並びの先頭位置に
置かれ、残りは skip 数で飛ばすため、pc 位置は一切動かず、
ジャンプ先・srcMap は有効なまま。パターンは数値ツリー内に
生成される正確な並びにだけ一致し、その内部位置が分岐先に
なることはない。意味論は計算コア（`numericBinaryVals`、
`numericCmpVals`、`numericNegVal`、`numericPlusVal`）を
従来命令と共有することで同一に保つ: 評価・変換順序、
valueOf の副作用（両スロットオペランドは変換前に取得する）、
-0、NaN、BigInt のエラー、スロット読み取りの epoch 検査
（`numSlot`/`setNumSlot` は無変更で使用）、代入値の push が
すべて従来どおり。融合対象は slot+slot、tmp+slot、tmp+tmp
の二項演算、単項 neg/plus、右辺がスロットの比較で、各々に
任意の store 融合が付く。対象外: 左スロット＋右サブツリー
（ロードが隣接しない）、stack/stash 形式の数値命令、単なる
変数間コピー。

命令数（opcount ビルドタグ、決定的指標。各プログラム1回
実行、変更前→変更後）:

- Mandelbrot: 10,517,918 → 6,845,738 命令（-34.9%）。
  `_nOp3` は 1,963,816 回、`_nCmp3` は 244,052 回実行。
  loadNumSlot 3,663,380 → 489,404（-86.6%）、storeNumSlot
  986,308 → 488,104（-50.5%）。残る storeNumSlot の大半は
  `zr = tr` のような単なる変数間コピーで、演算の並びでは
  ない。
- PartialSums: 3,714,478 → 2,889,124（-22.2%）。
- NBody: 8,512,407 → 7,662,180（-10.0%）。
- SpectralNorm: 20,485,876 → 20,085,676（-2.0%）。
- FannkuchRedux: 24,876,923 → 24,836,603（-0.2%。支配
  コストは要素アクセスとスタックロードで、#52 の段階2の
  領域）。

壁時計（ベース 6bbf792 と本変更を交互に実行、`-benchmem
-benchtime 3x/5x`。共有VMの負荷でバッチ間に2〜3倍振れる）:
Mandelbrot は最も空いたバッチで約20〜26%改善、PartialSums
はバッチにより約11〜44%改善、他3本はノイズ範囲〜 moderate
な改善。アロケーションは全ベンチで不変（融合が消すのは
スロット間の値コピーで、もともと確保を伴わない）。例:
Mandelbrot は 2,610 allocs/op のまま、FannkuchRedux も
57,015 allocs/op のまま。

正しさの担保: `jswani/tests/numeric_fusion_test.go` に全
融合パターンと上記境界ケースの意味論テストを追加（変換前の
ローカルを書き換える valueOf、例外を投げる valueOf、融合
並びを囲む三項演算子/switch/try-catch の制御フロー含む）。
同じスイートはパスを無効化しても合格し、等価性を固定する。
`jswani/tests/numeric_fusion_opcount_test.go`（ビルドタグ
`jswani_opcount`）は融合命令が実際に実行されること
（Mandelbrot 型スクリプトで _nOp3 8,040 回／_nCmp3
1,020 回）を証明し、パスを無効化すると失敗する――#34 の
教訓。ミューテーションテストは5件全検出（_nOp3 のオペ
ランド入れ替え、融合 store の無効化、_nCmp3 の skip 除去、
ピープホールの store push 落とし、スロット epoch 検査の
迂回）。Codex Sol レビューの Critical 指摘1件（_nOp3 の
pc 進行）は実コードで検証し誤検出と確認した（_nOp3 が全
経路で呼ぶ `setFusedTmp` が pc を1進めるため、合計は
1 + skip）。Medium 2件（飛ばす位置への分岐、エラー pc /
profiler の観測可能性）は上記の設計上の不変条件として
記録する。Test262 は PASS 39,243／FAIL 0 を維持。

## 高速化 第13弾: 関数呼び出しのオーバーヘッド削減（Issue #35）

[English version](benchmarks.md)

着手前のプロファイル（Issue #35 に記録）: Recursive は
呼び出し 385,894 回/実行で、call＋vmCall＋pushCtx＋_ret＋
popCtx の入口・出口が CPU の約30%。ただし allocs は
148/op しかなく、削る対象は確保ではなく固定費。BinaryTrees
は通常呼び出し 271,718 回に加えて `new` が 135,854 回あり、
こちらは VM 内で完結せず Go 側 Construct → __call（引数の
積み直し＋pushTryFrame＋番兵フレーム＋runTryInner のネスト
実行）を通っていた。

変更は2点:

1. **通常関数専用の VM 内コンストラクタ経路**（`_newCall` /
   `_newFixup`）。`new` 式の callee が通常関数
   （`*funcObject`、型アサーションで厳密に判定）の場合だけ、
   construct() と同じ方法でインスタンスを生成してスタック上
   に [callee, this, args...] を組み、vmCall と同型の入口で
   本体に入る。戻り値が Object でない場合にインスタンスを
   返す規則は、呼び出し側の `_newFixup` が _ret 直後に
   this スロット（enterFunc 系が決して上書きしない）を見て
   処理する。class・generator・async・method・native・
   bound・Proxy と variadic な `new` は従来経路のまま。
2. **pushCtx の slim 化**。数値スロット状態（fusedTmp /
   slotGen）を静的に触らないことが確定できる通常関数
   （Program の `noNumSlots`: numTmpDepth == 0 かつ非
   dynamic スコープ）では、pushCtx の付け替え・プール操作・
   slotEpoch 払い出しを省き（`pushCtxSlim`）、popCtx 側も
   slim フレームではプール処理を省く。saveCtx / restoreCtx
   は従来どおりで、例外巻き戻しと epoch の単調性は不変。

経路が実際に使われた証拠（opcount のカウンタ、決定的指標）:
BinaryTrees で newFast = 135,854（全 `new` が fast 経路）、
ctxSlim = 271,709。Recursive で ctxSlim = 385,891（ほぼ全
呼び出し）。数値本体を持つコンストラクタや itemCheck
（数値モード使用）は正しく slim 対象外になる。

壁時計（ベース b2dd4a2 と交互計測・中央値、共有VMのため
目安）: BinaryTrees は約 -9〜-12%、allocs は 679,456 →
543,601（-20.0%、コンストラクタ1回あたりちょうど1確保の
削減＝ __call 経由の余分な確保）。Recursive は約 -3%
（3ラウンドとも同方向だが小さい。呼び出し側マイクロベンチ
でも約 -2〜4%で、pushCtx の付け替えは呼び出し固定費の
一部にすぎないことが分かる）。コンストラクタのマイクロ
ベンチは約 -15〜-24%。全16本の合計への影響は `just bench`
の結果を Issue #5 に記録する。

正しさの担保: `jswani/tests/call_fastpath_test.go` に
意味論テスト32件（戻り値の Object 上書き、prototype の
差し替え／非オブジェクト時のフォールバック、new.target
（ネストしたアロー越し含む）、投げるコンストラクタと
スタックトレース、arguments、class / generator / async /
native / bound のコンストラクタ、数値関数と通常関数の
相互・兄弟・再帰呼び出し、slim フレームをまたぐ例外、
SetMaxCallStackSize での StackOverflow）。ミューテー
ションテストは5件中4件検出（_newFixup の Object 判定
除去、newTarget 設定の除去、slim を常に無効化→カウンタ
で検出、pushCtxSlim の上限チェック除去→タイムアウトで
検出）。残る1件（noNumSlots の isDynamic 条件の除去）は
生存したが、dynamic スコープのコードはスロット命令を
出さず（自前の融合利用は fusedDepthMax に数えられ slim
対象外になる）、eval されたコードも dynamic として
コンパイルされるため、保護対象の経路自体に到達できない
ことを確認したうえで、防御として条件を残した。Codex Sol
レビューで正確性の指摘なし。Test262 は PASS 39,243／
FAIL 0 を維持。

## 値表現の移行・段階2（Issue #37）: == と nil 番兵の置換

#37 移行の段階2では、3つの PR（2a: PR #60、2b1: PR #61、2b2: 本
PR）で、テスト以外のコードにある「Value と番兵定数または nil との
比較」をすべて、段階1の述語（isUndefinedValue、isNullValue、
isFloatZeroValue、isEmptyValue、identical、および仕様が SameValue
を要求する箇所では SameAs）に置き換えた。型情報を使った
（go/types）監査での件数は、番兵比較が述語本体の外で 176 -> 0、
Value の nil 比較が value_kind.go（述語の実装）の外で 333 -> 0。

述語の本体は現在の == の意味そのものなので、この段階で観測できる
挙動は変わらない。目的は、段階6で Value を比較不能にし、取りこぼし
をコンパイラに見つけさせることである。`repr_guard_test.go` が
ラチェットで、番兵と nil が混在する行の上限は 0、nil 比較の総数の
上限は 1350 になった。

新しい安全網テスト（`jswani/tests/value_semantics_test.go`）で、
2つの意味論上の罠を固定した。

- `== _negativeZero` は IEEE の比較で、浮動小数点のゼロの両方の
  符号に一致する（正規化されていない valueFloat(+0) が
  _inc/_dec や parseFloat から生成される）。そのため置換先は
  ビット単位で厳密な isNegZeroValue ではなく、新設した
  isFloatZeroValue である。
- SpeciesConstructor の「コンストラクタが undefined の場合の
  フォールバック」（両方の変種）は、既存のテストでは
  カバーされていなかった。

意図的に置換しなかったもの:

- valueInt.SameAs は直接比較のまま残した。これは SameValue の
  末端の定義であり、identical() 経由にすると ArrayOps で
  +2.0M allocs/op のコストがかかった（実測）。
- 2か所の yieldEmpty のポインタ比較も残した。yieldMarker は
  valueNull を埋め込んでいるため、種別ベースの identical では
  任意の null がそれと等しくなってしまう。

`modules_namespace.go` は、仕様のアルゴリズムが要求するとおり、
ディスクリプタの値に SameAs（SameValue）を使うようになった。
従来のインターフェース比較は unicodeString の値でパニックする
可能性があった。

結果（`just bench`、16 プログラムの合計。基準 = 段階2より前の
main 5a6087c）:

- jswani の allocs/op: 基準 14,390,488、各 PR 後は 14,390,443
  （2a）/ 14,390,467（2b1）/ 14,390,498（2b2）で、変化なし。
- 実時間の合計は、毎回、共有 VM のノイズの範囲内で動いた
  （goja との時間比は4回の計測で x1.24〜x1.29）。
- Test262 は終始 PASS 39,243／FAIL 0 を維持。
- ミューテーションテスト: 3つの PR で合計8個のミュータを作り、
  すべて検出した（2個は最初は生存したが、上記の新しい安全網
  テストで検出できるようになった）。
- Codex Sol が3つの差分をすべてレビューした。指摘は Medium が
  1件（modules_namespace の SameValue の件、2a で対応済み）で、
  それ以外の指摘はなかった。

## 値表現の段階3a1: ビルトイン層その1（Issue #37）

段階3は `Value` への型スイッチと型アサーションを、段階1の抽象API（`kindOf`、`asObject`、`asInt`、`asFloat`、`asString`、`asProp`、および新規の `asBigInt`、`asSymbol`、`asBool`）へ置き換える。分割は層ごとで、本PRは `builtin_object.go`、`builtin_array.go`、`builtin_json.go`、`builtin_iterator.go`、`builtin_string.go` の5ファイルが対象。監査済み（非テストソースへの go/types 監査）の89件を全て置換した。`repr_guard_test.go` に新しいラチェットを追加し、非テストソース全体の表現型アサーション表記の総数をキャップした（段階3前 613 → 本PR後 535。下記の残置を含む）。

意図的な残置が1件ある。`builtin_json.go` の JSON stringify の最終ディスパッチスイッチは型スイッチの形を保つ。`kindOf` + `asString` 形式は JSON ベンチで allocs が +75,009/op 悪化した（2,202,184 → 2,277,185、このスイッチ単独への切り分け済み）。`asString` はインライン化されない関数境界を越えて `String` interface 値を返すため全ての文字列値がヒープにボックス化されるが、型スイッチはスタック上に保てる。段階6で `String` が struct になったら再検討する。

既知の意図的な差異（段階1の設計で、`TestValueKindAccessors` が固定している）: `asString` は型付き nil の `*concatString` / `*importedString` に対して `ok=false` を返すが、`.(String)` は true だった。そのような値は生成できない（文字列の構築子は決して作らない）うえ、置換した全箇所で旧挙動は nil レシーバのパニックだった。Codex Sol のレビューはこの種の差異を7箇所（Medium/Low）指摘し、それ以外の意味論の差異は見つからなかった。この種は上記の理由で受け入れる。

結果（`just bench`、全16本の合計。基準線 = main e96909d）:

- jswani の allocs/op: 基準線 14,390,466 → 本PR後 14,390,477（+11 はベンチごとの数件レベルのノイズ。上記の JSON の悪化は本PR中に発見して差し戻した）
- 時間の合計は共有VMのノイズ範囲（この実行では goja 比 x1.25、基準線の実行では x1.31）
- Test262: PASS 39,243 / FAIL 0
- ミューテーションテスト: 3件全て検出（JSON の BigInt toJSON ケースと Object.prototype.toString の null/undefined 入れ替えは Test262 が検出、asString の concat ケースはユニットテストが検出）

## 値表現の段階3a2: ビルトイン層その2（Issue #37）

残りの `builtin_*.go`（typedarrays、bigint、symbol、regexp、number、function、date、proxy、math、boolean、error、promise、weakmap、set、asyncgenerator）。監査済み81件のうち79件を置換した。アサーション表記のラチェットは 535 → 449 に下がる。

意図的な残置が2件あり、どちらも「アサーション自体が検査になっている」単独形である。

- `bigintproto_toString`: `thisBigIntValue` は `objectGoReflect` の valueOf から BigInt 以外を返しうるもので、アサーションのパニックが現在の失敗挙動である
- `regexpproto_stdMatcherAll`: `call.This` が `*Object` である保証はなく（toObject はプリミティブをボックス化する）、アサーションのパニックが現在の失敗挙動である。どちらの置換にも機械的な書き換えではなく意味論の判断が要るため、両箇所にコメントを付けた

特筆する書き換えが1件ある。`functionproto_bind` の length 処理は、型スイッチの中で `valueFloat` を `_positiveInf` / `_negativeInf` / `_negativeZero` の番兵と比較していた。これを `asFloat` で得た `float64` と `math.Inf(+-1)`・`0` の比較に変えた。Go の浮動小数点等価では `case 0` が両符号のゼロに一致し、`_negativeZero` への IEEE 比較と等価であるため、この書き換えは等価である。Codex Sol もレビューで等価性を確認し、本PRへの指摘はなかった。

結果（`just bench`、全16本の合計。基準線 = 段階3a1後）:

- jswani の allocs/op: 14,390,477 → 14,390,509（+32、ノイズ。50を超えて動いたベンチはない）
- 時間の goja 比はこの実行で x1.28（共有VMノイズ）
- Test262: PASS 39,243 / FAIL 0
- ミューテーションテスト: 3件全て検出（BigInt Equals の int ケース、Symbol.keyFor の ok 反転、Date の primitive-to-time の int ずれ。いずれも全スイートが検出）

## 値表現の段階3b: オブジェクト層（Issue #37）

オブジェクト層（`object.go`、`object_args.go`、`object_template.go`、`object_goreflect.go`、`array.go`、`array_sparse.go`、`proxy.go`、`func.go`、`typedarrays.go`、`asyncgen.go`、および `string_ascii.go` / `string_unicode.go` / `string_imported.go` の Value 向けヘルパー）。監査済み110件のうち107件を置換した。アサーション表記のラチェットは 449 → 344 に下がる。

`kindOf` では区別できない表現上の区別が2つあり、元の アサーションそのものを本体として `value_kind.go` に集約したアクセサにした。

- `asMappedProperty`: `mappedProperty` は `valueProperty` を埋め込むため、kind はどちらも kindProperty になる
- `asYieldMarker`: `yieldMarker` は `valueNull` を埋め込むため、kind はどちらも kindNull になる（段階2で yieldEmpty のポインタ比較を残したのと同じ理由）

意図的な残置が3件ある。3つの文字列実装ファイルの `StrictEquals` スイッチは文字列型自身の表現ディスパッチで、ケースが具体型の内部（importedString の未スキャンの生文字列、concatString の flatten）を使うため、段階1のアクセサでは公開されていない。`value.go` と同様に表現の実装自体に属するもので、コメントを付けた。

ミューテーションテストで実際のカバレッジ不足が見つかった。`toUint8Exact` の範囲を <= 255 から < 255 に狭める mutant が、Test262 を含む全スイートを生存した。新しい `jswani/tests/stage3_safety_test.go` が、整数 TypedArray 6種全ての厳密変換の境界を indexOf/includes 経由で固定し、この mutant は検出可能になった。他の2件の mutant（Object.get の int ルーティング、asMappedProperty）は既存スイートが検出した。Codex Sol のレビューは指摘なしだった。

結果（`just bench`、全16本の合計。基準線 = 段階3a2後）:

- jswani の allocs/op: 14,390,509 → 14,390,472（-37、ノイズ。proxy の asString 箇所も ObjectAccess を悪化させなかった）
- 時間の goja 比はこの実行で x1.26（共有VMノイズ）
- Test262: PASS 39,243 / FAIL 0

## 値表現の段階3c: runtime 層と value.go（Issue #37）

段階3の最後の層。`runtime.go`、`value.go`、`compiler.go`、`compiler_expr.go`、`modules_namespace.go` の監査済み82件を全て置換し、この層に残置はない。アサーション表記のラチェットは 344 → 262 に下がる。段階3前の613件のうち残っているのは、vm.go / vm_numeric.go（133件、段階5）、value_kind.go のアクセサ本体（36件）、Value 以外を対象とする型スイッチ（コンパイラの AST スイッチ、オブジェクトの `self` スイッチ）、および段階3a1〜3bで記録した残置である。

Codex Sol が見つけて本PRで修正した実際の落とし穴が1件ある。`toPropertyKey` を `kindOf` スイッチに書き換えたが、`*yieldMarker` は `valueNull` を埋め込むため kindNull になり、元の型スイッチには含まれず `ToString()` を経由していたものが、そのまま返るようになっていた。kindNull ケースで `isNullValue`（動的型の完全一致比較）による再確認を行うようにし、正確な等価性を回復した。`TestToPropertyKeyYieldMarker` がこれを固定している。同じレビューは `valueNull.SameAs`/`Equals` と `checkObjectCoercible` にも同じ問題があると指摘したが、こちらは該当しないことを確認した。`isNullValue`/`isUndefinedValue` は番兵への interface `==` 比較であり、`*yieldMarker` を元々拒否する（実測で確認し、同じテストで固定した）。

ミューテーションテストは3件。valueInt.Equals の float 反転は全スイートが検出した。toPropertyKey の自己返却集合への kindConcat 追加は、カバレッジ不足ではなく等価 mutant だった（concatString の ToString() は自身を返すため、どちらの形式でも同じ値が返る）。公開 API の `IsNumber` から kindFloat を落とす mutant は全てを生存した。リポジトリ内に呼び出し側がなく埋め込み利用者向けの公開 API であるため、`TestPublicValuePredicates` で `IsNumber` / `IsString` / `IsBigInt` を直接固定し、検出可能にした。

結果（`just bench`、全16本の合計。基準線 = 段階3b後）:

- jswani の allocs/op: 14,390,472 → 14,390,466（-6、ノイズ。50を超えて動いたベンチはない）
- 時間の goja 比はこの実行で x1.30（共有VMノイズ）
- Test262: PASS 39,243 / FAIL 0
- Codex Sol: 上記の yieldMarker の指摘（対応済み）。反証した2件の指摘はここことテストのコメントに記録した

## 値表現の段階4a: 暗黙変換の明示化、ビルトイン層その1（Issue #37）

段階4は `Value` への暗黙変換を段階1の構築子（`valInt` / `valFloat` / `valBool` / `valStr` / `valObj` / `valSym` / `valBig` / `valProp`）による明示変換へ置き換える。作業リストは、パッケージ jswani の非テストソースに対する型情報つき（go/types）監査によるもので、静的型が具体的な表現型（または `String` インターフェース）で、`Value` 型のスロット（代入・return・引数・可変長引数・`append`・複合リテラル要素・構造体フィールド）へ流れる式を数えた。監査の総数は1,427件で、vm.go / vm_numeric.go の127件は段階5の担当、value_kind.go の構築子本体5件と value.go の番兵定義・自己返却 `ToString` の4件は表現の実装本体として残し、段階4の対象は1,291件。別に、無型の `nil` が `Value` スロットへ流れる箇所が515件あるが、`nil` は struct 化（段階6でゼロ値になる）まで正規の空 Value リテラルであり、段階1に構築子もないため、段階6への引き継ぎとして記録する。

本PRはビルトイン層の前半（builtin_string/array/typedarrays/regexp/json/number/math/boolean/bigint/date/error の監査489件、式としては472件。二つの文脈で数えられた同一式を含む）。置換は監査のバイトオフセットに基づく決定的な AST 書き換えで適用し、監査の再実行で検証した（対象11ファイルの残件は0）。なお `valInt` / `valFloat` / `valBool` は素の Go 型を取るため、既に `valueInt` / `valueFloat` / `valueBool` 型の式は `valInt(int64(x))` の形で包んでいる。

ミューテーションテスト: 包んだ箇所への mutant 4件（配列 length の +1、文字列の空→undefined、JSON holder の nil オブジェクト化、TypedArray reduce の添字 +1）。1件目はユニットテストで検出、残り3件は Test262 で検出したため、安全網の追加は不要だった。

結果（`just bench`、全16本の合計。基準線は段階3c完了後）:

- jswani の allocs/op: 14,390,473 → 14,360,555（-29,918。悪化したベンチは無し。文字列・配列系ベンチに共通する約-767の段差は共有のセットアップ経路によるもの）
- 時間の goja 比は今回の実行で x1.36（共有VMのノイズ。本段階の信頼できる指標は allocs）
- Test262: PASS 39,243 / FAIL 0
- Codex Sol レビュー: 全カテゴリ（誤検出の流れ、評価順序・nil の意味論、二重変換、複合リテラル・可変長・map キーの同一性）で指摘なし
- 実装メモ: Claude Code Sonnet は着手前にセッション上限に達したため、定石のフォールバックとして生成側のレビュー支援を Codex Terra に切り替え、機械的な適用は決定的書き換えツールで行い、監督側が監査再実行・ビルド・全テスト・Test262・ベンチで検証した

## 値表現の段階4b: 暗黙変換の明示化、ビルトイン層その2＋モジュール層（Issue #37）

段階4の2本目。builtin_promise/iterator/global/set/map/object/function/reflect/symbol/weakmap/weakset/proxy/asyncgenerator と modules/modules_namespace の監査383件（式としては381件）を、同じ監査駆動の決定的書き換えで段階1の構築子へ置き換え、監査の再実行で検証した（対象15ファイルの残件0。段階4c の残りは423件で、value.go の固定した実装本体4件を含む）。

ミューテーションテスト: 包んだ箇所への mutant 4件（Promise の結果→undefined、Object のプロトタイプ→null、iterator の `This`→nil オブジェクト、グローバルの `Object` プロパティ→`Function` オブジェクト）。全てユニットテストのみで検出した。

結果（`just bench`、全16本の合計。基準線は段階4a完了後）:

- jswani の allocs/op: 14,360,555 → 14,360,575（合計 +20。ベンチ単体の変動は最大8で、ノイズの範囲。体系的な悪化なし）
- 時間の goja 比は今回の実行で x1.26（共有VMのノイズ）
- Test262: PASS 39,243 / FAIL 0
- Codex Sol レビュー: 指摘なし。`valObj(nil)` が従来の暗黙変換と同じ型付き nil の interface 挙動を保つこと、数値の二重変換が符号付きゼロと NaN ペイロードを保つことを明示的に確認した

## 値表現の段階4c: 暗黙変換の明示化、オブジェクト・runtime 層（Issue #37）

段階4の最終 slice。オブジェクト・runtime 層（object*.go、array*.go、proxy.go、runtime.go、value.go、func.go、string*.go、regexp.go、typedarrays.go、asyncgen.go、destruct.go、compiler*.go）の監査423件のうち392件を置換し、31件を下記の残置とした。2つの罠の系統が見つかり、段階6向けの表現本体・素通しとして意図的に暗黙のまま残した:

- value.go（24件）: 番兵変数の定義（包むと構築子が番兵を参照するため初期化循環になる）、valueInt/valueFloat/valueBool の自己返却メソッド本体（ToString / ToNumber / ToObject / Equals。正規化する valInt/valFloat でレシーバを包むと、非正規化の表現値の動的型が変わってしまう）、intCache の `init()` ループ（intToValue は充填中のキャッシュを読むため、包むとキャッシュが nil で埋まる）
- object_gomap_reflect.go（7件、Codex Sol の指摘を実測で確認）: getIdx/getOwnPropIdx/setOwnIdx は `valueInt` 引数を `_get`/`toKey` へ素通しする。valInt は範囲外の valueInt を valueFloat へ正規化し、2^53 を超えるキーが丸められて（2^53+1 が 2^53 になる）Go map のヒット先が変わる。新規テスト `TestStage4GoMapReflectHugeValueIntKey` が素通しを固定する（残置形で合格、包んだ形で失敗することを確認済み）

本PRで段階4の監査は完了した。監査総数1,427件のうち置換は1,264件（4a/4b/4c で 489＋383＋392）、残り163件は vm.go / vm_numeric.go（127件、段階5）、value_kind.go の構築子本体（5件）、value.go（24件）と object_gomap_reflect.go（7件）の記録済み残置である。nil → Value の515件は段階4a の記録どおり段階6への引き継ぎのまま。

ミューテーションテスト: 包んだ箇所への mutant 4件（オブジェクト get→undefined、Proxy.toValue→null、imported 文字列変換→空文字列、配列イテレータの添字 +1）。3件はユニットテストで、1件は Test262 で検出した。最初の試行2件はコンパイルできない無効な mutant だったため差し替えた。

結果（`just bench`、全16本の合計。基準線は段階4b完了後）:

- jswani の allocs/op: 14,360,575 → 14,360,581（合計 +6。ベンチ単体の変動は最大10でノイズの範囲）。段階4開始前の基準線との比較では 14,390,473 → 14,360,581（-29,892）
- 時間の goja 比は今回の実行で x1.24（共有VMのノイズ）
- Test262: PASS 39,243 / FAIL 0
- Codex Sol レビュー: Medium 指摘1件（上記 gomap_reflect の素通し。残置＋テストで固定して対応）、他の指摘なし

## 値表現の段階5a: VM ホットパスの型スイッチ・アサーション置換（Issue #37）

段階5は段階3・4が残した vm.go / vm_numeric.go が対象。監査済みの型スイッチ・アサーション133件（vm.go 128件、vm_numeric.go 5件）のうち125件を、段階1のアクセサ（asObject / asInt / asFloat / asProp / asBigInt）、kindOf スイッチ（toNumeric、_typeof、isIntOrFloat）、述語（isEmptyValue / isNullishValue）へ置換した。repr_guard_test.go のアサーション表記ラチェットは 262 → 144 に下がる。

実装メモ: Claude Code Sonnet がセッション上限に達したため、段階4で記録した定石のフォールバックとして、監督側が決定的 AST 書き換えツール（comma-ok アサーションのみ、意味論同一）＋型スイッチ37件の手作業書き換えで適用し、監査の再実行・ビルド・全テスト・Test262 で検証した。

残置（vm.go の表記8件、理由つき）:
- toCallee のスイッチ: kindOf では memberUnresolved と valueUnresolved を区別できず（どちらも kindUnresolved）、asUnresolved アクセサもない。joptc/joptdelc/joptdelcP/_typeof の書き換えも同じ理由で memberUnresolved の正確なアサーションを残している
- `o.self.(type)` スイッチ2件: Value ではなく objectImpl のスイッチ
- concatStrings（スイッチ＋アサーション3件）: 具体的な文字列表現（*importedString / *concatString）の取り出しには段階1のアクセサがない
- exceptionFromValue のスイッチ: オペランドは Value ではなく interface{}
- _pushArrayItem / _pushArraySpread: パニックするアサーション自体がコンパイラ不変条件の検査（Codex Sol の Low 指摘で対応）

計測中に見つけて差し戻した罠が2つある:
- asString は *concatString を平坦化し unicodeString を包み直すため、addValues・cmp・callEval の文字列オペランドは素の .(String) アサーションのままにした（asString 化すると StringConcat で +111k、Sorting で +4k の allocs/op。差し戻し後は基準線どおり）。段階6では素の String を返すアクセサがこれらのサイトに必要
- cmp の identical() には、非ボックス化した float ではなくボックス済みの px/py 自体を渡す（再ボックス化の回避）

ミューテーションテスト: 書き換え箇所への mutant 6件のうち5件はユニットテストで検出。6件目（negValue の int 分岐の符号反転除去）はユニットテストでも Test262 でも検出できなかったため、安全網テスト TestStage5NegValueSafetyNet を追加して検出可能にした。

結果（`just bench`、全16本の合計。基準線は段階4完了時点の main 9d9f693）:

- jswani の allocs/op: 14,360,602 → 14,360,571（合計 -31。ホットパス対象の Mandelbrot / FannkuchRedux / NBody / SpectralNorm / Recursive はいずれも完全一致で不変）
- 時間の goja 比は今回の実行で x1.33（共有VMのノイズ）
- Test262: PASS 39,243 / FAIL 0
- Codex Sol レビュー: Low 指摘1件（上記 _pushArrayItem のパニック型。アサーション残置で対応）、他の指摘なし

## 値表現の段階5b: VM ホットパスの暗黙変換の明示化（Issue #37）

段階5の後半。vm.go / vm_numeric.go の暗黙変換が対象。監査125件（vm.go 120件、vm_numeric.go 5件。段階4監査からは2件減った。段階5a で cmp の identical() 呼び出し側を書き換えたため）のうち110件を、恒等変換である構築子（valObj 63件、valStr 23件、valBig 21件、valProp 2件、valSym 1件）で包んだ。段階4と同じ監査駆動の決定的書き換えである。これで両ファイルの段階5監査は完了した。

残置（15件、理由つき）:
- 構築子自身の本体（3件）: intToValue / floatToValue の return。valInt は intToValue、valFloat は floatToValue そのものであるため、包むと再帰するか正規化が二重になる
- 非正規化の表現値を意図的に生む箇所（6件）: _neg / negValue / _inc / _dec は非正規化の valueInt / valueFloat を作る（例: float の 5.0 をインクリメントした後の valueFloat(6.0)、符号反転で生じる -0 や非標準 NaN）。valInt / valFloat で包むと正規化（int 化、-0 と NaN の標準化）が起き、生成される値の動的型と同一性が変わる
- 段階1に構築子がない箇所（6件）: valueUnresolved の複合リテラル（2件）、*yieldMarker（3件）、*mappedProperty（1件）。表現型自身を書き換える段階6で、段階4の value.go / object_gomap_reflect.go の残置とまとめて解消される想定。nil → Value の515件も段階6への引き継ぎのまま

ミューテーションテスト: 包んだ箇所への mutant 3件（valBig の return を undefined に置換、グローバルオブジェクトの valObj を nil に置換、_typeof の valStr を別の文字列に置換）は全てユニットテストで検出した。

結果（`just bench`、全16本の合計。基準線は段階5a完了後）:

- jswani の allocs/op: 14,360,571 → 14,360,583（合計 +12。ベンチ単体の変動は最大16で両方向あり、ノイズの範囲。ホットパス対象の5ベンチは完全一致で不変）
- 時間の goja 比は今回の実行で x1.24（共有VMのノイズ）
- Test262: PASS 39,243 / FAIL 0
- Codex Sol レビュー: 指摘なし

本PRで段階5は完了。#37 の残りは、段階6（表現の反転そのもの）にはユーザーの判断 D1（公開 API の非互換の受け入れ）と D2（2-E の16Bレイアウトか、2-C の24Bへのフォールバックか）が必要で、その後に段階7（後片付け）がある。

## Issue #37 段階6: 表現の反転（2-E）

`Value` が interface から16バイトのタグ付き構造体へ変わった（設計: docs/value-representation-ja.md）。基準は段階5完了時点のツリー（main d35d5cd）で、同じマシンで `just bench` により計測。goja 比は同回実行の goja の数値を使う。

| Benchmark | ms/op 前 | ms/op 後 | allocs/op 前 | allocs/op 後 |
|---|---:|---:|---:|---:|
| ArrayOps | 370.80 | 334.13 | 2,546,902 | 472,899 |
| BinaryTrees | 145.12 | 130.63 | 543,606 | 543,523 |
| FannkuchRedux | 301.01 | 278.50 | 57,005 | 59 |
| JSON | 230.63 | 199.36 | 2,201,367 | 1,483,564 |
| Mandelbrot | 85.38 | 83.22 | 2,605 | 19 |
| NBody | 139.81 | 103.81 | 854,193 | 115 |
| NSieve | 221.09 | 147.93 | 930,224 | 240 |
| ObjectAccess | 125.38 | 123.53 | 653,269 | 315,897 |
| PartialSums | 68.49 | 55.12 | 363,984 | 66 |
| Recursive | 67.26 | 64.11 | 144 | 43 |
| Sorting | 144.00 | 127.15 | 677,617 | 171,704 |
| SpectralNorm | 224.27 | 224.19 | 404,273 | 301 |
| StringConcat | 228.74 | 181.09 | 1,761,523 | 209,635 |
| StringLarge | 98.58 | 70.63 | 917,997 | 72,270 |
| StringOps | 158.78 | 126.12 | 1,599,223 | 96,432 |
| StringRegexp | 152.01 | 124.81 | 846,669 | 477,440 |
| **合計** | **2761.35** | **2374.33** | **14,360,601** | **3,844,207** |

- 合計時間 -14.0%。合計 allocs -73.2%（bytes/op 458,462,118 → 344,841,434、-24.8%）。数値系ベンチマーク（FannkuchRedux、Mandelbrot、NBody、NSieve、PartialSums、SpectralNorm）は allocs がほぼゼロになった: 数値が interface の語へボックス化されなくなったため。
- 同回実行の goja 合計: 3744.89 → 3383.21 ms/op で、合計の goja 比は x1.36 → x1.42（goja 自体の数値は実行ごとに変動する。jswani 合計の -14.0% が本体）。
- 時間・allocs ともに悪化したベンチマークはない。
- Test262: PASS 39,243 / FAIL 0。全テスト、`-race`（checkptr）、`-tags jswani_reprcheck` が合格。
- ミューテーションテスト: 表現層の mutant 8件、すべて検出。

## Issue #37 段階7: 後片付け（fusedTmpVal の除去、移行ガイド、ガードの最終形）

段階7は後片付けのみ。`fusedTmpVal`（数値融合命令が使っていた
32バイトの `{float64, Value, bool}` タグ）を廃止し、fusedTmp /
数値スロットは素の `Value` を保持するようになった。数値は
`valFloatRaw` / `numericTmp` で raw float 形式のまま保持し、
旧来 `.value()` が適用されていた地点でのみ `tmpValue` で
正規化する。スロットのサイズは半分になる（32 → 16バイト）。
あわせて repr ガードの最終形を確定し（docs/value-representation-ja.md
§11）、利用側向け移行ガイド（docs/value-migration-ja.md）を追加した。
基準は段階6のツリー（main ff3b93e）で、同じマシンで `just bench`
により計測。

| Benchmark | ms/op 前 | ms/op 後 | allocs/op 前 | allocs/op 後 |
|---|---:|---:|---:|---:|
| ArrayOps | 334.13 | 307.71 | 472,899 | 472,965 |
| BinaryTrees | 130.63 | 135.10 | 543,523 | 543,536 |
| FannkuchRedux | 278.50 | 287.63 | 59 | 65 |
| JSON | 199.36 | 214.87 | 1,483,564 | 1,483,592 |
| Mandelbrot | 83.22 | 83.48 | 19 | 20 |
| NBody | 103.81 | 102.10 | 115 | 123 |
| NSieve | 147.93 | 146.62 | 240 | 249 |
| ObjectAccess | 123.53 | 126.72 | 315,897 | 315,955 |
| PartialSums | 55.12 | 54.79 | 66 | 66 |
| Recursive | 64.11 | 63.57 | 43 | 43 |
| Sorting | 127.15 | 157.33 | 171,704 | 171,715 |
| SpectralNorm | 224.19 | 209.20 | 301 | 315 |
| StringConcat | 181.09 | 201.90 | 209,635 | 209,655 |
| StringLarge | 70.63 | 72.96 | 72,270 | 72,285 |
| StringOps | 126.12 | 117.60 | 96,432 | 96,610 |
| StringRegexp | 124.81 | 126.51 | 477,440 | 477,472 |
| **合計** | **2374.33** | **2408.07** | **3,844,207** | **3,844,215** |

- 合計 allocs は不変（3.84M に対して +8、実行ごとのばらつき）。
  合計時間は +1.4% 動いたが、同じ2回の実行の間で goja 自体の
  合計も +6.2% 動いており（3383.21 → 3591.89 ms/op）、合計の
  goja 比は x1.42 → x1.49 と改善した。ベンチごとの時間差は
  共有VMのノイズである。最大の差だった Sorting は前後を
  交互に測る A/B で実行間ばらつきが差自体より大きいことを
  確認し、数値系ベンチマークの個別 A/B（benchtime 3x）では
  fusedTmp の利用側が横ばい〜改善だった（Mandelbrot
  95.3 → 80.3 ms、NBody 105.7 → 98.6 ms、SpectralNorm
  206.0 → 195.8 ms、PartialSums 54.9 → 54.2 ms）。
  ノイズを超えて悪化したベンチマークはない。
- Test262: PASS 39,243 / FAIL 0（実数確認）。全テスト、
  `-race`（checkptr）、`-tags jswani_reprcheck` が合格。
- ミューテーションテスト: 変更箇所の mutant 5件、すべて検出。
  うち1件（`_mulToTmp` の float 積）は当初 short スイートを
  生存したため、安全網テスト
  （`jswani/tests/stage7_safety_test.go`）で固定した。
- Codex Sol レビュー: 正確性の指摘なし。

## 高速化 第14弾: 要素アクセスのロード融合（Issue #5 候補1、Issue #52 段階2）

[English version](benchmarks.md)

ブラケットアクセスのレシーバと添字がどちらも素の局所変数参照の
場合、コンパイラがアクセスを1命令に融合するようになった。読み取りは
`getElemLocal`（`loadStack`/`loadStackLex` + `loadStack`/`loadStackLex`
+ `_getElem` が1命令になる）、書き込みは `setElemLocal`。両オペランドは
各 binding の access point として登録され、`finaliseVarAlloc` が
`localSlotRef`（stack / lex / stack1 / stash の各 kind）へ書き換えるため、
クロージャに捕捉された変数・引数・TDZ チェックは対応するロード命令と
まったく同じ挙動になる（融合アクセスがある binding は、数値スロット化の
対象からも外れる。`localSlotRef` では数値スロットを参照できないため）。

融合命令と汎用の `_setElem`/`_setElemP`/`_setElemStrict`/`_setElemStrictP`
は、密配列の fast path（`plainArrayElem`）を共有する。範囲内の整数添字で、
スロットが素のデータ値（穴でなく、`valueProperty` でない）なら
`arrayObject.values` を直接読み書きする。アクセサ要素・書込み不可要素・
凍結要素は `valueProperty` として格納されるため除外され、穴も除外される
（プロトタイプ探索が必要）。それ以外はすべて従来の汎用経路
（`baseObject`/`ToObject` + `toPropertyKey` + `get`/`setOwn`）へ落ち、
プロトタイプ探索・アクセサ呼び出し・receiver の扱い・例外の挙動を保存する。

書き込み融合は読み取り融合より意図的に狭い。`setElemLocal` は、代入値が
リテラルか素の識別子ロードの場合にだけ emit する。それ以外の値式
（ブラケット／ドット読み取り、二項演算、呼び出し、代入）は、getter・
Proxy トラップ・`valueOf` といったユーザーコードを実行し得て、その間に
レシーバや添字の局所変数が書き換わる可能性がある。未融合の命令列は
それらの局所変数を値式より前に読む。Codex Sol レビューが Proxy／getter／
`valueOf` の例で乖離を実証し（すべてローカルで再現: `9,0` であるべきが
`0,9`）、この制限と `jswani/tests/elem_local_fusion_test.go` の回帰テストで
正しい順序を固定した。融合されない書き込みも、上記の命令内 fast path の
恩恵は受ける。

実行命令数（`go test -tags jswani_opcount -run TestOpCounts
./benchmarks`、ベースラインは main e02f8c0）:

| プログラム | 変更前 | 変更後 | 変化 |
|---|---:|---:|---:|
| array-ops.js | 10,535,939 | 10,511,933 | -0.23% |
| binary-trees.js | 5,712,881 | 5,712,881 | +0.00% |
| fannkuch-redux.js | 24,836,606 | 23,131,300 | -6.87% |
| json.js | 1,115,157 | 1,095,157 | -1.79% |
| mandelbrot.js | 6,845,738 | 6,845,738 | +0.00% |
| n-body.js | 7,662,185 | 7,462,115 | -2.61% |
| nsieve.js | 11,917,081 | 10,058,185 | -15.60% |
| object-access.js | 5,863,631 | 5,271,631 | -10.10% |
| partial-sums.js | 2,889,124 | 2,889,124 | +0.00% |
| recursive.js | 5,565,631 | 5,565,631 | +0.00% |
| sorting.js | 8,209,748 | 7,143,664 | -12.99% |
| spectral-norm.js | 20,085,698 | 19,276,498 | -4.03% |
| string-concat.js | 8,168,859 | 8,168,859 | +0.00% |
| string-large.js | 1,608,255 | 1,608,255 | +0.00% |
| string-ops.js | 4,251,851 | 4,095,851 | -3.67% |
| string-regexp.js | 1,165,373 | 1,105,373 | -5.15% |
| **合計** | **126,433,757** | **119,942,195** | **-5.13%** |

- 命令数が増えたプログラムはなく、アロケーションも同一セッションの
  A/B で不変（FannkuchRedux 65 → 65、NSieve 250 → 249 allocs/op。
  e02f8c0 の bench-base.csv は別ハーネス設定で 77 / 263）。
- NSieve では `_getElem`/`_setElemP` がすべて融合に置き換わった
  （読み取り 209,991 件、書き込み 719,457 件が融合命令で実行）。
  書き込みはリテラル（`flags[i] = true`）なので完全融合形になる。
  FannkuchRedux は対象の読み取り 783,365 件すべてと、識別子値の
  書き込みを融合する。ブラケット値の書き込み（`perm[i] = perm1[i]`）は
  汎用命令列のままだが、命令内の fast write 経路を通る。
- 壁時計 A/B（交互実行・中央値）: 静かなバッチで FannkuchRedux
  -13.2% と -17.5%（benchtime 2x/3x）、NSieve は初回バッチ -15.5%、
  最終バッチ -11.7%。後半のバッチは 1.5 CPU に対して load average
  約2.0 で、サンプルごとの振れが数百%に達し（無変更の PartialSums
  対照が1バッチで +47.5% 振れた）、主要な証拠は上記の決定的な
  命令数である。
- Test262: PASS 39,243 / FAIL 0（実数確認。評価順序の修正前後とも）。
  short スイート全合格。
- ミューテーションテスト: 新規コードの mutant 5件（`valueProperty`
  ガード除去、穴ガード除去、getter の receiver 誤り、`bindLocalRefs`
  の lex kind 無視、`fusionSafeValue` 常時 true）、すべて検出。
  修正後にも `valueProperty` ガード mutant を再確認（サブテスト5件失敗）。
- Codex Sol レビュー: 重大な指摘1件（setter の評価順序、上記）があり、
  再現して修正した。残りの論点（fast path のガード、スタック規約、
  `bindLocalRefs` の冪等性、スロット除外）は妥当と確認された。

## 高速化 第15弾: 数値取り込み融合（Issue #5 候補2）

[English version](benchmarks.md)

数値式モードでは、数値スロットに既に載っていないリーフは「汎用ロード／呼び出し＋`_toNum`」にコンパイルされ、値をスタックから数値 tmp へ即座にポップしていた。`fuseNumericOps` がその `_toNum` を生成側の命令へ吸収するようになった:

- `getElemLocalNum`（レシーバ・添字が局所の要素ロード）、`getElemNum`（スタック形式の要素ロード）、`getPropNum`（プロパティロード。インラインキャッシュは引き継ぐ）が `numericTmp(結果)` を直接格納する。
- `callNum` は `call`＋`_toNum` を置き換える。callee の `vmCall` に委譲する前に保留中の取り込み（`vm.numCapture`、コールコンテキストと一緒に保存／復元される）を仕掛け、フレーム切替する callee は `_ret` が、同期完了する callee（ネイティブ・async・ジェネレータ・bound）はその場で取り込む。どちらの経路も戻り先が実際に吸収した `_toNum` であることを検証し、例外の巻き戻し（`handleThrow`）は保留中の取り込みを破棄するため、古いフラグが無関係な値を取り込むことはない。
- `captureNum` は単一のスタック／stash／スロットロード（`loadStack`/`loadStackLex`/`loadStash`/`loadSlotBoxed` 系）を包む。関数引数の読み取り（SpectralNorm の `A(i, j)` 内側の `_toNum` の支配項）をカバーする。

ロードと呼び出し自体は不変（同じ fast path・汎用経路・評価順序・例外）で、`_toNum` 自身も ToNumber 変換を行わないため、意味論は同一。Test262 がクロージャ捕捉時のコンパイル失敗を検出したため、`finaliseVarAlloc` にも新しい形式（`captureNum` の内側ロード書き換え、`getElemLocalNum` の `bindLocalRefs`）を教えた。

実行命令数（opcount、ベースは候補1マージ後の main 9b63298）:

| プログラム | 変更前 | 変更後 | 変化 |
|---|---:|---:|---:|
| array-ops.js | 10,511,933 | 10,175,547 | -3.20% |
| binary-trees.js | 5,712,881 | 5,577,029 | -2.38% |
| fannkuch-redux.js | 23,131,300 | 23,131,300 | +0.00% |
| json.js | 1,095,157 | 1,025,152 | -6.39% |
| mandelbrot.js | 6,845,738 | 6,835,638 | -0.15% |
| n-body.js | 7,462,115 | 6,761,835 | -9.38% |
| nsieve.js | 10,058,185 | 10,058,176 | -0.00% |
| object-access.js | 5,271,631 | 4,951,591 | -6.07% |
| partial-sums.js | 2,889,124 | 2,825,636 | -2.20% |
| recursive.js | 5,565,631 | 5,565,631 | +0.00% |
| sorting.js | 7,143,664 | 7,061,216 | -1.15% |
| spectral-norm.js | 19,276,498 | 16,476,098 | -14.53% |
| string-concat.js | 8,168,859 | 7,903,329 | -3.25% |
| string-large.js | 1,608,255 | 1,568,247 | -2.49% |
| string-ops.js | 4,095,851 | 3,899,721 | -4.79% |
| string-regexp.js | 1,105,373 | 1,067,873 | -3.39% |
| **合計** | **119,942,195** | **114,884,019** | **-4.22%** |

- `_toNum` の実行回数は全プログラム合計で 16,062,352 → 5,946,000（-63.0%）。対象プログラムでは SpectralNorm 4,400,400 → 1,600,000（-63.6%）、NBody 725,301 → 25,021（-96.6%）。命令数が増えたプログラムはなく、アロケーションは不変（NBody 112 → 112、SpectralNorm 297 → 297 allocs/op など）。
- 壁時計 A/B（交互実行・5回の中央値、benchtime 1x）: SpectralNorm 200.79 → 194.01 ms（-3.4%）、NBody 98.97 → 97.51 ms（-1.5%）、BinaryTrees -1.6%、NSieve -0.3%、Sorting +1.1%。StringOps は実行順で +1〜+5% と測れたが、命令数は -4.79% でアロケーションも不変、両バージョンの絶対時間がバッチをまたいで一緒にドリフトしていたため、実証された回帰ではなく共有VMの測定ドリフトとして記録する。確定的な命令数を主たる根拠とする。
- Test262: PASS 39,243 / FAIL 0 を維持（ユニークファイル抽出では main・本ブランチとも 39,242）。全スイート合格（repr ガード含む。新しいパスケースは `.(type)` 表記を増やさない形にした）。
- ミューテーションテスト: 5件（captureNum がポップしない、callNum が取り込みを仕掛けない、getElemNum が1スロットしかポップしない、getElemLocalNum が tmp+1 に書く、_ret の取り込みがポップしない）、全検出。スタック規律の mutant は固定スタック位置を読む `pushArrayItem` を含む配列リテラル形状が、仕掛け忘れの mutant は opcount テストの `_toNum == 0` アサーションが検出した。
- 実装メモ: 初版は Claude Code Sonnet のセッション上限到達のため Codex Terra（gpt-5.6-terra）で下書きし、呼び出し取り込みの設計・`finaliseVarAlloc` 統合・検証は監督側が行った。
- Codex Sol レビュー: 指摘1件。スロット適格性の走査が全ての `captureNum` を数値演算として数えていたが、スロット化の書き換えが対応するのは内側が通常の `loadStack` の場合だけだった。走査は `captureNum{loadStack}` のみを数え、それ以外の内側ロードは数値スロット適格から外すよう修正した。指摘の lexical／引数形状は回帰テストとして追加済み（修正前後とも合格し、修正は残る理論的経路を塞ぐもの）。

## 高速化 第16弾: JSON の alloc 削減（Issue #5 候補3）

[English version](benchmarks.md)

JSON はスイート最大のアロケータだった（1,483,587 allocs/op）。候補1・2後の main f80ef07 で alloc プロファイルを取り直した内訳（/op）: `encoding/json` の `Decoder.Token` 約380k（flat）、`asciiString.utf16Reader` 約297k（stringify の `quote()` が文字列ごとにリーダーを確保）、`(*baseObject).addSlot` 約268k（slots スライスがプロパティごとに再成長）、`(*baseObject).stringKeys` 約106k（stringify のキー列挙がオブジェクトごとに再成長）、`builtinJSON_decodeArray` の append 約75k、`Decoder` 内部の `jsontext.Token.String` 約69k。

実施した削減（意味論は不変）:

- `quote()` は `kindASCII` の文字列をバイト単位で引用するようにし（エスケープは utf16 リーダー経路と完全に同一）、文字列ごとのリーダー確保をなくした。非 ASCII の種別は従来経路のまま。
- `jo()` はプロパティキーのスライスをネスト深さごとに再利用する（`ctx.keysStack`）。内側の `jo()` はより深いスロットを使うため、反復中の親のスライスが上書きされることはない。
- `(*baseObject).stringKeys` は呼び出し側が nil スライスを渡した場合に結果を事前確保する（容量＝自前の名前の数）。
- `(*baseObject).addSlot` は slots スライスを容量4で開始し、小さいオブジェクトが最初の数プロパティで再確保を繰り返さないようにした。
- `builtinJSON_decodeArray` は要素スライスを容量8で開始する。

見送ったもの: `encoding/json` デコーダ自体の自作スキャナへの置換は残り最大項目（`Token` とその内部で約450k/op）だが、JSON.parse のエラー挙動と境界ケースの受理可否をその実装が担っているため、候補の期待値 -20〜30% がこのリスクなしで到達できた今回は見送った。Issue #5 の今後の候補として残す。

結果（交互 A/B、JSON は3回の中央値。allocs は決定的で全実行で同一）:

| benchmark | allocs/op 前 | allocs/op 後 | 時間 前 | 時間 後 |
|---|---:|---:|---:|---:|
| JSON | 1,483,564 | 998,560 | 約199 ms | 約152 ms |

- JSON: allocs **-32.7%**、bytes/op 64,525,436 → 51,686,494（**-19.9%**）、時間 **約-24%**。
- 全16本: allocs の悪化はゼロ（合計 3,844,768 → 3,201,892、-16.7%。addSlot の変更で BinaryTrees も -25.0%、ObjectAccess -3.0%）。容量4の slots により bytes が数本で微増（BinaryTrees +7.1%）するが、時間は共有VMのノイズを超える悪化なし。
- 実行命令数は全プログラムで完全一致（合計 114,884,019）。
- 検証: 全テスト合格、Test262 PASS 39,243 / FAIL 0（ユニークファイル抽出では 39,242 で main と一致）、新規の JSON 意味論テスト `jswani/tests/json_alloc_semantics_test.go`（キー順序・重複キー・循環構造・toJSON・replacer/reviver・深いネスト・大きな配列とオブジェクト・エスケープ）。
- ミューテーションテスト: 5件（ASCII 経路の `\n` エスケープ誤り、keysStack の深さを0に固定、stringKeys の enumerable 判定反転、decodeArray の make を容量でなく長さで初期化、制御文字を無エスケープ化）、全検出。
- 実装メモ: 初版ドラフトは Claude Code Sonnet のセッション上限到達のため Codex Terra（gpt-5.6-terra）で生成し、ASCII 引用経路の 0x80 以上バイトの安全策は監督側が追加した。検証はすべて監督側が行った。
- Codex Sol レビュー: 指摘なし。

## 高速化 第17弾: 変数間コピーの融合（Issue #5 候補4）

[English version](benchmarks.md)

#52 段階1（3番地化）の対象外として残っていた、数値コード内の単純な変数間コピー。候補1〜3後の main 13f425b で opcount を取り直すと、Mandelbrot は `loadNumSlot` 489,404回・`storeNumSlot` 488,104回を実行し、`storeNumSlot` は他のプログラムでは一切現れなかった。そのうち 1,300 回を除くすべてのロードが、`zr = tr` / `zi = ti` のために `tryEmitNumericAssign` が発行する `loadNumSlot`/`storeNumSlot` のペアである（他のベンチの数値ストアはすべて `_nOp3` の融合ストアに消えている）。NBody・SpectralNorm・PartialSums・NSieve は `loadNumSlot` を実行する（350k / 400k / 381k / 9）が `storeNumSlot` は 0 のためコピーペアは存在せず、本施策では変化しない。

実施した内容（意味論は不変）: `fuseNumericOps` が、同じ tmp に対する `storeNumSlot` が直後に続く `loadNumSlot` を、単一の `copyNumSlot{src, dst, push, skip}` 命令に書き換える。その `exec` は元のペアの挙動をそのまま合成したもので、読み取りは `numSlot` 経由（epoch 検査。未書き込みの代入元は `undefined` として読まれる）、書き込みは `setNumSlot` 経由（epoch のマーキング）、pop でないストアではコピーした値を push する（代入式の結果値）。`src == dst` の自己コピーもそのまま保存される。

結果（opcount は決定的。時間は交互 A/B の中央値）:

| benchmark | 命令数 前 | 命令数 後 | 時間 前 | 時間 後 |
|---|---:|---:|---:|---:|
| Mandelbrot | 6,835,639 | 6,347,535 | 80.10 ms | 75.70 ms |
| 合計（16本） | 114,884,019 | 114,395,915 | — | — |

- Mandelbrot: 命令数 **-488,104（-7.14%）**。コピーペアはすべて融合した（`copyNumSlot` が 488,104 回実行され、`storeNumSlot` は 0 に、残りの `loadNumSlot` 1,300 回は他の形状への供給）。時間は交互7回の中央値で **-5.5%**（先行する5回のラウンドでは -2.6% で、方向は一致）。
- 他の15本: 実行命令数は命令単位で**完全一致**し、allocs も不変（全16本 1x 実行の合計 3,203,965 → 3,203,930 で実行ごとのばらつき範囲）。NSieve はあるラウンドで +13.6%、再測定ラウンドで -0.18% と出たが命令数は完全一致のため、共有VMのドリフトであり悪化ではない。
- 検証: 全テスト合格、Test262 PASS 39,243 / FAIL 0、新規テストに `-race` と `-tags jswani_reprcheck` 合格。新規の意味論テスト `jswani/tests/num_copy_fusion_test.go`（連鎖・自己コピー、代入式の値、同じスロット経由の非数値の再代入、クロージャ、未書き込みの代入元、Mandelbrot 風ループ）と、コピーループで `copyNumSlot` が実行され `storeNumSlot` が残らないことを示す opcount テスト `jswani/tests/num_copy_fusion_opcount_test.go`。
- ミューテーションテスト: 5件（代入先スロットを読む、push しない、epoch を付けずに書く、融合が一致しない、skip = 0 で吸収したストアも実行する）、全検出。
- 実装メモ: 初版ドラフトは Claude Code Sonnet のセッション上限到達のため Codex Terra（gpt-5.6-terra）で生成し、適用と検証は監督側が行った。
- Codex Sol レビュー: 指摘なし。
## 高速化 第18弾: stashless 関数の直接 enter（Issue #78 PR1）

[English version](benchmarks.md)

Issue #78（呼び出し経路の特殊化、Opus 設計。全文は Issue 上）の第1段階。stashless な関数への通常呼び出しは、呼び出し経路だけで5回のディスパッチ（`loadUndef`、callee ロード、`call`、`enterFuncStashless`、`_ret`）に加え、`call` 内の `toCallee` 呼び出しと `vmCall` の interface ディスパッチがかかっていた。

実施した内容（意味論は不変）: `call` / `callNum` の callee が、先頭命令が `enterFuncStashless` の Program を持つ `*funcObject` の場合、`vm.callDirect` が `funcObject.vmCall`（そのまま `vm.enterFuncObject` として切り出し）と enter（`enterFuncStashless.enter` として pc を進めない形に切り出し）を1段で実行し、callee を pc 1 から再開する。JS フレームは従来どおり `pushCtx`/`pushCtxSlim` で積むため、スタックトレース、オーバーフローのタイミング、`arguments`、`this` には影響しない。`Program.directEnter` は関数コンパイルの最後に `code[0]` から導出するので、`directEnter == code[0]` が構造的に保証される。`_newCall`（PR1b）も stashless なコンストラクタに対して同じことを行う。arrow、generator、async、class、bound、native、Proxy の callee は `*funcObject` への厳密な型アサーションで除外され、stash を持つ関数は `directEnter == nil` で外れる。新規カウンタ `CallDirectCount()`（既存の `CallPathCounts` のシグネチャは不変）と `benchmarks/opcount_test.go` のアサーションで、経路が実際に使われることを示す: Recursive 385,891回、SpectralNorm 400,061回、BinaryTrees 271,709回で、`enterFuncStashless` のディスパッチは Recursive で最大10回。

結果（opcount は決定的。時間は main 9105de4 との交互 A/B の中央値）:

| benchmark | 命令数 前 | 命令数 後 | 時間の変化 |
|---|---:|---:|---:|
| Recursive | 5,565,631 | 5,179,740（-6.93%） | 約 -1%（7回・15回ラウンドの中央値で -2.2%、-0.7%） |
| BinaryTrees | 5,577,029 | 5,169,466（-7.31%） | -5.5%（15回の中央値、12/15 勝ち） |
| SpectralNorm | 16,476,098 | 16,076,037（-2.43%） | 測定可能な変化なし |
| 合計（16本） | 114,395,915 | 113,001,437（-1.22%） | — |

- 命令数が増えたプログラムはなく、allocs も不変（これらのベンチでは呼び出し経路は1回あたり確保を伴わない）。
- Recursive の時間改善は設計見積もり（本段階で -5〜-8%）よりずっと小さい。除去した enter ディスパッチと interface 呼び出しが安かったためで、残りの呼び出しあたりコストは context の保存・復元と run ループ自体である。設計の継続条件（Recursive の改善が 3% 未満なら打ち切る）に従い、PR2（callee ロード融合）、PR3（再代入されない宣言への直接呼び出し）、PR4（純粋数値リーフのガード付きインライン化）は**実施しない**。いずれも PR1 が除去したものより安い処理しか除去できず、コンパイラ側のリスクは高い。判断と実測は Issue #78 に記録した。
- 検証: 全テスト合格、Test262 PASS 39,243 / FAIL 0（実行結果から実数カウント）、新規の意味論テスト `jswani/tests/issue78_pr1_test.go`（再代入フォールバック、callee を arrow/bound/native/class/generator/Proxy に差し替え、引数の過不足、this 束縛、new.target、スタックトレース、オーバーフロー後の継続、デフォルト/rest/分割代入引数、ジェネレータ、throw する callee を含む数値文脈の捕捉、ローカル変数を持つコンストラクタ）。
- ミューテーションテスト: mutant 4件。検出: callDirect で pc 0 から再開する、enterFuncObject の callee/this swap を除く、_newCall で pc 0 から再開する（当初は生存し、上記のローカル変数を持つコンストラクタのテストを追加して検出可能にした）。生存: callNum フォールバック経路の `numCapture` リセットを除く mutant — このリセットは防御的で、到達可能なフローでは古い値は saveCtx/restoreCtx で上書きされるか汎用経路で再設定され、JS レベルの再現ケースは構成できなかった。リセットは残置する。
- 実装メモ: 初版の実装は Claude Code Sonnet が書き、ビルド・テスト検証、レビュー対応、テスト追加は監督側が行った。
- Codex Sol レビュー: Critical/High の指摘なし。Medium 1件（初版が公開 API `CallPathCounts` のシグネチャを変えていた）は `CallDirectCount()` の追加で対応。Low 1件（`directEnter == code[0]` の不変条件が強制されていない）はコンパイル後に `code[0]` から導出する形で対応。Low 1件（fast path が使われることを示すテストがない）は上記の opcount アサーションで対応。
## 高速化 第19弾: JSON デコーダの自作スキャナ化（Issue #80）

[English version](benchmarks.md)

`JSON.parse` の fast path は `encoding/json` の `Decoder.Token` を経由しなくなった。第16弾で残した項目（約450k allocs/op）である。置き換えは入力文字列に対する自作スキャナ（`jswani/builtin_json_scanner.go`）で、トークンのボックス化がなく、エスケープなし文字列とオブジェクトキーは部分文字列、数値は部分文字列への `strconv.ParseFloat`（15桁以下の整数には fast path）、配列・オブジェクトは直接構築する。

互換戦略（この作業を後回しにしていたリスクへの対処）: スキャナは従来デコーダと等価だと証明できる入力だけを受理し、文法エラー・末尾の余分な内容・生の制御文字・モデル化していない無効 UTF-8・深さ10000超のネストなど、**あらゆる**却下は従来デコーダ経路（`builtinJSON_parseLegacy`、旧コードそのまま）へフォールバックする。従来経路は成功するか、バイト単位で同一の従来 `SyntaxError` メッセージで panic する。置き換えに先立ち、従来挙動を新規の安全網テスト（`jswani/tests/json_scanner_safety_test.go`、約120ケース: `missing value after object key` や `Unexpected token at the end: %v` 等の正確なエラーメッセージ、リテラル・数値・文字列の受理境界、`1e999` のオーバーフロー対 `1e-999` のアンダーフロー、単独サロゲートの U+FFFD 化、無効 UTF-8 の強制変換）で固定した。差分テスト（`jswani/builtin_json_scanner_internal_test.go`）はシード文書に変異（各位置での切り捨て・削除・挿入）を加え、スキャナと従来経路の受理/拒否と stringify 結果の一致を assert する。したがって置き換えは有効入力については実質的に全面であり、従来経路はエラー生成とモデル外入力のためにだけ残る。

結果（`just bench`、この VM、main 437d502 と本ブランチの単回計測。allocs は決定的）:

| benchmark | 時間 前 | 時間 後 | allocs 前 | allocs 後 |
|---|---:|---:|---:|---:|
| JSON | 148.19 ms | 113.31 ms（-23.5%） | 998,556 | 443,552（-55.6%） |
| 合計（16本） | 2231.60 ms | 2138.43 ms（-4.2%） | — | — |

- JSON の bytes/op: 51,685,786 → 45,179,807（-12.6%）。alloc 削減量（-555,004/op）は第16弾時点の見積もり約450k を上回った。
- 他の全プログラムの allocs は同一（`benchcsv diff` で ±0.0%）で、時間は共有 VM のノイズ範囲内の変動のみ。
- 合計 goja 比（ms/op の合計）: 同一計測で x1.49 → x1.54。JSON 単独では x1.90 → x2.37。

検証:

- 全テスト合格、Test262 PASS 39,243 / FAIL 0（実行結果から実数カウント、ユニークファイル 39,242 で main と一致）。
- ミューテーションテスト: mutant 6件全検出（サロゲートペア化の無効化、末尾チェック除去、生の制御文字の許可、`\n` エスケープを `\r` に変更、数値オーバーフローの受理、先行ゼロ数値の貪欲な消費）。追加の1件（単独サロゲート→U+FFFD 代入の除去）は等価 mutant だった: `utf8.AppendRune` 自体がサロゲートを U+FFFD に変換するため、この代入は防御的なもので残置する。
- Codex Sol レビュー: High 1件・Low 1件、いずれもサロゲートペアのカーソル計算（`i += 6` と共通の `i++`）について。実コードとライブ再現で確認したところ、最初の `\uXXXX` の後に `i` はその最後の16進桁上にあり、`i += 6` は2番目のエスケープの最後の16進桁に着地し、共通の `i++` がその次へ進むため、計算は正しい。Sol の再現ケース（`["\uD800\uDC00\",0]`）は従来メッセージで正しく却下され、ペアで終わる文字列も正しくパースできることを確認し、これらのケースを安全網に追加した。コード変更は生じなかった。
- 実装メモ: 初版の実装は Claude Code Sonnet が書いた（この VM では Bash を実行できず未検証のまま納品された）。検証一式は監督側が実行し、差分テストで見つかった2件（無効 UTF-8 の U+FFFD 強制変換、非オーバーフローの `ParseFloat` レンジ結果＝非正規化数などの受理）を修正した。

## 高速化 第20弾: StringRegexp の allocs 削減（Issue #82）

[English version](benchmarks.md)

まずプロファイルを取得した（`go tool pprof`、alloc_objects / alloc_space、main 854b280 の BenchmarkStringRegexp、464,968 allocs/op、44.5 MB/op）。支配項は次のとおり:

| 部位 | alloc_objects 比率 |
|---|---:|
| `findAllSubmatchIndexUTF16` コールバック（flat/results の append 増加） | 18.2% |
| `asciiString.Concat`（プログラム側の文字列構築、正規表現固有ではない） | 11.9% |
| `baseObject.addSlot`（結果・オブジェクト構築） | 7.7% |
| `regexpPattern.clone`（ループ内で再評価される正規表現リテラル） | 7.1% flat / 9.5% cum |
| `asciiString.utf16Runes`（呼び出し毎の []rune 変換） | 6.4%（alloc_space では 21.9%） |
| `findSubmatchIndexUTF16` コールバック（マッチ毎の indexes + groups スライス） | 4.5% |

変更（すべて `jswani/regexp.go`）:

1. グループ名をコンパイル済みパターン毎に1回だけ計算して wrapper にキャッシュし（`groupNamesFor`）、クローンや全マッチ結果で共有する。名前付きグループの無いパターンは、マッチ毎に `[]string` を確保せず nil（または共有の空）スライスを持つ。
2. find-all の結果と flat インデックス配列を事前確保する（`len(runes)/8 + 2`、上限256）。
3. find-all の UTF-16 経路の []rune 変換バッファを `sync.Pool` で再利用する（プール自身のスライスポインタを返す形。ローカル変数のアドレスを返す初版は呼び出し毎に1回確保してしまい、効果ゼロだった）。

見送り: Concat とオブジェクト構築は文字列・オブジェクト全般と共有のため触らない。単一マッチ経路の runes はマッチキャッシュに保持されるため、変換の確保は残す。

結果（`just bench`、この VM、main 854b280 と本ブランチ、単回計測。allocs は決定的）:

| ベンチマーク | 時間 前 | 時間 後 | allocs 前 | allocs 後 |
|---|---:|---:|---:|---:|
| StringRegexp | 127.67 ms | 123.65 ms (-3.2%) | 464,919 | 387,049 (-16.7%) |

- StringRegexp の bytes/op: 44,502,432 → 39,760,697（-10.7%）。単体ベンチの直接計測では時間の改善はより大きく（145.3 ms → 113〜123 ms、3x の繰り返し）、上表の `just bench` は共有 VM のノイズが大きい回（同一ペアで goja 合計も +6.4% 変動）だったため、保守側の数字を採用した。
- 他の全プログラムの allocs は同一（±0.0%）。例外は FannkuchRedux の 52 → 55（正規表現を使わないプログラムで +3 件、diff ツールが 5% 閾値で警告したが絶対値は僅少）。
- 合計 goja 比（ms/op の合計）: 同一計測で x1.55 → x1.60。

検証:

- 新規の意味論テスト `jswani/tests/regexp_alloc_test.go`（18ケース: exec・matchAll・replace コールバック・`$<name>` における名前付き／無名グループ、パターンの交互使用、unicode と sticky の find-all、キャプチャ付き split、ループ内の新鮮なリテラル）と全テスト合格。Test262 は PASS 39,242（ユニークファイル数）／FAIL 0 で、同じ数え方をした main と一致（従来の記録 39,243 は数え方の違い）。
- ミューテーションテスト: mutant 4件全検出（グループ名インデックスの +1 ずらし、文字列マーカー語を含む unicode runes 変換、find-all 名前の空センチネル固定、submatch の groups 落とし）。
- Codex Sol レビュー: High 1件。無名キャプチャが `GroupNameFromNumber` から数値名を得て全パターンが名前付き扱いになるという指摘。実コードと regexp2 のソースで確認したところ、本エンジンは `regexp2.ECMAScript` でコンパイルしており、このモードでは無名グループに名前は無い（regexp2 のドキュメントコメントにも明記。従来コードも同じ呼び出しでグループ名を得ていた）。無名グループの新規テスト（`groups === undefined`）・全テスト・Test262 が合格しており、コード変更は生じなかった。プールしたバッファの寿命については指摘なし。
- 実装メモ: グループ名キャッシュと find-all の事前確保は Claude Code Sonnet が書いた（この VM では編集のみでシェル不可）。プール化した runes バッファと検証一式は監督側が実施し、プール初版の問題（`&ローカルスライス` を返す形で毎回確保し効果ゼロ）も監督側で修正した。

## 高速化 第21弾: レジスタオペランド命令（Issue #90 段階A〜C）

ローカル変数と定数を命令の中で直接指定する命令を追加した。コンパイル完了後の
ピープホール融合（`jswani/compiler_regops.go`）で、対象の列は次のとおり。

| 融合前 | 命令 | 段階 |
|---|---|---|
| `X` `Y` 演算 | `regBin`（結果を積む） | A |
| `X` `Y` 比較 `jneP`/`jeqP` | `regCmpJump`（比較して分岐） | B |
| `X` `Y` 演算 `storeP d` | `regBin`（結果を直接書く） | C |
| `L` `inc`/`dec` `storeP L` | `regIncDec`（文としての `i++`） | C |

`X`、`Y` はローカル変数（`var`／`let`／`const`、引数）か定数。演算は
`+ - * % < <= > >= === !==`。

意味論の保ち方:

- 高速経路は、オペランドがすべて初期化済みで、演算が副作用も例外も起こせない
  場合（算術と大小比較は数値のみ、`===`／`!==` は任意の値）だけを通る。それ以外は
  置き換えた先頭命令だけを実行し、残りの元の列がそのまま走る（フォールスルー
  による脱最適化）。TDZ、`valueOf`、文字列連結、BigInt は従来の命令が処理する。
- 融合命令は列の先頭だけを置き換えて残りを飛び越すため、pc、分岐先、srcMap は
  変わらない。
- 内側の関数のアクセス命令は、外側のスコープの `finaliseVarAlloc` が後から
  書き換える。そのため融合はトップレベルのコンパイル完了後に一括で行う。

`enableRegOps` を無効にした実行との差分テストと、命令が実際に選ばれることの
テストは `jswani/regops_internal_test.go`。Test262 は FAIL 0。

### 結果

実行命令数は `-tags jswani_opcount`、時間は main との交互 A/B 5回の中央値
（`-benchtime=3x`、Apple Silicon）。allocs/op は全プログラムで実質不変。

| ベンチ | 命令数 前 | 命令数 後 | ms/op 前 | ms/op 後 |
|---|---:|---:|---:|---:|
| ArrayOps | 48.1M | 39.5M (-18.0%) | 500.7 | 471.7 (-5.8%) |
| AsyncPromise | 14.7M | 12.2M (-16.8%) | 507.0 | 497.6 (-1.9%) |
| BinaryTrees | 51.3M | 44.5M (-13.2%) | 469.8 | 450.5 (-4.1%) |
| Closure | 55.6M | 47.1M (-15.2%) | 508.3 | 483.2 (-4.9%) |
| FannkuchRedux | 115.7M | 73.8M (-36.2%) | 476.3 | 346.5 (-27.2%) |
| JSON | 10.8M | 10.2M (-6.2%) | 489.0 | 482.5 (-1.3%) |
| Mandelbrot | 101.5M | 80.1M (-21.1%) | 502.7 | 415.1 (-17.4%) |
| MapSet | 54.4M | 46.1M (-15.3%) | 506.3 | 481.1 (-5.0%) |
| NBody | 97.3M | 88.2M (-9.3%) | 516.8 | 480.3 (-7.1%) |
| NSieve | 107.3M | 67.4M (-37.2%) | 501.0 | 326.1 (-34.9%) |
| ObjectAccess | 71.4M | 64.4M (-9.8%) | 514.5 | 497.3 (-3.3%) |
| PartialSums | 69.7M | 69.7M (0.0%) | 524.5 | 527.7 (+0.6%) |
| Recursive | 119.1M | 65.6M (-45.0%) | 520.5 | 392.8 (-24.5%) |
| Sorting | 91.6M | 69.7M (-23.9%) | 528.0 | 462.5 (-12.4%) |
| SpectralNorm | 108.4M | 94.8M (-12.6%) | 495.2 | 446.5 (-9.8%) |
| StringConcat | 63.2M | 48.8M (-22.9%) | 508.4 | 457.7 (-10.0%) |
| StringLarge | 36.5M | 28.2M (-22.7%) | 510.8 | 487.4 (-4.6%) |
| StringOps | 46.1M | 38.2M (-17.3%) | 516.2 | 492.7 (-4.5%) |
| StringRegexp | 12.5M | 10.6M (-15.6%) | 538.8 | 531.8 (-1.3%) |
| **total** | **1,275.1M** | **998.8M (-21.7%)** | **9,635** | **8,731 (-9.4%)** |

PartialSums は数値スロットと融合命令で動くため、対象の列がほとんど無い。

残り（Issue #90）: プロパティ・要素アクセスと呼び出し引数（段階D）、一時値の
レジスタ割り当て（段階E）。`/`、ビット演算、`==` は今回の対象外。

### コンパイル時のコスト

上の表は計測前にコンパイルを済ませるため、融合処理のコストを含まない。
`jswani` パッケージの `BenchmarkRegOpsCompile` で、融合の無効／有効を比べた
（`-count=6` の中央値、Apple Silicon）。

| 対象 | 時間 無効→有効 | bytes/op | allocs/op |
|---|---:|---:|---:|
| 短いスクリプトを `RunString` で実行（ランタイム生成込み） | 6.66 → 6.89 µs (+3.5%) | 15,000 → 15,272 | 203 → 207 |
| `benchmarks/*.js` 全19本のコンパイル | 1.17 → 1.24 ms (+5.8%) | 1,884,833 → 1,910,112 | 28,811 → 29,221 |

融合箇所ごとに命令1個分の割り当てが増える。短いループでも実行するスクリプト
なら実行側の短縮で回収できるが、ほとんど実行しないコードが大半を占める場合は
この分がそのまま上乗せになる。

## 高速化 第22弾: ループ末尾の分岐の融合（Issue #90）

ループ1周の末尾 `regIncDec > jump > regCmpJump` を1命令にした。

- 条件判定（`regCmpJump`）へ飛ぶ `jump` を `regLoopJump` に置き換え、条件をその場で
  判定する。数値でないなど高速経路に乗らない場合は、単に飛んで従来どおり処理する。
- `i++`／`i--`（`regIncDec`）は、直後の `jump` も自分で実行する。
- 置き換えた命令は同じ位置に残るため、ほかから飛び込んでも動作は変わらない。

`enableRegOps` で無効化できる。差分テストに `break`／`continue`／入れ子／
途中で条件の型が変わるループを追加した。Test262 は PASS 39,244 / FAIL 0。

### 結果

命令数は `-tags jswani_opcount`、時間は main（第21弾）との交互 A/B 5回の中央値。
allocs/op は実質不変。

| ベンチ | 命令数 前 | 命令数 後 | ms/op 前 | ms/op 後 |
|---|---:|---:|---:|---:|
| ArrayOps | 39.5M | 37.4M (-5.4%) | 472.1 | 469.4 (-0.6%) |
| AsyncPromise | 12.2M | 11.6M (-4.7%) | 499.5 | 496.5 (-0.6%) |
| BinaryTrees | 44.5M | 44.5M (-0.0%) | 451.4 | 447.4 (-0.9%) |
| Closure | 47.1M | 45.4M (-3.6%) | 481.2 | 480.2 (-0.2%) |
| FannkuchRedux | 73.8M | 63.7M (-13.7%) | 346.0 | 334.9 (-3.2%) |
| JSON | 10.2M | 9.9M (-2.2%) | 482.1 | 484.1 (+0.4%) |
| Mandelbrot | 80.1M | 72.2M (-9.9%) | 415.0 | 408.9 (-1.5%) |
| MapSet | 46.1M | 43.0M (-6.6%) | 480.7 | 474.3 (-1.3%) |
| NBody | 88.2M | 85.2M (-3.4%) | 480.4 | 470.5 (-2.1%) |
| NSieve | 67.4M | 53.0M (-21.4%) | 325.2 | 306.7 (-5.7%) |
| ObjectAccess | 64.4M | 60.9M (-5.4%) | 496.0 | 492.2 (-0.8%) |
| PartialSums | 69.7M | 69.7M (-0.0%) | 525.4 | 529.7 (+0.8%) |
| Recursive | 65.6M | 65.6M (-0.0%) | 390.5 | 391.7 (+0.3%) |
| Sorting | 69.7M | 66.6M (-4.5%) | 460.7 | 452.8 (-1.7%) |
| SpectralNorm | 94.8M | 89.3M (-5.7%) | 445.9 | 443.6 (-0.5%) |
| StringConcat | 48.8M | 43.2M (-11.4%) | 458.9 | 451.6 (-1.6%) |
| StringLarge | 28.2M | 27.1M (-4.1%) | 488.5 | 487.1 (-0.3%) |
| StringOps | 38.2M | 35.8M (-6.2%) | 493.0 | 490.5 (-0.5%) |
| StringRegexp | 10.6M | 10.0M (-5.5%) | 530.9 | 531.9 (+0.2%) |
| **total** | **998.8M** | **933.9M (-6.5%)** | **8,723** | **8,644 (-0.9%)** |

命令数の減り方に比べて時間の短縮は小さい。取り除いた `jump` は分岐予測が効く
安い命令で、条件判定の仕事自体は残るためである。命令数だけから時間を見積もる
ことはできない。PartialSums は命令数が同じなので、+0.8% は計測の揺れと見ている。

コンパイル時コスト（`BenchmarkRegOpsCompile`、融合の無効→有効、第21弾と第22弾の
合計）: 短いスクリプトの `RunString` は 7.10 → 7.11 µs、allocs 203 → 208。
全19本のコンパイルは 1.21 → 1.28 ms（+6.5%）、allocs 28,811 → 29,358。
第22弾単体（第21弾と第22弾を、どちらも融合を有効にして比較）では、allocs が
全19本で 29,221 → 29,358（+137）、短いスクリプトで 207 → 208 増えた。時間の差は
計測の揺れの範囲だった。

### 高速経路に乗れないループ（PR #93 のレビュー）

当初の実装では、`regLoopJump` が条件の確認に失敗すると飛び先の `regCmpJump`
へ飛び、同じ確認がもう一度行われていた。失敗したときは `regCmpJump` を通らず、
それが置き換えた元の命令を直接実行するように修正した。

`BenchmarkRegOpsLoopEnd`（`jswani` パッケージ）で、条件が `i < 1`（数値）と
`i < true`（非数値、常に高速経路外）のループを比べた。交互9回の中央値（ms/op）。

| 条件 | 第21弾 | 第22弾（修正前） | 第22弾（修正後） |
|---|---:|---:|---:|
| 数値 | 7.22 | 6.54 | 6.64（第21弾比 -8.1%） |
| 非数値 | 16.20 | 17.92 | 15.45（第21弾比 -4.6%） |

修正後は数値の場合が修正前より約1.5%遅いが、第21弾に対する改善は残っている。

## 高速化 第23弾: 数値命令の特殊化（Issue #90）

第22弾で、命令数を減らしても安い命令では時間が縮まないことが分かったため、
時間のかかっている命令そのものを軽くする方針に切り替えた（Issue #90 の計画の
見直し）。Mandelbrot では `_nOp3` とその下の関数が実行時間の 41% を占めていた。
`_nOp3` は1回の演算ごとに、演算子の判定（2回）、オペランドの置き場所の判定
（2回）、書き込み先の容量確認を行う。

- `_nOp3` を、演算子（`+ - * /`）× 各オペランドの置き場所（一時領域 T／数値
  スロット S）× 書き込み先（T／S／S と push）の48個の専用命令に、`_nCmp3` を
  比較演算子 × 置き場所の16個の専用命令に分けた。命令の型で組み合わせが決まる
  ため、実行時の判定は命令のディスパッチ1回にまとまる。
- 専用命令は、両オペランドが浮動小数点数（数値スロットと一時領域の通常の
  中身）で書き込み先の容量が足りる場合だけ自前で計算し、それ以外は元の命令を
  そのまま実行する。
- 数値式の定数 `loadVal n; _toNum t` を `_nConstSkip` 1命令にした。
- 専用命令は生成コード（`jswani/vm_numeric_spec.go`、生成器は
  `jswani/gen_numspec.go`、`go generate ./jswani`）。置き換えは
  `jswani/compiler_numspec.go`。`enableNumSpecialize` で無効化できる。

テスト（`jswani/numspec_internal_test.go`）:

- `TestNumSpecEachType`: 64個の専用命令それぞれを、同じ VM 状態から汎用命令と
  並べて実行し、一時領域・スロットの世代・スタック・pc・例外・`valueOf` の
  呼び出し回数を比べる。値は17種類（浮動小数点数の特殊値、int 型の値、数値
  以外、未初期化のスロット）のすべての組で、書き込み先の容量が足りない場合も
  含む。生成コードに不具合を入れた3種類の変異（比較演算子、スロットの世代、
  push する値の正規化）をすべて検出した。
- `TestNumSpecDifferential`: 21種類の値のすべての組で、スクリプト全体の結果を
  有効／無効で比べる。ただし、このテストで生成される専用命令は64種中の一部
  （算術11種、比較0種）なので、命令ごとの検証は上のテストが担う（PR #94 の
  レビュー）。

Test262 は PASS 39,244 / FAIL 0。

### 結果

main（第22弾）との交互 A/B 5回の中央値（ms/op、`-benchtime=3x`、Apple
Silicon）。allocs/op は全プログラムで実質不変。

| ベンチ | 前 | 後 |
|---|---:|---:|
| ArrayOps | 473.1 | 476.4 (+0.7%) |
| AsyncPromise | 503.9 | 508.0 (+0.8%) |
| BinaryTrees | 457.4 | 450.5 (-1.5%) |
| Closure | 492.1 | 490.5 (-0.3%) |
| FannkuchRedux | 334.2 | 329.4 (-1.4%) |
| JSON | 492.4 | 495.2 (+0.6%) |
| **Mandelbrot** | 412.0 | **341.0 (-17.2%)** |
| MapSet | 480.1 | 477.7 (-0.5%) |
| **NBody** | 474.2 | **445.4 (-6.1%)** |
| NSieve | 311.7 | 309.9 (-0.6%) |
| ObjectAccess | 493.3 | 481.0 (-2.5%) |
| **PartialSums** | 532.2 | **455.1 (-14.5%)** |
| Recursive | 392.5 | 392.4 (-0.0%) |
| Sorting | 459.1 | 452.2 (-1.5%) |
| **SpectralNorm** | 446.9 | **399.9 (-10.5%)** |
| StringConcat | 456.6 | 449.0 (-1.7%) |
| StringLarge | 488.4 | 487.7 (-0.1%) |
| StringOps | 498.5 | 491.1 (-1.5%) |
| StringRegexp | 548.0 | 544.4 (-0.7%) |
| **total** | **8,747** | **8,477 (-3.1%)** |

実行命令数は合計 -3.3%（SpectralNorm -12.1%、PartialSums -10.1%、Mandelbrot
-5.9%、NBody -0.4%）。命令数の減り方より時間の短縮のほうが大きく、第22弾とは
逆になった。

`BenchmarkNumSpec`（`jswani` パッケージ、交互11回の中央値）。ループの式は
`s = x * y + s * 0.5 - y / x` と `s = x * y * y`。

| 対象 | 無効 | 有効 |
|---|---:|---:|
| 浮動小数点数（すべて高速経路） | 4.40 ms | 2.74 ms (-38%) |
| 数値文字列、1つ目の式（`x * y` と `y / x` は高速経路外、その結果どうしの演算は高速経路。高速経路と混在） | 23.52 ms | 22.95 ms (-2.4%) |
| 数値文字列、`x * y * y`（2つの演算とも文字列を読み、常に高速経路外） | 17.96 ms | 17.95 ms (±0%) |
| `benchmarks/*.js` 全19本のコンパイル | 1.31 ms、29,358 allocs | 1.33 ms、29,590 allocs |

常に高速経路から外れる場合の差は計測の揺れの範囲（同条件の別の計測では
±2%）だった。当初の版では2行目を「常に高速経路外」と記載していたが、実際は
混在していたため分けた（PR #94 のレビュー）。コンパイル時の割り当ては 232 件
（0.8%）増えたが、時間の差は計測の揺れの範囲だった。

## 高速化 第24弾: 関数呼び出しのコスト削減（Issue #90）

- 外側の関数を呼ぶ前の `_loadUndef` + `loadStashLex` を1命令にした（`enableCallPreamble`）。
- スロットと整数定数の比較分岐（`n < 2`、`n === 0`）を `regCmpJumpK` に特殊化した（`enableIntCompare`）。
- `===`／`!==` は、両方が整数なら直接比較する。
- 呼び出しフレームを、ゼロ初期化してから埋めるのをやめた（`vm.newCtx`）。`context` のフィールドを増やしたら、テストが失敗して書き込みを促す。

main（`89dc965`）との交互 A/B 5回の中央値（ms/op、`-benchtime=3x`、Apple Silicon）。ほかの14本は ±1.3% 以内。

| ベンチ | 前 | 後 |
|---|---:|---:|
| Recursive | 390.7 | 331.4 (-15.2%) |
| Mandelbrot | 333.9 | 319.0 (-4.5%) |
| BinaryTrees | 445.1 | 430.2 (-3.4%) |
| SpectralNorm | 396.4 | 385.3 (-2.8%) |
| PartialSums | 450.9 | 455.6 (+1.0%) |
| total (19) | 8,356 | 8,235 (-1.4%) |

Test262 は PASS 39,244 / FAIL 0。

## 高速化 第25弾: 配列要素の読み書き（Issue #90）

- `new Array(n)` は、n が 100,000 以下なら最初から n 要素分の容量を確保する（`enableArrayPrealloc`）。実際に書き込むまでは内部スライスの長さを伸ばさないため、列挙で未使用の穴を走査せず、疎な書き込みは従来どおり疎配列へ移行する。これまでは長さだけを設定し、埋めるたびに倍々で確保とコピーをしていた。上限は V8 が同じ判断に使う値（`kInitialMaxFastElementArray`）。
  - NSieve の割り当ては **181.9MB → 36.5MB/op**、2,139 → 314 allocs/op になった（quickjs は 36.5MB、302 allocs）。
- 要素の書き込み（`_setElem`、`_setElemP`、`_setElemStrict`、`_setElemStrictP`）は、密な配列の既存要素への整数添字の書き込みを、`ToObject` と `toPropertyKey` より先に試す（`enableSetElemFast`）。受け手がオブジェクトで添字が整数なら、この2つは何もしないので、観測できる違いはない。
- 配列、添字、値がレジスタオペランドで書ける要素の読み書きを1命令にした（`regGetElem`、`regSetElem`、`enableRegElem`）。添字は `k - i` のような2項の算術でもよい。速い経路から外れたら、置き換えた最初の命令をそのまま実行する。

main（`e5cc60e`）との交互 A/B 5回の中央値（ms/op、`-benchtime=3x`、Apple Silicon）。

| ベンチ | 前 | 後 |
|---|---:|---:|
| FannkuchRedux | 328.6 | 273.9 (-16.7%) |
| NSieve | 312.4 | 288.6 (-7.6%) |
| Sorting | 444.5 | 432.8 (-2.6%) |
| ArrayOps | 462.7 | 454.8 (-1.7%) |
| total (19) | 8,173 | 8,059 (-1.4%) |

同じ回で PartialSums +2.7%、Recursive +2.3%、Mandelbrot +2.2% と出た。そこで、同じコードで3つのスイッチだけを切り替えたビルド同士で比べ直した。PartialSums +1.0%、Recursive -0.5%、Mandelbrot は15回で +0.3% だった。これらは配列を使わない（または変更した経路を通らない）ので、コード配置による揺れと判断した。

コンパイル時のコスト（`BenchmarkRegOpsCompile`、5回の中央値）: 7.22 → 7.53 µs、15,064 → 15,512 B、206 → 212 allocs。

テスト:
- `TestArrayElemDifferential`（3つのスイッチの有効/無効で 122 本のスクリプトの結果が一致する）
- `TestArrayElemEmitted`
- `TestArrayPrealloc`

4種類のわざと入れたバグ（穴への書き込み、添字の演算子の取り違え、`setElemFast` の穴の扱い、`objCount`）をすべて検出した。Test262 は PASS 39,244 / FAIL 0。

## 高速化 第26弾: レジスタを受け手とするプロパティ読み出し（Issue #90 段階D）

- 受け手がローカル変数・引数・`this` の名前付きプロパティ読み出しを1命令にしました（`enableRegProp`、`jswani/compiler_regprops.go`）。
  - `R getProp n` → `regGetProp`（`o.x`）
  - `R _dup getProp n` → `regGetPropDup`（`o.x op= v` の前半）
  - `R getPropNum n` → `regGetPropNum`（数値式の中の `o.x`）

  融合命令は、後ろに残した getProp のインラインキャッシュを使います。受け手のスロットが未初期化か、キャッシュに当たらないときは、置き換えたロードを実行し、そのあと元の getProp が実行されてキャッシュを埋めます。
- 配列の `length` の名前付き読み出しは、`getStr` を通さずに `a.length` を返します（`enableArrayLengthFast`）。`getProp`、`getPropNum`、融合命令のすべてが対象です。配列の `length` は設定変更できない自身のデータプロパティで、値は常に `a.length` なので、結果は変わりません。`i < recs.length` のようなループ条件で効きます。

main（`86648e7`）との交互 A/B 5回の中央値、ms/op、`-benchtime=3x`、Apple Silicon。

| ベンチ | 前 | 後 |
|---|---:|---:|
| ObjectAccess | 491.8 | 437.7 (-11.0%) |
| NBody | 451.6 | 411.8 (-8.8%) |
| StringConcat | 478.5 | 459.1 (-4.0%) |
| SpectralNorm | 415.5 | 400.9 (-3.5%) |
| JSON | 479.2 | 463.1 (-3.4%) |
| Sorting | 449.3 | 437.3 (-2.7%) |
| BinaryTrees | 415.4 | 405.3 (-2.4%) |
| 合計（19本） | 8,279 | 8,137 (-1.7%) |

B/op と allocs/op は変わりません。同じ回で Mandelbrot が +5.5%（追加の12回では +3.6%）でしたが、Mandelbrot のループにはプロパティの読み出しがありません。同じコードで2つのスイッチを無効にしたビルドも同じく遅かった（337.3 対 335.8 ms/op、12回）ため、第25弾と同じく、コード配置による揺れと判断しました。

コンパイル時のコスト（`BenchmarkRegOpsCompile`、5回の中央値）: 7.62 → 7.94 µs。バイト数（15,064）と割り当て回数（206）は不変です。

テスト:
- `TestRegPropDifferential`: スイッチの有効/無効で、55本のスクリプトの結果が一致することを確かめます。受け手は、自身と継承のアクセサ、Proxy、プリミティブ、`null`/`undefined`、辞書モードのオブジェクト、配列（穴あき、`new Array(n)`、凍結、短くしたもの、サブクラス）、`arguments`、TypedArray、引数のあるメソッドの `this` など。キャッシュが温まった後の形状の変化と、初期化前の `let` の受け手も含みます。
- `TestRegPropEmitted` と、`TestRegPropOpCounts`（ビルドタグ `jswani_opcount`）。後者で、融合しない getProp/getPropNum が最初の読み出しでしか実行されないことを確かめます。

わざと入れたバグ7種類（`regGetPropDup` の受け手の欠落、`regGetPropNum` の飛び先の誤り、`this` を別のスロットから読む、配列の長さの誤り2種類、`length` 以外の名前にも長さの経路を使う）を、すべて検出しました。もう1種類（未初期化スロットの確認を省く）は動作が変わりません。空の値はオブジェクトではないため、結局置き換えたロードが実行されて例外を投げるからです。Test262 は FAIL 0。

今回やらなかったこと: `Math` などの組み込みオブジェクトは `templatedObject` で、インラインキャッシュの対象外です。NBody の `Math.sqrt` は遅い経路で CPU 時間の約4%を使っています。

## 高速化 第27弾: 組み込みオブジェクトのインラインキャッシュと文字列の長さ（Issue #90）

- `Math`、`JSON`、各コンストラクタなどの組み込みオブジェクトは `templatedObject` で、常に辞書モードです。形状によるインラインキャッシュが効かず、`Math.sqrt` のたびにプロパティのマップを引いていました。名前付き読み出しのインラインキャッシュ（`propIC`）が、こうしたオブジェクト1つの自身のデータプロパティ1つも保持するようにしました（`tmplEntry`、`enableTmplIC`）。
  - エントリは、オブジェクトの `propGen` が変わらない間だけ有効です。`propGen` は、自身の文字列キーのプロパティを追加・置き換え・再定義・削除するすべての経路で増えます（`propsChanged`）。#95 のグローバル変数キャッシュを無効化する4か所と同じです。
  - キャッシュした `valueProperty` は当たるたびに読み直すので、値をその場で書き換えた場合も反映されます。アクセサはキャッシュしません。
  - `templatedArrayObject`（`Array.prototype`）は、`length` を読むたびに計算するため対象外です。
  - `getPropCallee`（`Math.sqrt(...)` の形）も `loadFast` を通るようにしました。
- プリミティブの文字列の `length` の名前付き読み出しは、長さを直接返します（`enableStringLengthFast`）。String ラッパーの自身の `length` はプロトタイプチェーン上のものより優先されるので、結果は変わりません。ラッパーの割り当ても省けます。

main（`dfb3a9f`、第26弾）との交互 A/B 5回の中央値、ms/op、`-benchtime=3x`、Apple Silicon。

| ベンチ | 前 | 後 |
|---|---:|---:|
| PartialSums | 419.5 | 379.1 (-9.6%) |
| StringOps | 475.2 | 430.0 (-9.5%) |
| StringConcat | 444.6 | 411.1 (-7.5%) |
| JSON | 439.5 | 429.1 (-2.4%) |
| 合計（19本） | 7,755 | 7,619 (-1.7%) |

割り当ては、キャッシュのエントリ（プログラムごとに数個以下）を除いて変わりません。Sorting（+1.7%）と ObjectAccess（+1.1%）は、追加の10回では -0.8% と +0.3% で、揺れの範囲でした。

コンパイル時のコスト（`BenchmarkRegOpsCompile`、5回の中央値）: 7.63 → 7.72 µs、15,064 → 15,560 B、206 → 212 allocs（`propIC` のポインタが1つ増えたため）。

エントリは記録したランタイムのオブジェクトを参照するので、そのランタイムより長く残る Program は、そのオブジェクトを保持し続けます。形状のエントリも、すでに形状について同じことをしています。

テスト:
- `TestTmplICDifferential`: スイッチの有効/無効で、18本のスクリプトの結果が一致することを確かめます。うち16本は、キャッシュが温まった後に `Math`、`JSON`、`Object`、グローバルオブジェクトを変更します。変更方法は、代入、`delete`、`defineProperty`（アクセサと読み取り専用）、`Object.assign`、`Reflect.set`、`Object.freeze`、`setPrototypeOf`、グローバル変数への代入と `var` 宣言、`eval` です。残りの2本は、各種の文字列（ASCII、Unicode、サロゲートペア、単独のサロゲート、連結）と、`Object.prototype.length` のゲッタを扱います。
- `TestTmplICSharedProgram`: 2つのランタイムで共有した Program が、`propGen` が同じでも、もう一方のランタイムのエントリを使わないことを確かめます。
- `TestTmplICRecorded`: 温まった `Math.sqrt` / `Math.PI` の読み出し箇所が、現在の `propGen` の `Math` を保持していることを確かめます。

わざと入れたバグ5種類（`propGen` の確認なし、オブジェクトの同一性の確認なし、`setOwnStr` と `deleteStr` で増やさない、UTF-16 ではなく UTF-8 の長さ）を、すべて検出しました。もう1種類（アクセサも受け付ける）は動作が変わりません。アクセサの値は常に空だからです。Test262 は FAIL 0。

第27弾として計画していた実行ループ `vm.run` の改善は、次の弾に回します。
