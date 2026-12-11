# 高速化の記録（Issue #5）

[English version](speedup.md)

jswani エンジンの高速化作業の簡潔な記録です。測定値は
アロケーション回数（allocs/op、開発 VM で
`go test -bench -benchmem -benchtime=1x`）で、共有 VM でも
決定的に測れる指標です。壁時計時間は実行ごとのぶれが大きいため
載せていません。ベンチマークの全表は [benchmarks-ja.md](benchmarks-ja.md)
にあります。

## 第一弾 — 整数キャッシュと float 変換の軽量化（PR #17、2026-12-11 マージ）

Mandelbrot と N-Body の CPU プロファイルから発見しました。
`floatToValue` 累計 約32%、`toNumeric` 累計 約22%、
`runtime.convT64` 累計 約17% でした。

- **小さい整数のキャッシュ**: `intToValue` のキャッシュは -256〜-1
  しかカバーしておらず、0 と正の整数が毎回アロケーションして
  いました。キャッシュを -256〜1023 に広げました。
- **`floatToInt` の軽量化**: `math.Trunc` を、範囲チェック＋
  `int64` 往復検証に置き換えました（NaN と ±Inf は範囲チェックで
  弾かれ、-0 の除外は維持しています）。

結果（allocs/op）: Recursive 32,582 → 162、FannkuchRedux
86,108 → 67,353、SpectralNorm -3.0%、NSieve -1.7%、
PartialSums -1.2%。浮動小数点が支配的なベンチマーク
（Mandelbrot、N-Body）はアロケーションがほぼ動かず、
CPU 時間だけの改善です。

## 第二弾 — `Array.prototype.push` の fast path（PR #18、2026-12-11 マージ）

ArrayOps のアロケーション・プロファイルから発見しました。
`generic_push` が上位の割り当て元で、push はよく使う配列メソッドの
中で唯一 fast path がないメソッドでした（pop には既にあります）。

- length が書き込み可能な実物の `*arrayObject` を直接処理します。
  長さは、文字列キーの `getStr("length")`／`setOwnStr("length", …)`
  往復ではなく、オブジェクトから直接読みます。要素の書き込みは
  従来どおり `obj.self.setOwnIdx` 経由なので、プロトタイプの
  setter、拡張可否のチェック、疎配列への変換の挙動は
  `generic_push` とまったく同じです。それ以外のレシーバは
  引き続き `generic_push` を使います。

結果（allocs/op）: ArrayOps 3,752,888 → 3,311,285（-11.8%）。
他のベンチマークはノイズの範囲で不変でした。

## 第三弾 — 数値 fast path と融合 multiply-add（Issue #5）

Mandelbrot のプロファイルで目立ったのは `toNumeric`（累積約22%）、
`_mul`（同36%）、`floatToValue`／`floatToInt`（合わせて約57%）の
3か所でした。`toNumeric` は算術演算のたびに `valueFloat` の
オペランドを `floatToValue` で正規化し直しており、すでに float で
ある値に新しいボックスを割り当てていました。

- `_add`、`_sub`、`_mul`、`_div` は、両オペランドが
  `valueInt`／`valueFloat` の場合に `toNumeric` を丸ごと省略する
  数値 fast path を取るようになりました。非数値のオペランドは
  抽出した `addValues`／`subValues`／`mulValues` ヘルパー（従来の
  汎用本体そのまま）を使うため、BigInt の混在、文字列連結、
  `valueOf` の順序は従来と完全に同じです。
- `(a*b) +/- X` と `(a*b) +/- (c*d)` は融合命令対にコンパイル
  されます。`_mulToTmp` が左オペランドを変換・乗算して積を
  アクティベーションごとのスロット（`vm.fusedTmp`）に非ボックスで
  置き、末尾オペランドは通常の位置で評価・変換されてから
  `_tmpAdd`／`_tmpSub`／`_tmpAddMul`／`_tmpSubMul` が結合します。
  評価・変換順序は汎用シーケンスと完全に同一です。末尾オペランドを
  左の変換より先に評価する初期のスタック形式は、末尾変数を書き換える
  `valueOf` を観測できなければならないため、レビューで却下され
  ました（回帰テストあり）。tmp スライスは vm コンテキストと一緒に
  保存・復元され、`pushCtx` で交換、spare スロットで再利用され、
  `suspend` では専用コピーを保存するため、関数呼び出し、再帰、
  直接 `eval`、`yield`、`await` をまたいでも正しく動きます。

結果（allocs/op）: Mandelbrot 5,708,878 → 1,461,749（-74%）、
N-Body 4,055,026 → 1,504,515（-63%）、SpectralNorm
3,446,700 → 2,656,415（-23%）、PartialSums 1,304,250 → 1,019,025
（-22%）。他のベンチマークはノイズの範囲で不変です。テストは
`jswani/tests/fused_ops_test.go`（意味論、変換順序、再入、停止）と
`jswani/fused_ops_internal_test.go`（命令の生成と write-before-read
の対応不変条件）です。

## 第四弾 — 数値式モード（Issue #21、PR #25 と PR-1）

Issue #21 に投稿した設計では、静的な float 証明ではなくタグ付き
スロットを選びました。スロットは非ボックスの float64 か通常の
Value のどちらかを持つため、型の証明も deopt も不要で、引数や
プロパティから来る値も速い経路に乗ります。

- PR-0（PR #25）は命令だけを追加しました: `_toNum`、`_nConst`、
  `_nAdd`/`_nSub`/`_nMul`/`_nDiv`、`_nNeg`/`_nPlus`、`_nCmp`、
  `_nBox`。いずれも既存の `fusedTmp` スロット上で動きます。
- PR-1 でコンパイラを接続しました: 算術演算子を2つ以上含み
  文字列リテラルを含まない式ツリーを `emitNumericTree` で
  コンパイルします。ツリーの出力中は `fusedDepth` をツリーが
  使うスロットの上に退避させるため、葉の式の中の融合パターンが
  使用中の結果を壊しません。算術を含む関係比較は `_nCmp` を
  使います。各演算子は汎用経路と完全に同じ位置でオペランドを
  変換するため、`valueOf` の順序は保たれます。融合 multiply-add
  は数値式モードが取らない形のために残ります（融合の出力テスト
  は数値式モードを無効化して単独で検証するようになりました）。
  `enableNumericExpr` でモードを止めて差分テストができます。

結果（allocs/op）: Mandelbrot 1,461,752 → 495,493（-66%）、
N-Body 1,504,539 → 1,054,445（-30%）、SpectralNorm
2,656,409 → 1,200,968（-55%）、PartialSums 1,019,026 → 775,456
（-24%）。Test262 は全件合格を維持しています。残件は `var`
ローカル自体の数値スロット化（Issue #21 計画の PR-2）で、
Mandelbrot の内側ループに残る「ストアごとのボックス化1回」が
消える見込みです。

## 試して見送った案

- **`vm.run` の割り込みチェックの間引き**（`vm.interrupted` を
  全命令ではなく約100命令に1回チェックする案）: Go コールバック
  内で発生した割り込みが次の命令で効く、という確立した意味論を
  壊しました。既存の割り込みテスト4件が失敗し、キャプチャされる
  スタック位置も変わります。不採用です。

## 未着手の候補

- プロパティ取得: `getProp`／`baseObject.getStr` の文字列マップ
  参照の繰り返し（マップのハッシュ計算が N-Body／ObjectAccess の
  プロファイルで約2割）。プロパティの追加・削除やプロトタイプの
  変更に対して正しく保てるキャッシュ設計が必要です。
- float のボックス化: 第三弾で算術内部の再ボックス化と融合
  multiply-add パターン内の中間ボックスは無くなり、第四弾
  （Issue #21）で大きな算術ツリー内の中間ボックスも無くなり
  ました。残るのは、結果を Value のローカル変数へ格納する、
  引数として渡す、プロパティへ格納するときのボックス化です。
  ローカル変数については Issue #21 計画の PR-2（数値スロット
  化）が扱い、それ以外は局所的な修正ではなく値表現の変更が
  必要になりそうです。
