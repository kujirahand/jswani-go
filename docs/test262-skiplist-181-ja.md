[English version](test262-skiplist-181.md)

# Test262 skipList の削減（Issue #181）

このドキュメントは、`jswani/tc39_test.go` の `skipList`（67件）と機能ブラックリストで省略していた Test262 テストへの取り組みを記録する。

## 棚卸し（2026-12-17）

skipList の67件を、スキップを全て外して実走した結果:

- 9件は現行実装で既に合格していた。
- 58件が失敗し、原因の塊は次のとおり:
  - 古いテスト（下記）: 15件
  - JSON parse-with-source: 6件
  - RegExp の `v` フラグ（CharacterClassEscapes）: 12件
  - モジュール系（曖昧な star export、早期エラーの不足、top-level await）: 10件
  - RegExp の unicode モード制限構文: 6件
  - RegExp `source` の lone surrogate 表記: 6件
  - `new` と `import()`: 1件
  - RegExp 量指定子の整数上限: 1件
  - Date/UTC の浮動小数点評価順: 1件

古いテスト15件は、skipList のコメントで out-of-date とされている `++`/`--` と複合代入のテスト（tc39/test262#3407）で、Node 24 でも同様に失敗するため実装対象ではなく、その理由を明記してスキップを残す。

別途確認した `skipPrefixes` の有効分は31件（RegExp リテラル `u-*` 29件、for-await-of の let 改行2件）で、うち29件は既に合格している。今回の範囲に含めるかは Issue #181 で追跡する。

## 第1弾: 既に通る項目＋JSON parse-with-source

- 既に合格する9件のスキップを解除した: Date `toISOString` の3件、`optional-chaining/member-expression`、分割代入の function-arguments-length 2件、`hashbang/function-constructor`、`Object/seal/seal-asyncgeneratorfunction`、`RegExp/unicode_restricted_octal_escape`。
- JSON.parse の reviver の第3引数（ES2025 の parse-with-source）を実装した。reviver は第3引数として素のオブジェクトを受け取る。テキストからパースされたままのプリミティブ値については、その値の生の JSON テキストを保持する `source` プロパティを持つ。配列とオブジェクトでは独自プロパティを持たず、走査中に reviver が置き換えた値や追加した値には `source` が付かない。
  - 高速パススキャナ（`builtin_json_scanner.go`）が、パース結果と並行するソースツリーを構築する。ただし reviver がある場合のみ。レガシーな `encoding/json` フォールバックではツリーを作らないため、その経路の context には `source` が入らない。
  - `builtinJSON_reviveWalk` は、現在の値がパースされた値と一致しなくなった時点で、その値のソースノードを破棄する（オブジェクトは同一性、プリミティブは `SameAs` で比較）。
- これにより残りの JSON 6件のスキップも解除した: `built-ins/JSON/parse/` の reviver テスト5件と `built-ins/JSON/rawJSON/bigint-raw-json-can-be-stringified.js`。
- 回帰テスト: `jswani/tests/json_parse_source_test.go`。
- ミューテーションテスト: 変異3件（置き換え済み値のチェック除去、コンテナへの `source` 付与、スキャナノードの primitive 印の除去）はすべて新規テストで検出できた。
- レビューでの修正: reviver の抽出をパース前に移したことで、`JSON.parse("{", null)` が SyntaxError ではなく TypeError になる退行が出た。呼び出し可能でない reviver は仕様どおり無視する（呼び出し可能なオブジェクトだけを使う）よう直し、`JSON.parse("1", null)` が 1 を返すようにもなった。`TestJSONParseNonCallableReviver` でカバー。
- 検証: スキップ解除した Test262 の15件は全て合格。Date の3件は TZ=UTC、America/Los_Angeles、America/New_York、Pacific/Kiritimati、Australia/Sydney、Asia/Tokyo でも追加確認した。フルテスト（`go test ./...`、フル Test262 を含む）も合格。

## 残りの弾

棚卸しの他の塊（RegExp `v` フラグ、モジュール系、RegExp unicode 制限、lone surrogate の `source` 表記、`new`+`import()`、量指定子の上限、Date の浮動小数点）は Issue #181 で追跡する。

## 第2弾: skipPrefixes の撤廃＋RegExp unicode モード構文検証

`skipPrefixes` は個別に数えずに31件を丸ごと外していた（RegExp リテラル `u-*` 29件、for-await-of の let 改行2件）。prefix を外して実走した監査では29件が既に合格し、失敗した2件はいずれも unicode モードの構文検証のケースだった。

この弾では unicode モードのパターン検証（`jswani/regexp_unicode_validate.go` の `validateUnicodeRegexp`）を実装し、`u` フラグ時に `compileRegexp` から、regexp2 への変換前の元のパターンに対して呼ぶ。regexp2 が緩く通してしまう制限を検証する: identity escape（構文文字と `/`、クラス内では `-` のみ）、有効なエスケープ文字とそのオペランドの形（`\c`、`\x`、`\u`、`\k`、`\p`）、キャプチャグループ数で上限を付けた10進エスケープ、直前に量指定可能な要素がある完全な `{n,m}` 量指定子、対応の取れない `]`、`}`、グループ。

これで prefix で外していた31件と skipList の6件、計37件が合格するようになり、prefix の3エントリと該当する skipList エントリを削除した。

- 回帰テスト: `jswani/tests/regexp_unicode_validate_test.go`。
- ミューテーションテスト: 変異3件（後方参照の上限チェック除去、クラス内の `\B` 許可、量指定子の完全性チェック除去）はすべて検出できた。

レビュー所見（Opus の厳格レビュー）: 本物の false positive が1件あった。`\u` エスケープで書いたグループ名（`(?<\u0041>.)\k<A>`）が生のまま比較されて弾かれていたが、これは main ではコンパイルできる。名前は両側でデコードして比較するよう直した（`decodeRegexpGroupName`）。同じ関数内の既存バグも見つかった: `u` フラグの重複が、エラーが上書きされて黙って通っていた。`compileRegexp` で return するよう直し、回帰テストを付けた。残る緩さ（`\b{2}` のような assertion への量指定、`[a-\d]` のようなクラスエスケープの範囲）は現在 regexp2 側で弾かれているため、そのままにしている。
