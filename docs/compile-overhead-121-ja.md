# 数値ブロックのコンパイル費用（Issue #121）

[English version](compile-overhead-121.md)

## 背景

数値ブロック（`numericBlock`。`jswani/compiler_numeric_block.go` の
`fuseNumericBlocks` / `buildNumericBlock` が生成）の導入で、コンパイル時間が
+3.83%、割り当てが +6.92% 増えました。Issue #121 は、ブロックにならない式の
解析費用と一時領域を測り、早期判定や再利用で抑えることを求めています。

## 出発点

`benchmarks` の `BenchmarkCompileSuite`（build tag `jswani_compilebench`、
19 本のスクリプトを 1 op あたり各 1 回コンパイル）。2026-12-31、依頼者の VM、
main `baf6ec2` で計測:

| 設定 | allocs/op | B/op |
| --- | ---: | ---: |
| 数値ブロック有効（既定） | 41826 | 3121898 |
| `JSWANI_NUMERIC_BLOCKS=0` | 40137 | 2966743 |
| 差 | +1689 | +155155 |

数値ブロック走査に起因する割り当ては約 +1689 allocs/op、+155 KB/op です。

## 無駄の内訳

`fuseNumericBlocks` は全命令で `buildNumericBlock` を呼びます。ブロックの先頭に
なり得る型（`loadNumSlot`、`loadNumStack`、`loadNumStack1`、`captureNum`、
`loadVal`、`_nOp3`、`*stageEImmediate`）の命令はすべて候補で、`loadVal` だけでも
プログラム中の定数読み込みすべてが候補になります。旧コードは候補ごとに:

1. 何も調べる前に `numericBlock` 本体を確保していました（`b := &numericBlock{...}`）。
   成功時に返すためエスケープし、常にヒープ確保です。
2. `regs := make(map[uint32]uint8)` を作り、最初の挿入で領域を確保していました。
3. `b.inputs` と `b.ops` を `append` で伸ばしていました（2〜4 要素の典型的な式で
   複数回の再確保）。

候補が棄却されるとこれらはすべて捨てられます。棄却は一般的なケースです:
`_toNum` が続かない `loadVal`（文字列・オブジェクト定数）、式の根でない候補
（根が失敗すると式の内部の読み込みが順に試される）、boxing だけの終了
（`_nBox`、常に不採用）、push する store、演算が 2 つ未満、など。

## 実施した対策

変更は `jswani/compiler_numeric_block.go` のみです。意味論と生成されるブロックは
変わりません。`fuseNumericBlocks`、他の融合パス、VM は変更していません。

- **スタック上の作業領域（`numericBlockScratch`）。** 入力・演算・一時値から
  レジスタへの対応を固定長配列でスタックに持ちます。レジスタは入力か演算の
  どちらかなので、前二者はそれぞれ `numericBlockRegisters`（32）で抑えられます。
  走査する 1 命令が束縛する一時値は高々 1 つなので、対応表は走査ウィンドウ
  （`numericBlockWindow`、64。従来のリテラル上限と同じ）で抑えられ、線形走査で
  引きます。同じ一時値の再束縛はエントリを上書きし、map と同じ意味になります。
  容量チェックはウィンドウ内では失敗せず、上限の保護のためだけにあります。
  レジスタ上限（`next >= numericBlockRegisters`）と finish 条件（`len(ops) >= 2`、
  boxing 終了でない、式の根、一時値 0、比較以外の結果を push しない）は従来と
  まったく同じに判定します。
- **ヒープ確保は成功時だけ。** `finish` が `numericBlock` を確保し、入力・演算配列の
  使用部分をコピーします。棄却された候補は何も確保しません。フィールド値は旧
  コードと同一です（`right` と `compare` は比較終了以外ではゼロ、空スライスは
  `nil` のまま）。
- **命令型だけの事前走査（`numericBlockViable`）。** 作業領域をゼロ初期化する前に、
  ビルダーと同じ読み進め規則で候補をたどります: `captureNum` と `loadVal` は次の
  エントリを吸収し（`loadVal` は次が `_toNum` であることを従来どおり要求）、
  `_nOp3` と `*stageEImmediate` は `skip` 分進み、同じ 64 命令ウィンドウを使います。
  棄却するのはビルダーも必ず棄却する形だけです: 終了前の対象外命令、`_nBox` 終了、
  push する／一時値 0 以外の store、一時値 0 以外の `_nCmp`、終了時点で演算が
  2 つ未満。事前走査が扱わないオペランドの判定（レジスタ参照、重複
  `stageEImmediate` のガード、`_nCmp3` のオペランド種別、定数の `numericFloat`、
  32 レジスタ上限）はビルダーに委ねるので、演算数を少なく数えることはなく、
  従来ブロック化された候補はすべて従来どおりブロック化されます。
- 事前走査は `TestReprGuardValueAssertions` がこのファイルについて既に除外している
  `switch t := code[pc].(type) {` と同じ綴りを使うので、表現アサーションの上限は
  変わりません。

## テスト

`jswani/tests/compile_numeric_block_overhead_test.go`:

- `TestCompileNumericBlockOverheadAllocs` は、文字列・オブジェクト中心のスクリプト
  （棄却される `loadVal` 候補）と、boxing だけの短い数値式のスクリプト（読み込みと
  演算の後で棄却される候補）について、`jswani.Compile` の
  `testing.AllocsPerRun` を固定します。生成する 24 個の関数はそれぞれ少なくとも
  1 つの棄却候補を持ち、旧コードは棄却候補ごとに少なくとも 1 つの
  `numericBlock` を確保していたので、期待される削減は 1 スクリプトあたり少なくとも
  24 回です。上限は変更前の値からその半分を引いた値です。テスト中の変更前の値
  （`nonNumericCompileAllocsBefore` = 4529、`smallNumericCompileAllocsBefore` =
  2836）は `baf6ec2` での実測値で、修正後は 4454 と 2571 に下がりました。
- `TestCompileNumericBlockOverheadScripts` は両スクリプトが正しく実行できることを
  確認します。文字列・オブジェクト中心のスクリプトの結果は、24 件すべて
  （`a-b/k0,...,a-b/k23`）を順序どおり完全一致で比較します。
- `TestCompileNumericBlockOverheadEquivalence` は代表的なブロック形（スタック・
  スロットへの代入、ループを含む比較終了、即値演算、代入チェーンの結合、定数畳み込み、
  `-0`、`NaN`、`valueOf` によるガードミス、文字列オペランド、値文脈の代入、長い
  チェーン）を実行し、結果を確認します。

`jswani/numeric_block_viable_internal_test.go`（内部テスト）。事前走査が誤って
棄却しても元の命令列が実行されるので結果には現れません。そこでブロック形成そのものを
固定します:

- `TestNumericBlockViableSources` は、既存テストでブロックが形成されることが
  分かっているソース（引数の capture、定数を含むスロット代入チェーン、ループ、
  Stage E のチェーン）をコンパイルし、ブロックが形成されることを確認します。
- `TestNumericBlockViableShapes` は受理される形（スロット・stack・stack1 への代入、
  `_nCmp` と `_nCmp3` の比較終了、`_nOp3` の store、オペランドおよび store としての
  `stageEImmediate`、`captureNum`、`loadVal`+`_toNum` の定数、64 命令ウィンドウと
  32 レジスタをちょうど使い切るチェーン）を命令列で直接組み立て、事前走査が受理する
  こと、`buildNumericBlock` がブロックを返すこと、終了種別・`skip`・index・演算数・
  push・比較演算子を確認します。
- `TestNumericBlockViableRejects` は、boxing 終了、演算 1 つ、push する store などの
  棄却される形で `nil` が返ること、またどれが事前走査で落ち、どれがビルダーで初めて
  落ちるか（オペランド未登録、根でない開始、一時値 0 を使わない `_nCmp3`、
  `stageEImmediate` の影コピー、レジスタ上限）を確認します。
- `TestNumericBlockRejectAllocs` は、同じ事前に組み立てた候補で `buildNumericBlock` を
  `testing.AllocsPerRun` で測り、両方の棄却経路で割り当てが 0 であることを求めます。

既存テストは変更していません。既存の内部テスト（`numeric_block_internal_test.go`、
`numeric_block_stagee_internal_test.go`）も `buildNumericBlock` を直接呼び、
`stageEImmediate` の影コピーの棄却も含めて検証しています。

## ミューテーションテストとレビュー

`compiler_numeric_block.go` に4件の変異を入れました（ファイルは退避し、各実行後に `cp` で復元）。

- 事前走査が `_nCmp` 終了を棄却する変異: **検出**（内部の形テストが失敗）。
- ビルダーの終了条件を演算2つから1つに緩める変異: **生存**。事前走査が先に同じ
  下限を強制するため、この検査は冗長な防御であり、変えても観測可能な挙動は
  変わりませんでした。
- レジスタ検索の off-by-one（`tmp+1`）: **検出**。
- 入力の重複排除が index を無視する変異: **検出**。

レビューは Codex GPT-6.2-Sol（日本語・厳格）が実施し、実装自体の欠陥指摘は
ありませんでした。テスト補強の指摘3点（ブロック形成の直接固定、棄却2段両方の
割り当て0検証、非数値スクリプト結果の全件比較）には上記の内部テストで対応しました。

## 残る作業

- **変更後の実測**（2026-12-31、このVM、交互実行）: 数値ブロック有効時の
  `BenchmarkCompileSuite` は 41825〜41826 → 40209〜40210 allocs/op（−1616、−3.9%）、
  3121502〜3121898 → 2972585〜2972869 B/op（−4.8%）となり、数値ブロック無効時の
  水準（40137 allocs、2966743 B/op）まで戻りました。壁時計時間は測定時にVMが
  共有負荷下にあったため結論を出していません。
- まだ差が残る場合の次の候補は、成功経路（ブロックごとの `numericBlock` 1 つと
  スライス 2 つの確保、チェーン結合時に `appendBlock` が `inputs`/`ops` を伸ばす分）と、
  根の候補が遅く失敗したときの内部候補の再走査です。
