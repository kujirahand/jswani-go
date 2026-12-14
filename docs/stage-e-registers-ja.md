# 段階E: 数値式の固定一時レジスタ割り当て (#90)

[English](stage-e-registers.md)

[数値ブロックとの併用計測と既定値の判断（#119）](stage-e-blocks-119-ja.md)

本体への実装と実行・コンパイル計測の要約は
[Issue 91](issue91-optimizations-ja.md)を参照してください。

段階Eの最初の実装です。VM全体をレジスタ方式にするのではなく、既存の数値式の
コンパイル経路を拡張しました。式の木から関数呼び出しごとに必要な一時レジスタの
範囲を先に求め、そこに命令を生成します。たとえば `(x * 2) - (20 / y + 3)`
に同時に必要な一時レジスタは3つから2つに減ります。即値演算命令は入力レジスタ、
リテラル、出力レジスタを直接指定します。対象となる数値ローカル変数の読み書きは
従来どおり融合できます。両辺がレジスタの演算には既存の数値命令を使います。

対象は識別子、Numberリテラル、単項 `+`・`-`、二項 `+`・`-`・`*`・`/`
だけで構成され、即値演算を一つ以上含む式です。対象外の式は従来の経路で
処理します。省くのは副作用のないリテラルの一時レジスタへの書き込みだけで、
識別子の読み出しや型変換はJavaScriptの評価順のままです。Number以外は従来の
演算処理を通るため、文字列連結、BigInt混在時の例外、初期化前のレキシカル変数
読み出しの例外は変わりません。文、分岐、呼び出し、中断をまたぐ値の割り当ては
対象外です。

## 再現方法

試験機能のため、既定では無効です。プロセス起動前に `JSWANI_STAGE_E=1` を設定
すると有効になります。

```sh
JSWANI_STAGE_E=1 go run ./cmd/jswani benchmarks/mandelbrot.js
go test ./jswani -run '^TestStageE'
go test -tags jswani_opcount ./jswani -run '^TestStageEMandelbrot$' -v
```

命令数テストは、バイトコードの生成だけでなく実際のMandelbrotを走らせて結果と
命令の実行を確認します。有効・無効の両方でチェックサムは `274590562` です。
段階Eの命令は4,245,842回実行され、VM命令の実行数は67,916,128回から
63,650,286回に減りました（−6.28%）。命令カウント用のビルドは時間計測には
使いません。A/B比較は同じバイナリを使い、実行ごとに環境変数の値を切り替えます。

```sh
cd benchmarks/compare
go test -c -o /tmp/jswani-compare.test
JSWANI_STAGE_E=0 /tmp/jswani-compare.test -test.run '^$' -test.bench '^BenchmarkMandelbrot$' -test.benchtime=1x -test.benchmem -bench-engines=jswani,quickjs
JSWANI_STAGE_E=1 /tmp/jswani-compare.test -test.run '^$' -test.bench '^BenchmarkMandelbrot$' -test.benchtime=1x -test.benchmem -bench-engines=jswani,quickjs
```

VMの実行命令数が減るだけで、実行時間が短縮されたり、QuickJSのインタプリタと
同じ速度になったりするわけではありません。

### 初回実装の計測結果

Linux amd64（EPYC 9V74）、Go 1.27.3、CPUを1コアに固定し GOMAXPROCS=1。
有効・無効の実行順を交互にした9組、各回1反復です。JITなしのQuickJSは
別に5回測った中央値です。段階Eを有効にして19本の出力がQuickJSと一致しました。

| ベンチマーク | jswani 無効（中央値） | jswani 有効（中央値） | 組ごとの時間差の中央値 | QuickJS（中央値） |
| --- | ---: | ---: | ---: | ---: |
| Mandelbrot | 677.71 ms | 640.85 ms | −6.01% | 169.35 ms |
| NBody | 1,103.75 ms | 1,089.55 ms | −0.25% | 175.09 ms |

Mandelbrotが速くなったのは9組中6組で、各組の時間差は−32.5%〜+30.3%でした。
両ベンチマークとも割り当て数は変わりません。別のコンパイル単体計測では
無効4.70 ms、有効5.71 msでした（各5回、ばらつきあり）。既定値を変更する根拠には
まだならず、Mandelbrotの実行時間はQuickJSの3.78倍です。
