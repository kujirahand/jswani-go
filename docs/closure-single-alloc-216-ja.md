# Closure 単一確保化スパイク（Issue #216）— 実装・計測のうえ不採用

[English version](closure-single-alloc-216.md)

## 目的

クローズ済み総括 Issue #205 の提案3: クロージャとその捕捉変数を共割り当てし、「クロージャ＋stash で 2 malloc」を **1 malloc** にする。捕捉変数は関数オブジェクト側のインライン配列に持つ（QuickJS の形）。これは PR #149 で不採用になった S3（コンパイラの適格性パスによる読み取り専用キャプチャの値渡しコピー）とは別物で、クロージャごとのコピーもコンパイラ解析パスも、stash 常駐変数の変更も行わない。

事前基準（実装前に Issue #216 に明記）: Closure 交互計測の中央値で **-8% 以上**、allocs/op **20% 以上削減**、B/op 増加 **+5% 以内**、フルテスト（Test262 含む）合格、`go vet` クリーン、他ベンチで再現性のある退行なし。**すべて**満たす場合のみ採用。

## 出発点のプロファイル（main f524e4b、このVM、Go 1.27.3）

`BenchmarkClosure`（benchmarks/）: **3,076,5xx allocs/op、533.5 MB/op**。

| 箇所 | alloc_objects（サンプル） | alloc_space |
|---|---:|---:|
| `Runtime.newFunc` | 1,762,259（59.02%） | 349.6 MB（69.37%） |
| `allocStash` | 1,191,621（39.91%） | 142.0 MB（28.18%） |
| — `enterFunc.enter` 経由 | cum 794,261 | cum 93.5 MB |
| — `enterBlock.exec` 経由 | cum 397,360 | cum 48.5 MB |

合計で確保の 99.9%。サイズ実測: `Object` 32B、`funcObjectAlloc` 200B（208Bクラス）、`stash` 88B、`stashInl2` 120B（128Bクラス）。構造上の注意: 素の関数オブジェクトは既に単一確保（Object と関数が共割り当て）で、stash はクロージャ生成時ではなく**活性化時**（`enterFunc` / `enterBlock`）に別途確保される。つまり「2 malloc」は活性化と生成にまたがるペアである。

スパイク前の上限見積り: GOGC=800 と既定の交互計測（各5回、このVM）で中央値 1011ms → 940ms、GC サイクル全体でも約7%。さらに S3 は確保を31%削って再計測 -3.3% だった実績がある。

## スパイク設計（Claude Code Opus が実装、ブランチ `perf/r2-closure-alloc`、コミット ade40fd）

stash の遅延実体化:

- `enterFunc`（非 extensible・名前なし・余分な引数なし）と名前なし `enterBlock` は**保留 stash** を作る: ヘッダは vm 内プール（128スロット）、値は vm の事前確保バッファに置き、LIFO 規律で管理する。ヒープ確保はゼロ。
- 最初の捕捉時（`vm.stash` を関数オブジェクトへ格納する全箇所、`captureStash`/`heapStash` 経由）に、保留 stash を**捕捉する関数オブジェクト自身の確保の中へ**実体化する。以後、保留ヘッダは実体化コピーへ転送し値を共有するため、実行中の活性化とクロージャは従来どおり全バインディングを共有する。後続の捕捉はそれを再利用する。
- 捕捉されなかった保留 stash は、確保されることなく解放される。
- 従来の即時 `allocStash` へフォールバック: 名前付き／extensible スコープ（eval・`with`）、余分な引数、`enterFunc1`、`enterFuncBody`、`enterCatchBlock`、`copyStash`、モジュールコード。ジェネレータ／非同期は `vm.suspend` で実体化。マップ付き `arguments` と保留値への ref は実体化時に向け直す。
- 代償: `stash` は 88 → 96B に増加。ホットパス（`pushCtx`、`popCtx`、`pushTryFrame`）に小さな管理分岐が追加。vm あたり約28KB のバッファ。

## 結果

| 指標 | base f524e4b | スパイク | 判定 |
|---|---:|---:|---|
| allocs/op | 3,076,537 | 1,720,537 | **-44.1%** ✓ |
| B/op | 533.5 MB | 550.8 MB | +3.25% ✓（+5% 以内） |
| Closure 時間、Mac（下記） | 295.6 ms | 302.3 ms | **+2.3%** ✗（基準 -8%） |
| Closure 時間、VM | 約1132 ms | 約1249 ms | 悪化（ノイズ大、同方向） |

**Mac A/B（kujiramac、arm64、go1.27.3、交互、benchtime=1x、7ラウンド、中央値）** — VM の数値はコードレイアウト（randlayout）と負荷で ±10% 揺れるため、定めにより Mac の数字で判定する: base 295.6ms 対 スパイク 302.3ms、**+2.3% の悪化**で、ペア比較でも一貫して base 以上だった。Mac でのスポット確認（3ラウンド、中央値）: Recursive +1.5%、AsyncPromise +2.9%、BinaryTrees +1.1% で、波及効果もなし。

スパイク状態の正しさ:

- 新規意味論テスト（`jswani/tests/closure_single_alloc_test.go`、8グループ: 共有可変状態、ブロック／ループ、再帰、例外、入れ子呼び出し、マップ付き arguments、ジェネレータ、非同期）と内部の確保テスト（`TestPendingStashCoAlloc`）: 合格。
- Test262（`TestTC39`、全データ）: 合格。
- 新規／内部テストの `-race -short`: 合格。`go vet ./jswani`: クリーン。
- **ただし** フル `go test ./jswani` では、base で合格するガードテストがちょうど2件失敗する: `TestContextFieldsAllSaved`（スパイクの保留 stash 状態がコンテキスト保存／復元の完全性契約に含まれていない）と `TestReprGuardValueAssertions`（表現型スイッチ 80 > 上限 79）。採用には両方の修正が必要だった。
- ミューテーションテスト（復元は cp バックアップから）: `heapStash` の値コピーを落とす mutant — 新規テスト両パッケージで検出。実体化後の `s.values = n.values` 共有を落とす mutant — 内部テストでは生存したが `jswani/tests` で検出。
- 実装者が挙げレビューでも未解決のリスクとして確認: `vm.stash` を長期保持する未監査の箇所があればプールの再利用データを黙って読む。ホストレベルの panic で失われたプールスロットは回収されない。アロー関数は共割り当ての対象外。

## 結論: 不採用

確保削減の目標は達成し超過した（allocs -44.1%）が、Closure は**遅くなった**（Mac で +2.3%）。malloc/GC の節約は、実体化コピー、より大きな関数確保（捕捉する関数が stash を抱える: B/op +3.25%、スキャン対象バイト増）、呼び出し経路のプール管理で相殺され尽くした。スパイク前の上限見積り（GC サイクル全体で約7%）と一致し、S3 のパターンをより大きな規模で繰り返した形である。確保回数そのものはもはや Closure の律速ではなく、残るのは呼び出しディスパッチと活性化あたりの残作業である。ブランチ `perf/r2-closure-alloc`（スパイクコミット ade40fd と本記録）は参照用に残し、マージも PR 作成もしない。再挑戦には確保回数とは別のレバー（関数確保自体の縮小、ディスパッチ単価の削減など）が必要で、その出発点は本記録である。
