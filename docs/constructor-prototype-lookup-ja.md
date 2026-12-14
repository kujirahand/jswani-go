# 通常の関数の prototype を一度だけ検索する

[English](constructor-prototype-lookup.md)

`new C(...)` はインスタンスの生成前に `C.prototype` を読みます。通常の
JavaScript関数では、遅延生成される自前のプロパティが存在するか確認した後、
存在すれば同じ名前で再検索していました。存在確認で見つけた値をそのまま使い、
ない場合の遅延生成は変えません。値のキャッシュや記述子の処理の省略はせず、
オブジェクト以外が設定されていた場合の `Object.prototype` へのフォールバックも
従来どおりです。

main `95996b2` のBinaryTrees全体をプロファイルすると、CPUサンプルの累計の
23.7%が通常のコンストラクタの呼び出し、23.5%が名前付きプロパティの書き込み
命令でした。割り当てバイト数の99.6%は通常オブジェクトの生成に由来し、
この変更は割り当て量を減らすものではありません。

## 再計測

同じベンチマークを使うため、`jswani/constructor_prototype_bench_test.go` を
ベースコミットの作業ツリーにもコピーします。両方を
`go test -c -o /tmp/proto-<variant>.test ./jswani` でビルドし、同じCPUに固定して
ペアごとに実行順を交互にします（Go 1.27.3、Linux amd64、AMD EPYC 9V74）。

```sh
GOMAXPROCS=1 taskset -c "$CPU" /tmp/proto-<variant>.test \
  -test.run '^$' -test.bench '^BenchmarkPlain(FunctionPrototypeLookup|ConstructorBatch)$' \
  -test.benchtime=600ms -test.benchmem -test.cpu=1
```

BinaryTrees全体は `benchmarks/compare` で
`go test -c -o /tmp/binarytrees-<variant>.test` を実行してビルドします。
同じディレクトリから `-test.run '^$' -test.bench '^BenchmarkBinaryTrees$'
-test.benchtime=2x -test.benchmem -test.cpu=1 -bench-engines=jswani` で測定します。

## 結果

| 計測 | mainの中央値 | 変更後の中央値 | ペアごとの時間差の中央値 |
| --- | ---: | ---: | ---: |
| 生成済みの prototype 検索（8組） | 34.39 ns | 19.73 ns | −45.3% |
| インスタンス1,000個の生成（11組） | 653.75 µs | 582.82 µs | −11.3% |

検索だけでは8組すべてで高速化しました（各450 ms、両方とも割り当てゼロ）。
1,000個の生成は11組中8組で高速化しました（各600 ms、ばらつきあり）。
共有ホストでのBinaryTrees全体は初回7組で−8.9%、再計測13組では+6.8%
（再計測は各回2反復）と方向が一致せず、
上の数値はベンチ全体の高速化やQuickJSとの同速を示すものではありません。
BinaryTreesのチェックサム7行は期待値どおりで、ベンチマーク19本の出力も
go-quickjsインタプリタと一致しました。

別案としてインライン領域を2プロパティ分に絞ると、BinaryTreesの割り当ては
1回あたり約194 MBから173 MBに減りました。ただし3プロパティ目から別領域が
必要になるため、この変更には含めていません。
