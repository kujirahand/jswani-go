# stack-fuse: loadVal+setElemLocal と loadStack+loadStack の融合（Issue #133）

[English version](stack-fuse.md)

## 何をするか

`jswani/compiler_stackfuse.go` の2つのピープホール融合。numStackBin と同じ流儀で、
融合命令は列の最初の命令を置き換え、残りの元命令はそのまま残るため、
列の途中へのジャンプは手つかずの元命令を実行する。両パスとも `fuseRegOps` の
最後に走るので、レジスタ融合を生き残ったスタック形式の列だけが対象になる。
これは opcount ビルドが実行時に測る列と一致する。

- **setElemLocalK** は `loadVal; setElemLocal` を融合する。定数の要素代入
  （`flags[i] = true`）の形。融合後の exec は定数を push し（loadVal の動作）、
  pc を setElemLocal の位置へ進めてから（代入の中で例外が起きても、報告される
  pc が融合なしの場合と一致する）元の setElemLocal を実行する。setElemLocal は
  スタックトップから値を読み戻す。観測できる全ての時点でスタック状態は
  元のペアと同一。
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
