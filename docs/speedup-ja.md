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
- float のボックス化: 非整数の結果は今も `floatToValue`／
  interface 変換でアロケーションします。Mandelbrot 系のループに
  残る主なコストで、局所的な修正ではなく値表現の変更が
  必要になりそうです。
