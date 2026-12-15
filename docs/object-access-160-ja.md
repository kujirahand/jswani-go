[English version](object-access-160.md)

# ObjectAccess の改善（Issue #160）

目的は、ObjectAccess ベンチマークが踏むプロパティアクセス経路の無駄を削ることです。本ラウンドは勝利狙いではなく改善が目的で、狙いは汎用経路のオーバーヘッドと確保の無駄であって、go-quickjs インタプリタに勝つことではありません。

## 出発点（main 00f309e、開発 VM）

ObjectAccess: 約1,048 ms/op、124.3 MB/op、662,862 allocs/op（統制 A/B の基準値、交互5ラウンドの中央値、benchtime=3x）。compare ハーネスでの go-quickjs インタプリタ（JIT なし）比は約1,048 vs 約427 ms で約2.45倍。

セクション内訳（ベンチを同じ IIFE 構造のセクション別プログラムに分割、benchtime=3x）:

| セクション | 時間 | allocs/op | 備考 |
|---|---:|---:|---|
| S1 dot access | 86 ms | 15k | propIC ヒット経路 |
| S2 bracket / dynamic key | 181 ms | 15k | 汎用 [[Get]]、IC なし |
| S3 nested | 65 ms | 15k | |
| S4 method calls | 85 ms | 15k | 呼び出し機械 |
| S5 `in` / hasOwnProperty | 139 ms | 15k | hasOwnProperty はネイティブ呼び出し |
| S6 add/delete | 166 ms | 36k | dict モードの map 操作 |
| S7 enumeration | 332 ms | 627k | 全 allocs の約95% |
| S7a Object.keys | 9 ms | 2k | stringKeys 直接 |
| S7b Object.values | 56 ms | 6k | イテレータ3層 |
| S7c Object.entries | 142 ms | 606k | ペア1件あたり2 alloc |
| S7d for-in | 104 ms | 16k | seen map が約36 MB/op |

プロファイルでは、確保オブジェクトの累積の約91%が `object_entries` 由来（ペア配列1件 = plainArray 1 alloc + `[]Value{name, value}` リテラル 1 alloc）、alloc_space のトップは `recursivePropIter.next`（約26%）で、for-in の列挙のたびに訪問済み名前のハッシュセットを新規に構築していることが原因でした。

## 変更内容

1. **Object.values / Object.entries の直接ループ**（`baseObject.forEachOwnEnumerable`）。素の `*baseObject` については、汎用イテレータ3層（objectPropIter → enumerableIter → enumPropertiesIter）を経由せずに走査します。キー列を先にスナップショットし（イテレータと同じ copy-on-write 保護つき）、各キーをライブに読み直すため、先行する getter に削除されたプロパティはスキップされ、列挙不可のプロパティ（途中から列挙不可になったものを含む）はスキップされ、アクセサはオブジェクトをレシーバとして getter 経由で読まれます — 汎用層が計算する走査と完全に同じです。埋め込み型のオブジェクト（配列、テンプレートオブジェクト等）は、`ownProp` から見えない計算済み own プロパティを持ちうるため、従来どおり汎用経路を使います。

2. **entries ペア配列の一括構築**（`Runtime.newEntryPairArrays`）。名前と値のペアを1本の flat スライスに集めてから、ペア配列を1つの `[]plainArray` チャンクから構築し、要素ストレージには flat スライス自体を使います。各ペアのストレージは full slice 式（cap == len == 2）なので、ペアへの append は個別構築した配列とまったく同じく再確保され、隣のペアを壊しません。ペアは getter 実行中には JS から到達できず、配列プロトタイプは呼び出し中に変わりようのない Runtime 内部オブジェクトなので、一括構築は逐次構築と区別できません。

3. **for-in の訪問済み名前をスライス化**（`recursivePropIter`）。名前の重複はプロトタイプチェーンの異なる階層間でのみ起こります（各階層の own 名前は一意）。そこでメンバーシップ確認は最初の階層を過ぎてからだけ行い、yield した名前をスライスに保持して線形に走査します。ハッシュセットは、深い階層で yield した名前が128件を超えたときにだけ遅延構築します（大きなプロトタイプが長く連なる場合）。一般的なケース（own 名前が支配的なオブジェクト＋短いチェーン）ではセットは一切確保されません。yield/visited の意味論は不変で、「名前は実際に yield されたときにだけ visited に入る」という現行の挙動（先行する own プロパティが削除されると同名のプロトタイププロパティが見える）もテストで固定しています。

4. **動的文字列キーの own data 直接読み**（`ownDataProp`。`toPropertyKey` 実行後に `getElemLocal`、`_getElem`、`_getElemRecv`、`_getKey` が consult）。レシーバが素の baseObject（shape モード／dict モード）で、キーが own data プロパティを指す場合にスロットから直接読みます。アクセサ、不在、素でないレシーバは汎用 [[Get]] にフォールバックします。`toPropertyKey` を先に実行することが重要です。これはユーザーコード（valueOf/toString）を実行してレシーバを変更しうるためで、その後に `ownProp` がライブな状態を読むことで、その変更が正しく反映されます。整数キーは意図的に対象外です。コンパイルされた整数インデックス読みは `getElemNum` が担い、これらの命令には到達しません（命令カウントとミューテーション実験で確認、下記）。

## 結果（統制 A/B、交互計測、中央値、benchtime=3x）

| 指標 | 変更前 | 変更後 | 変化 |
|---|---:|---:|---:|
| ObjectAccess 時間 | 1,048 ms | 940 ms | −10.4% |
| B/op | 124.3 MB | 115.9 MB | −6.8% |
| allocs/op | 662,864 | 53,863 | −91.9% |

セクション別: values 56 → 約34〜40 ms、entries 142 → 約95〜100 ms、for-in 104 → 69 ms（B/op 32.9 → 11.6 MB）、動的キー読み 181 → 173 ms。同一セッションの compare ハーネスでは jswani 925.6 ms vs go-quickjs インタプリタ 427.1 ms で約2.17倍（基準は約2.45倍）。意図どおり、勝利ではなく改善です。

残っているのは主に「壁」です。S4/S5 は呼び出し機械（メソッド呼び出し、`hasOwnProperty` のネイティブ呼び出し）、S6 は dict モードの map 操作、S1/S3 は propIC のディスパッチ自体が支配的で、動的キー読みもスロット読みの周りの汎用命令形のコストが残ります。

## 退行チェックと正直な留保

全19ベンチを変更前後で比較（3回の中央値、benchtime=1x）: ObjectAccess 以外では allocs と B/op は同一で、期待結果文字列も不変（TestBenchmarkProgramsRun / TestCompareProgramsRun 合格）。Mandelbrot と StringLarge は compare ハーネスで go-quickjs インタプリタへの勝利を維持（162.2 vs 166.5 ms、690.6 vs 962.4 ms、3回の中央値）。

1点、正直な留保を記録します。StringLarge 単独の交互 A/B（benchtime=3x、6ラウンド）では、新しいツリーが約+4%遅く出ました（中央値 731.7 vs 701.5 ms）。切り分けの結果:

- StringLarge のホットプロファイルは変更前後で同一で、変更したコードパスは一切実行されません（Object.values/entries も for-in も使わず、動的キー高速経路も発火しないことを CPU プロファイルで確認）。
- 動的キーの呼び出し箇所（vm.go の唯一の挙動変更）を無効化しても結果は動きませんでした（722.4 vs 731.7 ms、範囲は重なる）。
- ヌル変更実験 — 旧ツリーに「決して呼ばれない関数」を1つ足しただけでも、StringLarge は中央値で約+2%動き、ばらつきも大きい（679〜809 ms）。つまりこの VM 上のこのベンチは、不活性なコードレイアウト変更に、観測された差と同じ帯域で反応します。

結論として、StringLarge の差は実行パスの変更ではなくコードレイアウト／セッションのノイズと判断し、将来の読者が再導出しなくて済むよう、ここに記録します。

## 検証

- 意味論は `jswani/tests/objectaccess_fastpath_semantics_test.go`（32ケース: キー順序、後続キーを削除／追加／再定義する getter、setter のみのアクセサ、dict モード、凍結オブジェクト、ペア配列の同一性と append 隔離、for-in のシャドーイングと削除の挙動、shape が変わる温まったサイトでの動的キー読み、後から入れたプロトタイプ getter）で先に固定しました。著者の初期の期待値4件は誤りで、未変更のエンジンに合わせて修正済みです（テスト内のコメントに記録）。
- ミューテーションテスト（変異の復元はバックアップコピー）: 7変異すべて検出。うち6件は新規の意味論テストが検出（列挙可能性チェック除去、削除キー skip 除去、ペアストレージの cap 無制限化、for-in 重複排除除去、getter 未実行化。ディスクリプタ展開の変異は既存スイート、特に TestRegPropDifferential が検出）。示唆的な生存者も1件ありました。新ヘルパーの整数キー分岐の off-by-one は、コンパイルされた整数インデックス読みが `getElemNum` を通るため、どの JS レベルのテストでも検出できませんでした。到達不能な分岐は、テスト不能なコードとして残さず削除しました。
- `go vet ./...`、`go test -short ./...`、Test262 を含むフル `go test ./jswani`（test262 チェックアウトを一時リンクして実行）、`go test -race ./jswani/tests/` はすべて合格。新しい共有可変状態（キャッシュ類）は導入していないため、Program の Runtime 間並行共有の保証には影響しません。

## レビュー後の修正（PR #161 の Copilot レビュー）

Copilot レビューの総合判定は条件付き可で、列挙の意味論、ペア配列の隔離、`ownDataProp` は妥当と確認されました。指摘のうち4件を実コードで裏取りし、マージ前に修正しました。

1. **全てシャドーされた階層での for-in の二乗爆発**（`recursivePropIter`）: visited セットへの昇格カウンタは深い階層で *yield された* 名前しか数えていなかったため、プロトタイプの名前が全て own プロパティにシャドーされる階層では閾値に永遠に届かず、名前ごとに visited リストの線形走査が走りました。実測では、20,000 キーのプロトタイプを子が全てシャドーする for-in が修正前 494 ms、修正後 15 ms でした。カウンタは深い階層で調べた名前を重複も含めて数えるようになりました。
2. **DynamicObject の重複キーと for-in**: 階層内一意性の前提は、ホスト実装の `DynamicObject` には成り立ちません。`Keys()` は重複チェックをしないことがインターフェースに明記されています。そのようなオブジェクトへの for-in で重複キーが2回 yield されました（"a,b,a,c,b"）。`enumerateRecursive` は dynamicObject がルートの場合に限り visited ハッシュセットを最初から構築し、従来の map ベースの挙動に戻しました。回帰テストは `TestObjectAccessDynamicObjectForInDuplicates` です。
3. **`forEachOwnEnumerable` がコピーオンライトのマーカーを残していた**: 汎用経路の `objectPropIter` は走査完了時にマーカーをクリアしますが、新ループはクリアしていなかったため、dict モードのオブジェクトへの後続の変更で名前配列のコピーが1回余分に発生していました。完了時にクリアするようになりました（getter が throw した場合は、放棄された汎用イテレーションと同様にマーカーが残ります）。
4. **`Object.values`/`entries` の無制限な事前確保**: 高速経路は全 own 名前分の容量を確保していましたが、既存の汎用ヒント（`enumerableResultBuffer`）は上限付きです。同じ上限（値 1024 件／flat スロット 2048 件）に揃えました。

レビューを契機に追加した回帰カバレッジ: ペア配列の変更隔離（length リセット＋push、添字書き込み、length 拡張）、読んでいるプロパティを `toString` が削除するキーオブジェクト、200件のシャドーされた重複の後に1件の固有名が来る階層への for-in（`forInDeepDuplicates`）。
