# StringOps の高速化: quickjs インタプリタとの差を詰める（Issue #150）

[English version](string-ops-150.md)

## 目的

StringOps ベンチマークで go-quickjs の**インタプリタ**（JITなし）に勝つこと。JIT 版への勝利は主張しない。**結果: まだ勝てていない** — 差は 2.03倍から 1.36倍まで縮まった（jswani 804 → 538ms、インタプリタは 397ms、交互計測の中央値）。残差は短い文字列メソッドの呼び出し単価であり、末尾で分析する。

## 出発点（このVM、linux/amd64、Go 1.27.3、main e22dc9d）

StringOps: `benchtime=1s` 単発で jswani 818ms vs go-quickjs インタプリタ 505ms（1.62倍）。下記の交互対決プロトコルでは同じコードが 804ms vs 397ms（2.03倍）だった。1回の実行で 83MB を 1.09M 回のアロケーションで確保していた（インタプリタは 197MB・2.21M回。回数とバイト数は既に jswani が少ない。問題は regexp replace 経路のバイト数と呼び出し単価）。

## まずプロファイル（推測ではなく実測）

string-ops.js のセクション内訳（単体スクリプト、CLI、best of 3、main）:

| セクション | 時間 |
|---|---:|
| s7 `"  " + word + " "` + trim | 217ms |
| s5 slice / substring | 166ms |
| s9 startsWith / endsWith | 130ms |
| s8 charCodeAt ループ | 121ms |
| s3 replace（regexp） | 77ms |
| s4 indexOf / includes | 53ms |
| s6 toUpperCase / toLowerCase | 43ms |
| s1 split / join | 35ms |
| s2 replace（文字列） | 21ms |

支配要因は regexp ではなく、**ネイティブ文字列メソッドの呼び出し単価**である。charCodeAt のマイクロループは 195ns/回 vs インタプリタ 24ns/回で、メソッド本体は約10nsしかない。周囲の呼び出し機械（toCallee、ctx の push/pop、FunctionCall 構築）が支配的だった。アロケーションのバイト数では約50%が regexp replace 経路（`findAllMatchPairsUTF16` の pairs スライス増殖コピー）で、オブジェクト数の約89%は trim セクションの eager な中間連結だった。

## 変更内容

1. **融合命令 `stackStrCall`**（`jswani/compiler_strcall.go`、`jswani/string_method_fast.go`）。最終コードのパターン `[レシーバのロード][getPropCallee][純粋な引数ロード群][call/callNum]` を1命令に融合する。実行時に直接実行するのは、レシーバが文字列プリミティブで、かつ文字列 IC が解決した callee が標準の `String.prototype` メソッドオブジェクトそのもの（Runtime ごとに同一性テーブルを構築）だった場合だけ。ctx の push/pop、FunctionCall、toCallee を経ない。それ以外は元の先頭命令を再生して元の命令列にフォールバックする（元の命令列は残るため、途中へのジャンプも正しい）。
   - 対象: charCodeAt、charAt、codePointAt、at、indexOf、lastIndexOf、includes、startsWith、endsWith、slice、substring、trim、trimStart、trimEnd（trimLeft/trimRight は同一オブジェクト）、toUpperCase、toLowerCase（toLocale* は本エンジンでは同一実装）。
   - 引数ゲート: 位置引数は int/float/undefined のみ、検索引数は文字列のみ（変換に副作用がない範囲）。それ以外（valueOf を持つオブジェクト、RegExp 引数など）は汎用経路にフォールバックし、変換と例外は従来どおり。
   - 吸収できる引数ロード: スタック/ローカル/stash のロード（`loadLocalSlot` 経由。TDZ の読み取りはスタックと pc に触れる前に命令を中止する）、定数、boxed 数値スロット、`loadStackPair`、密配列の `getElemLocal` 読み取り（純粋な前段のみ。汎用経路は getter を呼びうる）、store しない `regBin`（置き換えた原命令のスロット分をスキップ）。
   - callNum の融合では結果をスタックに残して吸収した `_toNum` に捕捉させる（callNum の同期完了時の意味論と同一）。
   - プロファイルで callee→kind の map 参照が charCodeAt ループの約20%を占めたため、命令内に最後に解決した callee オブジェクトをメモ化した（steady state は同一性比較のみ。別オブジェクトはテーブルで再解決）。
2. **trim の ASCII バイト走査**（`builtin_string.go`）。ASCII 文字列では trim/trimStart/trimEnd を `strings.TrimLeft/Right` のルーン単位 cutset 走査から、ASCII 空白集合 {0x09–0x0D, 0x20} のバイト走査に置き換えた。`WhitespaceChars` の残りの要素は非ASCIIコードポイントであり、ASCII 文字列には現れないため走査は等価。非ASCII文字列は従来経路のまま。結果は部分文字列ビューで変わらない。
3. **regexp replace のストリーミング化**（`regexp.go`、`builtin_string.go`、`builtin_regexp.go`）。`findAllMatchPairs` の走査をコールバック形（`forEachMatchPair`、UTF-16 経路と完全 Unicode 経路の両方）に切り出した。global かつ置換文字列に `$` がなくグループもない replace 経路は、マッチ範囲を実体化せず結果ビルダーへ直接書き込む（`stringReplaceEach`）。キャプチャグループのあるパターンは、何も観測可能なことが起きる前に失敗を返して汎用経路に落ち、レガシーな `RegExp.$&`/`$\``/`$'` プロパティには最終マッチが従来どおり渡る。収集形は上限のあるチャンク（`matchPairCollector`、`findAllSubmatchIndexUTF16` が既に使う方式）に集めて最後に1回だけ平坦化し、増殖コピーをなくした。
4. **融合命令 `concatChain3`**（`compiler_strcall.go`）。3オペランドすべてが実行時に flat な ASCII 文字列なら、`a + b + c` を中間文字列＋再連結ではなく単一アロケーションで構築する。融合はコンパイル時に「第3オペランドが ASCII 文字列リテラルのチェーン」（`prefix + value + "suffix"` の形）に限定した。同じ命令形状は数値チェーンにも一致し、無制限版は Closure ベンチを +8% 悪化させた（熱い数値 add の前に余分なディスパッチが入るため）。スタック上のオペランドは中間ロードを読む前に検査するので、文字列でないチェーンは元の評価順序のまま元の `_add` を再生する。

## 結果（compare ハーネス、benchtime=1x、交互計測、9試行の中央値）

| | main e22dc9d | 本変更 | go-quickjs インタプリタ |
|---|---:|---:|---:|
| StringOps | 804ms | **538ms** | 397ms |
| B/op | 83MB | 41MB | 197MB |
| allocs/op | 1.09M | 0.61M | 2.21M |

インタプリタ比は 2.03倍 → **1.36倍**。変更後のセクション内訳（単体スクリプト、best of 3）: s7 217→109ms、s5 166→112、s9 130→90、s8 121→83、s3 77→67、s4 53→50、s6 43→43、s1 35→33、s2 21→21。

ベンチの期待結果文字列は不変（`TestBenchmarkProgramsRun` 合格）。

## 他ベンチへの副次効果（中央値、同系プロトコル）

- **StringLarge: 865 → 737ms、B/op −42%** — チャンク収集は `match()` にも効き、インタプリタへの既存の勝利が広がった。
- StringRegexp: 1847 → 1807ms、B/op −0.8%（初回のスイープで見つかったチャンク初期サイズの退行は修正済み）。
- Mandelbrot の対決比は不変（1.005 → 1.006、この計測窓では誤差内の同等）。Issue #139 で記録した勝利は本変更で退行していない（両エンジンが同方向にドリフト）。
- Closure と ArrayOps は初回スイープで +8% を示したが、交互再計測で Closure 分は無制限版 `concatChain3` が原因と特定して上記のリテラル限定で修正し、ArrayOps 分は実行順ドリフトだった。最終の交互中央値は同等。全ベンチともアロケーションは不変で、その他はノイズ範囲内。

## 検証

- `go vet ./...`、`go test -short ./...`、Test262 フルスイートを含む `go test ./jswani`（本体ツリーのチェックアウトを利用）、文字列/regexp 経路の race 実行: すべて合格。
- 新規の意味論テスト（`jswani/tests/string_fastpath_test.go`）: 融合呼び出し（prototype 上書き、TDZ レシーバ、引数変換のフォールバック、RegExp 引数）、ASCII trim 集合（全 ASCII 空白バイト、NBSP・em space・BOM は汎用経路）、連結チェーン（オブジェクト/Unicode/rope のフォールバック、評価順序）、ストリーミング replace（チャンク境界をまたぐ1000マッチ、空マッチ、sticky、グループのフォールバック、レガシープロパティ、lastIndex リセット）をカバー。opcount テスト（`jswani_opcount` タグ）で両融合命令の実行を証明。
- ミューテーションテスト（復元はバックアップコピー、というハウスルールどおり）: ASCII 空白集合（`\r` を落とす）、マッチ終端インデックス（+1）、charCodeAt/charAt の境界（`>=` → `>`）、concatChain3 の kind ゲート、ストリーミングの gap 範囲の各変異はすべて新規テストで検出（kill）された。空白集合の変異は既存スイートでは生き残っており、新規 trim テストがその穴を塞いだ。1件だけ生き残った変異（pair コレクタのチャンク閾値 `< 2` → `< 1`）は意味論的に等価だった（`append` の増殖でも pairs は正しく、コピー回避の性質だけが劣化する）。
- `TestReprGuardValueAssertions`: `compiler_strcall.go` の命令型スイッチ3件は、命令スイッチに対する既存の先例どおり正確な行で免除した（Value 表現には一切触れない）。上限値は不変。

## 残差の分析

インタプリタは依然として StringOps で約1.36倍速い。残っているのは融合ディスパッチ自体の床であり、レシーバ読み取り・IC 解決・kind ディスパッチ・メソッド本体で1回あたり約40–60ns、インタプリタの直接 C 呼び出し約15–25ns との差と、その周囲のループ機械（両者で共有）が残差の内訳である。残りの大きいセクションは slice/substring（112ms）、trim セクション（109ms）、startsWith/endsWith（90ms）。残りを詰めるには汎用の融合呼び出しではなく、メソッド専用の特殊化命令（例: charCodeAt を数値式へ直接折り込む）が要り、より大きな一歩として次ラウンドに残す。
