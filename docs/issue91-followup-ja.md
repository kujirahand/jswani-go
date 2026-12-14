# Issue 91: 統合計測とレジスタP0試作

[English](issue91-followup.md)

本書は実装前の`2e940c5`時点の調査記録です。本体への実装と最新の変更前後の比較は
[本体の高速化](issue91-optimizations-ja.md)を参照してください。

## 最新mainの統合結果

19本の実行時間中央値の合計は **jswani 9,640.29 ms**、goja 19,193.51 ms、
**go-quickjs 3,341.06 ms** で、jswani/quickjsの時間比は **2.885倍** です。
19本の時間比の幾何平均は **3.272倍** でした。この機械ではマージ前の2.50倍の
代わりに今回の値を使います。以前の計測との機械・条件の同一性を確保していないため、
約15%退行したという意味にはなりません。絶対時間差が大きいMapSet・BinaryTrees・
StringConcatの3本で1,481.82 ms、全差分6,299.23 msの23.5%を占めます。

| ベンチ | jswani ms | goja ms | go-quickjs ms | 時間比 | 差 ms |
|---|---:|---:|---:|---:|---:|
| MapSet | 696.55 | 712.10 | 169.44 | 4.11 | 527.11 |
| BinaryTrees | 613.26 | 978.35 | 135.60 | 4.52 | 477.65 |
| StringConcat | 647.00 | 972.90 | 169.94 | 3.81 | 477.06 |
| ArrayOps | 681.22 | 888.96 | 237.23 | 2.87 | 443.99 |
| Closure | 693.64 | 926.96 | 337.79 | 2.05 | 355.85 |
| AsyncPromise | 678.60 | 942.28 | 324.61 | 2.09 | 353.99 |
| StringRegexp | 627.67 | 835.70 | 277.70 | 2.26 | 349.98 |
| StringOps | 532.23 | 968.63 | 182.72 | 2.91 | 349.51 |
| NBody | 387.24 | 1586.21 | 65.22 | 5.94 | 322.02 |
| JSON | 542.81 | 1446.60 | 226.20 | 2.40 | 316.61 |
| PartialSums | 393.32 | 1036.57 | 80.30 | 4.90 | 313.03 |
| SpectralNorm | 384.51 | 940.89 | 73.17 | 5.25 | 311.34 |
| Sorting | 429.85 | 993.59 | 136.19 | 3.16 | 293.65 |
| ObjectAccess | 451.43 | 895.32 | 158.51 | 2.85 | 292.93 |
| StringLarge | 705.06 | 1048.32 | 416.43 | 1.69 | 288.63 |
| Mandelbrot | 315.43 | 1826.13 | 59.27 | 5.32 | 256.16 |
| NSieve | 305.85 | 1071.00 | 80.33 | 3.81 | 225.52 |
| FannkuchRedux | 250.48 | 570.70 | 51.67 | 4.85 | 198.82 |
| Recursive | 304.15 | 552.29 | 158.76 | 1.92 | 145.39 |

Stage Eオンの中央値合計は9,544.59 ms（−0.99%）でした。組ごとの変化率の中央値は
Mandelbrot **−3.53%**（4/5組で短縮）、NBody **+0.04%**（2/5組で短縮）、
StringOps **+9.47%**（4/5組で遅延）です。ベンチによって効果が違い、既定オフを
維持する判断です。各ベンチのStage Eのサンプル・メモリ統計はCSVに残しています。

## 再現手順と範囲

基準: 2026-12-14のmain `99668dab83c1c77f04a4735db1cf7ddf9b2819bb`。
Apple M4、Darwin arm64、Go 1.27.3、`GOMAXPROCS=1`。CPUコアへの固定はしていません。
比較対象は **go-quickjs v0.46.0のJITなし** です。C版QuickJSとは異なります。
ほかのアプリやmacOSのスケジューリングによる変動は残ります。

5巡、各サンプル3反復で、プロセスを直列実行します。エンジンの順序は
`jswani,goja,quickjs`とその逆を交互にします。Stage Eのオフ・オン順も交互にし、
オンではjswaniだけを測ります。19本の実行計測ではコンパイルとRuntime生成を
除外し、19本のソースのコンパイルを別途計測します。合計は各ベンチの中央値の
合計で、アプリ全般の性能を予測するものではありません。倍率の幾何平均は各ベンチを
同じ重みで扱います。組ごとの差は5組それぞれの変化率の中央値です。

```sh
cd benchmarks/compare
go test -c -o /tmp/issue91-compare.test .
cd ../..
python3 benchmarks/experiments/issue91/run.py /tmp/issue91-compare.test docs/measurements/issue91
python3 benchmarks/experiments/issue91/followup.py docs/measurements/issue91
python3 benchmarks/experiments/issue91/summarize.py docs/measurements/issue91
```

追試時は新しい出力先を使います。スクリプトはエラーで停止し、`summarize.py`は
未完了ログを除外します。全サンプルは[samples.csv](measurements/issue91/samples.csv)、
時間の範囲・中央値とB/op・allocs/opの中央値は
[medians.csv](measurements/issue91/medians.csv)に残します。
Goのベンチランナーによる校正実行も各サンプルに先立って行われます。
ルートの`bench.csv`と`bench.md`は既存のユーザーファイルです。

## BinaryTreesの分解

追加した比較ベンチの処理単位は **32,767ノード**（深さ14の木）です。
`EmptyConstruct`と`ConstructTwoFields`は生成したオブジェクトをJS配列に保持するため、
配列とループの費用も含みます。`FirstWrites`では空のインスタンス群を、`Overwrite`では
2プロパティ付きのインスタンス群を、それぞれ計測外で準備します。`TraverseOnly`も
木を計測外で生成します。`BuildOnly`は走査せずにルートを保持し、
`BuildAndTraverse`は生成と走査を両方測ります。

これらは条件を分けた観測であり、**足し合わせてBinaryTrees全体を復元できる内訳では
ありません**。寿命、GC、再帰深度、shapeのウォームアップ、配列への保持が違います。
計測外の準備も、その後の計測中のGCには影響し得ます。FirstWritesとOverwriteの差、
ConstructTwoFieldsとEmptyConstructの差は、命令単体の厳密な所要時間ではありません。

過去版との比較には隔離したソースを使います。#111は`d8266e0`とmain、#103は
mainと、mainの **`regSrc.get`だけ** を`8abdb32^`の実装に戻した版を比べます。
復元差分は[without103.patch](measurements/issue91/without103.patch)に記録します。
どちらもStage Eオフ、順序を交互にした5組、各サンプル3反復です。

## BinaryTreesの分離計測結果

| 観測（32,767ノード） | jswani ms | goja ms | go-quickjs ms | 時間比 |
|---|---:|---:|---:|---:|
| EmptyConstruct | 7.107 | 13.639 | 2.551 | 2.79 |
| ConstructTwoFields | 12.914 | 23.069 | 2.644 | 4.88 |
| FirstWrites | 7.336 | 12.330 | 1.149 | 6.38 |
| Overwrite | 3.907 | 8.909 | 0.857 | 4.56 |
| BuildOnly | 14.167 | 21.139 | 2.867 | 4.94 |
| TraverseOnly | 7.472 | 6.174 | 1.066 | 7.01 |
| BuildAndTraverse | 19.500 | 30.758 | 4.062 | 4.80 |

生成単独が走査単独より重くなっています。最初の2プロパティの書き込みは7.336 ms、
既存プロパティの上書きは3.907 msです。書き込み付きのコンストラクタ群も空のものより
重くなっています。FirstWritesの割り当てはバッチ全体で664 B・11回、Overwriteは
306 B・5回だけで、ノードごとのヒープ割り当てがなくても書き込みが重いと分かります。
走査単独にも比較先の約7.0倍かかるため、割り当て削減だけでは差を埋められません。
生成＋走査の時間は、単独計測の足し算にはなりません。

## 過去版との比較とコンパイル

| #111の観測 | 適用前 ms | main ms | 組ごとの変化率の中央値 | 短縮した組 |
|---|---:|---:|---:|---:|
| BinaryTrees | 630.182 | 609.563 | −3.59% | 5/5 |
| ObjectAccess | 451.963 | 453.834 | +0.41% | 2/5 |

ObjectAccessの各組の変化は−1.96%〜+1.45%で、以前の+3.9%の退行は
**一貫して再現しません**。BinaryTreesのメモリ量は194.26→172.68 MB/op（−11.11%）、
ObjectAccessは147.17→141.91 MB/op（−3.57%）です。19本の計測とは別のA/B計測なので、
mainの時間も多少異なります。ここで分離したのは#111だけで、`95996b2`以降の全変更の
差ではありません。

| #103の観測（比較元はregSrc.getだけ復元） | 比較元 ms | main ms | 組ごとの変化率の中央値 | 短縮した組 |
|---|---:|---:|---:|---:|
| FannkuchRedux | 274.454 | 252.186 | −8.57% | 4/5 |
| Mandelbrot | 310.339 | 314.459 | +1.45% | 2/5 |
| NBody | 405.271 | 389.328 | −3.73% | 4/5 |
| NSieve | 318.753 | 301.365 | −5.46% | 5/5 |
| PartialSums | 395.927 | 391.771 | −1.00% | 4/5 |
| SpectralNorm | 390.025 | 389.781 | −1.05% | 3/5 |

FannkuchReduxとNSieveの短縮は再現しましたが、以前の−9.8%とは大きさが違います。
6本すべてが安定して改善したという結果ではありません。NBodyとSpectralNormには
各組で+50.7%、+86.4%の外れた測定があるため、小さい中央値の差を安定した効果と
解釈せず、生データの範囲も確認してください。

**19ソース全体** のコンパイル時間の中央値は、jswani 1.956 ms、goja 1.596 ms、
go-quickjs 1.049 msでした。Stage Eオンの別々の中央値は1.922 msで、組ごとの差は
生データに残しています。3反復という短い測定で変動があり、コンパイルが改善した
根拠にはなりません。

## 絶対時間差の大きい箇所のプロファイル

CPU・割り当てのプロファイルは別途10反復で取得しました。CPUプロファイル全体には
`runtime.kevent`・`madvise`が大きく出ています。以下は
`pprof -focus=jswani.*vm.*run -relative_percentages`でVM実行を含むスタックに絞った値です。
**累計の割合は重複し、実時間の内訳ではありません。**

- **BinaryTrees:** プロパティ書き込み（`setPropP`）が累計17.28%、リターン（`_ret`）が
  21.30%、`newBaseObject`が9.26%、write barrierが32.10%です。割り当てバイトの99.82%は
  `newBaseObject`でした。オブジェクトのサイズに加え、コンテキスト・リターン処理と
  プロパティ書き込みも検討対象です。
  [CPU](measurements/issue91/profile-BinaryTrees-cpu-vm.txt)、
  [割り当て](measurements/issue91/profile-BinaryTrees-mem.txt)。
- **MapSet:** ビルトイン関数の呼び出しが累計55.72%。割り当てバイトは`orderedMap.insert`
  が55.34%、`newArray`が17.75%、配列イテレータが13.82%です。数値バイトコードだけでなく、
  Map/Setへの挿入とイテレータ生成を直接調べるのがよい結果です。
  [CPU](measurements/issue91/profile-MapSet-cpu-vm.txt)、
  [割り当て](measurements/issue91/profile-MapSet-mem.txt)。
- **StringConcat:** ビルトイン呼び出しが累計41.70%。割り当てバイトは配列領域の拡張が
  58.14%、連結文字列ノードが14.85%、Builderへの書き込みが14.85%です。配列の拡張、
  ropeの生成、joinのバッファを分けて検証する価値があります。
  [CPU](measurements/issue91/profile-StringConcat-cpu-vm.txt)、
  [割り当て](measurements/issue91/profile-StringConcat-mem.txt)。

## レジスタP0の範囲

[issue91_p0_internal_test.go](../jswani/issue91_p0_internal_test.go)に、
Mandelbrot(400)とNSieveの全ワークロードを手書きレジスタ命令列で実装しています。
各命令は既存の`vm.run`を通り、割り込み確認も維持します。書き込み先の転送と
インクリメント・比較分岐の融合を使い、レジスタ領域を先に確保して、
fusedTmpの世代管理を省いています。

`Value`は既存のValue表現とNumberのガード、`Raw`はfloat64レジスタへの直接アクセスです。
どちらもローカル変数がNumberで制御フローが固定という前提です。汎用の型変換、TDZ、
コールバック、例外位置、中断・再開、コンパイラの変換処理は実装していません。
NSieveはJS Arrayの生成・密配列ガード・通常のプロパティ処理へのフォールバックを
残しており、Goのbool配列で置き換えてはいません。Mandelbrotの端数バイト処理は
400が8の倍数なので省いています。JSラッパー、関数の入口・出口、結果の文字列化も
P0にはなく、試作側が有利な条件です。

両チェックサムを2回ずつ確認し、割り込みも検証します。時間は通常ビルド、
命令数は別の計測用ビルドで測り、混同しません。P0はCurrent/Value/Rawとその逆順を
交互に5巡測ります。#91の1.5倍という目安は実験上の判断材料であり、レジスタ方式全般の
限界や、自動コンパイルで達成できる性能を保証しません。P0は本番のコンパイル経路から
呼び出されません。

## P0の結果と判断

以下の最終値では、現行JSと配列の事前確保条件を揃えています。初回の試作は整数を
引数に取るコンストラクタの`newArrayOfLength`ではなく`newArrayLength`を使ったため、
NSieveの配列領域を繰り返し拡張し、36.46 MB/opではなく181.88 MB/opを割り当てていました。
この条件の違う初回計測は[p0-unmatched-array-policy](measurements/issue91/p0-unmatched-array-policy/)
に保管し、CSVの集計から除外しました。試作を修正してP0の全組を再計測しています。
計測対象の本体ソースは変更していません。

| ベンチ | 現行 ms | Valueレジスタ ms | float64専用レジスタ ms | 組ごとの現行/Value | 組ごとの現行/Raw |
|---|---:|---:|---:|---:|---:|
| Mandelbrot | 291.820 | 284.094 | 139.019 | 1.02倍 | **2.13倍** |
| NSieve | 332.824 | 225.190 | 177.003 | 1.45倍 | **1.83倍** |

全P0方式が5/5組で短縮しました。Rawの高速化倍率の範囲はそれぞれ2.04〜2.25倍、
1.81〜2.21倍です。倍率は組ごとの比の中央値で、表の別々の時間の中央値の比では
ありません。現行欄は **P0用テストバイナリ** でJSを実行した別の計測で、上の比較用
モジュールの測定とは異なります。このRuntimeにはconsoleを登録していません。

最終的なNSieveの割り当てはP0が36.460 MB・291回/op、現行が36.464 MB・318回/opです。
MandelbrotはP0が計測内0回、現行が3,512 B・20回です。大きな数値系の高速化を、
ふるいの配列確保条件の違いで説明する結果にはなっていません。

| ベンチ・方式 | 実行命令数 | 時間の中央値÷命令数 ns |
|---|---:|---:|
| Mandelbrot / 現行 | 67,916,128 | 4.30 |
| Mandelbrot / Value | 53,333,078 | 5.33 |
| Mandelbrot / Raw | 53,333,078 | 2.61 |
| NSieve / 現行 | 52,958,871 | 6.28 |
| NSieve / Value | 29,281,636 | 7.69 |
| NSieve / Raw | 29,281,636 | 6.04 |

命令数は21.47%、44.71%減っています。nsの値は全処理時間を実行dispatch数で割ったもので、
配列処理や割り当ても含み、命令ハンドラ単体の時間ではありません。ValueとRawの命令数は
同じなので、dispatch数だけでなく、値表現・型ガード・スロットへのアクセス費用が効いています。
[命令数のログ](measurements/issue91/p0-counts.txt)。

**Rawの数値専用方式は、両方で暫定目安の1.5倍を超えました**。Valueレジスタだけでは
届いていません。次は、数値だと確認できるブロックに限定し、入口のガード・現行命令列への
フォールバック・型付きレジスタの事前確保を実装して、評価順・例外・割り込みの差分検証を
行う価値があります。VM全体の移行の効果や、未実装のコンパイラ解析を検証できたわけでは
ありません。数値系6本は19本合計の約21%で、オブジェクト・ライブラリ側の対応も必要です。
Stage Eは既定オフを維持し、プロパティ書き込みとコンテキスト処理、Map/Setの挿入と
イテレータ、配列・文字列の割り当てをそれぞれ独立して計測する方針が妥当です。

## 検証

- Stage Eオフ・オンの双方で、3エンジンの19本の出力が一致。BinaryTreesとAsyncPromiseの
  既知の完走値も一致。木の7種類の観測も各エンジン・両モードで2回ずつ通過しました。
- P0の両方式でMandelbrotのチェックサム`274590562`、NSieveの`246208`を2回ずつ確認し、
  通常のVMループ経由の割り込みも確認しました。
- `go test -short -count=1 ./...`、`go test -short -race -count=1 ./...`、
  `JSWANI_STAGE_E=1 go test -short -count=1 ./...`が通過。`-short`により
  **Test262は除外**しており、Test262全体を今回再検証したという意味ではありません。
- `benchmarks/compare`の`go vet ./...`は通過。リポジトリルートでは、
  `jswani/compiler_fuse.go:105`の`propIC`に含まれる`atomic.Pointer`/`noCopy`のコピーという
  **mainに既存の警告**が出ます。同じ式が基準コミットに存在することを確認しました。
  計測基準を変える本体の修正は行わず、この指摘は未対応として残しています。

検証ログ: [通常](measurements/issue91/tests-short.txt)、
[レース検出](measurements/issue91/tests-race.txt)、
[Stage E](measurements/issue91/tests-stage-e.txt)、
[P0](measurements/issue91/p0-validation.txt)。
