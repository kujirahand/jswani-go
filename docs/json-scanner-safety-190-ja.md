[English version](json-scanner-safety-190.md)

# TestJSONScannerSafetyNet のバージョン非依存化（Issue #190）

## 問題

`TestJSONScannerSafetyNet` は、拒否される入力の `SyntaxError` メッセージ全文を比較していた。このメッセージは `encoding/json`（レガシーのフォールバック）が生成し、Go のバージョンで文言が異なる。Go 1.26.0 では 22 個のサブテストが確定的に失敗し、Go 1.27 では成功していた。例:

- 文字列内の生の制御文字: `... in string literal`（1.26）と `... in string`（1.27）。
- 不正なエスケープ: 同じ入力でも文言が異なる。
- `{"a":}`: `missing value after object key`（1.27）と、汎用の `invalid character '}' looking for beginning of value`（1.26）。

## 修正

拒否ケースは、期待するエラーの「カテゴリ」を宣言する。テストは実際のメッセージを、順序付きでバージョンに依存しないルール（`classifyJSONError`、最初に一致したものを採用）で分類し、一致を要求する。

カテゴリ: `catEOF`、`catInvalidChar`、`catInvalidLiteral`、`catInvalidString`、`catInvalidEscape`、`catTrailing`、`catOverflow`。

拒否ケースで引き続き検証すること: エラー名がちょうど `SyntaxError`、メッセージが空でない、カテゴリが一致する。受理ケースは jswani 自身の挙動なので、従来どおり `OK|<typeof>|<JSON.stringify>` 全体を比較する。

固定しなくなったもの: メッセージの文言そのもの。`encoding/json` のものであり、Go のリリースごとに変わるため。CI の `-skip` も削除した。

## 検証

- Go 1.26.0: `TestJSONScannerSafetyNet` が成功し、`go test -short ./...` も `-skip` なしでモジュール全体が成功。
- Go 1.27.3: `TestJSONScannerSafetyNet` が成功し、`go test -short ./...` もモジュール全体が成功。
- ミューテーションチェック（各変異は実行後に復元）: 不正なエスケープの受理、数値オーバーフローの受理、文字列内の生の制御文字の受理、末尾コンテンツの受理は、いずれも対応するケースで書き換え後のテストを失敗させたため、カテゴリ方式でも検出能力は維持されている。
