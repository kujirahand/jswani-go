# モジュール評価の残件2件（Issue #192）

[English version](module-eval-followups-192.md)

PR #189（Issue #181 第6弾）の Opus レビューで見つかった、モジュール評価の既存の仕様逸脱2件と、その修正の記録です。

## 1. 非ルート循環メンバーの評価が CycleRoot へ切り替わらなかった

仕様では `CyclicModuleRecord.Evaluate` は、モジュールが評価中／非同期評価中の循環の一部である場合 `module.[[CycleRoot]]` で評価を進め、返る Promise は循環ルートの top-level capability になります。実装はメンバー自身の capability を新規に作っており、そのメンバーのインスタンスが既に存在し自身の `asyncEvaluation` が 0 だったため、循環ルートのトップレベル await が完了する前に即座に解決してしまいました。そのようなメンバーへの dynamic import が早く解決しすぎる問題です。

修正: `CyclicModuleRecordEvaluate` が capability を作る前に、そのレコードのインスタンスの `cycleRoot` が別のモジュールを指していないかを確認し、指していれば循環ルートのレコードの評価へ委譲するようにしました。

## 2. 拒否された非同期モジュールの asyncEvaluation が残っていた

仕様の `AsyncModuleExecutionRejected` は `[[AsyncEvaluation]]` を false にしますが、`asyncModuleExecutionRejected` は `state.asyncEvaluation[c]` をクリアしていませんでした。そのため、後からそのモジュールに依存するモジュール（直接、またはその循環メンバーの cycle-root フォールバック経由）を評価すると、完了済みのモジュールを非同期依存として数え続けて評価が永遠に完了しませんでした（dynamic import のハング）。

修正:

- `asyncModuleExecutionRejected` が `state.asyncEvaluation[c] = 0` をクリアするようにしました（fulfilled 側と同じ扱い）。
- `innerModuleEvaluation` が保存済みの `[[EvaluationError]]` を伝播するようにしました（新しい `storedEvaluationError` ヘルパーで変換）。黙って成功扱いにはしません。仕様がエラーを返す3か所すべてが対象です:
  - インスタンス化済みモジュールへの早期 return
  - Evaluated 済みの依存先モジュール
  - cycle root に置き換えた依存先（ルート側の保存エラーを返す）

なお、この修正の初版への Opus レビューで、asyncEvaluation のクリアだけでは循環ルートのケースが「ハング」から「誤った成功」に変わるだけだという指摘がありました。上のエラー確認が仕様上の仕組みであり、クリアは無害な補完として残しています。

## 回帰テスト

`jswani/modules_cycle_root_test.go`:

- `TestModuleEvaluateNonRootCycleMemberWaitsForRoot` — 非ルート循環メンバーの評価が、ルートのゲート付きトップレベル await が完了するまで pending のままで、その後 fulfill される。
- `TestModuleRejectedAsyncDependencyDoesNotHangLaterEvaluation` — 拒否された非同期モジュールの後からの依存側が、ハングせず元のエラーで reject される。
- `TestModuleRejectedCycleRootDoesNotHangLaterEvaluation` — 拒否された循環の実行済みメンバーへの後からの依存側が、ルートを待ち続けず、ルートのエラーで reject される。
- `TestModuleEvaluateRejectedModuleDirectlyRejects` — 拒否済みモジュールへの直接の Evaluate と、拒否された循環の非ルートメンバーへの Evaluate が、保存済みエラーで reject される。

ミューテーション確認: cycle-root 委譲の無効化、拒否時の asyncEvaluation クリアの除去、エラー伝播の各ポイントの無効化は、それぞれ対応するテストを失敗させることを確認済みです。
