# Promise／非同期経路の高速化（Issue #144）

[English version](async-promise-144.md)

## 目標

Mandelbrot（Issue #139 で勝利済み）、StringLarge（Issue #141、PR #142 で対応中）に次いで go-quickjs **インタプリタ（JITなし）** との差が小さい **AsyncPromise** で勝つこと。

## 出発点（このVM、linux/amd64、Go 1.27.3、main 2c1fd18 で実測）

- benchmarks/compare（benchtime=1x）: jswani 1051.8 ms/op vs go-quickjs インタプリタ 686.3 ms/op = **1.53倍差**。
- 6,784,171 allocs/op、660 MB/op とアロケーション支配。CPUプロファイルでは GC／アロケーション関連が約35%。
- セクション別（5倍スケール計測の1/5）: S1 await連鎖 ≈352ms、S2 thenチェーン ≈223ms、S3 Promise.all ≈384ms、S4 Promise.race ≈116ms。無駄は Promise／非同期経路全体に分布している。

## プロファイルで特定した jswani 固有の無駄

1. **yield のたびに保存コンテキストを使い捨てていた**: generator の step() が suspend の前に `g.ctx` をゼロ値へ戻し、vm.suspend が stack/try/iter/ref のコピーを毎回新規確保していた。fusedTmp/slotGen も suspend のたびに新規コピー。
2. **ジョブキューがクロージャ列だった**: 反応ジョブごとに「ジョブのクロージャ＋vm.try 用クロージャ＋可変長引数スライス」が確保され、alloc プロファイル最大級のサイトだった。
3. **Promise コンビネータが要素ごとに JS から見える呼び出しをしていた**: all/race（と any/allSettled の resolve）がコンストラクタの resolve と各要素の then をフル JS 呼び出し機械経由で呼び、all は要素ごとにネイティブ関数オブジェクトを生成していた。
4. **pending 反応スライスが Promise ごとに確保され**、then() のハンドラはメソッド値（ハンドラごとにヒープ確保）として保持されていた。

## 変更内容

- `vm.suspend` が保存バッファの長さを常に正しく設定する（再充填しないバッファは切り詰める）ようにし、generator の step() は保存コンテキストをゼロ化しない。これによりバッファの容量が yield/await をまたいで再利用される。
- ジョブキューを値構造体 `[]promiseJob` に変更。反応ジョブは反応と引数を直接持ち、thenable ジョブ（稀）はクロージャの代わりに必要なフィールドを持つ。新設の `vm.tryCall` で、呼び出し側のクロージャなしにジョブコールバックを実行する。
- `jobCallback` が呼び出し可能オブジェクト（`*Object`）を直接保持できるようにし（performPromiseThen がオブジェクトハンドラで使用）、呼び出し可能体は実行時に解決する。then() ごとにメソッド値を生成しない。
- `Promise` が pending 反応の最初の1件分のバッキングを内蔵し、最も一般的な「pending 中に1回だけ接続」ケースでスライス確保をしない。
- コンビネータ高速経路: コンストラクタが組み込み `Promise` で、その `resolve` プロパティが組み込み関数のままで、要素が「素の Promise」（組み込みプロトタイプ、own の `then`/`constructor` なし、`Promise.prototype` の `then`/`constructor` が組み込みのまま）の場合に限り、all と race は内部反応を直接接続し、全コンビネータは `Runtime.promiseResolve` を直接呼ぶ。サブクラス、`Promise.resolve` の上書き、`Promise.prototype.then` の差し替え、own `then`、thenable 等のいずれかがある場合は従来の汎用経路へフォールバックし、観測可能な検索・呼び出し順序は従来と同一に保つ。

## 結果（このVM、交互計測、benchtime=3x、中央値）

| | 変更前 (main) | 変更後 | go-quickjs インタプリタ |
|---|---:|---:|---:|
| ms/op | 1157 | 927（対決ラウンドでは 954） | 724 |
| allocs/op | 6,784,392 | 4,863,143 | 5,217,965 |
| B/op | 660 MB | 546 MB | 448 MB |

- main 比では **時間 0.80倍、アロケーション −28%**。
- go-quickjs インタプリタ比では差が 1.53倍 → **約1.3倍まで縮小したが、勝利には届かなかった**。結果文字列 `9180000:22480994:162490265:11113382` は一致。
- 残差はアロケーション数ではない（jswani の方が go-quickjs より allocs は少ない）。多数の小さい JS 関数本体（ハンドラ、executor、非同期関数の本体）を実行する1回あたりのコストであり、Recursive ベンチで測れる呼び出し／ディスパッチの壁（2.1倍）と同じもの。ここを詰めるには呼び出し経路自体の低コスト化が必要で、別のプロジェクトになる。

## 退行チェック

全19ベンチを再計測。大きく悪化して見えた2件（NSieve、JSON）は交互再計測で main と同等（中央値で約1%以内＝VMノイズ）と確認。Mandelbrot のインタプリタへの勝利は維持。StringLarge は main 比で不変（#142 の作業とは別）。StringOps と Closure は単発計測で改善したが、交互計測ではノイズ範囲。

## ミューテーションテスト

4件全検出（復元はバックアップコピー）:

1. `plainPromise` の own プロパティチェック除去 → `TestPromiseCombinatorOwnThen` が失敗。
2. ジョブキューの LIFO 化 → `TestPromiseJobOrderPreserved` が失敗。
3. `vm.suspend` の try スタック切り詰め除去 → ジェネレータ／非同期テストがハング（古い try フレームでループ）。タイムアウトで検出。
4. Promise.all 高速経路の reject 反応の capability 落とし → `TestPromiseAllFastPathBasic` が失敗。

新規テストは `jswani/tests/promise_fastpath_test.go`。`Promise.prototype.then` 差し替え、`Promise.resolve` 上書き、Promise サブクラス（species）、own `then`、thenable 解決、ジョブ順序、try の深さが変わる suspend をまたぐ try/finally の経路（変異3の属するクラス）などを固定している。

## 検証

- `go vet ./...`、`go test -short ./...`: 合格。
- Test262（ピン留めスイート）を含むフル `go test ./jswani`: 合格。
- 新規＋既存の Promise／ジェネレータテストの race 検出: 合格。

## 実装モデルの分担

設計・実装・計測・検証は本タスクの担当エージェントが直接実施し、外部コーディングモデルへの委任は行わなかった。
