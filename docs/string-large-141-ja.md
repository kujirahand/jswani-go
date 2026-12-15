# 文字列処理の高速化: StringLarge で quickjs インタプリタに勝つ（Issue #141）

[English version](string-large-141.md)

## 目的

Mandelbrot（Issue #139）の次に go-quickjs との差が小さい StringLarge で、go-quickjs の**インタプリタ（JITなし）**に勝つ。JIT 版への勝利は主張しない。

## 出発点（このVM、linux/amd64、Go 1.27.3、main 2c1fd18）

`just bench`（benchtime=1s）: StringLarge は jswani 1096.69 ms/op、goja 2297.89、quickjs インタプリタ 979.41 で、差は 1.12 倍。単体ベンチでは 303 MB/op・74264 allocs/op とアロケーション圧が非常に大きい。

## まずプロファイル（推測ではなく実測）

string-large.js のセクション別時間配分（setup を差し引いた概算）:

| セクション | 時間 | 割合 |
|---|---:|---:|
| (1) indexOf 走査（メソッド呼び出し 672k 回） | ≈203 ms | 18% |
| (2) includes | ≈20 ms | 2% |
| (3) split("\n") / split(" ") | ≈184 ms | 17% |
| (4) replace(/dog/g) ＋ indexOf | ≈227 ms | 21% |
| (5) match / replace（regexp） | ≈273 ms | 25% |
| (6) slice ＋ charCodeAt（呼び出し 1.12M 回） | ≈278 ms | 25% |

CPU プロファイルの要点:

- `getPropCallee` がセクション (1) で cum 27%、(6) で cum 32%。**プリミティブ文字列の名前付き読み取りは propIC（オブジェクト専用）の対象外で一切キャッシュされず**、全 179 万回のメソッド呼び出しが毎回 String ラッパーを生成し、String.prototype → Object.prototype を走査していた。
- アロケーション: `stringproto_split` cum 44%（`strings.SplitN` の中間 `[]string` が支配的で、結果はさらに `[]Value` へコピーされる）、regexp の findAll 事前収集 cum 40%（`regexpResult` ヘッダ 40B × 約 134 万マッチ/op）。
- regexp2 の走査自体は両エンジン共通のコストと判断し、手を入れていない。

## 変更内容

1. **プリミティブ文字列のインラインキャッシュ**（`propIC.scache`、`loadStrPrim`/`recordStrPrim`、compiler_regprops.go）。プリミティブ文字列の名前解決は String.prototype の own データプロパティ（深さ 0）か、そのプロトタイプの own データプロパティ（深さ 1）に帰着する。両者は templatedObject なので、tmplEntry の前例に倣い、同一性＋`propGen`（own プロパティの全変更経路 setOwnStr / defineOwnPropertyStr / deleteStr が増やす）をキーにする。キャッシュした `*valueProperty` はヒットごとに再読みするのでインプレース書き換えも見える。アクセサはキャッシュしない（ゲッターはプリミティブをレシーバとしてスローパスで実行される）。プロトタイプ差し替えは同一性チェックで検出する。"length" は既存の isLength 高速経路に任せて除外。キャッシュは `loadFast` ミス時にのみ参照するので、オブジェクトの命中パスには一切コストが乗らない。対象は getProp、getPropCallee、getPropRecv、getPropRecvCallee、getPropNum と融合済み regGetProp 系。
2. **ASCII split の直接構築**（`splitASCII`、builtin_string.go）。`String.prototype.split` の ASCII/ASCII ケースを、`strings.SplitN` と同じ意味論（空セパレータ、limit+1 まで作って切り捨てる挙動を含む）で `[]Value` へ直接構築し、中間 `[]string` とコピー 1 回分を無くした。
3. **regexp replace/match のフラットなマッチ範囲収集**（`findAllMatchPairs`、regexp.go／`stringReplacePairs`、builtin_string.go）。置換文字列に `$` を含まないグローバル replace はキャプチャグループを使わず、グローバル match もマッチ範囲だけが要る。両者とも、パターンにキャプチャグループが無い場合は `[]regexpResult` の代わりに開始/終了のフラットなペアを集める（グループ付きパターンは汎用経路へフォールバック）。legacy RegExp プロパティは最終マッチについてグループなしの合成結果から更新し、これはグループなしパターンの実結果と同一。lastIndex の扱いは不変。

新規テスト `jswani/tests/string_large_141_test.go` が 3 件すべての観測可能な挙動を固定する: キャッシュ warm-up 後のプロトタイプ変更／ゲッター／シャドーイング／削除、SplitN の隅ケース（空文字列、空セパレータ、limit）、pairs 経路（lastIndex、legacy プロパティ、sticky 連鎖、空マッチ、unicode、グループ付きフォールバック）。

## 結果（このVM、交互 A/B 計測、中央値）

StringLarge、main との比較（5 ラウンド、benchtime=3x）:

| | main | 変更後 |
|---|---:|---:|
| 中央値 | 1119 ms/op | **871 ms/op** |
| B/op | ≈303 MB | ≈253 MB |

go-quickjs インタプリタとの対決（benchmarks/compare、benchtime=3x、独立した 5 ラウンド系列を 2 本）:

| 系列 | jswani 中央値 | quickjs 中央値 | 勝ちラウンド |
|---|---:|---:|---:|
| 1 | 892.6 ms | 964.5 ms | 5/5 |
| 2 | 913.9 ms | 972.5 ms | 4/5 |

**判定: 勝利**（2 系列を通じた中央値比 0.925〜0.940 倍）。差は実在するが大きくはなく、このVMはノイズが大きい。結果文字列は 3 エンジンで期待値と一致（TestCompareProgramsRun/string-large.js）。

副次効果（全19ベンチの A/B、jswani のみ）: 文字列 IC のおかげで StringOps も大きく改善（2 ラウンド走査の中央値で 0.787 倍）、StringConcat 0.937 倍、JSON 0.926 倍。初回走査で悪化が疑われた AsyncPromise / MapSet / NBody は、5 ラウンド交互計測では再現しなかった（1.014 倍 / 0.975 倍 / 0.903 倍 = ノイズ）。Mandelbrot はインタプリタへの勝利を維持（中央値 161.6 vs 168.3 ms、10x・5 ラウンド）し、main 比でも不変（1.000 倍）。

## ミューテーションテスト

変異 4 件、すべて検出、すべてバックアップコピーで復元:

1. `loadStrPrim` の `propGen` チェックを外す → TestStrPrimIC* が失敗（String.prototype にシャドーイングするプロパティが追加された後も古い値を返した）。
2. `splitASCII` のセパレータ読み飛ばしを off-by-one → TestSplitASCIIDirect が失敗。
3. `findAllMatchPairsUTF16` のマッチ終端を +1 → TestRegexpMatchPairsPaths が失敗。
4. `stringReplacePairs` の gap と置換の書き込み順を入替 → TestRegexpMatchPairsPaths が失敗。

## 検証

- `go vet ./...` 合格。変更ファイルは gofmt 準拠（`gofmt -l` が挙げるファイルは main からの既存分）。
- `go test -short ./...` 全合格。フル `go test ./jswani`（ピン留めコミットの Test262 を含む）合格。
- race 検出: 新規テストと文字列/regexp テストの部分集合が `-race` で合格。

## コストと限界

- 文字列 IC は propIC の 3 つ目のキャッシュで、tmpl IC と同じ propGen 機構で守られる。対象は文字列プリミティブのみ（数値・真偽値プリミティブは従来どおりラッパー経路）。
- `findAllMatchPairs` はグループなしケースのために find-all の反復を複製している（UTF-16 版と Unicode 版）。グループ付きパターンは中断した走査 1 回分を余分に払ってからフォールバックする。
- StringLarge の残りコストは、両エンジン共通の作業（regexp2 の走査、split と match で仕様上必要な結果配列）が支配的。
