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

## 第3弾: RegExp `v` フラグの基本サポート

CharacterClassEscapes の12件は、クラスエスケープの意味論ではなく、エンジンが `v` フラグ自体を受け付けないためにスキップされていた。この弾では `v`（unicodeSets）の基本サポートを入れる: フラグとして解釈し（重複と `u`+`v` の併用はエラー）、マッチングは unicode のコードパスを使う（新しい `regexpPattern.unicodeMode()` がマッチの入口をカバーし、フラグ文字列から fullUnicode を決めていた2箇所も `v` を見るよう直した）。フラグの見え方も正しくした（`flags` に `v` が出る、`unicodeSets` ゲッター追加、`unicode` は false のまま、`toString` に `v` が入る）。v モードのクラス集合演算（`&&`、`--`、入れ子のクラス、`\q`、文字列のプロパティ）は未実装で、それらを使うパターンは引き続き regexp2 で失敗し、`regexp-v-flag` の機能ブラックリスト（約187件）はそのまま残す。

これで CharacterClassEscapes の12件が合格し、スキップを解除した。

- 回帰テスト: `jswani/tests/regexp_v_flag_test.go`。
- ミューテーションテスト: 変異2件（unicodeMode が unicodeSets を無視、`u`+`v` 併用を許可）はどちらも検出できた。1件目は最初検出できず、それが astral 文字のドットのテスト追加につながった。

レビュー所見（Opus の厳格レビュー）: 汎用パスの2箇所（matchAll イテレータと Symbol.replace）がフラグ文字列の `u` だけで fullUnicode を決めていたので、どちらも `v` を見るよう直し、カスタム `exec` と astral 文字列での回帰テストを付けた。もう1点、`v` のパターンは検証を丸ごと素通りしていて `[a&&b]` が従来の意味で黙ってマッチしていた。検証器を `v` でも回すようにし、未実装の集合構文（入れ子のクラス、`&&`、`--`、v がクラス内で予約する構文文字）は SyntaxError で弾くようにした。ベンチマーク確認: main と交互に回した StringRegexp と StringOps の A/B では悪化なし（allocs は完全一致、中央値は計測ノイズの範囲内）。

## 第4弾: 単独テスト3件の修正

- **RegExp 量指定子の整数上限**: regexp2 は 2147483647 を超えるカウントを「capture group number out of range」で弾くが、ECMAScript では任意のカウントが許される。`clampRegexpQuantifiers`（`jswani/regexp_clamp.go`）が、クラス外の完全な `{n}` / `{n,}` / `{n,m}` 量指定子を書き換え、各カウントを 2147483647 に切り詰める（それでもマッチ可能な反復回数を遥かに超える）。
- **Date.UTC の評価順**: `Date.UTC` は仕様どおりの順序で float64 計算するようになった（`jswani/builtin_date.go` の `makeDateUTCSpec`）。MakeTime は `h*3600000 + m*60000 + s*1000 + ms` で、各積の丸めが巨大な引数では観測できる。ローカル時刻の経路は不変。
- **括弧付き `import()` への `new`**: パーサーは裸の `new import('')` だけを弾く。`new (import(''))` は構文として通り、Promise がコンストラクタでないため実行時に TypeError になる。

ミューテーションテスト: 変異3件（クランプ無効化、DayFromYear のうるう項の除去、括弧付き import の許可の除去）はすべて検出できた。

レビュー対応: `{2147483648,2147483647}` のような大小逆転した巨大レンジはクランプせず構文エラーのままにした。極端な月の `Date.UTC` が範囲外インデックスで落ちないよう、float64 の剰余のずれは無効な日付として扱う。MakeTime の積が arm64 で FMA に融合されないよう、明示的な float64 変換を入れた。

## 第5弾: lone surrogate（RegExp の source）とモジュールの文字列名

- **eval 経由の RegExp `.source`（6件）**: `escapeInvalidUtf16` が eval ソース中の生の lone surrogate を `\uXXXX` テキストに変えていたため、リテラルの source がエスケープ表記になっていた。さらに、サロゲートの直前のバックスラッシュの扱いが両方向で間違っていた（余分なバックスラッシュが付き、文字列もパターンも壊れていた）。エスケーパーは、サロゲートをエスケープするバックスラッシュ（奇数個の連続）を取り除き、偶数個は保持するようになり、各エスケープの挿入位置を報告する（`escapeInvalidUtf16WithPositions`）。`Runtime.eval` はその位置をパーサーへ渡し（`parser.WithRawSurrogateEscapes`）、パーサーは新しい `RegExpLiteral.Source` フィールドに生の文字を復元してオブジェクトの source に使う。もともと `/\ud800/` と書かれたリテラルの source はエスケープ表記のまま。旧挙動を前提にしていたリポジトリ内テスト2件（`TestRegexpUTF16` の #11/#12、`TestEscapeInvalidUtf16`）は正しい期待値に直した。
- **モジュールの文字列名（5件）**: 文字列リテラルのモジュール export/import 名の値が整形式 Unicode でない（対でないサロゲート）場合と、`from` 句のない `export { "name" as ... }` を、arbitrary-module-namespace-names の早期エラー規則に従いパースエラーにするようにした。

ミューテーションテスト: 変異3件（バックスラッシュのパリティ反転、パーサー側のバックスラッシュ復元の無効化、モジュール名チェックの無効化）はすべて検出できた。Opus レビューは承認で、その性能面の指摘（パーサー側の復元処理）には、二分探索＋前方一回の走査に書き換えて対応した。

## 第6弾: モジュール評価の意味論（最終バッチ）

- **宙に浮いたエントリ**: `test/language/dynamic-import/for-await-resolution-and-error.js` は実ファイル（`test/language/expressions/dynamic-import/` 配下、合格済み）と一致しないパスだったため、コメントアウトされていた同名エントリとあわせて削除した。
- **early-dup-top-function**: モジュールのトップレベルの宣言の重複を、パーサーがパース時点で報告するようにした。モジュールのトップレベルの関数宣言は字句宣言なので、字句集合（import、let/const、class、関数）内部の重複と、字句集合と var 集合の衝突がパース時の SyntaxError になる。
- **namespace の star export の曖昧さ（2件）**: `ResolveExport` が、ローカルな export エントリについて、それが指す import バインディングをたどって解決するようにした。異なるモジュール経由でも同じ実バインディング（例: あるモジュールの名前空間オブジェクト）に行き着けば「曖昧」にならない。
- **pending-async-dep-from-cycle**: `innerModuleEvaluation` の DFS 祖先インデックスの更新が、対象を取り違えていた（現在のモジュールではなく、依存先の祖先を更新していた）。そのため循環のメンバーが自分自身を循環の根として切り離され、依存側が循環全体ではなく1メンバーだけを待っていた。仕様どおり、現在のモジュールの祖先インデックスを祖先の値まで下げるよう直した。
- **dynamic import の拒否の型**: 重複チェックをパース時点へ移したことで潜在バグが表面化した。パースに失敗したモジュールを dynamic import すると、SyntaxError ではなく Go の生エラーで拒否されていた。`continueDynamicImport` が、読み込み失敗の `CompilerSyntaxError` を SyntaxError 例外に変換するようにした（dynamic-import の catch 系16件がこれをカバーする）。
- **module-graphs-does-not-hang**: 同期的に実行されたモジュールに非同期評価の順序値が残り続け、後からの dynamic import が、既に終わったはずの完了を永遠に待っていた。`asyncModuleExecutionFulfilled` が同期実行したモジュールの非同期評価順序をクリアするようにした。

これで skipList に残るのは、現行 Node でも落ちる古いテスト15件（test262 issue #3407）のみとなった。

ミューテーションテスト: 変異3件（祖先インデックス更新の巻き戻し、非同期順序リセットの除去、export 解決のバインディング追跡の無効化）はすべて検出できた。
