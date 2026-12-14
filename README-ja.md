# jswani - Pure GoのJSエンジン

[English version](README.md)

[asagao-browser](https://github.com/kujirahand/asagao-browser) のために開発している Go 製の JavaScript エンジンです。

このプロジェクトは [grafana/sobek](https://github.com/grafana/sobek) をベースにして、さまざまな改良を加えたものです。

特に、下記の点に注力しています。

- 積極的に最新のJS仕様を取り込むこと
- 実行速度を速くすること

## goja との速度比較

Apple M4・Go 1.27.3 で[19本のベンチマーク](benchmarks/README-ja.md)を2回実行したところ、jswani の実行速度はどちらも **goja の約2.14倍** でした。倍率は、各ベンチマークの実行時間（ms/op）をエンジンごとに合計し、goja の合計を jswani の合計で割った値です。

| 計測 | jswani 合計 | goja 合計 | 速度比 |
|---|---:|---:|---:|
| 1回目 | 6,746.70 ms | 14,469.00 ms | 2.1446倍 |
| 2回目 | 6,717.20 ms | 14,383.96 ms | 2.1414倍 |

実行環境やプログラムによって速度比は変わります。[計測の再現手順と高速化の詳細](docs/stack-fuse-ja.md)を参照してください。

## v0.0.3 の目立ったポイント

3番目のリリース [v0.0.3](https://github.com/kujirahand/jswani-go/releases/tag/v0.0.3) も性能改善に絞ったリリースで、公開 API の変更はありません。

- **命令融合の追加** — フレーム変数への単演算子の数値代入文（`k += i` など）を4命令から1命令 `numStackBin` に融合しました（#122、PR #131）。NSieve の命令数は −32.2%、実行時間は VM 計測で約 −19.5% です。さらに `setElemLocalK` と `loadStackPair` の2パターン（#133、PR #134）で、nsieve の命令数がさらに −21.4%、fannkuch-redux が −9.0% になりました
- **スタック・配列・ネイティブ呼び出し・Promise の軽量化**（#133、PR #135）— 比較と条件分岐、プロパティ書き込みを隣接する演算と融合し、密配列への要素代入では不要なスタック操作を省き、ネイティブ呼び出しに軽量フレームを使い、内部用 Promise では外部に渡さない解決・拒否関数を作らないようにしました。上記の融合と合わせて、19本ベンチマークの合計は **goja の約2.14倍** になりました（上記の比較節を参照）
- **計測作法の文書化**（PR #134）— 交互ラウンド＋順序入れ替え、比の中央値で判定する A/B 計測の手順を [docs/benchmark-method-ja.md](docs/benchmark-method-ja.md) にまとめ、小さな高速化と計測ノイズを区別できるようにしました
- **バグ修正** — `Array.fromAsync` が穴あき配列の空値を仕様どおり `undefined` に変換するようになりました。Test262 で検出した問題です（PR #135）

v0.0.2 以降の変更点の全リストは [リリースノート](https://github.com/kujirahand/jswani-go/releases/tag/v0.0.3) を参照してください。

## v0.0.1 の目立ったポイント

最初のリリース [v0.0.1](https://github.com/kujirahand/jswani-go/releases/tag/v0.0.1) を公開しました。元の sobek と比べた目立ったポイントは次のとおりです。

- **実行速度： Mandelbrot で 4.26 倍、各種ベンチマーク平均で 1.8 倍** — 数値演算の fast path、命令融合、レジスタ・オペランド命令、プロパティ読み取りの inline cache、手書き JSON スキャナなどによる高速化
- **メモリ使用量の効率化** — 値表現の刷新（interface から 16 バイトのタグ付き struct へ）と、オブジェクト／ランタイムの割り当て削減により、合計 allocs は 73.2% 削減。個別では Sorting の allocs -97.6% など
- **最新仕様への追従** — `Array.fromAsync`、async generator、`for await...of` に対応し、Test262 は **PASS 39,243 / FAIL 0（83.1%）**

なお、その過程で sobek との一部 API 互換性は失われています。`Value` は interface ではなく struct になりました。必要な書き換えは [移行ガイド](docs/value-migration-ja.md) を、変更点の全リストは [リリースノート](https://github.com/kujirahand/jswani-go/releases/tag/v0.0.1) を参照してください。

高速化は引き続き進めています。進捗は Issue [#90](https://github.com/kujirahand/jswani-go/issues/90) と [#91](https://github.com/kujirahand/jswani-go/issues/91) を参照してください。

## ライセンス

MIT License（詳細は [LICENSE](LICENSE) を参照してください）
