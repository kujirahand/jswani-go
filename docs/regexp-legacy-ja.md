# RegExp レガシー静的プロパティ（Annex B）

[English version](regexp-legacy.md)

Issue: [#84](https://github.com/kujirahand/jswani-go/issues/84)

## 概要

ECMA-262 Annex B で定義される RegExp レガシー静的プロパティ
（Legacy RegExp features 提案）を実装した。従来は `RegExp.$1` などが
常に `undefined` で、Wikipedia の WikiMiniAtlas のように
`exec` の戻り値ではなく `RegExp.$1`〜`$9` 経由で結果を読む古い
スクリプトが例外で落ちていた。

## プロパティ

いずれも RegExp コンストラクタ上のアクセサで、`Enumerable=false`、
`Configurable=true`。別名同士は同じ getter 関数オブジェクトを共有し、
初期値はすべて空文字列。

| プロパティ | 別名 | 意味 |
| --- | --- | --- |
| `$1`〜`$9` | — | キャプチャグループ1〜9。参加しなかった／存在しないグループは `""` |
| `input` | `$_` | 直近の成功したマッチの対象文字列 |
| `lastMatch` | `$&` | マッチ全体 |
| `lastParen` | `$+` | 参加したキャプチャのうち最後のもの。無ければ `""` |
| `leftContext` | `` $` `` | マッチ開始より前の部分 |
| `rightContext` | `$'` | マッチ終了より後の部分 |

setter を持つのは `input`/`$_` のみで、代入すると input スロットが
設定される。他はすべて setter なしの読み取り専用アクセサ。

`GetLegacyRegExpStaticProperty` / `SetLegacyRegExpStaticProperty` に
従い、getter と setter はレシーバがそのレルムの `RegExp` コンストラクタ
自身でない場合に `TypeError` を投げる。

既知の制限: `[[LegacyFeaturesEnabled]]` の無効化（RegExp サブクラスの
作成でレルムのレガシー機能が恒常的に無効になる挙動）は未実装で、
Issue #84 の範囲外とした。また `split` の高速経路は今回の判断として
走査全体の最後のマッチを記録するため、`limit` で打ち切られる場合は
逐次 `exec` と最終値が異なることがある。

## 更新ルール

- 状態はレルム単位で `Runtime` に保持する
  （`jswani/runtime.go` の `regexpLegacyState`）。
- 更新するのは**成功したマッチのみ**。失敗したマッチでは従来値を保持する。
- 値の計算は `jswani/regexp.go` の
  `Runtime.updateRegExpLegacyProps(target, result)` が一括して行う。

フック箇所:

1. `regexpObject.execRegexp` — 中核経路。`RegExp.prototype.exec` /
   `test` / `[Symbol.search]`、非 global の `[Symbol.match]` がここを
   通り、汎用経路（`regExpExec` 経由の `Symbol.match`/`search`/
   `split`/`replace` と `matchAll` イテレータ）も標準 RegExp では
   ここに落ちる。global な `exec` の繰り返しでは成功ごとに更新され、
   最終値は最後のマッチになる（ブラウザ互換）。
2. `pattern.findAllSubmatchIndex` を直接使う高速経路は、結果リストの
   最後のマッチで1回更新する（結果ゼロなら更新しない）:
   - global な `regexpproto_stdMatcher`
   - `regexpproto_stdSplitter`
   - `regexpproto_stdReplacer`
3. カスタム `exec` オブジェクト（汎用経路）では更新しない。仕様上、
   更新するのは `RegExpBuiltinExec` のみであるため、これで正しい。
4. `String.prototype.replace` のプレーン文字列検索は正規表現マッチ
   ではないため更新しない。

## テスト

`jswani/regexp_legacy_test.go` で以下を検証する:

- 初期値（すべて空文字列）とプロパティディスクリプタ
- Issue #84 の最小再現2件
- `exec` / `test`（成功で更新・失敗で不変）
- `String.prototype.match`（global・非global）/ `matchAll` /
  `replace` / `search` / `split` の各経路
- `lastParen` が非参加グループを飛ばすこと
- `input` の setter と `` $` `` / `$'` / `$&` のブラケット記法の別名
- WikiMiniAtlas 相当コード（`RegExp.$1`〜`$9` だけで座標を組み立てる）
- プレーン文字列の `replace` で更新されないこと

ミューテーションテスト: leftContext/rightContext の取り違えと、
`$2` を更新しない変異のいずれも、新テストで検出できた。

## 検証結果

- 新テストは実装前に FAIL、実装後に PASS
  （`jswani/regexp_legacy_test.go` の11件）。
- `go test -short ./...` はリポジトリ全体で合格。
- Test262（ピン留めコミット `3af36bec45bd4f72d4b57366653578e1e4dafef7`、
  `go test -v -run TestTC39 ./jswani` で実行）: 39,244 PASS / 0 FAIL
  （main の従来値 39,243 PASS / 0 FAIL を下回らない）。なおハーネスは
  `legacy-regexp` フィーチャーをブラックリストに入れているため
  Test262 の `legacy-accessors` テストはこの実行には含まれず、
  相当するディスクリプタ／レシーバ確認は上記の単体テストで担保する。
- 別モデルレビュー（Copilot CLI、読み取り専用）を実施し、正しい指摘
  （レシーバの `TypeError` チェック）を反映した。残りは上記の既知の
  制限として記録したか、該当しないものだった（split の `limit == 0` は
  フックより前に return する）。
