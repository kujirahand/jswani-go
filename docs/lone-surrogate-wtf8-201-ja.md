[English version](lone-surrogate-wtf8-201.md)

# Go 境界での lone surrogate: WTF-8 による往復保存（Issue #201）

## 問題

ECMAScript の文字列は UTF-16 コードユニットの列であり、lone surrogate
（対になっていないサロゲート、例: `"\uD800"`）を含みうる。エンジン内部
ではこれは以前から正しく扱えていた。内部表現が UTF-16 ベースであり、
length、charCodeAt、連結、ケース変換、プロパティキー、JSON.stringify
などエンジン内の操作はすべて lone surrogate を保持していた。

情報が失われていたのは Go との境界で、具体的には次の3箇所である。

1. **書き出し（JS → Go）**。`unicodeString.String()` が `utf16.Decode`
   を使っており、lone surrogate が U+FFFD に置換されていた。そのため
   `Value.String()` と `Value.Export()` で失われていた。
2. **取り込み（Go → JS）**。`unistring.Scan` は Go 文字列をルーン単位で
   デコードしており、(1) が生み出すはずだった WTF-8 バイト列や、その他の
   不正バイトはすべて U+FFFD になり、往復保存が不可能だった。
3. **JSON.parse**。手書きスキャナが、lone surrogate を指す `\uXXXX`
   エスケープを U+FFFD に変換していた。

下流での実測影響: asagao-browser の WPT dom/nodes で10件
（CharacterData-surrogates 8件、querySelector-escapes 2件）がこの1点で
落ちていた（asagao-browser Issue #866）。

## 設計: 境界での対称な WTF-8

[WTF-8](https://wtf-8.spec.whatwg.org/) は lone surrogate
U+D800..U+DFFF を3バイト `ED A0..BF 80..BF` で符号化する。これは
コードポイントを UTF-8 の形に符号化したもので、RFC 3629 が実在の
スカラー値に対して禁じているため、正しい UTF-8 出力と衝突することは
決してない。

- 書き出し: `unistring.DecodeWTF8` が UTF-16 ユニット列を Go 文字列に
  変換する。正しいサロゲートペアとその他のコードポイントは通常の
  UTF-8 で、lone surrogate だけが WTF-8 になる。`unicodeString.String()`
  と `unistring.String.String()` の両方がこれを通る。
- 取り込み: `unistring.Scan` が WTF-8 シーケンスを認識し、元のコード
  ユニットに復元する。未スキャンの `importedString` 用リーダ
  （`stringUtf16Reader`）も、スキャン前のイテレーションのために同じ
  扱いをする。
- JSON.parse: スキャナは lone surrogate を U+FFFD に置換する代わりに
  WTF-8 符号化をバッファへ追加する。そのバッファは `unistring.Scan`
  経由で `String` になるため、ユニットが復元される。JSON.stringify は
  以前から lone surrogate を `\ud800` とエスケープしていたので、
  parse/stringify の往復が成立するようになった。

保証されるのは **JS → Go → JS の往復が無損失** であること。逆方向は
正規化されうる。すなわち、正しいペアを CESU-8/WTF-8 形式（3バイト
シーケンス2つ）で保持した Go 文字列は、ペアとして取り込まれ、通常の
UTF-8 として書き戻される。

### 速度への配慮

通常の文字列にコストを負わせない。

- `Scan` は、文字列に `0xED` バイトを含む場合にのみ WTF-8 対応経路を
  通る（`strings.IndexByte`、memchr）。それ以外の文字列は従来の実装を
  そのまま使う。`0xED` は U+D000..U+D7FF（ハングルなど）の先行バイト
  でもあるが、対応経路はそれらを通常の UTF-8 としてデコードし、
  `ED A0..BF 80..BF` の形だけを WTF-8 として扱う。
- `DecodeWTF8` はまず lone surrogate の有無を走査し、無ければ従来
  どおり `utf16.Decode` に委譲する。
- 変更前後のスポットベンチマーク（ns/op）: BenchmarkToUTF8String
  4.44 → 4.56、BenchmarkJSONStringify 5324 → 5353、
  BenchmarkToString1/2 は誤差範囲で不変。

## 意図的な相違と限界

- lone surrogate を含む文字列の `Value.String()` / `Export()` は
  WTF-8 バイト列を返すようになる。これは有効な UTF-8 ではない。
  テキストとして表示・保存するコードには生バイトが見えるが、
  エンジンへ渡し戻すコード（この修正が対象とする、組み込み側が
  保存するパターン）には元の文字列が正確に戻る。
- legacy な JSON フォールバック（encoding/json）は lone surrogate を
  U+FFFD に置換したままである。これはスキャナが拒否した文書でのみ
  走る経路で、lone surrogate を含む正しい文書は拒否されない。
  そのため `TestJSONScannerDifferential` は、サロゲートエスケープを
  含む文書については受理の一致だけを求め、`TestJSONScannerSafetyNet`
  は新しい値を固定している。
- JS のソーステキストは引き続き有効な UTF-8 を前提とする。ソース中の
  `"\uD800"` のようなエスケープは以前からパーサが直接処理している。

## 下流への注記（asagao-browser）

このエンジン修正だけでは10件の WPT サブテストはまだ通らない。
asagao 側の CharacterData 実装が `internal/scripting/dom_jswani.go`
で `string(utf16.Decode(...))` を使ってテキストを切り取っており、
lone ユニットが asagao 側で置換されるためである。今回公開した部品
（`unistring.DecodeWTF8`、`unistring.AppendWTF8`、
`unistring.WTF8SurrogateAt`、WTF-8 対応の `unistring.Scan`）が、
asagao 側を無損失にするために必要なもの一式である。

## テスト

- `jswani/tests/lone_surrogate_test.go`: エンジン内での保持、WTF-8
  書き出し、Go 往復（短い/長い imported 文字列、イテレーション）、
  lone surrogate とキーの JSON.parse、`StringFromUTF16` の往復、
  ハングルと不正バイトの非回帰。
- `unistring/string_test.go`: `TestWTF8RoundTrip`。
- `go test ./...` 全合格。Test262 の built-ins/String（1249件）、
  built-ins/JSON（167件）、StringIteratorPrototype、
  language/literals/string の各サブセットは pristine な main と同一
  結果で合格。
- ミューテーションテスト: WTF-8 先行バイトの変更（0xED → 0xEE）と
  第2バイト範囲の縮小（0xA0 → 0xB0）はいずれも新規テストで検出
  された。どちらもバックアップコピーから復元し、再合格を確認した。
