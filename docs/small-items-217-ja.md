# 小物群ラウンド: Issue #205 提案6の残件（Issue #217）

[English version](small-items-217.md)

起点は main `f524e4b`（PR #207/#208/#211/#212 マージ済み）。各小物は着手前に実測し、事前基準を置き、対象が実在し支配的なものだけ実装した。実装は Claude Code Opus、検証・ミューテーションテスト・計測はレビュアーが担当。時間の数値は共有開発VMのもので、コードレイアウトノイズ（±10%級）が大きいため交互A/Bの中央値を記す。Mac（M4）での裏取りは未実施で、各PRのマージ前に再確認すること。

## (a) let/const の数値スロット化 — 実装した（PR: perf/issue-217-let-numslot）

着手前実測（命令ダンプ）: `function f(n){ var a=0.0; for(var k=1;k<=n;k++){ a+=1.0/k; } return a; }` の var 版は完全にスロット化される（`storeSlotP`、`loadNumSlot`、`numericBlock`）一方、同一の let 版は `noNumSlots=true` で、反復ごとに汎用の `loadStackLex` / `_div` / `_add` / `storeStackLexP` だった。PartialSums 本体の蓄積変数は var であり、現行 main でスロット化済みであることを確認した。残件は lexical 側だった。

事前基準: let マイクロ形状で実行命令数の明確な削減＋時間 −3%以上、既存19ベンチで退行なし。

結果: スタック上に住む lexical バインディングが、var と同じバランスルールに加えて TDZ のプログラム順序ルール（同一プログラム内に初期化がちょうど1つ、全ての他のアクセスポイントがその後ろ）を満たす場合にスロット適格になった。switch 本体と catch のスコープは除外し、const への代入は汎用経路のまま。スロット化されなかった lexical バインディングには TDZ チェック付きの新命令 `loadNumStackLex`/`storeNumStackLex` を使う。

- let マイクロ形状の実行命令数: 16,013 → 14,013（−12.5%）。汎用の `_add`/`_div` は消えた。var 版（4,011）との残りの差は、ループ変数の `loadNumStackLex` と、スタック常駐のループ変数に対して numeric block が形成されないこと。
- 時間（VM、交互計測5ラウンド×3回の中央値）: 200k反復あたり 31.63 ms → 27.86 ms（−11.9%）。
- 検証中に見つかった表現ガードの失敗（命令型に対する `.(type)` スイッチ2件の追加）は、カンマok形式の型アサーションへの書き換えで解消し、上限79を維持した。
- ミューテーションテスト: 3/3 kill（プログラム順序ルールの除去、switch 本体除外の除去、`loadNumStackLex` の TDZ チェック除去）。

## (b) %= の複合代入の数値化 — 実装した（**= は Mac 実測で撤回、下記参照）（PR: perf/issue-217-mod-compound）

着手前実測（命令ダンプ）: `a %= 7` は `loadSlotBoxed` / `loadVal` / `_mod` / `storeSlotP` で、`a += k` の数値スロット形と非対称だった。19ベンチのプログラムに `%=`/`**=` は出現しないため、判定はマイクロ形状で行う。ビット演算系の複合代入は ToInt32 が別機械系のため対象外。

事前基準: マイクロ形状で −3%以上、他で退行なし。

結果: `tryEmitNumericCompoundAssign` が REMAINDER と EXPONENT を受理して `_nMod`/`_nPow` を出すようになり、`numericBinaryVals` に `%` と `^` を追加した。汎用フォールバックは `_mod`/`_exp` から抽出した `modValues`/`expValues` を共用するため、BigInt 混在・RangeError・−0 の意味論は同一。初版は int 中心のマイクロ形状で約10%遅くなった（`_mod` が int64 の `%` を使う所で float 経路が `math.Mod` を呼んだため）。float 高速経路に整数オペランド用の整数経路を追加して `_mod` と揃えた。

- 反復あたりの実行命令数は不変（mod 形状の合計 26,013 が両側とも同じ）だが、汎用の `_mod`/`_exp` とボクシングする `loadSlotBoxed`/`storeSlotP` が `loadNumSlot`/`_nMod`/`_nPow`/`storeNumSlot` に置き換わった。
- 時間（VM、交互計測7ラウンドの中央値）: mod 形状 31.07 ms → 28.80 ms（−7.3%）、pow 形状 60.64 ms → 48.39 ms（−20.2%）。ラウンド間のばらつきは大きく、Mac での裏取りは未実施。
- ミューテーションテスト: 2/2 kill（`math.Mod` のオペランド入れ替え、`_nMod` を `_nDiv` に置換）。

## (c) stackStrCall の特殊化対象追加 — 見送り（記録のみ）

StringOps の `stackStrCall` 実行は 3,078,540 回。ベンチソースからの内訳推計は charCodeAt 約74万、slice/substring 約72万、startsWith/endsWith 約72万、trim 約48万で、約86%が特殊化済み。未特殊化の残りは toUpperCase/toLowerCase 約38万回と indexOf/includes 約5万回だが、これらの汎用 fused 本体は既に `strings.ToUpper` / `asciiString.index`（内部は `strings.Index`）の薄いラッパであり、特殊化で消せるのは switch ディスパッチと `toString()` 変換のみで、見積もりは StringOps 全体の1%未満、事前基準 −3%に届かない。実装しない。

## (d) StringRegexp の単純パターンバイパス — 実装した（PR: perf/issue-217-regexp-bypass）

着手前実測: StringRegexp は 3,468,923 allocs/op（VM、1x）。pprof では regexp2 の `FindRunesMatches` が累積CPUの約34.5%。ベンチのパターンの大半はリテラル／単純（`/ERROR/`、`/status=5\d\d/`、`/\d+/g`、`/user\d+/g`、`/[ =]+/`、`/status/`、`/ms$/`）。

事前基準: StringRegexp 全体で −3%以上、意味論（lastIndex、sticky、/g の空マッチ進行、キャプチャ、$置換）を壊さないこと。

結果: リテラル列・文字クラス・単純な数量詞だけからなるパターンは貪欲安全性（素集合性）の証明を通し、純ASCII対象に対して小さな手書きマッチャ（`regexp_simple.go`）で処理する。フックは `findSubmatchIndex`、`findAllSubmatchIndex`、`findAllMatchPairs`、`forEachMatchPair`（find-all 系は空マッチし得ないパターンのみ）。他は全て regexp2 にフォールバックする。実装中に書かれたテスト期待値（`\d+[a-z]?x`）が素集合ルールと矛盾していたため修正した。この形のパターンは regexp2 のままになる。

- StringRegexp の結果文字列はベンチヘッダの期待値とバイト一致。
- allocs（決定的な数値）: 3,468,461 → 3,276,770（−5.5%）、B/op 396.8 MB → 325.6 MB（−17.9%）。VM の時間は同居負荷でノイズが大きく引用しない。Mac での裏取りは未実施。
- ミューテーションテスト: 2/2 kill（貪欲安全性チェックの無効化、find-all フックの「空マッチ不可」制限の除去。後者は設計どおり find-all ループが停止しなくなることで検出）。

## 検証（3つのPRブランチすべて）

- `go vet ./...` クリーン。
- `go test -short ./...` 全パッケージ合格。
- `go test -race -short ./jswani/ ./jswani/tests/` 合格。
- Test262 全体（`TestTC39`）が各ブランチで合格。
- ベンチマークプログラムの期待結果は不変（StringRegexp は明示確認。PartialSums/StringOps/StringRegexp の結果文字列は着手前実測時に opcount スイートで確認）。

## Mac 裏取り（2026-12-23、kujiramac / Apple M4、交互5ラウンド中央値）

- (a) let/const マイクロ形状: 6,733,506 → 4,938,550 ns/op（**−26.5%**、allocs 不変）。基準達成。
- (b) mod 形状: 6,104,269 → 5,634,508 ns/op（**−7.7%**）。一方 pow 形状は VM の数値に反して **Mac では +13.7% 悪化**（2,500,321 → 2,842,194 ns/op）。Mac 優先の決まりにより `**=` を数値経路から撤回した（コミット `9ee4194`）。残るのは `%=` のみ。撤回後の再計測: mod 6,048,423 → 5,649,760 ns/op（**−6.6%**、基準達成）、pow 形状は両側とも汎用経路でレイアウトノイズ範囲に戻った。
- (d) StringRegexp: 451,976,750 → 373,811,833 ns/op（**−17.3%**、allocs −5.5%、B/op −17.9%）。基準達成。
- 既存19ベンチ（jswani のみ、1x 単発）でも3ブランチとも退行らしい差はなし。
