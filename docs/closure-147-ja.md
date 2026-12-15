# Closure の高速化（Issue #147）

[English version](closure-147.md)

## 目標

Closure ベンチマークで go-quickjs **インタプリタ（JITなし）** との差を詰める。先行事例: Mandelbrot（Issue #139、勝利）、StringLarge（Issue #141、勝利）、AsyncPromise（Issue #144、1.53倍→約1.3倍まで改善も未達）。

## 出発点（このVM、linux/amd64、Go 1.27.3、main 97527f0 で実測）

- benchmarks/compare（benchtime=3x）: ある系列では jswani 2,428 ms/op vs go-quickjs インタプリタ 1,085 ms/op。より静かな交互計測の系列では main の中央値は 1,262 ms vs 672 ms（1.88倍）。このVMは負荷変動が大きいため、判定には交互計測の中央値のみを使う。
- 3.08M allocs/op、588 MB/op。アロケーションの内訳は2箇所に集中していた: `Runtime.newFunc`（約57%）と `allocStash`（約43%）。
  - 関数オブジェクトは約172万回/op（1個 240B = Object＋funcObject）。生成のたびに "length"/"name" の汎用 `_put`（own プロパティ検索＋スロット追加＋shape遷移のマップ参照）を2回払っていた。
  - stash は約133万回/op（88B＋値のインライン保持）。大半は意味論上必要なもの（キャプチャ変数を宣言する関数／ブロックの活性化ごとに1つ）。
- セクション別（jswani 単体、benchtime=3x）: (1)カウンタ 57ms、(2)パイプライン 433ms、(3)ブロック let 137ms、(4)compose 639ms。
- 命令数: 44.2M 命令/op。`call` 2.27M 回のうち 1.72M 回は Issue #78 の callDirect 高速経路に乗ったが、残り 876k 回は stash を作る関数への呼び出しで、callDirect が先頭命令として `enterFuncStashless` しか認識しなかったため汎用 vmCall 経路に落ちていた。

## 変更

1. **関数オブジェクトの "length"/"name" の直接 shape 遷移**（`baseFuncObject.initLengthNameSlots`）: 生成直後の関数オブジェクトは空の shape を持つことが保証できるため、init で 空 → +length → +name と直接遷移し、インラインスロットへ直接書くようにした。遷移できない場合（shape テーブル上限など）は従来どおり `_put` にフォールバックし、ディクショナリモードへの降格も含めて従来と同じ挙動になる。`baseFuncObject.init` を通る全ての関数種別（通常・メソッド・矢印・非同期・ジェネレータ・ネイティブ等）に効く。
2. **stash を作る関数の直接 enter**（`directEnterFunc`）: `enterFunc.exec` を `enter`＋pc 進行に分割し、`enterFuncStashless.enter` と対にした。code[0] が `*enterFunc` のプログラムは `Program.directEnterFunc` として公開し、`callDirect` と `_newCall` の両方がインラインで enter を実行して pc=1 から再開する。stash を作る関数への呼び出しごとに、インターフェースディスパッチと命令ディスパッチが1回ずつ減る。

どちらも一般的な高速化で、ベンチマーク専用の最適化はない。観測可能な意味論は新規テスト（`jswani/tests/closure_fastpath_test.go`、`jswani/closure_direct_internal_test.go`）で固定した: length/name のディスクリプタと own 名の順序（未実体の "prototype" が stringKeys で先頭に報告される従来の癖を含む）、prototype の遅延生成、length/name の再定義、矢印関数とメソッドが own "prototype" を持たないこと、カウンタファクトリ、引数の過不足、arguments オブジェクト、stash を作る関数内での direct eval、再帰、stash を作るコンストラクタへの `new`、ループ内 `let` の反復ごとバインディング、デフォルト／残余パラメータ。

## 結果（このVM、交互計測、benchtime=3x、中央値）

| 系列 | jswani main | jswani 本PR | go-quickjs インタプリタ |
|---|---:|---:|---:|
| 対決（compare） | 1,262 ms（3ラウンド） | 1,136 ms（5ラウンド） | 655〜672 ms |
| セクション合計（jswani 単体） | 1,266 ms | 1,034 ms | — |

セクション別（jswani 単体）: (1) 57→44ms、(2) 433→397ms、(3) 137→126ms、(4) 639→514ms。高速 init だけでも、jswani 単体系列では全体が 1,398→1,079 ms になった（直接 enter 投入前の計測）。

**判定: 勝利には届かなかった。** 差は 1.88倍 → 約1.73倍まで縮まったが、インタプリタが依然明確に速い。

## 残差

残りは集中した無駄ではなく拡散している:

- クロージャごとの関数オブジェクト（240B）と活性化ごとの stash は意味論上必要な確保で、GC 圧力（mallocgc、スキャン、ライトバリア）はプロファイルの約2割を占め続ける。これを縮めるにはオブジェクト／stash のレイアウト再設計が必要で、エンジン全体に影響する。
- 小さいクロージャ本体は数命令しか実行しないため、呼び出しごとのディスパッチ単価が支配的になる。これは AsyncPromise（Issue #144）が行き着いたのと同じ壁で、Recursive とも共通する。

## 検証

- ミューテーションテスト（復元はバックアップコピー）: `initLengthNameSlots` の length/name スロット値の入替 → 検出。shape 遷移順序の入替（name を先に） → 検出。`callDirect` の directEnterFunc 分岐から `enterFuncObject` を除去 → 検出。なお `vm.pc = 1` の代入を重複させる変異は no-op で当然に生存したため、検出とは数えずその旨を記録する。
- `go vet ./...`、`go test -short ./...`、Test262 を含むフル `go test ./jswani`、新規テストと比較経路テストの race: すべて合格。
- 全19ベンチ退行チェック（当初悪化に見えた4本は交互再計測）: 再現性のある退行なし。Mandelbrot と StringLarge はインタプリタへの勝利圏を維持（スポット確認で StringLarge は2ラウンドとも勝利、Mandelbrot は1勝1敗で main での僅差の範囲内）。
