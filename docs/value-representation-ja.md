# 値表現の変更（Issue #37）

[English version](value-representation.md)

`Value` の表現を interface からタグ付き固定長表現へ移し、ボックス化に
よるアロケーションと間接参照を無くすための設計記録です（Issue #37）。
状態: **実施済み** — 反転は段階6で完了し（§10）、段階7の後片付け
（§11）で移行は完了しました。ライブラリの利用者は、本書ではなく
[移行ガイド](value-migration-ja.md) を参照してください。

- 対象: jswani-go main `4dd2955`（Go 1.26.0）
- 硬い制約: **Go の GC から見えない形でポインタを持たない**
- 受け入れ条件: 全テスト合格、Test262 PASS 39,243 / FAIL 0 を維持、
  `just bench` 全16本で悪化なし

## 1. 目的と現状の調査結果

### 1.1 `Value` と `String`

- `Value` は interface（`jswani/value.go:83`）で、16B（型語 + データ語）。
  メソッドは14個（`ToInteger, toString, string, ToString, String, ToFloat,
  ToNumber, ToBoolean, ToObject, SameAs, Equals, StrictEquals, Export,
  ExportType`）。このほか非公開の `baseObject(*Runtime)` と
  `hash(*maphash.Hash)` がある。実装型は13種。
- `String` も interface（`jswani/string.go:57`）で、**`Value` を埋め込んで
  いる**（`type String interface { Value; CharAt(int) uint16; ... }`）。
  `String` → `Value` の変換は暗黙で、コストもかからない。
- 実装型と、interface へ格納するときのコスト:

| 実装型 | Go 上の形 | interface 格納時のアロケーション |
|---|---|---|
| `valueInt` | `int64` | `convT64`: 確保 8B。ただし値が 0..255 なら `staticuint64s`、-256..1023 は `intCache`、定数は静的データになり確保なし |
| `valueFloat` | `float64` | `convT64`: 確保 8B（実質毎回確保）。`_NaN` / `±Inf` / `-0` は `floatToValue` が共有の箱を返す |
| `valueBool` | `bool` | 確保なし |
| `valueNull`, `valueUndefined` | サイズ0の struct | 確保なし（`zerobase`） |
| `asciiString` | `string`（2語） | `convTstring`: 確保 16B（空文字列のときだけ確保なし） |
| `unicodeString` | `[]uint16`（3語。先頭は BOM） | `convTslice`: 確保 24B |
| `*Object`, `*Symbol`, `*valueBigInt`, `*concatString`, `*importedString`, `*valueProperty` | ポインタ | 確保なし（データ語にポインタをそのまま格納） |
| `valueUnresolved`, `memberUnresolved` | 32B の struct | 確保 32B（`vm.go:3443` などのコールドパスだけ） |

  つまりボックス化が起きるのは、キャッシュ範囲外の `valueInt`、
  `valueFloat`、`asciiString`、`unicodeString`。
- `intToValue`（`vm.go:495`）は、絶対値が `maxInt = 1<<53` 以下の整数だけを
  `valueInt` にし、超える値は `valueFloat` にする。ただし `valueInt(x)` の
  直接構築（例: `builtin_array.go:107,135`）は範囲チェックを通らないので、
  「`valueInt` は ±2^53 以内」は**慣習であって型の不変条件ではない**。
  新しい表現でも int64 の全域を保持する必要がある。
- `floatToValue`（`vm.go:521`）は値を正規化する。整数として表せる float
  （-0 は除く）は `valueInt` に、NaN は共有の `_NaN` になる。

### 1.2 値が interface として保持される場所

| 場所 | 型 | 参照 |
|---|---|---|
| VM スタック | `valueStack []Value` | `vm.go:28`, `vm.go:1031-1044`, `vm.go:554` |
| スコープの変数 | `stash.values []Value` | `vm.go:30` |
| 定数 | `loadVal{v Value}` | `vm.go:1175`, `compiler.go:70` |
| オブジェクトのプロパティ | `baseObject.slots []Value` / `values map[unistring.String]Value`。既定以外の属性を持つプロパティは `*valueProperty` | `object.go:243-246` |
| 密配列 | `arrayObject.values []Value`。**`nil` が穴（hole）** | `array.go:70`, `array.go:107-110` |
| 疎配列 | `sparseArrayItem{idx, value Value}` | `array_sparse.go:14` |
| Map/Set | `mapEntry{key, value Value}` | `map.go:7` |
| 関数呼び出し | `FunctionCall{This Value; Arguments []Value}`（公開型） | `object.go:279` |
| 数値スロット／融合命令の一時値 | `fusedTmpVal{f float64; v Value; isFloat bool}`（32B）。すでにタグ付き struct の先例 | `vm.go:47` |

### 1.3 既存の緩和策と残っている問題

- `intCache`（-256..1023）、#21 の数値スロット（ローカル変数と融合命令の
  中間値は非ボックス）、#52 の命令融合。
- `docs/speedup.md` の「Candidates not yet done」にある通り、残っている
  ボックス化は値型のローカル変数への格納、引数への受け渡し、プロパティへの
  格納で、「値表現を変えないと消せない」と結論済み。N-Body（854k allocs）や
  StringConcat がこの影響を受けている。

### 1.4 nil と `==` の使われ方（移行で最も注意する点）

- `nil` の `Value` は番兵として使われている。プロパティが存在しない
  （`getStr` が nil を返す。公開 API の `Object.Get` も同じ）、配列の穴
  （`arrayObject.values[i] == nil`）、`valueProperty.value == nil`、変数が
  見つからない（`vm.go:4425` の `if val == nil`）。
- 番兵との `==` 比較は非テストコードに約150箇所ある（`== _undefined`、
  `== _null`、`== _negativeZero`、`== valueTrue` など。`builtin_regexp.go` 22、
  `builtin_typedarrays.go` 21、`builtin_array.go` 20、`vm.go` 14 など）。
- interface の `==` は動的型が同じならその型の `==` で比べる。そのため:
  - `asciiString` 同士は**内容で**比較される
  - `valueFloat` 同士は IEEE の `==`（`NaN != NaN`、`+0.0 == -0.0`）
  - 型が同じ `unicodeString`（スライス）同士を比べると**実行時 panic**
    （現行コードは偶然そうならずに済んでいる）
- 新しい表現で struct の `==` を使えるままにすると、文字列が内容比較で
  なくなる、NaN の扱いが変わる、など意味が静かに変わる。そのため `==` は
  **コンパイル時に禁止する**（§7）。
- `*Object` の nil が `Value` に入っている場合（型付き nil）は、interface
  としては非 nil になる。`(*Object).StrictEquals` は `o != nil && other != nil`
  でこれを考慮している（`value.go:760`）。

### 1.5 規模

- 非テストの Go ファイル: 60
- `Value` への言及 2,567、型スイッチ 174、具体型への型アサーション 309
- 具体型から `Value` への暗黙変換（`return obj`、`vm.push(asciiString(...))`
  など）は grep では数えられない。段階0の「影武者コンパイル」（§5）で正確な
  件数を出す。おおよそ千件台と見込んでいるが、未計測。

## 2. 純粋 NaN-boxing を採らない理由

純粋 NaN-boxing とは、`type Value uint64` の1語に float64 を格納し、NaN
空間の未使用ビットにタグとポインタ（48ビットのアドレス）を埋め込む方式。
V8 や SpiderMonkey、LuaJIT で使われているが、Go ではメモリ安全性を壊す。

1. **GC は型情報が「ポインタ」と言った語しか走査しない。** Go の GC は
   正確（precise）GC で、ポインタ型の語（`*T`、`unsafe.Pointer`、interface
   の2語、スライス・文字列・map などのデータポインタ）だけをたどる。
   `uint64`、`float64`、`uintptr` はスカラー扱いで見ない。参照が `uint64`
   のビットにしか残っていないオブジェクトは到達不能とみなされて回収され、
   復元したポインタは解放済みメモリや別の型として再利用されたメモリを指す。
2. **`uintptr` → `unsafe.Pointer` の変換は規則上ほぼ不正。** `uintptr` を
   変数やフィールドに保存して後で戻すことは明示的に不正（`go vet` も警告
   する）。
3. **書き込みバリアが働かない。** `uint64` への書き込みにはバリアが入らない
   ため、マーク中に参照が付け替えられるとマーカーから見落とされるおそれが
   ある。
4. **スタックの移動とエスケープ解析。** スタックが伸びるときに調整される
   のはポインタ型のスロットだけ。エスケープ解析は `uintptr` 経由の漏出を
   検知しないので、スタックの移動後に古いアドレスが残りうる。
5. **逆向き（数値ビットをポインタ型の語に入れる）も不可。** `unsafe.Pointer`
   フィールドに float のビットを入れると、GC はそれをポインタとして読む。
   ヒープアリーナ内の未割り当て領域を指せば `found bad pointer in Go heap`
   で fatal 終了し（`invalidptr=1` が既定）、そうでなければ無関係な
   オブジェクトを生かし続ける。したがって**ポインタと数値は別の語に分ける
   しかなく、GC 安全な表現の下限は2語（16B）**。
6. **ハンドル表で代替すると自前の GC が必要になる。** ランタイムごとの
   `[]any` の添字を入れる変種は GC 安全だが、エントリをいつ解放してよいか
   を知るには自前のトレーシング GC が必要になり、目的に反する。
7. **移植性の問題。** 48ビット仮想アドレスという前提は、x86-64 の5段
   ページング（57ビット）や arm64 の構成によっては崩れる。Go は将来 GC を
   移動型にする余地も残している（既存の `(*Object).hash` は
   `uintptr(unsafe.Pointer(o))` を使っていて、すでに非移動 GC を前提にして
   いる。`value.go:810`）。

結論: 純粋 NaN-boxing は制約違反なので不採用。「数値は数値の語に、ポインタは
ポインタ型の語に置く」2語構成であれば制約を満たせる。

## 3. 候補の比較

基準は現行 interface の 16B（型語 + データ語。GC からは両方ともポインタに
見える）。

- **案1: 純粋 NaN-boxing（8B）** — 不採用（§2）。
- **案2: GC から見えるタグ付き struct 値**（レイアウト 2-A〜2-E）
  - 2-A: 型付きフィールドを列挙する（104B）。コピーとメモリが現行の6.5倍で
    論外。
  - 2-B: タグ + 数値 + `any`（32B）。unsafe なし。int/float/bool の確保は
    消えるが、文字列は `ref` に入れる時点で `convTstring` / `convTslice` が
    走り確保が残る。サイズが2倍で、NSieve、Sorting、ArrayOps、BinaryTrees
    が悪化するリスクが高い。
  - 2-C: センチネル付き `any` + 数値語（24B）。unsafe なし。数値系は
    `ref` に種別センチネル（`*kindMarker` 型のグローバル。確保なし）を入れ、
    ペイロードは `bits` にインラインで持つ。ヒープ系は `*Object` などを
    そのまま格納。文字列のボックス化は現状と同じ（悪化はしない）。サイズは
    1.5倍。
  - 2-D: `unsafe.Pointer` + 数値語 + タグ（24B）。すべてのプリミティブで
    ボックス化が消え、種別判定はバイト1つ。サイズは1.5倍。
  - 2-E: `unsafe.Pointer` + 数値語（16B）。**推奨**（§4）。
- **案3: 現行 interface のまま部分改善に留める**
  1. #21 の数値スロットを広げる（`let/const` スロット、`%=` などの複合代入、
     3番地形式）
  2. 要素の種類で分けた配列（数値だけの配列は `[]float64`）。格納の確保は
     消えるが、読み出しのたびに箱としての `Value` が必要になり確保が起きる
  3. ボックスのスラブ確保。確保回数は1/Nになるが、値1つがチャンク全体を
     保持する。`==` がポインタ比較に変わり、`== _negativeZero` などの意味が
     壊れる
  4. ホットパスの型スイッチの並び替え。確保は減らない

  引数・戻り値・プロパティへの格納・汎用スタック上の float/int/文字列の
  ボックス化は構造上消せない（`docs/speedup.md` の結論と同じ）。効果は特定の
  ベンチマークに偏り、上限は低い。案2 と排他ではないが、案2 を実施すると
  1〜3 の多くは不要になる。

### 3.1 レイアウト比較

| 案 | サイズ | unsafe | int/float の確保 | 文字列の確保 | 種別判定 | コピー/メモリ（現行比） |
|---|---:|---|---|---|---|---|
| 現行 interface | 16B | – | あり（キャッシュ範囲外） | あり（16B / 24B） | itab 比較 + データの間接参照 | 1.0× |
| 2-A 型付きフィールド | 104B | なし | なし | なし | tag | 6.5× |
| 2-B tag+bits+any | 32B | なし | なし | **あり** | tag | 2.0× |
| 2-C センチネル any+bits | 24B | なし | なし | あり（現状維持） | 2語比較 / ヒープ系は型アサーション | 1.5× |
| 2-D ptr+bits+tag | 24B | あり（局所化） | なし | なし | tag | 1.5× |
| **2-E ptr+bits** | **16B** | あり（局所化） | **なし** | **なし** | 範囲比較 + バイト1つ | **1.0×** |

### 3.2 案ごとの効果・リスク・工数

| | 期待できる効果 | リスク | 工数の見込み |
|---|---|---|---|
| 案1 NaN-boxing | 最大（8B） | メモリ安全性の破壊（制約違反） | – |
| 案2-B (32B) | 数値の確保が消える | サイズ2倍で、配列・オブジェクト系が悪化しやすい。文字列の確保は残る | 大（2-E と同等） |
| 案2-C (24B) | 数値の確保が消える。unsafe なし | サイズ1.5倍。文字列の確保は残る | 大（2-E と同等） |
| **案2-E (16B)** | 数値と文字列の確保が消える。サイズは変わらない。GC 走査とバリアが半分 | unsafe を局所化する規律が必要。公開 API の非互換 | 大: 11〜15 PR（§5 の合計） |
| 案3 | 数値スロットの対象範囲だけ減る | 低い | 小〜中: 1項目 1〜2 PR |

- 2-E では `convT64`（int/float）、`convTstring`、`convTslice` がすべて消える。
  BinaryTrees の確保の大半は `*Object` 本体なので変わらない。Mandelbrot は
  すでに 2,634 allocs まで減っているので伸びしろは小さい。N-Body、
  SpectralNorm、PartialSums、StringConcat、StringOps、JSON、Sorting、
  ArrayOps は確保が減ると見込む（数値は段階6で実測する）。
- 型スイッチ 174箇所と具体型アサーション 309箇所は、`kind()` による整数の
  スイッチと、インラインのアクセサに置き換わる。

## 4. 推奨案: 2-E

`unsafe.Pointer` + `uint64` の16B 2語構成。

```go
// value_repr.go（unsafe はこのファイルに閉じ込める）
type Value struct {
    _    [0]func()      // サイズ0。struct を比較不能にして == をコンパイルエラーにする
    p    unsafe.Pointer // nil / 種別センチネルのアドレス / 本物の Go ポインタ（GC はこの語を走査する）
    bits uint64         // 数値ペイロード、または (len<<8 | tag)
} // = 16B（現行 interface と同じ）

var kindAnchor [8]byte // 数値系の種別センチネル。p = &kindAnchor[k]

const (
    kEmpty valueKind = iota // p=nil, bits=0。現行の nil Value に相当。ゼロ値
    kUndefined              // p=&kindAnchor[1]
    kNull                   // p=&kindAnchor[2]
    kBool                   // p=&kindAnchor[3], bits=0/1
    kInt                    // p=&kindAnchor[4], bits=uint64(int64)  … int64 全域を保持
    kFloat                  // p=&kindAnchor[5], bits=Float64bits(f) … -0、NaN をビット単位で保持
    _; _
    kObject                 // p=*Object,         bits=kObject
    kSymbol                 // p=*Symbol,         bits=kSymbol
    kBigInt                 // p=*big.Int,        bits=kBigInt
    kASCII                  // p=StringData(s)（len==0 なら nil）, bits=len<<8|kASCII
    kUnicode                // p=SliceData(u),    bits=len<<8|kUnicode（BOM を含む長さ）
    kConcat                 // p=*concatString,   bits=kConcat
    kImported               // p=*importedString, bits=kImported
    kProperty               // p=*valueProperty,  bits=kProperty（内部専用）
    kUnresolved             // p=*valueUnresolved, bits=kUnresolved（内部専用。member 版はフラグで区別）
)

func (v Value) kind() valueKind {
    // ポインタ→uintptr の変換は比較に使うだけ（逆変換はしない）なので合法
    if d := uintptr(v.p) - uintptr(unsafe.Pointer(&kindAnchor)); d < uintptr(len(kindAnchor)) {
        return valueKind(d)
    }
    return valueKind(v.bits & 0xff) // p==nil && bits==0 → kEmpty
}

func (v Value) isFloat() bool { return v.p == unsafe.Pointer(&kindAnchor[kFloat]) } // 1回の比較
func (v Value) asFloat() float64 { return math.Float64frombits(v.bits) }
func (v Value) asASCII() asciiString { return asciiString(unsafe.String((*byte)(v.p), int(v.bits>>8))) }
func (v Value) asObject() *Object { return (*Object)(v.p) } // kind 確認後にだけ呼ぶ（このファイル内）
```

### 4.1 GC 安全性

ポインタは常に `unsafe.Pointer` 型の語にあり（GC が走査する）、数値は常に
`uint64` の語にある（GC は見ない）。Go の GC は、ポインタの静的型ではなく
指す先のスパンのメタデータからオブジェクトの先頭と型ビットマップを求める。
そのため `unsafe.Pointer` が `*Object` を指していても文字列データの内部を
指していても正しくマークされ、グローバルのセンチネルを指す場合も合法。
**§2 のどの問題にも当たらない。**

### 4.2 推奨理由

1. 制約を満たす。ポインタは常に GC が走査する語にあり、数値はスカラーの語に
   ある（§2 の5で示した下限の2語と同じ構成）。
2. 現行と同じ16B なので、スタック・配列・slots・Map のメモリとコピー量は
   悪化しない。「16本すべて悪化なし」という条件にとって、サイズが増える案
   （2-B/2-C/2-D）はそれ自体がリスクになる。
3. 残っている主要なボックス化（数値と文字列）をまとめて消せるのはこの案
   だけ。
4. interface は2語ともポインタ語だが、2-E ではポインタ語が1語だけなので、
   `[]Value` の GC 走査量と書き込みバリアのコストが減る。

タグ判定が速くなる根拠:

- 現行の `v.(valueFloat)` は、itab ポインタの比較のあと、データ語の指す
  ヒープの箱から8B を読む（依存ロードが1段増える）。2-E では `p` を定数と
  比べるだけで、ペイロードの `bits` はレジスタにある。
- interface のケースを含む型スイッチは `runtime.interfaceSwitch` と呼び出し
  箇所ごとのキャッシュで解決され、具体型の比較より重い。2-E では `kind()`
  1回のあと整数の `switch`（ジャンプテーブル化できる）になる。
- interface のメソッド呼び出しは itab 経由でインライン化できない。2-E では
  小さいメソッドがインライン化の対象になる。
- ボックス化の確保（`mallocgc` で 1 回 10〜20ns 程度。加えて GC の負荷）が
  消える。これが最大の効果。

### 4.3 リスクと対策

`unicodeString` は cap を捨てて `unsafe.Slice(p, len)` で復元する。cap == len
になるので、復元したスライスに `append` しても元の配列には書き込まれない。

最大のリスクは**型の取り違え**。種別を確認せずに `(*Object)(v.p)` で別の型
として読み書きすると、GC から見えないポインタの書き込みが起こりうる（実体の
型ビットマップでスカラーとされている語にポインタを書くなど）。クラッシュ
より悪い。対策:

1. `unsafe` を使うのは `value_repr.go` の構築子とアクセサ（20個程度）だけに
   する。他のファイルの `unsafe.Pointer` 使用を検査テストで禁止する
2. 構築子以外で `p` に代入しない。`p` の算術をしない。`bits` からポインタを
   作らない。長さ0のときは `p=nil` にする
3. ビルドタグ `jswani_reprcheck` 付きのときは、アクセサが種別を検証して
   panic する
4. 既存の `go test -race`（`tc39_race_test.go` を含む）は `-d=checkptr` を
   自動で有効にするので、`unsafe.String` / `unsafe.Slice` の境界違反を
   検出できる

### 4.4 代替案: 2-C

unsafe を認めない場合は 2-C（24B）。§5 の段階1〜5はレイアウトに依存しない
（抽象 API 経由に書き換えるだけ）ので、段階6の反転 PR の中で `value_repr.go`
を差し替えて 2-E と 2-C を同じベンチマークで比べてから決めることもできる。

## 5. 段階分割

方針は「抽象化してから差し替える」。表現が interface のままのうちに、全
呼び出し箇所を小さな抽象 API（種別の判定・構築子・アクセサ・同一性の判定）
経由に書き換える。各 PR は振る舞いを変えないリファクタリングなので、単独で
全テストと Test262 が緑のままマージできる。最後に表現そのものを差し替える
PR を1本入れる。

| 段階 | 内容 | PR 数 |
|---|---|---|
| 0 | 安全網（テストと計測）。-0 / NaN / 2^53±1 / 2^63 付近の整数、`Object.is`、`===`、`SameValueZero`、`Export()` の Go 型、配列の穴とプロパティ不在、未解決参照、文字列の同一性、`Program` 共有の race テスト、allocs/op の基準線を追加。マージしないブランチで `type Value struct{...}` に変えてビルドする「影武者コンパイル」を行い、コンパイルエラーをファイル別に集計して段階2〜4の作業リストにする。本体は変更しない | 1 |
| 1 | 抽象 API の導入（新規 `jswani/value_kind.go`）。`valueKind` と `kind()`、構築子（`valInt`, `valFloat`, `valBool`, `valStr`, `valObj`, `valSym`, `valProp` …）、述語（`isEmpty`, `isUndef`, `isNull`, `isNullish`, `isNegZero`）、アクセサ（`asObject`, `asFloat`, `asInt`, `asString`, `asProp` …）、`identical(a, b Value) bool`。interface の段階ではほぼ恒等変換で、コストは現状と同じ。追加のみ | 1 |
| 2 | `==` と nil 番兵の置換。非テストコードの `v == nil`、`== _undefined`、`== _null`、`== _negativeZero`、`== valueTrue/False` などを述語に置き換える（約150箇所に加え nil 比較）。ラチェットテスト `repr_guard_test.go` を足し、禁止パターンの件数が増えないことを検査する。述語の実装は今の `==` そのものなので振る舞いは同一 | 1〜2 |
| 3 | 型スイッチと型アサーションの置換（層ごと）。3a: `builtin_*.go`（24ファイル。2 PR に分けてもよい）、3b: `object*.go`, `array*.go`, `proxy.go`, `func.go`, `map.go`, `typedarrays.go`, `string*.go` 以外の値操作、3c: `compiler*.go`, `destruct.go`, `modules*.go`, `runtime.go`, `date*.go`, `regexp.go`。`switch o := v.(type)` → `switch kindOf(v)` とアクセサ、`v.(*Object)` → `asObject(v)`。ホットパス（`vm.go` / `vm_numeric.go`）はここでは触らない。各 PR でベンチマークを取りノイズの範囲内であることを確認する | 3 |
| 4 | 暗黙変換の明示化（層ごと）。具体型から `Value` への暗黙変換を構築子に、`Value` から `String` への変換を `asString` に置き換える。`String` interface の `Value` 埋め込みを外す準備として、`String` を `Value` として使っている箇所をすべて `valStr(s)` にする。構築子は interface の段階では恒等関数なので生成コードはほぼ同じ | 2〜3 |
| 5 | VM のホットパス。`vm.go`, `vm_numeric.go`, `compiler_expr.go` の数値命令の型スイッチを `if asFloat / asInt` の連鎖に書き換える。この段階からベンチマークを厳格に判定する | 1 |
| 6 | 表現の反転。`value_repr.go`（新規。2-E と unsafe はここに局所化）、`value.go`（13型を `kind` 別のペイロード型へ格下げ）、`string*.go`（`String` を `Value` と同じ下位型を持つ struct にする）、`value_kind.go`（実装を差し替え）、公開 API の変更（§8）。`intCache` を削除する。`_ [0]func()` で `Value` を比較不能にし、取りこぼした `==` をコンパイルエラーとして検出する。呼び出し箇所はほぼ変わらない。(D2) が否決された場合は `value_repr.go` を 2-C 版に替える | 1 |
| 7 | 後片付け。`fusedTmpVal{f, v, isFloat}`（32B）を `Value`（16B）に単純化できるか、#21 の数値スロットを残すか縮小するかを計測して決める。`floatToValue` の正規化と共有センチネルの役割を見直す（正規化自体は `Export` の型と `SameValue` の高速判定のために残す）。`docs/value-representation*.md`、`docs/speedup*.md`、`docs/benchmarks*.md` を更新し、asagao-browser 向けの移行ガイドを書く | 1〜2 |

合計 11〜15 PR。

## 6. 検証方法

全段階共通:

- `go test ./...`、Test262（PASS 39,243 / FAIL 0）、`go test -race` の
  Test262 サブセット

段階ごとの追加:

- 段階2以降: `repr_guard_test.go` のラチェット（禁止パターンの件数は単調に
  減らす）
- 段階5以降: `just bench` 16本で ns/op、B/op、allocs/op を比べる。**allocs/op
  を主指標とする**（決定的な指標。共有 VM の時間はノイズが大きいので、複数回
  測って判定する）
- 段階6: `-tags jswani_reprcheck` での全テスト、checkptr（`-race`）

## 7. 意味論の落とし穴

1. **-0 の保持**: 2-E では `kFloat` がビットをそのまま持つので保持される。
   `floatToValue` が整数化するときに -0 を除外する現行のロジックは維持する。
   `hash` は ±0 を同じ値にする（`value.go:699`）。段階2では、`== _negativeZero`
   が今は IEEE の比較で正規化されていない `valueFloat(+0.0)` も真にする点を
   監査し、`isNegZero` をビット比較にする前に、正規化されていない +0.0 が
   流れ込む経路がないことを段階0のテストで確認する。
2. **NaN の保持**: ビット単位で保持できるが、`floatToValue` が `_NaN` に
   正規化する挙動は残す（Map/Set のキーとハッシュが一致することに依存）。
   `identical(a, b)` のビット比較では NaN 同士が真になる一方、現行の `==` は
   偽になる。段階2の監査では、`==` で NaN が偽になることに依存した箇所が
   ないことを確認する。
3. **2^53 を超える整数**: `kInt` は int64 の全域を保持する。`valueInt` の直接
   構築もそのまま表現できる。`Export()` の int64 と float64 の境目は種別だけ
   で決まるので、現行と同じ。
4. **文字列の同一性**: 2-E の文字列は (ポインタ, 長さ) なので、**`==` では
   内容比較にならない**。`_ [0]func()` で `==` を禁止して比較不能にし、比較は
   必ず `StrictEquals` / `SameAs` / `identical` を通す。`identical` は文字列
   ならポインタと長さが一致すれば真で、一致しなければ内容比較にフォール
   バックする。
5. **nil と型付き nil の区別**: 現行の「nil の Value」は `kEmpty`（ゼロ値）に
   対応させる。**型付き nil の `*Object` は `kObject` で `p=nil` として表し、
   `kEmpty` とは区別する**（現行の「非 nil の interface に nil ポインタが
   入っている」状態を保存する。`ToValue` は `*Object` の nil を `_null` に
   変換する。`runtime.go:1923`）。配列の穴と、プロパティが存在しないことは
   `kEmpty` で表す。
6. **`valueProperty`**: `kProperty` として slots や配列の要素に入る内部専用の
   値。`StrictEquals` などが偽を返す挙動、`SameAs` がポインタの同一性になる
   挙動はそのまま残す（`value.go:545`）。公開 API に漏らさない。
7. **`valueUnresolved` と `memberUnresolved`**: 32B の値型から
   `*valueUnresolved` のポインタ種別に変える。コールドパスなので確保回数は
   現行と同じ。`memberUnresolved` との区別は struct 内のフラグで行う。
8. **`Export()` と Go の相互運用**: 種別ごとの戻り値の型は現行と同じ
   （int64 / float64 / string / bool / nil / Object 依存）。`unicodeString` を
   UTF-8 に変換するときの置換規則も変えない。`ToValue(Value)`
   （`runtime.go:1933` の `case Value:`）は struct になっても型スイッチで
   扱える。ただし `any` に入れると 16B の確保が起きる（境界でのことなので
   許容する）。
9. **`Program` 共有の安全性（既存の契約の範囲内）**: 定数（`loadVal.v`）は
   コンパイル時に作られて読み取り専用になり、2-E では値としてコピーされる。
   文字列定数の `p` は不変な Go 文字列のデータを指すので安全。`*Symbol` は
   ランタイム間で共有できる（既存の契約）。`concatString` の平坦化は `mu` で
   保護されており、2-E でも `concatString` の内部状態を `Value` 側に
   キャッシュしない。`importedString.scan()` は現行でも同期なしで遅延初期化
   している（既存の問題であり範囲外。本変更で悪化させない）。2語の値を同期
   なしで読み書きすれば読み取りが裂けうるのは interface と同じなので、新しい
   危険は増えない。
10. **ハッシュ**: `(*Object).hash` はアドレスを使っていて非移動 GC を前提に
    している（現行と同じ）。2-E の文字列のハッシュは内容から計算し、`p` は
    使わない。
11. **unsafe の規律**: `p` に入るのは nil、センチネル、本物の Go ポインタ
    だけ。数値を `p` に入れない。`bits` からポインタを作らない。種別を確認
    する前にポインタを型変換しない。

## 8. 公開 API への影響（段階6）

`Value` を interface から struct に変えるのは、**公開 API の非互換な変更**。

| 現行の書き方 | 移行後 |
|---|---|
| `v == nil`（例: `Object.Get` の戻り値） | `v.IsZero()`（ゼロ値 `Value{}` が「存在しない」を表す） |
| `v.(*jswani.Object)` | `v.AsObject() (*Object, bool)` |
| `*Object` をそのまま `Value` として返す、渡す | `obj.Val()`（名前は仮） |
| `v.(jswani.String)` | `v.AsString()` |
| `jswani.String`（interface） | struct（`StringFromUTF16` などの構築子はそのまま） |
| `FunctionCall.Arguments []Value` | 型名は同じ（中身が struct になる） |
| `IsUndefined / IsNull / IsNaN / Undefined() / Null()` | そのまま残す（実装だけ変わる） |

`cmd/jswani/main.go` の使い方（`[]jswani.Value`、`jswani.Undefined()`）は
変更なしで動く見込み。

## 9. 未確定事項と判断が必要な点

メンテナの判断が必要な点（いずれも2026-12-12に決定済み）:

- **(D1)** 公開 API の非互換（§8）を受け入れるか。asagao-browser 側の追従が
  必要になる。**決定: 受け入れる。**
- **(D2)** `unsafe` を `value_repr.go` に局所化して使ってよいか。だめなら
  2-C（24B）。**決定: 2-E（unsafe は局所化）。**

段階1〜5はレイアウトに依存しない（抽象 API 経由に書き換えるだけ）。

未計測・未確定だった事項（いずれも解決済み）:

- 暗黙変換の件数（段階0の影武者コンパイルで確定。最終の監査定義では1,427件）
- 各ベンチマークで確保がどれだけ減るか（段階6で実測。合計 allocs -73.2%）
- 公開 API での新しいメソッドの名前（`IsZero`、`AsObject`、`AsString`、`Val` で確定）
- 段階7で `fusedTmpVal` を単純化するかどうか（実施した: §11）

## 10. 段階6の結果: 反転（実施済み）

#37 に記録したとおり、1つの原子的な PR で実施した。反転は独立にグリーンなステップへ分割できない。すべての途中状態で両方の表現が同時に必要になるためである。段階0〜5で全呼び出し箇所が抽象 API の背後に移されていたので、反転そのものはその API の背後にある定義の差し替えと、旧 interface を直接参照していた箇所（テストを含む）の機械的な翻訳で構成される。

変更内容:

- `Value` は §3 の 2-E 構造体になった: `{unsafe.Pointer, uint64}`（16バイト、比較不可）。`value_repr.go` が構造体、§3 の kind エンコーディング（スカラー種は `kindAnchor` 内を指し、文字列は `len<<8 | kind` を詰め、mapped/member の変種は kind バイトより上のフラグビット）、そして表現のための `unsafe` 使用はこのファイルだけに局所化した。`jswani_reprcheck` ビルドタグと checkptr（`-race` 経由）の両方が通る。
- `String` は `Value` を埋め込んだ構造体になった。文字列ペイロードへはディスパッチ層（`value_dispatch.go`、`string_dispatch.go`）が `kind()` で切り替えて到達する。
- 公開 API は §8 のとおり: `Value.IsZero()`、`Value.AsObject()`、`Value.AsString()`、`(*Object).Val()` を追加した。判断 D1（非互換の受け入れ）と D2（2-E）は2026-12-12にメンテナが決定した。
- 旧 interface の振る舞いが Go 側から観測できた箇所の互換シム: `Runtime.ToValue` はゼロ値の `Value` を `null` に写し（旧 nil interface の振る舞い）、`String` と `*Symbol` を直接受け付ける（どちらも旧 `Value` interface を満たしていた）。Go コンテナ内に格納された `Value`/`String` は reflect のエクスポート経路で Go オブジェクトとしてラップせずそのまま返し、その中の typed-nil の `*Object` は `null` になる。ゼロ値の `Value.String()` は `"<nil>"` を返す（nil interface の旧 `fmt` 出力に一致）。`exceptionFromValue` は `Value` が運ぶエラーオブジェクトから捕捉済みスタックを再び引き継ぎ（モジュール評価はアイドルな vm 上で promise の結果から例外を再構成する）、投げられた `*Symbol` を受け付ける（tc39 ハーネスのマーカー）。

結果（詳細は docs/benchmarks-ja.md）: 合計時間 2761.35 → 2374.33 ms/op（-14.0%）、合計 allocs 14,360,601 → 3,844,207 ops（-73.2%）。悪化したベンチマークはない。Test262 は PASS 39,243 / FAIL 0 を維持。全テスト、`-race`（checkptr）、`-tags jswani_reprcheck` が合格。ミューテーションテスト: 表現層の mutant 8件（文字列長の詰め込み、identical()、undefined アンカー、int ペイロード、kind() のアンカーデコード、ゼロ値の String()、mapped プロパティのフラグ、yield マーカーのアンカー除外）はすべて既存テストで検出された。

当時の残件: 段階7（後片付け。例: `fusedTmpVal` の単純化と本書の移行ノート）と、D1 の API 変更への asagao-browser 側の追従（62ファイル・数百か所と実測済み）。段階7は §11 に記録した。asagao-browser 側の追従は本 Issue のエンジン側作業の範囲外として残っている。

## 11. 段階7の結果: 後片付け（実施済み）

- **`fusedTmpVal` の単純化: 実施した。** 数値融合命令（Issue #21/#52）が `vm.fusedTmp` に保持していた32バイトの `{float64, Value, bool}` タグは、2-E の `Value` が既に表現できるものの重複だった。非ボックスの float は float 種の `Value` そのものである。スロット（および配列を共有する数値ローカルスロット）は素の `Value` を保持するようになり、数値は `valFloatRaw` / `numericTmp` で raw float 形式のまま保持し、旧来 `fusedTmpVal.value()` が適用されていた地点でのみ `tmpValue` で正規化する。スロットのサイズは半分になる（32 → 16バイト）。実測（詳細は docs/benchmarks-ja.md）: 合計 allocs は不変（3,844,207 → 3,844,215）、合計時間は共有VMのノイズ範囲（同じ2回の実行で goja 比 x1.42 → x1.49）、数値系ベンチマークは個別 A/B で横ばい〜改善。注意点として実コードとレビューで確認した点: 汎用 `_mulToTmp` 経路が格納した float 種の結果は、新表現では `tmpAddSub` の float fast path に入りうる（旧タグでは汎用経路に固定されていた）。`numericFloat` は副作用のない純粋な kind 判定であり、汎用演算子とは全オペランド種で結果が一致する（BigInt 混在のパニックを含む）ため、振る舞いは変わらない。
- **移行ガイド**: docs/value-migration-ja.md（および英語版）に、利用側の書き換え（`IsZero`、`AsObject`、`AsString`、`Val`、ゼロ値の意味、§10 の `ToValue` 固有事項）をまとめた。
- **残置事項の棚卸し**（段階2〜6で「後で再検討」と記録されたもの）:
  - 段階6で解消済み: builtin_json の stringify 最終スイッチ（kind スイッチ化。段階3の allocs 悪化は `String` interface を関数境界で返していたためで、もう当てはまらない）、`addValues` / `cmp` の `asString` 箇所（段階5a で差し戻したのは旧 `asString` が concat 文字列を平坦化していたためで、段階6のものは平坦化しない）、`toCallee` の unresolved 区別（kind + `isMemberUnresolved`）、段階5b の「構築子がない」項目（明示的な raw 構築子 `valIntRaw` / `valFloatRaw` として整備）、`intCache`（削除済み）。
  - 理由を再確認して残置: `object_gomap_reflect.go` の素通しは、今は `valIntRaw` と明示されている。正規化する構築子では 2^53 を超える Go map キーが丸められてヒット先が変わるため（`TestStage4GoMapReflectHugeValueIntKey` で固定）。ガードにピン留めされた `yieldEmpty` のポインタ比較2件は、yieldMarker がポインタを運ぶ null 種の `Value` であり、kind ベースの `identical()` では全ての null と同一視されてしまうため。段階0のミューテーションテストで到達不能と分かった `valueFloat.SameAs` の符号検査（+0 は `SameAs` が float/float の組を見る前に int 種へ正規化される）は、ディスパッチ層の背後の防御的な末端実装として残す。
- **ガードの最終形**（`jswani/repr_guard_test.go`）: 番兵比較とマーカー比較のピン留めは恒常ガードとして残す。`maxValueAssertions` は 144 から実数 79 へ引き下げた（残りの表記の大半は、そもそも `Value` を対象としないコンパイラの AST / 命令型への型スイッチである）。段階2の nil 比較キャップは撤去した。反転以降、`Value` は比較不能な構造体であり `value == nil` はコンパイルエラーになる（キャップより厳密に強い）。また当該キャップは `Value` と無関係な通常の Go の nil チェックを1,334件数えていた。
- 検証: 全テスト合格、Test262 PASS 39,243 / FAIL 0（実数確認）、`-race`（checkptr）と `-tags jswani_reprcheck` が合格。ミューテーションテスト: mutant 5件すべて検出。うち生存した1件（`_mulToTmp` の float 積）については安全網テスト（`jswani/tests/stage7_safety_test.go`）を追加して検出可能にした。Codex Sol レビュー: 正確性の指摘なし。
