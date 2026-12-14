# スタック命令の融合と配列アクセス（Issue #133）

[English version](stack-fuse.md)

## #134 で導入した2つの融合

`jswani/compiler_stackfuse.go` の2つのピープホール融合。numStackBin と同じ流儀で、
融合命令は列の最初の命令を置き換え、残りの元命令はそのまま残るため、
列の途中へのジャンプは手つかずの元命令を実行する。両パスとも `fuseRegOps` の
最後に走るので、レジスタ融合を生き残ったスタック形式の列だけが対象になる。
これは opcount ビルドが実行時に測る列と一致する。

- **setElemLocalK** は `loadVal; setElemLocal` を融合する。定数の要素代入
  （`flags[i] = true`）の形。代入位置に pc を進めてから処理する。
  当初は常に定数を push していた。現在は下記の条件で省略する。
- **loadStackPair** は `loadStack; loadStack` を融合する。loadStack は例外も
  ユーザーコードの呼び出しも起こさないため、融合後の exec は2つの push を
  直接再現して pc を2つ進める。

## なぜこの2つか

opcount ビルドのペア数（`countOp` にペア数えを一時的に足した変種、基準は
main `db1bedb`）:

- nsieve: `loadVal > setElemLocal` が 7,674,208 回 — そのプログラムの loadVal と
  setElemLocal の全実行 — 。全命令 35,917,342 の 21.4%。
- fannkuch-redux: `loadStack > loadStack` が 4,464,785 回。全命令 49,488,842 の 9.0%。

## 計測

[ベンチマーク計測作法](benchmark-method-ja.md) に従い、命令数を先に、
交互ラウンドを後に。

命令数（opcount ビルド、本変更適用後）:

- nsieve: 全命令 35,917,342 → 28,243,134（**−21.4%**）。setElemLocalK は
  7,674,208 回発火し、setElemLocal の実行はゼロに、loadVal は
  7,674,595 → 387 になった。
- fannkuch-redux: 49,488,842 → 45,024,057（**−9.0%**）。loadStackPair は
  4,464,785 回発火し、loadStack は 9,477,704 → 548,134
  （= 9,477,704 − 2 × 4,464,785）になった。

時間（開発 VM、`benchmarks/tools/ab-rounds.sh`、21ラウンド、ラウンドごとの
比の中央値）: nsieve 0.940、fannkuch-redux 0.973。ただしこれらは確立した
効果では**ない**。基準ツリー同士のコントロール実行でも fannkuch-redux の
中央値が 0.949 になり、ラウンドごとのばらつきは 0.63〜1.15 に及んだため、
この規模の効果は VM のノイズフロアに埋もれる。各融合が削るのはヒット
1回あたりディスパッチ1回分で、実作業（格納、push）は残るため、期待できる
効果は1桁%台であり、確定計測は従来どおり静かな Mac が必要。信頼できる
信号は上記の命令数で、ペア数の予測と正確に一致した。

## テスト

`jswani/compiler_stackfuse_test.go`: マッチャの発火／非発火、sieve の形と
実物の fannkuch-redux.js での発火、両融合の融合あり／なし意味論等価
（複数型の定数代入、配列の伸長、代入式の値、プロトタイプのセッター、
strict モードの例外一致。ローカル読み、`this` 読み、コピーループ、スワップ）。
ミューテーションチェック: 間違った定数の格納、ペアの push 順の入れ替え、
両マッチャの無効化は、いずれもこれらのテストで検出される。

## #134 後の最適化

定数またはローカル変数を代入し、結果を捨てる場合、既存の通常の配列要素には
直接書き込む。穴、アクセサ、範囲外の添字は値をスタックに戻してから従来の
代入処理に渡す。代入結果を使う式は従来どおり値を残す。

追加した命令は次の4種類。いずれも2命令目を残し、そこへの分岐を維持する。

- `stackCallee` はローカル変数の読み出しとメソッド取得をまとめ、レシーバと既存のキャッシュを維持する。
- `stackStore` はローカル変数からの要素代入に上記の直接書き込みを使う。
- `elemJumpFalse` は要素を読み、偽なら元の分岐位置を基準にジャンプする。
- `elemInit` は要素を読み、ローカル変数を直接初期化する。

`forEach`、`map`、`filter`、`reduce` は各反復で現在の配列表現と要素を確認する。
コールバックが長さやプロトタイプを変更できるため、前回の配列領域は再利用しない。
穴やアクセサは通常の検索に戻す。テストでは反復中の削除、継承、ゲッター追加、
疎配列への移行に加え、融合命令の発火、例外、スタックへの書き込み省略を確認する。

### 計測

Apple M4 で `e373940` と比較した。19本を各1回実行した命令数は
709,304,347 → 690,688,393（−2.62%）。差は以下の発火回数の合計と一致した。

| 命令 | 実行回数 |
|---|---:|
| stackCallee | 10,012,514 |
| elemInit | 5,520,028 |
| elemJumpFalse | 2,239,904 |
| stackStore | 843,508 |

対象8本（FannkuchRedux、NBody、NSieve、StringConcat、StringOps、
ObjectAccess、ArrayOps、StringLarge）を `GOMAXPROCS=1`、`-benchtime=1x`
で7回、実行順を交互に入れ替えて比較した。各回の合計時間の比（変更後÷変更前）
の中央値は 0.9792。NSieve は 0.9401、FannkuchRedux は 0.9550。
ArrayOps と StringLarge はともに 1.0086 で、この2本の改善は確認できなかった。
この比較はコンパイル時間を含まず、19本全体の短縮率を示すものではない。

## 比較・数値演算・プロパティ書き込みの追加最適化

- `stackCmpFalse` は比較と `jneP` をまとめる。整数同士は整数で比較し、数値以外の
  関係比較は元の命令に戻して、型変換の順序と例外位置を保つ。
- `captureLocal` は変数の配置確定後にスタックやクロージャから数値式の一時領域へ
  直接読み込む。初期化前の参照は元の読み出し位置で例外になる。
  `captureBinary` と `constBinary` は右辺の一時領域を直後の算術演算が消費する場合に
  融合する。演算前に一時領域と命令位置を元の状態にそろえる。
- `arithSetProp` は数値の加減算結果を既存の書き込みキャッシュ経由で代入する。
  型・形状・属性の条件が合わないときは元の2命令を実行する。
- ネイティブ関数の呼び出しには `pushCtxSlim` を使う。JavaScript に再入するときは
  その呼び出し自身がフレームを確保する。
- 組み込み Promise の内部処理では resolve と reject の関数オブジェクトを省き、
  then の取得前に解決済みフラグを立てて再入を防ぐ。関数を外部に渡す
  `all`、`any`、`race`、`withResolvers` や独自コンストラクタでは関数を維持する。

Apple M4 で各段階の直前と比較した。条件は上記と同じで、各5回の交互計測を行った。
比較分岐は ObjectAccess・StringOps・Sorting・MapSet の合計で −2.12%、
直接読み出しは SpectralNorm・Closure・MapSet で −2.28%。
右辺の融合は同じ3本に ArrayOps を加えて −0.64% と小さく、効果の確度は低い。
Promise は AsyncPromise で −25.48%、ネイティブ呼び出しは StringConcat・
StringOps・StringLarge・MapSet・ArrayOps で −4.58%。
対象が異なるため短縮率は合算できない。文字列メソッドのキャッシュ追加と
ループ内のプロファイラ確認カウンタの変更は効果が不明確なため見送った。

### 正しさの確認

`Array.fromAsync` の穴あき配列を扱う Test262 で、内部用の空値が Promise の
解決処理に渡る問題を検出した。関数呼び出しを省く場合も `FunctionCall.Argument`
と同じく `nilSafe` を適用し、解決・拒否の両方で空値を `undefined` に変換する。
回帰テストでは then 取得中の再入、循環解決、外部に渡す関数、数値式の途中から
ネイティブ関数を経て JavaScript に戻る場合も確認する。

### goja との比較

Apple M4・Go 1.27.3 で、修正後の同一バイナリを使い、19本の ms/op を合計した。
`benchmarks/compare` で `go test -c -o /tmp/jswani-compare.test .` とし、
`/tmp/jswani-compare.test -test.run '^$' -test.bench . -test.benchtime 1s -bench-engines jswani,goja`
を2回実行した。倍率は goja の合計を jswani の合計で割った値。

| 回 | jswani (ms) | goja (ms) | 倍率 |
|---|---:|---:|---:|
| 1 | 6,746.70 | 14,469.00 | 2.1446 |
| 2 | 6,717.20 | 14,383.96 | 2.1414 |

この環境では2回とも目標の2.1倍を超えた。特定の環境とベンチマークに限った結果である。
