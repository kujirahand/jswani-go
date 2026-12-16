# catch 可能な中断と段階的エスカレーション（Issue #814）

[English version](interrupt-catchable-814.md)

## 問題

ホスト（asagao-browser）はページのジョブをウォッチドッグの下で実行する。ジョブが時間制限を超えるとホストは `Runtime.Interrupt` を呼び、中断は catch 不能な `InterruptedError` として上がる。VM は Go の panic で巻き戻るため、JavaScript の `catch` / `finally` は通常の形では走らない。本 Issue で先行して入れた finally のみ伝播により、巻き戻し中に `finally` は実行されるようになり、スケジューラ式の後片付けには足りるが、実 React 18 はそれでも復帰しない。ReactDOM は `executionContext` の復元を `do { try { workLoop } catch { handleError } } while (true)` ループの後の直通文で行っており、復旧には中断が `catch` ブロックへ届くことが必要だからである。

`Interrupt` 自体を catch 可能にすることはできない。その catch 不能という契約は確立されテストでも固定されている（JS の `try/catch` ループの中で割り込むホスト関数でも、Go 側には `InterruptedError` が届かなければならない）。そこで catch 可能な形は、段階的エスカレーション付きの opt-in な別 API とする。

## 設計

### 新 API: `Runtime.InterruptCatchable(v)`

エスカレーションはジョブ単位で段階を持つ。段階状態は VM が保持し、`ClearInterrupt()` と、最外の Go 呼び出し元へ制御が戻る時点（`leave` / `leaveAbrupt`。エンジンが見える唯一のジョブ境界）でリセットされる。1つのランタイムで複数ジョブを回すホスト（asagao）は、既にジョブ毎に `ClearInterrupt()` を呼んでいる。

1. **Soft（1回目の `InterruptCatchable`）**: 中断は catch 可能な JavaScript 例外として届く。`name` が `"InterruptError"`、`message` が中断値を文字列化したものを持つ `Error` インスタンスである。`catch` と `finally` は通常の例外意味論で走る。例外が catch されずに Go 境界やスタックの底へ伝播した場合は、Go 呼び出し元には通常の `*Exception` ではなく元の `*InterruptedError` が届くため、既存のホスト側エラー処理は変わらない。
2. **Hard（2回目の `InterruptCatchable`、または soft 中断が伝播中／catch 済みの間の通常 `Interrupt`）**: 中断は catch 不能になり、先行プロトタイプの finally のみ伝播になる。Go 呼び出し元には `*InterruptedError` が届く。
3. **Fatal（hard 中断の巻き戻し中の追加の中断要求）**: 即時 panic し、`finally` は放棄される。`finally` 自体が終わらない場合の fail-safe である。

`catch` / `finally` の中から新しい例外が投げられた場合は soft 中断を supersede する（通常の JS 意味論）。ただしエスカレーション自体はリセットされない。「soft 中断は既に1回届いた」という事実はジョブ境界まで保持され、自前の例外を投げて soft 段階を取り直すことはできない。

一方で hard 中断は通常の JS 例外ではなく、`finally` ブロック内の abrupt completion では破棄できない。`finally` から新しい例外が投げられた場合はそれを破棄して中断の巻き戻しを継続し、`return` / `break` / `continue` で `try` を抜けようとした場合は握り潰さず中断を再送出する（soft 段階と通常の例外では、これらは通常の JS 意味論のままである）。これがないと、`finally { return ...; }` 1つでホストの abort が完全に取り消されてしまう。

配送前に蓄積した要求は強さを失わない。ジョブがセーフポイントへ到達できない間（例: ネイティブ Go 関数の中で止まっていてホストの段階タイマーが発火し続ける間）に複数の `InterruptCatchable` が届いた場合、次のセーフポイントでの配送は soft ではなく直接 hard になる。また保留中の要求はジョブ境界での段階リセットを生き延びる。要求が保留中の間はリセットがスキップされ、実行が戻る直前に発行された要求も、その蓄積数とともに次の実行へ配送される。

soft エラーの `name` は `[[Set]]` による代入ではなくエラーオブジェクトの own データプロパティとして定義する。そのため、中断の構築中にページ側が仕掛けた setter が呼ばれることはない。

### なぜ識別可能なエラーにするか

届ける値は `name === "InterruptError"` を持つ `Error` である。ライブラリ側が識別する必要はない（React の復旧は、投げられた値をすべて一様に扱うからこそ成立する）。一方でホスト・テスト・ページスクリプトは、ウォッチドッグの中断と本物のバグを区別できる必要があり、匿名の `Error` では不可能になる。識別はあくまで助言的なもので、エンジン内部が名前を信頼することはない（ページ側は偽装できる）。握り潰しへの防御は名前ではなく hard 段階が担う。

### 通常の `Interrupt` は不変

`Interrupt(v)` の契約は維持する。catch 不能で、巻き戻し中に `finally` は実行され（`runtime.go` の finally 伝播の注記参照）、2回目の中断で巻き戻しを放棄する。メモリ制限のウォッチドッグは引き続きこちらを使う。メモリはプロセス全体の資源であり、メモリ中断を catch して確保を続けさせるとホスト全体の OOM を招く。またメモリ側の判定は（中断前に GC して確認するため）既に精密であり、「遅いが復旧中」と「止まっている」を区別できない時間制限とは事情が違う。

### ホスト側の段階化（asagao-browser）

ジョブ毎の時間ウォッチドッグは、制限 `L`（既定5秒）に対して3段階のタイマーになる。

| 段階 | 時刻 | 動作 |
|---|---|---|
| soft | `L` | `InterruptCatchable("time limit exceeded")` |
| hard | `L + L` | 再度 `InterruptCatchable`（VM が hard へエスカレーション） |
| fatal | `L + L + min(1s, L)` | 再度 `InterruptCatchable`（VM が fatal へエスカレーション） |

soft の猶予を `L` と同じにするのは、ライブラリのエラー処理と再試行レンダー自体が秒単位かかり得るためで、短い猶予（例: 1秒）では正当な復旧を途中で殺し、元のバグを再現してしまう。hard の猶予は、hard な巻き戻しは速く完了する前提なので短い。fatal 段階はそれが完了しない場合にのみ発火する。したがって1ジョブの最悪時間は `2L + min(1s, L)`（既定で11秒）に bounded で、`L` を超える時間を消費するのは soft 中断を catch して走り続けるジョブだけである。段階タイマーはジョブ毎の guard に属し、ジョブ終了時に解除されるため、前のジョブの段階が次のジョブに発火することはない。

## 制限事項

- 中断は JS のセーフポイントでのみ検出される。ネイティブ Go（ホスト）関数の中で止まったジョブは、従来どおりどの段階でも中断できない。
- catch された soft 中断は、設計上ジョブの戻り値には現れない。代わりにホストが段階遷移をログに残す。
