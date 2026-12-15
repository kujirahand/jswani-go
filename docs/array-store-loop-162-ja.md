# 配列ストアループ融合 (Issue #162)

[English version](array-store-loop-162.md)

## 目的

Issue #139 のループ全体融合 (`numericLoop`) を、純粋な数値スロット演算の
外側へ広げる。残る数値系ベンチ5本 — NSieve (約2.66倍)、PartialSums
(約2.94倍)、SpectralNorm (約3.54倍)、FannkuchRedux (約3.77倍)、NBody
(約4.73倍、いずれも go-quickjs **インタプリタ** (JIT なし) 比) — はすべて
`numericLoop` の適格条件の外にある。本スパイクでは、まずベンチごとに
「なぜ適格でないか」を切り分け、最も有望な1形について事前基準
(対象ベンチで15%以上の改善が見込めなければ拡張方向は中止し、分析のみを
残す) のもとで試作する。

## 5本が現行で適格でない理由

`numericLoop` の要求: 頭は不変な境界に対するスタックローカルの
`regCmpJump`、本体は数値スロットへの純粋 float 演算だけからなる単一の
`numericBlock` で終端が push する比較 (脱出パターン)、更新は `regIncDec`
の ±1。

- **PartialSums**: 本体に `Math.sin/cos/pow/sqrt` の呼び出しがあり、
  numericBlock にならない。終端比較のない素の蓄積ループでもある。
- **SpectralNorm**: ホットな内側ループはユーザー関数 `A(i, j)` の
  呼び出しと要素の読み書き (`v[j]`、`av[i] = sum`)。末尾のドット積
  ループも要素読み。呼び出しと要素アクセスの2つが独立した障壁。
  (2ストアの初期化ループも単一ストア本体ではない。)
- **NSieve**: ループ本体が配列要素の読み書き (`flags[i] = true`、
  `flags[k] = false`、`if (flags[i])`)。マーキングループは更新が
  スロットストライド (`k += i`) でもあり、スキャンループは本体に
  制御フローと内側ループを含むため、それ自体は適格にならない。
- **FannkuchRedux**: `while (true)` + ループ内 return、三項演算子、
  要素スワップ。要素アクセス以前にループ構造自体が形に合わない。
- **NBody**: 本体がオブジェクトのプロパティ読み書き (`bi.x`、
  `bj.mass` 等) と `Math.sqrt` 呼び出し。外殻のステップループも
  `advance()` を呼ぶ。

## NSieve の時間の内訳

基点コミットでの CPU プロファイル: `setElemLocalK` が累積34%、
その `storeSlow` が15%、配下に `Object.setOwn` /
`arrayObject._setOwnIdx` / `setForeignIdx` の連鎖。既存の高速路
(`plainArrayElem`) は「実体化済みの素要素の上書き」しかカバーせず、
NSieve のストアの大半は穴への書き込み (fill ループ) で、毎回汎用路を
通り、プロトタイプチェーンへの `setForeignIdx` 照会 (Array.prototype
は templated オブジェクト) まで走る。1回のプログラム実行での要素
ストア 7,674,208 件のうち、fill ループが約29%、マーキングループが
約62%を占め、どちらも定数1ストアのループである。

## 設計

姉妹命令 `arrayStoreLoop` (jswani/vm_array_store_loop.go) を、
`fuseRegOps` の最後に走る `fuseArrayStoreLoops`
(jswani/compiler_arrstoreloop.go) がマッチする。最後に置くことで、
確定済みの形だけを消費し、後段のパスがマッチ済みループの内部を
書き換えることがない。置き換えるのはループ頭のテストだけで、
元の命令はすべて残る。

コンパイル時の形 (構造のみ、プログラム固有名なし):

- 頭: `regCmpJump`/`regCmpJumpK`、`onTrue == false`、op は
  {<, <=, >, >=}、誘導変数は素のスタックローカル、境界は定数 /
  別のスタックローカル / 引数スロット — `matchNumericLoop` と同じ規則
- 本体: `setElemLocalK` + `setElemLocal` のペア (pop する定数ストア)
  のみ。receiver は誘導変数・境界と別の素のスタックローカル、
  インデックスオペランドは誘導変数のスロットそのもの
- 更新: フォームA — テスト方向への `regIncDec` ±1。または
  フォームB — 宛先が誘導変数スロットで、もう一方のオペランドが
  ループ内のどこからも書かれない別の素のスタックスロット (stride)
  である `numStackBin` の `+`
- 更新の直後の threaded な `regLoopJump` が同一オペランドで頭へ
  戻り、頭の exit がその直後の命令であること

実行時ガード (いずれかが失敗すれば、置き換えた頭テスト命令へ
deopt して元のループが走る):

- 誘導変数と境界が数値、誘導変数が整数で [0, 2^32) 内
- フォームB: stride が整数・非ゼロで、テストの方向へ進む
- receiver が素の `*arrayObject`、extensible、
  `propValueCount == 0` (プロパティセルである要素がない —
  アクセサも書込不可要素もない)、プロトタイプチェーン全体に
  インデックス付きプロパティがない (`Runtime.protoChainNoIdxProps`、
  `Array.prototype.push` の直接追加パスが使うのと同じガード)。
  この条件のもとでは、長さの範囲内のストアは横取りされ得ず、
  `arrayObject._setOwnIdx` の最終書き込みそのものになる

実行: ストアはループの進行に合わせて密な backing スライスへ直接
書き込み、穴埋め時の `objCount` は `_setOwnIdx` と正確に同じく
維持する。書き込みがすでに汎用路の書き込みそのものであるため、
ループ途中での手渡しができる — 誘導変数を、置き換えた更新命令
自身の格納意味論 (フォームA は `regIncDec` の int/生 float 規則、
フォームB は `numStackBin` の `floatToValue`) で書き戻してから
元の頭テストを再実行すると、汎用路が継ぎ目なく続く。手渡しは、
インデックスが [0, length) を出たとき (汎用路が配列の拡張や
名前付きプロパティ書き込みを引き継ぐ) と、拡張書き込みが
`arrayObject.expand` の sparse 移行の密度規則 (インデックス > 4096
かつ インデックス/objCount > 10) に触れるときに起き、規則は
チェック単位で鏡写しにしてある。実行は1024反復ごとにチャンク
分割し、境界ごとに誘導変数をコミットすることで、`numericLoop`
と同様に割り込みとプロファイラの遅延を抑える。

## 採用しなかった形

スロットストライドの更新が `numStackBin` 形になるのは、stride が
register 融合された外側ループの誘導変数のとき (nsieve パターン)
に限られる。素のローカル変数やパラメータが stride の場合は
コンパイラが代わりに `_nOp3` 形を出し、そのオペランドは
fusedTmp/numSlot ストレージに住む — 誘導値の置き場所が異なり、
格納意味論も異なる。本スパイクでは意図的に対象外とし、実在の
プログラム形が要求するようになれば後続課題とする。

## 結果

同一ツリーでの統制 A/B (`JSWANI_ARRAY_STORE_LOOPS=0` で切替)、
benchtime=3x、3回の中央値:

| ベンチ | 変更前 (main) | 変更後 | 変化 |
|---|---:|---:|---:|
| NSieve | 557 ms | 179 ms | **−68%** |

アロケーションと B/op は不変 (36.5 MB、約218 allocs — プログラム
自身の `new Array` のトラフィック)。事前基準の15%を大きく超えた
ため、拡張は残す。

go-quickjs インタプリタとの対決 (benchmarks/compare、交互計測、
5回の中央値): NSieve は jswani **172 ms** 対 インタプリタ
**207 ms** (比率 0.83) — Mandelbrot、StringLarge に続く3本目の
インタプリタへの勝利。同系列で Mandelbrot は勝利を維持
(159 対 165 ms、比率 0.97)、StringLarge も維持 (count=3 系列で
741 対 975 ms)。他の数値系4本には融合形が含まれず (spectral-norm.js、
fannkuch-redux.js、n-body.js、partial-sums.js で融合0件を確認)、
不変。全19ベンチで、アロケーションと期待結果は融合 OFF の実行と
実行間ジッタの範囲で一致する。

## 検証

- 意味論先行: 差分ケースは実装が存在する前に現行エンジンで固定した
  (例: Array.prototype の setter のケースは hits=1 / own キー9件、
  sparse のケースはキー19件)。スイート
  (jswani/array_store_loop_internal_test.go) は、発出 (fill=1、
  sieve=2)、負例6形、deopt シナリオ中心の差分34ケース
  (プロトタイプの setter とデータプロパティ、アクセサ要素と
  書込不可要素、凍結/封印/拡張不可の配列、strict モードの throw、
  長さ拡張の手渡し、負インデックスの手渡し、sparse の手渡し、
  小数の誘導変数、非数値 stride)、deopt 発出の固定、ホワイト
  ボックスの内部状態テスト (objCount、backing 長、sparse 変換)、
  割り込み処理、共有プログラムの並行実行をカバーする。
- `go vet ./...`、`go test -short ./...`、Test262 フルスイートを
  含む `go test ./jswani`、影響経路の `-race` がすべて合格。
- ミューテーションテスト (変異の復元はバックアップコピー、
  `git checkout` は使わない): 6件すべて検出 — `propValueCount`
  ガードの除去 (アクセサ/書込不可の差分ケースで検出)、
  プロトタイプチェーンガードの除去 (proto setter ケース)、
  sparse 密度ハンドオーバーの除去 (ホワイトボックスの sparse
  テスト)、穴埋め `objCount++` の除去 (ホワイトボックスの
  穴埋めテスト)、マッチャーのインデックス==誘導変数チェックの
  除去 (負例の発出ケース)、extensible ガードの除去 (凍結/封印
  ケース)。当初2件が生存したのはテスト側が無効だったため
  (トップレベル形で融合自体が発動しないプログラム、書き込みが
  すべて拡張ブランチを通る fill) で、融合が実際に効いている
  ことの assert と、ストレージ内穴ブランチをカバーするケースを
  追加して両方とも検出に至った。分析により変異を入れなかった
  もの: フォームBの stride ガード (現行コンパイラが発する形
  では到達困難な防御。到達可能なフォームBの deopt である密度
  ハンドオーバーはカバー済み)、`ind < 0` チェック (密度規則が
  backstop)、writeBack の表現規則 (`numericLoop` から逐語
  コピーで、本家のスイートがカバー)。
