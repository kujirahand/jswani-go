# ランタイムのアロケーション削減（Issue #100）

[English](runtime-allocations.md)

[Issue #100](https://github.com/kujirahand/jswani-go/issues/100) では、Sorting、ObjectAccess、AsyncPromise、Closure、StringRegexp の allocs/op が quickjs の数倍から数十倍ありました。各ベンチマークの `-memprofile`（`-memprofilerate 1`）で割り当て元を調べると、原因はバイトコードではなくランタイム側でした。以下の対策で割り当てを減らします。`Value` の表現と、オブジェクトの一括確保（[#96](object-allocation-ja.md)）の設計は変えません。

## 割り当て元と対策

### 1. ソートの比較関数の引数（Sorting）

`Array.prototype.sort` と `%TypedArray%.prototype.sort` は、比較のたびに `[]Value{x, y}` を確保していました。Sorting の割り当ての 97% がこれです。`arraySortCtx` と `typedArraySortCtx` に `args [2]Value` を持たせ、毎回使い回します。呼び出し後はバッファを空に戻し、比較した値を保持しません。JS の関数は引数を VM のスタックに写すので、バッファを後から書き換えても影響しません。`forEach` や `map` のコールバックと同じ方式です。比較関数の中で別の配列をソートしても、それぞれのソートが自分のバッファを使います。

### 2. プロパティ列挙の反復子（ObjectAccess）

`Object.keys` 以外の `Object.values`、`Object.entries`、`for-in` は `iterNextFunc` を返す反復子で列挙します。各反復子は項目を返すたびに自分の `next` メソッド値を返しており、メソッド値はクロージャを確保するため、プロパティ1個ごとに反復子の段数ぶん（2〜3回）の割り当てがありました。`objectPropIter`、`enumerableIter`、`enumPropertiesIter`、`recursivePropIter`、`objectAllPropIter` は、メソッド値を最初に1回だけ作って `nextFn` に保持し、以後は同じ値を返します。列挙の割り当て回数はプロパティ数によらなくなりました。

### 3. 関数オブジェクト（Closure、AsyncPromise）

関数の生成には3回の割り当てがありました（`*Object`、関数本体、`name` プロパティの `valueProperty`）。

- `newFunc`、`newMethod`、`newArrowFunc`、`newNativeFunc` は、`Object` と関数を1つの構造体（`funcObjectAlloc` など）で確保します（[#96](object-allocation-ja.md) の `plainObject` と同じ方式）。
- `baseFuncObject` は、既存の `lenProp`（`length`）と同様に `nameProp`（`name`）を埋め込みます。属性（書き込み不可・列挙不可・設定可能）は従来と同じです。

関数1個の割り当ては1回になりました。`baseFuncObject` を値でコピーしてはいけない点は `lenProp` と同じです。

### 4. スコープ（stash）（Closure）

クロージャが変数を捕捉する関数やブロックは、`stash` と `values` スライスの2回の割り当てをしていました。`allocStash` は値が8個までなら、`stash` と値の配列を1回で確保します（`stashInl1`〜`stashInl8`）。サイズは 1〜4、6、8 の6種類です。スライスの容量は長さと同じにしてあり、`createBinding` などで値を追加すると従来どおり別の配列に移ります。ループ変数をコピーする `copyStash` も同じ関数を使います。

### 5. Promise と await（AsyncPromise）

- `await` 1回ごとに、反応（`promiseReaction`）2個、ハンドラ（`jobCallback`）2個、メソッド値2個の計6回を確保していました。ハンドラは `asyncRunner` が持ち、メソッド値は最初の `await` で1回だけ作ります。2つの反応は `awaitReactions` で1回にまとめます。
- `then` も同様に、反応2個とハンドラ2個を `thenReactions` の1回にまとめます。
- `newPromise` は `Object` と `Promise` を1回で確保します。組み込みの `Promise` に対する `newPromiseCapability` は、capability も同じ割り当てに含めます。
- `createResolvingFunctions` は、`alreadyResolved` の状態と2つの関数オブジェクトを `resolvingFunctions` の1回で確保します（Go のクロージャ2個は残ります）。

### 6. 正規表現リテラル（StringRegexp）

正規表現リテラルは評価のたびに新しいオブジェクトを作ります（仕様どおり）。

- `newRegexpObject` は `Object` と `regexpObject` を1回で確保します。
- `regexpPattern.clone` は、パターンと `regexp2Wrapper` を1回で確保します（`regexp2Wrapper.clone` は `cloneInto` に置き換えました）。
- グループ名のキャッシュはクローンごとにあるため、ループ内のリテラルでは毎回空から始まります。`groupNamesFor` は先に名前付きグループの有無を調べ、名前付きグループがなければ名前の配列を確保しません。結果は従来と同じです。

## 計測結果

main `7d43dc7` と本変更の `./benchmarks` テストバイナリを `go test -c` で作り、`-test.bench . -test.benchmem -test.benchtime 2x` を交互に3ペア実行しました（ペアごとに先に実行する版を入れ替え）。Intel Xeon 2.30GHz の4コア共有 VM、Go 1.26.0 です。ns/op は中央値で、共有 VM のため ±10% 程度揺れます。B/op と allocs/op は実行ごとにほぼ一定です。

| ベンチマーク | ms/op 変更前 | ms/op 変更後 | B/op 変更前 | B/op 変更後 | allocs/op 変更前 | allocs/op 変更後 |
|---|---:|---:|---:|---:|---:|---:|
| Sorting | 749 | 602 (-19.6%) | 75,871,908 | 6,010,684 (-92.1%) | 2,236,224 | 53,002 (-97.6%) |
| ObjectAccess | 837 | 721 (-13.9%) | 190,578,576 | 147,200,928 (-22.8%) | 3,688,798 | 975,574 (-73.6%) |
| Closure | 1,063 | 868 (-18.3%) | 670,809,504 | 670,809,776 (±0%) | 7,864,915 | 3,076,908 (-60.9%) |
| AsyncPromise | 1,296 | 1,186 (-8.5%) | 1,126,235,928 | 1,116,830,672 (-0.8%) | 19,275,292 | 9,529,460 (-50.6%) |
| StringRegexp | 1,491 | 1,424 (-4.5%) | 637,634,920 | 632,338,380 (-0.8%) | 5,385,314 | 4,435,100 (-17.6%) |

Closure の B/op が変わらないのは、割り当てをまとめただけで中身の大きさは同じだからです。

ほかの14本は allocs/op と B/op がほぼ変わりません。所要時間は最初の3ペアで NSieve（+14%）、StringOps（+33%）、Recursive（+6%）が遅く見えたため測り直しました。NSieve、StringOps、SpectralNorm は5ペア（`-test.benchtime 3x`）でそれぞれ −11%、−6%、−6% でした。Recursive は8ペア（`-test.benchtime 4x -test.cpu 1`）の中央値が 428.6 → 428.2 ms/op で、差はありませんでした。いずれも割り当てに変化がなく、悪化は確認されませんでした。

### quickjs との比較（allocs/op）

quickjs の値は Issue #100 の表（main `e5cc60e`、`benchmarks/compare`）です。

| ベンチマーク | quickjs | 変更前 | 変更後 |
|---|---:|---:|---:|
| Sorting | 26,884 | 83倍 | 2.0倍 |
| ObjectAccess | 671,226 | 5.5倍 | 1.5倍 |
| AsyncPromise | 5,217,958 | 3.7倍 | 1.8倍 |
| Closure | 2,354,041 | 3.3倍 | 1.3倍 |
| StringRegexp | 1,380,300 | 3.9倍 | 3.2倍 |

## 残っている割り当て

- Sorting: 残りは文字列の連結と数値の文字列化（`"key" + n` と結果の作成）です。
- ObjectAccess: `Object.entries` の各エントリの配列（仕様上、エントリごとに新しい配列が必要）です。
- Closure: 関数1個につき1回、スコープ1個につき1回です。これ以上減らすには、クロージャとスコープの表現自体を変える必要があります。
- AsyncPromise: 解決関数の Go クロージャ、`newPromiseReactionJob` のジョブ用クロージャ、マイクロタスクのキューです。ネイティブ関数がクロージャ以外の呼び出し先を持てるようにすると、さらに減らせます。
- StringRegexp: `match`／`exec` の結果配列、マッチ位置の配列、ASCII 文字列から `[]rune` への変換、リテラルごとの正規表現オブジェクトです。

## 検証

`jswani/runtime_alloc_internal_test.go` は、比較関数の呼び出しが割り当てをしないこと、`newNativeFunc`／`newFunc`／`newArrowFunc` が1回、`allocStash` が1〜8個で1回であること、列挙の割り当てがキー数で増えないことを `testing.AllocsPerRun` で確認します。あわせて、入れ子のソート、`name`／`length` プロパティの属性と再定義・削除、ループ内のクロージャ、Promise の実行順、ループ内の正規表現リテラルと名前付きグループの動作も確認します。

全 Go テストを通常実行とレース検出付き（`-race`）で実行しました。固定コミット `3af36bec45bd4f72d4b57366653578e1e4dafef7` の Test262 は 39,218 件が PASS、FAIL は0件でした。`jswani/tests` の `TestJSONScannerSafetyNet` は、Go 1.26.0 の `encoding/json` のエラー文言（`in string literal`）がテストの期待値と異なるため失敗しますが、main `7d43dc7` でも同じく失敗し、本変更とは関係ありません。
