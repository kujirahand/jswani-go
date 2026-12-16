[English version](rope-length-overflow-177.md)

# rope の長さオーバーフロー: 負長文字列（Issue #177）

## 問題

rope（`concatString`）は長さを左右の長さの単純な `int` の和として記録し、内容を実体化しないため、連結を繰り返すと記録長だけが際限なく増える。長さ加算のどこにもオーバーフローのチェックがなく、合計が `math.MaxInt` を超えると負値にラップして壊れた文字列ができていた。PR #175 の厳格レビューで発見され、同 PR では `join` 側の防御だけを入れて rope 本体は範囲外として残置したもの。

ベース（main f482748）での実測:

```js
var cur = "ab";
var R = "ab";
for (var i = 0; i < 61; i++) { cur += cur; R += cur; }
R.length;        // 9223372036854776000（= 2^63 - 2、まだ正）
var neg = "xy" + R;
neg.length;      // -9223372036854776000（math.MinInt にラップ）
neg.length < 0;  // true
!!neg;           // false: 巨大な文字列が falsy になる
"éy" + R;        // unicode レシーバ側の経路でも同様にラップする
```

負長 rope の観測可能な不整合:

- `.length` が負になる。
- `concatString.ToBoolean()` は `length > 0` で判定するため、巨大な文字列が falsy になる。
- `concatString.Concat` 自身を通るラップはさらに悪い。ラップした負の合計が `totalLen <= concatThreshold` を満たしてしまい、flatten 経路に入ってエクサバイト級の文字列を実体化しようとする。メモリ制限なしでは38秒以上のハング、制限ありでは確保層の makeslice パニックが変換された偶発的な `RangeError: Invalid array or string length` になった。どちらも連結時点でのクリーンなエラーではない。
- 長さを信用する下流（PR #175 で防御した `join` の事前確保、ビルダーの `Grow` 等）が壊れた不変条件を引き継ぐ。

## 根本原因

記録長は rope を作る全サイトで無チェックに加算されていた:

- `jswani/string_concat.go` の `concatString.Concat`: `totalLen := s.length + other.Length()`
- `jswani/string_ascii.go` の `asciiString.Concat`（kindConcat ケース）: `length: len(s) + o.length`
- `jswani/string_unicode.go` の `unicodeString.Concat`（kindConcat ケース）: `length: s.Length() + o.length`

ascii/unicode の `Concat` に残る他の `totalLen` の和は、実体化済みの平坦文字列同士の長さであり、両方がメモリ上に実在する以上実際にはオーバーフローし得ない。ただし結果が rope になる場合は同じ長さフィールドへ入るため、統一して同じチェックの下に置いた。

## 修正

`jswani/string_concat.go` にチェック付きヘルパーを1つ追加:

```go
func concatLength(left, right int) int {
	length := left + right
	if length < 0 {
		panic(rangeError("Invalid string length"))
	}
	return length
}
```

両被演算子は非負なので、和がオーバーフローするのは結果が負になるときに限る（非負同士の1回の加算は最大で1回しかラップしない）。したがって符号テストが正確なオーバーフロー検出になる。3つの `Concat` メソッドにある11箇所の長さ加算はすべてこのヘルパーを通るようにした。

オーバーフローする連結の時点で `RangeError` を投げるのは、他の実装（V8 は `RangeError: Invalid string length` を投げる）とも、このコードベースの既存の流儀とも一致する。`toStringLen` と `unicodeStringBuilder.Grow` は既に `panic(rangeError("Invalid string length"))` しており、`safeMul` も乗算オーバーフローで同様に panic する。新たな最大長は設けていない。表現可能な上限未満の長さは従来どおり使え（テストで固定）、表現できない和だけが拒否される。

## テスト

`jswani/tests/string_rope_length_overflow_test.go` は、内容を実体化せずに int の境界直前の rope を構築し、次を固定する。長さはワードサイズ W に対して 2^(W-2) と 2^(W-1) - 2（64bit では 2^62 と 2^63 - 2、32bit では 2^30 と 2^31 - 2）で、倍増回数を `bits.UintSize` から導出することで、同じケースが両ワードサイズで境界を固定する:

- 上限直前の長さが正のまま使えること
- 3つのオーバーフローサイト（ascii レシーバ、unicode レシーバ、rope レシーバ）がいずれも `RangeError: Invalid string length` を投げること
- エラーが本物の `RangeError` インスタンスで、失敗した連結の後も被演算子が無事であること
- 通常の連結に影響がないこと

修正前は、オーバーフローの3ケースが失敗した（ascii/unicode レシーバは無言、rope レシーバは確保層の偶発的メッセージ）。ミューテーションチェック（復元はバックアップコピー）: `concatLength` の負値チェックを外すと3ケース全てが失敗し、ascii の kindConcat サイトだけ生の和に戻すと ascii のケースだけが失敗した。

## 厳格レビューからのフォローアップ

本 PR の厳格レビューで、`String.prototype.concat` は「実体化済み文字列同士の和だから対象外」という従来の前提を検証したところ、この前提が誤りであることが分かった。同じ実体化済み文字列を繰り返し渡せるため、和はメモリ量に縛られない。32bit では、16 MiB の文字列1個のエイリアスを256回渡した `"é".concat` の合計が 1 + 2^32 となり、1周ラップして 1 に戻る。unicode 経路は `make([]uint16, 2)` を確保してその範囲外を書くため、例外にならない index out of range パニックでホストがクラッシュしていた。`stringproto_concat` の2箇所の累積も `concatLength` 経由に変更し、`TestStringProtoConcatLengthOverflow32Bit` で挙動を固定した（32bit でのみ実行される。開発環境では 386 バイナリを実行できないため、そこではコンパイル確認のみ）。

VM の `concatStrings` 命令も分析した。こちらは rope を先に flatten し、合計長は `strings.Builder` / `unicodeStringBuilder` への容量ヒントとしてのみ使う（どちらも append ベースで、負の和は `toStringLen` / `Grow` が既に panic する）。ラップした和でも誤った結果にもクラッシュにもならないため、変更していない。

## 性能

チェックは加算・比較・分岐にインライン化される。決定的指標は不変で、StringConcat / StringOps / StringLarge / StringRegexp の B/op と allocs/op は修正前後で同一。交互 A/B の時間中央値は、StringConcat が低負荷時で約 +3%（このプロジェクトで繰り返し観測されている ±4% のコードレイアウトノイズ帯の内側。チェックを外してヘルパー呼び出しだけ残した変種でも同じ帯域で、StringLarge は約1%速くなった）、StringOps と StringRegexp は重なり、StringLarge はわずかに速くなった。全ベンチマークの期待結果文字列は不変。
