# 修正: async メソッドと AsyncFunction / GeneratorFunction コンストラクタのプロトタイプ (Issue #11)

[English version](async-method-prototype.md)

## バグ

- async メソッド(オブジェクトリテラル、クラスのインスタンスメソッド、
  static メソッド、計算名メソッド)の `[[Prototype]]` が
  `%AsyncFunction.prototype%` になっていませんでした。

  ```js
  Object.getPrototypeOf(({ async om(){} }).om) === Object.getPrototypeOf(async function(){})
  // Node.js: true、jswani(修正前): false
  ```

- `AsyncFunction` と `GeneratorFunction` コンストラクタの `[[Prototype]]` が
  `%Function%` ではありませんでした。(`AsyncGeneratorFunction` は既に正しい
  実装でした。)

## 修正

1. `jswani/runtime.go` の `Runtime.newAsyncMethod` で、`newAsyncFunc` と同様に
   `f.prototype = r.getAsyncFunctionPrototype()` を設定。
2. `jswani/builtin_function.go` の `createAsyncFunction` で
   `o.prototype = r.getFunction()` を設定。
3. `jswani/builtin_function.go` の `createGeneratorFunction` で、
   `createAsyncGeneratorFunction` と同様に `o.prototype = r.getFunction()` を設定。

また、`jswani/tc39_test.go` のスキップリストから Test262 の
`test/built-ins/AsyncFunction/AsyncFunction-is-subclass.js` を削除しました。

## テスト

新規ファイル `jswani/tests/async_method_proto_test.go`:

- オブジェクトリテラル、クラスのインスタンス/static、計算名の async メソッドが
  `%AsyncFunction.prototype%` をプロトタイプに持つこと。
- async メソッドが `instanceof Function` であること。
- 回帰ガード: async 関数宣言と async アロー関数、bind した async
  メソッド、`AsyncFunction` コンストラクタ経由で作った関数。
- `AsyncFunction`、`GeneratorFunction`、`AsyncGeneratorFunction` コンストラクタの
  `Object.getPrototypeOf` が `Function` であること。
