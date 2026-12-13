# AGENTS.md

日本語で指示があったときは、簡潔な日本語で応答してください。
Go言語のソースコードのコメントは、英語で記述してください。

## ドキュメント作成ルール

基本のドキュメント(`*.md`)は英語で記述しますが、必ず、日本語のドキュメント(`*-ja.md`)を作ります。
日本語が変更されたら英語も変更します。例えば、README-ja.md が更新されたら、README.md を更新します。
調査した内容や手順、修正したバグなどは、`docs/*.md`に記録します。そして、`docs/*-ja.md`もペアとして作成します。
そして、Markdownに英語→日本語、日本語→英語のドキュメントへのリンクを入れて。

## プロジェクトのファイル構成

このリポジトリは Pure Go の JavaScript エンジン本体（`jswani/` パッケージ）と、パーサ・AST・文字列処理などのサブパッケージ、サンプルコードで構成されています。

### `jswani/`（エンジン本体）

- **ランタイム・VM・コンパイラ**
  - `runtime.go`, `vm.go`, `value.go`: JS ランタイム、バイトコード仮想マシン（VM）、JS 値の表現
  - `compiler.go`, `compiler_expr.go`, `compiler_stmt.go`, `destruct.go`: AST からバイトコードへのコンパイラ、分割代入処理
  - `profiler.go`: 実行プロファイラ
  - `compiler_fuse.go`, `compiler_regops.go`, `compiler_regprops.go`, `compiler_numspec.go`: コンパイル後の命令融合（数値式、レジスタオペランド、レジスタを受け手とするプロパティ読み出しと組み込みオブジェクトのインラインキャッシュ、数値命令の特殊化）
  - `vm_numeric.go`, `vm_numeric_spec.go`: 数値式モードの命令と、その特殊化版（`vm_numeric_spec.go` は `gen_numspec.go` の生成コード。`go generate ./jswani` で再生成）
- **オブジェクト・Go 相互運用**
  - `object.go`, `object_args.go`, `object_dynamic.go`, `object_template.go`: JS オブジェクト基底、`arguments`、動的オブジェクト、オブジェクトテンプレート
  - `object_gomap.go`, `object_gomap_reflect.go`, `object_goslice.go`, `object_goslice_reflect.go`, `object_goarray_reflect.go`, `object_goreflect.go`: Go の型（map / slice / array / struct 等）と JS オブジェクトのブリッジ
  - `proxy.go`: `Proxy` の内部実装
- **データ型・基本機能**
  - `string.go`, `string_ascii.go`, `string_unicode.go`, `string_concat.go`, `string_imported.go`: 文字列の内部表現（ASCII / UTF-16 / 連結文字列など）
  - `array.go`, `array_sparse.go`: 配列の内部実装（密配列・疎配列）
  - `typedarrays.go`, `float16.go`: `ArrayBuffer` / `TypedArray` / `Float16` 実装
  - `map.go`: `Map` / `Set` 用の順序付きハッシュマップ
  - `func.go`: 関数オブジェクトの実装
  - `asyncgen.go`: 非同期ジェネレータオブジェクト（リクエストキューによる状態機械）と `Runtime.awaitValue`
  - `date.go`, `date_parser.go`: 日付計算・パース処理
  - `regexp.go`: 正規表現の実装
  - `base64.go`, `ipow.go`: Base64 処理・整数べき乗などの補助機能
- **ES Modules**
  - `modules.go`, `modules_sourcetext.go`, `modules_namespace.go`: ES モジュールの読み込み・リンク・評価・名前空間オブジェクト
- **ビルトインオブジェクト (`builtin_*.go`)**
  - `builtin_global.go`, `builtin_object.go`, `builtin_function.go`, `builtin_array.go`, `builtin_string.go`, `builtin_number.go`, `builtin_boolean.go`, `builtin_bigint.go`, `builtin_symbol.go`, `builtin_math.go`, `builtin_date.go`, `builtin_regexp.go`, `builtin_error.go`, `builtin_json.go`, `builtin_promise.go`, `builtin_proxy.go`, `builtin_reflect.go`, `builtin_map.go`, `builtin_set.go`, `builtin_weakmap.go`, `builtin_weakset.go`, `builtin_iterator.go`, `builtin_asyncgenerator.go`, `builtin_typedarrays.go`
- **テスト・検証スクリプト**
  - `*_test.go`: 各機能のユニットテストおよび結合テスト
  - `tc39_test.go`, `tc39_race_test.go`, `tc39_norace_test.go`: ECMAScript Test262 テストランナー
  - `testdata/`: テスト用フィクスチャ

### サブパッケージ

- `token/`: 字句解析用トークン定義（`token.go`, `token_const.go`, `tokenfmt`）
- `ast/`: 抽象構文木（AST）ノード定義（`node.go`）
- `parser/`: 字句解析器（Lexer）・構文解析器（Parser）・スコープ管理（`lexer.go`, `parser.go`, `expression.go`, `statement.go`, `scope.go`, `error.go`）
- `file/`: ソースファイルの位置情報・ソースマップ管理（`file.go`）
- `unistring/`: UTF-16 / ASCII 互換の文字列型（`string.go`）
- `internal/ftoa/`: 内部パッケージ。ECMAScript 準拠の浮動小数点数から文字列への変換（`internal/ftoa/internal/fast/` に高速変換アルゴリズムを含む）
- `cmd/jswani/`: CLI コマンド（`jswani -e "..."`、ファイル実行、標準入力実行）
- `examples/`: サンプルプログラム（`examples/hello/`, `examples/fizzbuzz/`）

### 設定・ドキュメント

- `go.mod`, `go.sum`: Go モジュール定義と依存関係
- `justfile`: ビルド・テスト・解析用の `just` レシピ定義
- `README.md`, `README-ja.md`: プロジェクト概要（英語・日本語）
- `AGENTS.md`（`CLAUDE.md` はシンボリックリンク）: エージェント向けルールとプロジェクト構成
- `LICENSE`, `CODEOWNERS`, `catalog-info.yaml`, `renovate.json`, `staticcheck.conf`: ライセンス・各種リポジトリ設定
