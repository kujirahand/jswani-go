# 修正: `constructor` ゲッターが例外を投げる Promise の await（Issue #10）

[English version](await-throwing-constructor.md)

## バグ

`constructor` プロパティが例外を投げるゲッターである Promise を
await すると、async 関数が reject されるのではなく、スクリプト
全体が落ちていた:

```js
var p = Promise.resolve(42);
Object.defineProperty(p, 'constructor', { get: function() { throw new Error('boom'); } });
async function f() { var v = await p; return v; }
f().then(function(v){ console.log('fulfilled', v); }, function(e){ console.log('rejected:', e.message); });
console.log('end of script');
```

- Node.js: `end of script` を表示し、続いて `rejected: boom`。
- jswani（修正前）: エラーが抜けてスクリプトが終了した
  （`Error: boom`、exit 1）。rejection ハンドラは動かず、
  `await` を囲む `try/catch` でも捕捉できなかった。

## 原因

`PromiseResolve` は Promise の `constructor` を読む。
`jswani/func.go` の `asyncRunner.step` が `Runtime.promiseResolve`
を無防備に呼んでいたため、その読み取りの例外が Go の panic として
ジョブの外へ伝播していた。async ジェネレータは無事だった:
`Runtime.awaitValue` が同じ呼び出しを既に守っていたためである。

## 修正

- `jswani/asyncgen.go` に `Runtime.tryPromiseResolve` を追加した:
  `promiseResolve(%Promise%, v)` を `vm.try` の中で実行し、例外を
  伝播させずに返す。`awaitValue` もこれを使うようになった
  （挙動は不変）。
- `asyncRunner.step` がこれを使い、エラー時は `ar.onRejected` を
  同期的に呼ぶ。これによりエラーは `await` の位置で async 関数内へ
  投げ入れられ、囲む `try/catch` で捕捉でき、そうでなければ関数の
  Promise が reject される。reaction の `asyncRunner: ar` フィールド
  （async スタック捕捉が依存している）は維持した。
- `Array.fromAsync`（`jswani/builtin_array.go` の
  `fromAsyncState.await`）にも同じ無防備な Await パターンがあった
  ため同様に直し、エラーを `onRejected` コールバックへ
  `pcap.try` の保護のもとで送るようにした（非同期の rejection
  経路と同じ保護である）。マップされた値の場合は `closeAndReject`
  になるため、Node.js と同様に元のイテレータが閉じられる。
  従来はこのケースではイテレータを閉じずに reject していた。
  なお、その閉じる処理でイテレータの `return()` が投げても、
  元の rejection 理由は置き換わらない。

## テスト

新規ファイル `jswani/tests/await_constructor_test.go`:

- Issue の再現（reject され、スクリプトが続く）。
- async 関数内の `try/catch` で捕捉できること。先行する `await` の
  後でも同様であること。
- async アロー関数と async メソッドでも同様に reject されること。
- `Array.fromAsync`: 例外を投げる constructor を持つ要素が reject
  されること、およびマップ関数がそれを返すと元のイテレータが
  閉じられること。

ミューテーションチェック: `asyncRunner.step` のガードを外すと
最初の4テストが失敗し、`fromAsyncState.await` のガードを外すと
イテレータを閉じるテストが失敗する。
