# モジュール評価エラーの同一性（Issue #193）

[English version](module-eval-error-identity-193.md)

Issue #192 の Opus レビューからのフォローアップ。モジュールが失敗したとき、`Evaluate` が返す promise が、投げられた値そのもので reject されていなかった。いくつかの箇所がエラーを `Runtime.ToValue` で変換していたが、`ToValue` には `*Exception` の case がないため、Go の構造体を新しい reflect オブジェクトで包んでしまっていた。reject 理由はそのラッパーになり、見た目はエラーらしく表示されるものの、投げられたオブジェクトではない。そのため、投げた値との `===` や、別の importer が観測する理由同士の `===` が成り立たず、仕様の `[[EvaluationError]]` の意味論に反していた。

## 修正

- 新しいヘルパー `evaluationErrorReason` が、評価エラーを「報告すべき JS 値」に戻す。`*Exception` はその `val` になり、それ以外は `Runtime.ToValue` を通す（`Value` や `*Object` はそのまま返る）。評価エラーを promise の reject に変える全箇所で使う：`CyclicModuleRecordEvaluate` の2つの reject、`asyncModuleExecutionRejected`、`continueDynamicImport` の2つの reject、`SourceTextModuleRecord.Instantiate` のインスタンス化失敗時の reject。
- `executeAsyncModule` は `NewPromise` の reject をそのまま `ExecuteModule` に渡さなくなった。その reject は引数を `ToValue` で変換するため、`*Exception` の引数が `asyncModuleExecutionRejected` に届く前にラッパーになっていた。今は reject をクロージャで包み、先に `evaluationErrorReason` で変換する。
- `storedEvaluationError` は保存された `Value` を `Export()` しなくなった。Export すると reflect ラッパーが生の Go error に剥がれ、それを戻すと別のラッパーができてしまう。保存された `Value` は常に `&Exception{val: v}` になり、再評価の伝播をまたいでも値が保たれる。
- `innerModuleEvaluation` の非 cyclic 分岐は、panic しうる `p.Result().Export().(error)` の型アサーションの代わりに `storedEvaluationError(p.Result())` を使う。

## Go 利用者への影響

評価 promise の `Result()` は、投げられた JS 値そのものになった。`Result().Export().(*Exception)` で Go のエラーを取り出していたコードは、値から変換する必要がある（パッケージ内のテストは `vm.exceptionFromValue` を使用）。既存テスト3件と Test262 のモジュールランナーをこの形に合わせた。検証内容自体は変えていない。

## テスト

回帰テスト `TestModuleEvalErrorIdentity` は4つのサブテストを持つ：エントリモジュールが投げる、静的依存が投げる、非同期依存が投げる、dynamic import（dynamic import のケースは promise 機構が例外を戻すため従来から通っていた。ガードとして残す）。`*Exception` の unwrap を取り除くミューテーションでは、4件中3件が落ちる。

既知の残件：ホスト側（モジュール評価の外）ですでにラッパー化されてエンジンに届いた reject 理由は、そのラッパーのままになる。対象はモジュール評価自身が生む値のみ。
