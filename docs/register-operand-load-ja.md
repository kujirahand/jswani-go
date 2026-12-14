# レジスタオペランドのスロット読み出し

[English](register-operand-load.md)

統合後のmainでの6本の単独A/B追試は
[Issue 91](issue91-followup-ja.md)を参照してください。

[Issue #91](https://github.com/kujirahand/jswani-go/issues/91) の追加検証。
VM や命令列は変更せず、`regSrc.get` でオペランドの種別からオフセットを
計算した後、フレーム上のスロット読み出しを共通化する。定数と省略された
引数の処理は従来どおり。未初期化スロットは元の命令に戻り、そこで処理する。

Linux amd64（AMD EPYC 9V74、Go 1.27.3）、基準は `7d43dc7`。
FannkuchRedux では `regSrc.get` が CPU サンプルの 14.36%（flat）を占めた。
1 CPU に固定し、基準版と試作版の順序を交互に入れ替え、各側 2 実行で
7 ペアを測定した。表はペアごとの実行時間差の中央値。

| ベンチマーク | 時間差 | 短縮したペア |
| --- | ---: | ---: |
| FannkuchRedux | −9.8% | 6/7 |
| NSieve | −9.8% | 7/7 |

全ペアで B/op・allocs/op は同じだった。この結果は対象 2 本に限られる。
再計測は基準版・試作版の `./benchmarks` を `go test -c` でビルドし、
`-test.run '^$' -test.bench '^(BenchmarkFannkuchRedux|BenchmarkNSieve)$' -test.benchtime=2x -test.benchmem -test.cpu=1`
を付けて交互に実行する。
