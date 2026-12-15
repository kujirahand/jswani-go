# Issue #154: JSON parse/stringify の確保削減

[English version (英語版)](json-154.md)

## 目的と位置づけ

`JSON.parse` と `JSON.stringify` の時間と確保コストを削減する。
本件は**勝利狙いではなく改善**である。出発点では jswani の JSON
ベンチマークは go-quickjs インタプリタ（JIT なし）より約2.2倍遅く、
確保は約2.5倍あった。その差の一部を、意味論を変えない一般的な
変更で詰めることが目的で、ベンチ専用の細工は使っていない。

## 出発点の内訳（基点 main 0c0eb36）

ベンチ全体（`BenchmarkJSON`、benchtime=3x）: 1168 ms/op、
386.7 MB/op、343.9万 allocs/op。セクション別（1ラウンド分、
Compile 済みスクラッチ計測）: stringify 13.4 ms / 3.20 MB /
2.79万 allocs、parse 12.8 ms / 5.68 MB / 5.00万 allocs。

parse の確保プロファイル（バイト数）: `newArray` 31%（Object と
arrayObject の別確保）、`newBaseObject` 19%、`addSlot` 18%（aux
確保＋overflow の逐次成長）。stringify の確保プロファイル:
`bytes.growSlice` 55%（出力バッファの逐次成長）、`Buffer.String`
22%（最終コピー、必須）、整数フォーマット約5%。stringify の CPU は
`shape.lookup` と `Object.get` が支配的で、キーごとに完全な
プロパティ検索が走っていた。

## 変更内容

### parse

- **配列シェルの共割り当て**（`builtin_array.go`）: 密配列は
  `Object` と `arrayObject` を埋め込んだ `plainArray` 構造体で
  1確保にする（既存の `plainObject` と同じパターン）。配列コンスト
  ラクタ全体に触れる変更だが、JSON 以外への影響は退行チェックで
  中立を確認した。
- **オブジェクトの一括構築**（`object.go`、`builtin_json_scanner.go`）:
  スキャナはコンテナのキーと値を集めてから構築する作りなので、
  shape 遷移チェーンを直接畳み（`initShapeSlots`）、overflow の
  スロット配列を最終サイズで一度だけ確保するようにした。従来は
  キーごとの `addSlot`（aux 確保と成長を伴う）だった。適格条件は
  保守的に、重複キーなし・インデックスキーなし・キー数64以下・
  重複チェックに上限、それ以外は従来のキーごと経路に落とす。
  さらに「直近のキー列→畳んだ shape」の1件メモを持ち、同じキー列の
  オブジェクトが続く場合は畳み直しを省く。メモには検証済みの列しか
  入らない。

### stringify

- **出力バッファのキャッシュ**（`runtime.go`、`builtin_json.go`）:
  最外の stringify 呼び出しは Runtime にキャッシュした
  `bytes.Buffer`（容量上限 32MB）を再利用し、逐次成長と最終コピーの
  大半を消した。再入呼び出し（`toJSON` の中からの stringify）は
  深さカウンタで守り、新規バッファを使う。
- **取得済み値の fast path**: `str` を `str` / `strFetched` に分割。
  呼び出し側が既に値を持っている場合（配列要素・オブジェクトの
  スロット）はキーごとの `getVStr` 検索を省く。
- **密配列 fast path**: replacer なしの素の密配列では、値プロパティの
  要素を直接 `strFetched` で処理する。穴とアクセサ要素は汎用経路の
  まま（穴はプロトタイプチェーンを参照する必要があるため）。
- **オブジェクトの shape 直接反復**: replacer・propertyList なしの
  shape モードオブジェクトはスロットを直接読んで直列化する。
  仕様適合のため、列挙可能なキーの集合は入口時点でビットマスクに
  スナップショットする（getter や `toJSON` が途中でキーを消したり
  足したりしうる。追加されたキーは出してはならず、削除されたキーは
  省かなければならない）。値はライブ読みし、途中で shape が変わった
  スロットは古いスロットを信用せずキー単位で汎用経路に落とす。
- **toJSON 検索のスキップ**: shape に自前の `toJSON` スロット位置
  （`shape.toJSONPlus`、遷移時に伝播）を記録するようにした。値自身の
  shape に `toJSON` がなく、プロトタイプが標準の `Object.prototype` /
  `Array.prototype` で、そのチェーンに呼び出し開始時点で `toJSON` が
  なかった（呼び出しごとに1回だけ判定）場合に検索を省く。呼び出し中
  に実際に `toJSON` が一度でも実行されたら、ユーザーコードがプロト
  タイプを書き換えうるため、残りはスキップを無効化する。理論上観測
  できない病理的ケースが1つ残る: getter が同じ呼び出し中に
  `Object.prototype.toJSON` を仕込み、後続の兄弟要素に適用されること
  を期待するケース（getter の存在は、避けたい当の検索をしないと
  検出できない）。
- **整数フォーマット**: `int64` は `FormatInt`＋文字列変換ではなく
  `strconv.AppendInt` で直接追記する。

## 結果

セクション別（同じハーネス）: stringify 13.4 ms → 8.0 ms、
3.20 MB → 1.70 MB、2.79万 → 0.49万 allocs。parse 12.8 ms →
約11.5 ms、5.68 MB → 4.80 MB、5.00万 → 4.00万 allocs。

ベンチ全体、交互対決（3ラウンド中央値）: main 1229 ms /
386.7 MB / 343.9万 allocs → 本変更 892 ms / 255.5 MB /
201.2万 allocs（時間 −27%、バイト数 −34%、allocs −42%）。
go-quickjs インタプリタ（JIT なし、同ラウンドの中央値約530〜550 ms）
との比率は約2.22倍 → 約1.69倍に改善。**quickjs にはまだ負けており、
勝利ではなく改善である。**

parse の改善が stringify より小さいのは、避けられる構築 overhead を
取り除いた後に残るのが、実オブジェクト構築（シェル・shape・スロット）
と走査の1件あたりコストで、特定のホットスポットに集中せず拡散して
いるためである。

## 意味論固定テストと検証

- 新規の固定テスト（`jswani/tests/json_fastpath_semantics_test.go`）を
  変更前の実装で先に書き、カバー範囲は: インデックスキーの順序、
  自前 getter、非列挙・属性付きプロパティ、子の `toJSON` による兄弟
  キーの削除／追加（空いたスロットを再利用する「末尾削除＋追加」を
  含む）、`toJSON` からの再入 stringify、プロトタイプ汚染時の配列の
  穴（リテラルの穴と、密ストレージに残る `delete` の穴の両方）、
  アクセサ要素、重複キー、インデックスキー、65件超のキー、
  overflow キー、parse 結果の可変性と非別名、空コンテナ、大配列、
  null プロトタイプ、辞書モード、gap 整形、`Object.prototype` /
  `Array.prototype` の `toJSON`、呼び出し中に `Object.prototype` へ
  仕込まれる `toJSON`、クラスプロトタイプの `toJSON`、後付けの
  自前 `toJSON`。
- `go vet ./...`、`go test -short ./...`、Test262 フル
  （`go test ./jswani -run TestTC39`）、JSON テストと Test262 の
  race 実行がすべて合格。
- ミューテーションテスト（レビュー前に実施）: 急所7件（一括構築の
  スロットオフセット、shape メモの比較、列挙マスク、密配列の穴
  チェック、toJSON スキップ条件、バッファ深さガード、shape 変化
  ガード）。6件検出。当初生存した2件は固定テストの追加で検出可能に
  した（`delete` による密な穴、「末尾削除＋追加」の兄弟キー）。
  バッファ深さガードの変異は生存したが、take/put の所有権により
  使用中のキャッシュバッファには到達できないため、このガードは
  load-bearing ではなく防御的（再入呼び出しによるキャッシュの
  攪拌を防ぐ）であると分析した上で残してある。
- 全19ベンチの退行チェック: 系統的な退行なし（当初悪化に見えた
  6本は main との交互再計測で共有マシンのノイズと確認）。ベンチの
  期待結果文字列は不変。

## 範囲の注記

変更の大半は JSON 実装に閉じている。例外は汎用的な2点で、配列
コンストラクタの `plainArray` 共割り当てと、shape 遷移が記録する
`toJSONPlus` フィールド（shape あたり int 1つ、既存の `child()`
走査の中で設定）。
