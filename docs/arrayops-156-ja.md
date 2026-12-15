# Issue #156: ArrayOps — 要素格納と結果構築から汎用プロパティ経路を外す

[English version (英語版)](arrayops-156.md)

## 目的と位置づけ

ArrayOps ベンチマーク（push/pop、map/filter/forEach、slice/splice、indexOf、flat、fill、concat、join）の時間と確保コストを削減する。これは**勝利狙いではなく改善**である。出発点では jswani の ArrayOps は go-quickjs インタプリタ（JIT なし）より約2.5倍遅く、確保は約4.3倍だった。ベンチ専用の調整は一切使っておらず、すべての変更は「汎用経路と等価であることが証明できる条件」でガードされた一般的な高速経路である。

## 出発点の内訳（基点 main 4d2f828）

ベンチ全体（`BenchmarkArrayOps`、benchtime=3x）: 2,034 ms/op、274.8 MB/op、2,126,409 allocs/op（変更後ツリーとの交互5ラウンド中央値。同セッションの go-quickjs インタプリタ: 511 ms/op、234.4 MB/op、493,503 allocs/op）。ベンチスクリプトのセクション内訳（CLI、セクションごと1プロセス）: big 約465ms、push/pop 約265ms、slice/splice 約137ms、indexOf 約116ms、map/filter 約120ms、forEach 約66ms、flat 約50ms、fill 約44ms、join 約31ms、concat 約30ms、reverse 約11ms。

確保プロファイル（alloc_space、3ラウンド、合計1,043MB）:

- `baseObject._defineOwnProperty` 287.5MB（27.6%）— **全額**が、plain data descriptor の早期 return で捨てられる `&valueProperty{}` の確保だった。
- `arrayObject.expand` 282.4MB、`newArrayOfLength` 174.6MB。
- `arrayproto_filter` 152.3MB — 全額が結果スライスの nil からの append 成長コピー。
- `Object.defineOwnProperty` 累積 371.5MB（35.6%）で、concat/slice/splice/map/filter/flat の汎用要素格納が `createDataPropertyOrThrow` 経由で到達していた。

コード調査で、既存の「高速経路」が2つとも事実上発火していないことが判明した:

- slice/splice は species 生成した宛先を `checkStdArrayObj` で検査していたが、これは `length == len(values)` を要求するのに対し、`ArraySpeciesCreate` が Array コンストラクタ経由で作る配列は `length == count, len(values) == 0` の形である。そのため全要素が要素ごとの `createDataPropertyOrThrow` を通っていた。
- fill の密配列高速経路も同じ形状を要求するため、`new Array(n).fill(v)` は常に要素ごとの汎用 `setOwnIdx` を使っていた。

関連する潜在事実: `Array.prototype` は `*templatedArrayObject`、`Object.prototype` は `*templatedObject` であり、既存の `checkStdArrayObjWithProto`（プロトタイプを `*arrayObject` と型アサーションする）は通常の配列では決して一致せず、呼び出し側は黙ってフォールバックしている。本ラウンドではこのヘルパーには触らず、新しい経路は独自のチェーン検査（後述）を使う。

## 変更内容

1. **`object.go` — `_defineOwnProperty`**: plain data descriptor の早期 return（writable/enumerable/configurable が全て true で値を持つ — まさに `CreateDataProperty` の形）を、互換性チェックの直後、`existing = &valueProperty{}` の確保より前へ移動した。挙動は不変で、捨てられていた確保（ベンチの確保空間の27.6%）が配列に限らず全呼び出し元で消える。
2. **宛先チェック `checkArrayDstObj` + `dstValues` を新設**: species 生成した結果配列（`*arrayObject`、プロパティラッパーなし、格納要素なし、`length == count`、拡張可能）を一括コピーで埋める。呼び出し側は `[0, count)` の全スロットを書くことが前提で、古い容量内容は漏れない。**slice** と **splice** に接続し、両者の std 高速経路が実際に発火するようになった。
3. **filter**: std 経路の結果を `min(length, 1<<20)` の容量で事前確保する（上限は巨大な疎ソースでの過大予約を避けるため）。
4. **concat**: 宛先が密な標準配列で、入口から長さが変わっていない場合（`@@isConcatSpreadable` ゲッターがユーザーコードを実行し得るため、チェックはその後に行う）、spreadable な密標準ソースを一括 append し、非 spreadable な要素は直接 append する。フォールバックは事前計算した spreadable／item を再利用し、ゲッターが二重に実行されることはない。
5. **fill**: `checkFillArrayObj` は、ストレージが長さをカバーしない標準配列（事前確保した `new Array(n)`、`length` で伸ばした配列）を、拡張可能でプロパティラッパーがなく、プロトタイプチェーンにインデックス付きプロパティがない場合に受け付ける。ストレージを一度だけ成長させ、範囲を直接書き込み、新たに埋まった穴を `objCount` に数える。
6. **push**: 同じ「チェーンにインデックス付きプロパティなし」ガードの下で、`idx == length` への追加をスロットへ直接書き込む（成長は配列自身の `expand` ポリシー）。スロットが占有されている引数、または書くと疎になる引数（expand 自身の密度ルール）では既存の `setOwnIdx` ループへ抜けるため、プロトタイプの setter、sparse 変換、凍結／length の意味論は正確に保たれる。
7. **flat**: 密な標準ソース（と再帰的に密な標準要素配列）でチェーンにインデックス付きプロパティがない場合、平坦化した内容を素の `[]Value` に集めてから密な標準ターゲットへ `setArrayValues` で一括確定する。走査中はユーザーコードが一切走らないため、打ち切り時（非標準の要素配列）でもターゲットは未変更で、汎用 `flattenIntoArray` が最初からやり直せる。`flatMap`（mapper あり）は対象外。
8. **join**: 密な標準配列をスロット直接読みで反復する。要素の `toString` が配列を変更し得るため、各反復で「受け手が同じ密配列のままか」「スロットが素の値のままか」を再検証し、外れたら `[[Get]]` にフォールバックして汎用経路のライブ読みと一致させる。
9. **indexOf / includes**: 数値の検索要素では密配列を int/float の直接比較で走査し、等価規則を正確に再現する（int/float 跨ぎの等価（`1` が `1.0` に一致）、`−0 === 0`、NaN は `indexOf` では決して一致せず `includes` では一致（SameValueZero））。
10. **ガード `protoChainNoIdxProps` / `objHasNoIdxProps` を新設**: プロトタイプチェーン全体を歩き、どのリンクにも own のインデックス付きプロパティがないことを要求する。チェーン上に現れ得る各表現（`*arrayObject`、`*templatedArrayObject`、`*templatedObject`、`*baseObject`）に対応する。チェーンにインデックス付きプロパティがなければ、インデックス付き `[[Set]]` は迎撃されず、穴の `[[Get]]` は何も見つけない。これが上記の直接書き込みを汎用経路と等価にする根拠である。

あえて見送ったもの:

- `arrayObject.expand` の成長ポリシーは変更しなかった。分析では、make+copy の段階は総確保バイトで append 成長より明確に悪いとは言えなかった。
- `map` での species 結果の容量再利用は不採用。カスタム species は書き込み範囲外に古いスロットを持つ再利用配列を返し得るし、`map` は全スロットを書かない（穴は穴のまま）ため、古い値が漏れる恐れがある。

## 意味論固定テストとミューテーションテスト

`jswani/tests/arrayops_fastpath_semantics_test.go` に48ケースを固定した: push と fill のプロトタイプ data プロパティのシャドーイングとプロトタイプ setter、凍結／拡張不可での throw（凍結した**事前確保**配列を含む）、穴の後への push と事前確保配列への push（sparse 変換を含む）、plain descriptor の `defineOwnProperty`（`configurable:false` だけが plain でない記述子を素の値として格納してはならない件を含む）、slice/splice（負インデックス、事前整形配列を返す species、Array サブクラスの species）、コールバックが変更する filter、concat（穴、非 spreadable、array-like）、flat（深さ、入れ子穴のプロトタイプ解決）、fill の範囲と穴の生成、プロトタイプ解決される穴を持つ join、indexOf/includes の数値境界（跨ぎ、NaN、−0、fromIndex）。全ケースは変更前実装でも合格する（旧コードが汎用経路でのみ到達していた挙動を固定するケースを除く — それが要点で、両経路が一致しなければならない）。

ミューテーションテスト（ガード条件への変異、復元はバックアップコピー）: 6件中5件を検出 —

- push のプロトタイプチェーンガード除去 → `pushProtoSetter` で検出。
- fill の extensible チェック除去 → `fillFrozenPreallocThrows` で検出（変異が最初に生き残ったため追加したケース）。
- `_defineOwnProperty` 早期 return の `configurable` 要求除去 → `definePlainExceptConfigurable` で検出（同上、追加したケース）。
- slice のコピー元をインデックス0に変更 → slice の各ケースで検出。
- indexOf の int 検索が float 要素を無視 → `indexOfNaNAndZero` で検出。
- flat のプロトタイプチェーンガード除去 → **生存。ただし分析の結果、この条件は冗長**である: 高速経路はそもそも**密**ソースを要求し、密配列の要素読みはプロトタイプを参照しない。密度の前提条件が将来変わった場合に備え、ガードは防御として残す。

## 結果（開発 VM、交互5ラウンド中央値、benchtime=3x）

| 指標 | 変更前（4d2f828） | 変更後 | 変化 |
| --- | --- | --- | --- |
| ArrayOps 時間 | 2,034 ms | 1,513 ms | −25.6% |
| B/op | 274.8 MB | 164.7 MB | −40.1% |
| allocs/op | 2,126,409 | 447,599 | −78.9% |

同セッションの go-quickjs インタプリタ: 511 ms / 234.4 MB / 493,503 allocs。時間比はこのセッションの負荷条件で約4.0倍→約3.0倍に改善した（より静かな別セッションでは基点は約2.5倍と測られていた）— **勝利ではなく改善**。確保は quickjs を下回った（447,599 vs 493,503）。ベンチの期待結果文字列は不変。

変更後のセクション内訳（CLI）: concat 約2ms（−93%）、indexOf 約41ms（−65%）、slice/splice 約52ms（−62%）、fill 約17ms（−61%）、flat 約28ms（−44%）、join 約24ms（−23%）、map/filter 約106ms、forEach 約63ms、push/pop 約250ms、big 約448ms。合計 約1,035ms vs 約1,350ms。

## 残っているもの（壁）

最大の2セクションは、要素格納ではなく呼び出し機械が支配するようになった: `big`（約448ms）は push ループと JS コールバック付き map/filter/reduce で、`push/pop`（約250ms）は JS ループからのネイティブメソッド呼び出し単価を払っている。変更前の CPU プロファイルでは `nativeFuncObject.vmCall` が累積57%を占めており、汎用プロパティ経路の除去はここに触れない。コールバック呼び出し単価は Closure、AsyncPromise、Recursive で見たのと同じ壁で、本ラウンドの範囲外である。

## 退行チェック

全19比較ベンチを両ツリーで実行した（benchtime=1x）: ノイズを超える退行なし（Closure、Mandelbrot、StringLarge は交互3ラウンド中央値でスポット確認し同等。go-quickjs インタプリタに対する Mandelbrot と StringLarge の勝利は維持）。`go vet ./...`、`go test -short ./...`、Test262 を含むフル `go test ./jswani`、tests パッケージと配列/JSON/オブジェクト系テストの `-race` 実行がすべて合格。

## レビュー後の修正（PR #157 の Copilot レビュー）

レビューで、固定テストが捉えていなかった種類のバグが見つかった。高速経路のチェックより前に走るユーザーコード（species コンストラクタ、引数の `valueOf`、要素の `toString`）が、直接アクセスの前提を壊すケースである。各件は修正前に PR ブランチと main の両方で再現確認した。

- **flat**: 高速経路が species の結果を密配列であれば無条件にターゲットとして受け入れ、中身を丸ごと置き換えていた。非空の結果は末尾が消え（汎用意味論では平坦化した接頭辞だけを上書きする）、拡張不可・凍結された結果では `CreateDataPropertyOrThrow` が投げるべき場面で黙って成功していた。ターゲットは `checkArrayDstObj(a, 0)`（空・拡張可・length 0）を必須とした。PR 由来の回帰（main は正常）。
- **fill**: 開始インデックスの `valueOf` が配列を縮めると、新設の `checkFillArrayObj` 分岐が変換前の範囲をストレージへ書き込むだけで `length` を戻さなかった（汎用の `[[Set]]` は length を再拡張する）。直接書き込みの両分岐に `final <= arr.length`（現在の length）を条件として追加し、外れたら汎用経路へ落とす。PR 由来の回帰。同じガードは、縮小が内部カウントと整合していた場合に旧来の密分岐で起きていた既存のパニックも直す。
- **join**: join の途中でできた穴（要素の `toString` が後ろのスロットを削除）が、プロトタイプチェーンを引く `[[Get]]` ではなく空スロットとして読まれていた。高速経路の空スロットは `getIdx` へフォールバックするようにした。PR 由来の回帰（main は正常）。
- **slice / splice**: `start`/`count`（と splice の操作ブロック）は、`arraySpeciesCreate` がユーザーコードでソースを縮める前に計算されている。両高速経路とも、ソースのストレージが変換前の範囲をまだ覆っていることを再検証し、外れたら汎用経路を使うようにした。splice については、同じシナリオで main にもあった既存のパニックもこれで直る（PR はパニック位置を移していただけだった）。slice はパニックを再現できなかった（コピーが容量で bound され、縮小経路が末尾をクリアするため）が、その偶然に依存しない形にした。

以上の回帰テストはすべて `jswani/tests/arrayops_fastpath_semantics_test.go` に追加した。レビューの残りの指摘は変更不要と確認した。`_defineOwnProperty` の早期 return は互換性チェック（唯一の副作用ステップ）の後にあるため順序は保たれている。indexOf/includes の数値ループの int/float 比較は `StrictEquals` と同一で、int 種は常に |i| <= 2^53 しか保持しないため float64 変換は正確である。
