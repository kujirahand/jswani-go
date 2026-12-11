# Async Generators と Async Iteration — 設計 (Issue #3)

## 背景

jswani(goja/sobek のフォーク)は、同期ジェネレータ、async 関数、`for await...of` をサポートしています。一方、`async function*` はコンパイル時に拒否されます。`compiler_expr.go:1754` が "Async generators are not supported yet" を発生させます。Test262 のカバレッジは `jswani/tc39_test.go` の次の 2 点で制限されています。`async-iteration` フィーチャのブラックリストと、約 40 件のスキップリストのエントリです。本ドキュメントでは既存コードの対応関係を整理し、ジェネレータの suspend/resume コアを再利用して、3 段階の PR で async generator を追加する方法を説明します。

---

## 1. 現状マップ

### 1.1 パーサ / AST — 対応済み
- **AST フラグ:** `ast.FunctionLiteral`(`ast/node.go:164`)は `Async, Generator bool` を持ちます。アロー関数は `Async` のみを持ちます。
- **宣言と式:** `parser/statement.go:245 parseFunction(declaration, async, start)` は、`function` の後に `*` があると `Generator` を設定します。
  - そのため `async function* f(){}` は、宣言、式、`export default` のいずれでも、すでに両方のフラグが設定された状態でパースされます。
  - `allowAwait`/`allowYield` のスコープフラグは正しく設定されます。
- **オブジェクトリテラル:** `parser/expression.go:482-506` が `async *m(){}` を処理します(`generator = true` を設定します)。
- **クラス:** `parser/statement.go:398-459` が `async *m`、`static async *m`、`async *#m` を処理します。
  - `parseMethodDefinition(..., generator, async)` が両方のフラグを持つ FunctionLiteral を構築します。
- **`for await`:** パース(`parser/statement.go:699`)は `scope.inAsync` で制御されます。
  - `parseFunctionBlock(async, ...)` は async generator に対してもこのフラグを設定します。
  - パーサのテストは `parser/for_await_test.go` にあります。

**結論: パーサと AST の変更は不要です。** すべての失敗はコンパイラで起きています。

### 1.2 コンパイラ
- **ブロックしているチェック:** `compileFunctionLiteral`(`compiler_expr.go:1748`)は、`v.Async && v.Generator` のときに SyntaxError を投げます。すべての経路がここを通ります。
  - 宣言(`compiler.go:1335-1356`、`1534`)
  - 式(`compiler_expr.go:250`)
  - クラスメソッド(`compiler_expr.go:1994`。その後に `lit.typ = funcMethod`)
  - オブジェクトリテラルのメソッド

  これが、class/elements の `*-async-generator-*` テストがスキップされている理由です。
- **`compiledFunctionLiteral`**(`compiler_expr.go:116`)は `typ funcType` と `isAsync, isGenerator` を持ちます。
  - `isGenerator` が設定されている場合、`compile()` は引数と関数のセットアップの後に `yieldEmpty` を出力します(`compiler_expr.go:1541`)。
  - このマーカーが「開始時点での中断」ポイントです。
- **関数オブジェクトの生成:** `emitGetter`(`compiler_expr.go:1712`)がオペコードを選びます。`newAsyncFunc`、`newAsyncMethod`、`newAsyncArrowFunc`、`newGeneratorFunc`、`newGeneratorMethod`、`newFunc`、`newMethod` のいずれかです。
- **`yield` と `await`:**
  - `yield`(`compiler_expr.go:3637`)は `yield`、`yieldRes`、`yieldDelegate`、`yieldDelegateRes` のいずれかを出力します。式の結果が使われる場合は `*Res` 系が使われます。
  - `await`(`:3629`)は `await` を出力します。
- **`return`:** `compileReturnStatement`(`compiler_stmt.go:778`)は、引数を評価し、ループのイテレータを閉じ(`emitIterClose(b.async)`)、外側の try ブロックに対して `leaveTry` を実行してから `ret` を出力します。await は一切行いません。
- **`for await`:** `compiler_stmt.go:412 compileLabeledForInOfStatement(..., async, ...)` は次を出力します。
  - `iterateAsyncP`
  - `asyncIterNext`(`next` を呼び出し、`await` をプッシュします)
  - `asyncIterStep(jmp)`
  - 終了時に `asyncIterClose(jmp)` + `checkObjectP`(`emitIterClose`、`compiler_stmt.go:516`)

  これは `await` マーカーだけに依存しているため、**async generator の本体内でも変更なしで動作します**。

### 1.3 VM の suspend/resume(ジェネレータと async 関数で共有)
- **`yieldMarker`**(`func.go:22`)は命令であり、同時に Value でもあります。
  - その `resultType` は `resultNormal`、`resultYield`、`resultYieldRes`、`resultYieldDelegate`、`resultYieldDelegateRes`、`resultAwait` のいずれかです。
  - `(*yieldMarker).exec`(`vm.go:6355`)は `vm.pc = -vm.pc` を設定して実行ループを停止し、自身をプッシュします。
- **`generator`**(`func.go:752`)は `ctx execCtx`、`vm`、`returning Value`、保存済みのスタック長を保持します。
  - `enter()` / `step()`(`func.go:808`)は VM が停止するまで実行します。スタックの先頭が `yieldMarker` なら、`step()` はオペランドをポップし、`vm.suspend(&g.ctx, ...)` を呼び出して `(value, resultType, ex)` を返します。
  - `next(v)` / `nextThrow(v)`(`func.go:906-928`)は `enterNext()` を呼び、その中で `vm.resume(&g.ctx)` が実行されます。その後 `v` をプッシュするか `vm.handleThrow(v)` を呼び出し、`step()` を呼び出します。
  - **return の注入:** `g.returning` を設定し、`enterNextFinallyFrame()`(`func.go:772`)で最も内側の `finally` にジャンプして実行します。`step()` には別途「returning」ループがあります。このループは、再び yield または await する finally ブロックを処理し、最後に `(returning, resultNormal)` で終了します。
- **`generatorObject`**(`func.go:157`)は `gen`、`delegated *iteratorRecord`、`state generatorState` を保持します。
  - 状態: `genStateSuspendedStart`、`Executing`、`SuspendedYield`、`SuspendedYieldRes`、`Completed`。
  - `init()` は `yieldEmpty` までのプロローグを実行するため、引数のエラーは同期的に投げられます。
  - `next`、`throw`、`_return`(`func.go:1091-1196`)は、`g.delegated` を介して `yield*` を **Go で**処理します。委譲ループはバイトコードにコンパイルされません。
  - `_return` の末尾、`g.gen.returning = v` 以降が return 注入の手順です。
- **関数オブジェクト:**
  - 型: `generatorFuncObject` と `generatorMethodFuncObject`(`func.go:78-105`)。
  - 呼び出し経路: `generatorCall` / `generatorVmCall`(`func.go:1198`)。
  - コンストラクタは `runtime.go:591, 635`、オペコードは `vm.go:4219, 4263` にあります。

### 1.4 async 関数
- **型:** `asyncFuncObject`、`asyncMethodFuncObject`、`asyncArrowFuncObject`。それぞれの `asyncCall`/`asyncVmCall` は `asyncRunner`(`func.go:693`)を作成し、これが `generator` と `promiseCapability` を保持します。
- **実行:** `asyncRunner.start` は最初の `await` マーカーまで同期的に実行します。
  - `step(res, done, ex)` は、関数が完了したときに `promiseCap` を resolve または reject します。
  - `resultAwait` の場合は `r.promiseResolve(%Promise%, res)` を呼び出し、続けて `jobCallback{callback: ar.onFulfilled/onRejected}` を使って `addReactions` を呼び出します。
  - 仕様の PerformPromiseThen を undefined の capability で呼ぶ場合と同様に、派生 promise は作成されません。
  - `onFulfilled` は `gen.next(arg)` を、`onRejected` は `gen.nextThrow(reason)` を呼び出します。
- **async スタックトレース:** `vm.curAsyncRunner` と `promiseReaction.asyncRunner`(`vm.go:804 captureAsyncStack`)から供給されます。
- **ジョブキュー:** `Runtime.jobQueue []func()`(`runtime.go:216`)は `enqueuePromiseJob`(`builtin_promise.go:190`)によって充填されます。
  - `Runtime.leave()`(`runtime.go:3089`)は、最も外側の呼び出しが戻るときにこれを空にします。
  - `addReactions` は `asyncContextTracker.Grab()` も呼び出します。
- **既知のギャップ:** `asyncRunner.step` は `promiseResolve` を保護していません。await された promise の `constructor` ゲッターが例外を投げると、そのエラーは関数内に投げ込まれず、ジョブの外に漏れてしまいます。新しいコードはこれを処理する必要があります。§2.3 の共有ヘルパーを参照してください。

### 1.5 async イテレーションのヘルパー
- **`SymAsyncIterator`** は存在します(`builtin_symbol.go:6`)。**`%AsyncIteratorPrototype%` は存在しません**。`[Symbol.asyncIterator]() { return this }` を定義しているものはありません。
- **`Runtime.getAsyncIterator(obj)`**(`runtime.go:2914`)は `@@asyncIterator` を使用し、なければ `createAsyncFromSyncIterator`(`runtime.go:2923`)にフォールバックします。このフォールバックのラッパーは最小限です。
  - ラッパーオブジェクトは `return()` だけを持ち、値を受け取りません。
  - `next` はレコード内にのみ存在し、引数を無視します。
  - `throw` はありません。

  これは `for await` には十分ですが、値を渡して `throw` を呼び出す **`yield*` には不十分です**。
- **`Array.fromAsync`**(`builtin_array.go:1571`、`fromAsyncState`):
  - `getV` で `@@asyncIterator` を取得し、なければ `createAsyncFromSyncIterator` にフォールバックします。
  - 独自の Go レベルのヘルパー `fromAsyncState.await` でステップを進めます。これは `promiseResolve` + `performPromiseThen` を使います。
  - async generator が使えるようになれば、変更なしでそれを消費できます。

### 1.6 Test262 の制御(`jswani/tc39_test.go`)
- **フィーチャのブラックリスト:** `featuresBlackList` は `"async-iteration"` を含みます(175 行目)。`featuresBlackListExceptions`(205 行目)は `test/language/statements/for-await-of/` を再び有効にしています。
- **`skip(...)` のプレフィックス**(238-288 行目):
  - `"test/built-ins/Async"`。このプレフィックスは AsyncFunction、AsyncGeneratorFunction、AsyncGeneratorPrototype、AsyncIteratorPrototype、AsyncFromSyncIteratorPrototype も対象とします。これらのテストは `async function*(){}` を評価する `harness/hidden-constructors.js` を必要とするためです。
  - class/elements の `*-rs-static-async-generator-` プレフィックス 22 件
  - `eval-code/direct/async-gen-`
  - `module-code/export-default-asyncgenerator-declaration-binding.js`
  - `for-await-of/async-gen-`
  - `for-await-of/async-func-dstr-{const,let,var}-async-`
  - `for-await-of/let-{block,identifier}-with-newline.js`
- **`skipList` のエントリ**(59-92 行目、コメント "async generator" の下):
  - class/elements の privatename ファイル約 30 件
  - `switch/scope-lex-async-generator.js`
  - `private-async-generator-method-name.js`
  - `expressions/async-generator/name.js`
  - `optional-chaining/member-expression.js`

---

## 2. 設計

### 2.1 コンパイラ(`compiler_expr.go`、`compiler_stmt.go`、`compiler.go`)
1. `compileFunctionLiteral` の SyntaxError を削除します。
2. async generator スコープを追跡します。
   - コンパイラの `scope` 構造体に `asyncGenerator bool` を追加します(`compiler.go:~316`)。
   - `compiledFunctionLiteral.compile()` の `s.funcType = e.typ`(`compiler_expr.go:1339`)の隣で設定します: `s.asyncGenerator = e.isAsync && e.isGenerator`。
   - `nearestFunction().asyncGenerator` を確認するヘルパー `c.inAsyncGenerator()` を追加します。
3. `emitGetter` で新しいオペコードを選びます。
   - `funcRegular` では、`isAsync && isGenerator` のとき `newAsyncGeneratorFunc` を出力します
   - `funcMethod`/`funcClsInit` では、`newAsyncGeneratorMethod` を出力します
   - アロー関数はジェネレータになれません
4. `compiledYieldExpression.emitGetter` では、async generator 内の通常の(委譲ではない)`yield` に対して、オペランドの後、`yield`/`yieldRes` の前に `await` を出力します。仕様の Yield は `AsyncGeneratorYield(? Await(value))` を行います。`yield*` には出力**しません**。委譲は Go 内で独自に await を行います。
5. `compileReturnStatement` では、`c.inAsyncGenerator()` で引数がある場合、引数の直後に `await` を出力します。仕様 14.10.1 が async generator では `return expr` が await すると定めているため、これは `leaveTry`/イテレータを閉じるループの前に置きます。引数なしの `return;` や暗黙の `loadUndef, ret` は await しません。
6. `yieldEmpty` はそのままです(`isGenerator` は true)。そのため、async generator の仕様が要求するとおり、引数のエラーは呼び出しから同期的に投げられます。これは async 関数とは異なります。

### 2.2 関数オブジェクト、オペコード、組み込みオブジェクト(intrinsics)
**`func.go`** — `asyncGeneratorFuncObject{baseJsFuncObject}` と `asyncGeneratorMethodFuncObject{methodFuncObject}` を追加します。
- `generatorFuncObject` を踏襲します: `vmCall`、`Call`、`assertCallable`、`export`、および nil を返す `assertConstructor()`。
- `(*baseJsFuncObject).asyncGeneratorCall(vmCall, nArgs)` を追加します。これは `asyncGeneratorObject` を構築し、`init` を呼び出し、プロトタイプを `getPrototypeFromCtor(f.val, nil, r.getAsyncGeneratorPrototype())` に設定します。

**`runtime.go`**
- `newGeneratorFunc/Method` をコピーして `newAsyncGeneratorFunc` / `newAsyncGeneratorMethod` を追加します。
  - `prototype = getAsyncGeneratorFunctionPrototype()` を設定します。
  - 自身の `"prototype"` プロパティを `newBaseObject(getAsyncGeneratorPrototype())` に設定します(writable、非 enumerable、非 configurable)。
- `global` のフィールドを追加します: `AsyncGeneratorFunction`、`AsyncGeneratorFunctionPrototype`、`AsyncGeneratorPrototype`、`AsyncIteratorPrototype`。
- `classGenerator` の隣にクラス定数 `classAsyncGenerator` と `classAsyncGeneratorFunction` を追加します。

**`vm.go`** — `newGeneratorFunc`(`vm.go:4219`)と `newGeneratorMethod`(`vm.go:4263`)をコピーして、オペコード `newAsyncGeneratorFunc{newFunc}` と `newAsyncGeneratorMethod{newMethod}` を追加します。

**新規 `builtin_asyncgenerator.go`** — `builtin_function.go:300-410` の遅延ゲッターのパターンに従います。
- **`getAsyncIteratorPrototype()`:** プロトタイプは `%Object.prototype%` です。`"[Symbol.asyncIterator]"` という名前の `[Symbol.asyncIterator]` を持ち、`this` を返します。
- **`getAsyncGeneratorPrototype()`:** プロトタイプは `%AsyncIteratorPrototype%` です。
  - `constructor` は `%AsyncGeneratorFunction.prototype%` を指します(writable ではなく、configurable)。
  - `next`/`return`/`throw` の length は 1 です。
  - `@@toStringTag` は `"AsyncGenerator"` です。
- **`getAsyncGeneratorFunctionPrototype()`:** プロトタイプは `%Function.prototype%` です。
  - `constructor` と `prototype` は writable ではなく、configurable です。
  - `@@toStringTag` は `"AsyncGeneratorFunction"` です。
- **`getAsyncGeneratorFunction()`:** `newNativeFuncConstructObj(..., r.builtin_asyncGeneratorFunction, "AsyncGeneratorFunction", ..., 1)`。
  - そのプロトタイプは `%Function%` でなければなりません。GeneratorFunction がどうしているかを確認してください。
  - `builtin_asyncGeneratorFunction` は `functionCtor(args, proto, true, true)` を呼び出します。これはすでに `(async function* anonymous(` という文字列を生成します。
  - グローバルバインディングではありません。
- **`builtin_asyncgenproto_{next,return,throw}`:** まず promise capability を作成します。レシーバが `*asyncGeneratorObject` でない場合は、capability を TypeError で**reject** し、その promise を返します。これらは決して例外を投げてはいけません(仕様の AsyncGeneratorValidate と IfAbruptRejectPromise)。

### 2.3 async generator オブジェクト(新規 `asyncgen.go`)
```go
type asyncGenState uint8
const (
    asyncGenStateSuspendedStart asyncGenState = iota
    asyncGenStateSuspendedYield
    asyncGenStateExecuting      // also while blocked on an internal await
    asyncGenStateDrainingQueue  // spec "draining-queue"
    asyncGenStateCompleted
)
type completionType uint8 // completionNormal, completionThrow, completionReturn
type asyncGenRequest struct { typ completionType; value Value; pcap *promiseCapability }
type asyncGeneratorObject struct {
    baseObject
    gen        generator
    state      asyncGenState
    wantsValue bool              // suspended at yieldRes / yieldDelegateRes
    queue      []asyncGenRequest // head = queue[0]; it stays queued until completeStep
    delegated  *iteratorRecord   // async iterator for an active yield*
}
```

**`func.go` の共有リファクタリング**(同期ジェネレータの挙動は同一のままでなければなりません):
- **`generator.start(vmCall, nArgs) *Exception`:** `generatorObject.init` から抽出します。
- **`generator.resumeReturn(v) (Value, resultType, *Exception)`:** `generatorObject._return` の末尾から抽出します。
  - `returning` を設定し、`enterNext` と `enterNextFinallyFrame` を呼び出します。その後、`(v, resultNormal, nil)` で即座に終了するか、`step()` を呼び出します。
  - `_return` はこれを呼び出し、その結果を `g.step` に渡します。
- **`Runtime.awaitValue(v, onF, onR func(Value))`:**
  - `vm.try` の中で `promiseResolve` を呼び出します。それが例外を投げた場合は、`onR(ex.val)` を同期的に呼び出します。これは `? Await` がその場で例外を投げることに対応します。
  - そうでなければ、`jobCallback` のハンドラで `addReactions` を呼び出します。これにより `asyncRunner.step` と同じティック数になります。
  - 任意で `asyncRunner.step` をこれに切り替えることができ、§1.4 のギャップが解消されます。

**エントリポイント**(仕様 27.6.3):
- **`next(v)`:** completed なら `{undefined, true}` で resolve して戻ります。そうでなければキューに追加します。状態が suspendedStart または suspendedYield なら `resumeNext()` を呼び出します。
- **`return(v)`:** キューに追加します。
  - suspendedStart または completed の場合: `state = drainingQueue` を設定して `awaitReturn()` を呼び出します。
  - suspendedYield の場合: `resumeNext()` を呼び出します。
- **`throw(v)`:** suspendedStart なら `state = completed` を設定します。completed なら `v` で reject して戻ります。そうでなければキューに追加します。suspendedYield なら `resumeNext()` を呼び出します。
- **再入のルール:** `executing` または `drainingQueue` の間は、これらのメソッドはキューに追加するだけです。すでに実行中のジェネレータに対して VM が再入されることはありません。

**`resumeNext()`**(仕様の AsyncGeneratorResume と AsyncGeneratorUnwrapYieldResumption)は `queue[0]` を取り出し、`state = executing` に設定します。
- **normal:** `delegated` があれば `delegateStep(normal, v)` を呼び出します。なければ `handleStep(gen.next(v if wantsValue else nil))`。
- **throw:** `delegated` があれば `delegateStep(throw, v)` を呼び出します。なければ `handleStep(gen.nextThrow(v))`。
- **return:** suspendedStart ではここに到達しません。そのケースは `awaitReturn` に行きます。yield の位置では、まず `awaitValue(v)` を行います。
  - fulfil 時: `delegated` があれば `delegateStep(return, awaited)`、なければ `handleStep(gen.resumeReturn(awaited))`
  - reject 時: `delegated` があれば `delegateStep(throw, reason)`(throw は内側のイテレータに渡されるため)、なければ `handleStep(gen.nextThrow(reason))`

**`handleStep(res, rt, ex)`:**
- **`ex != nil`:** `delegated = nil` および `state = drainingQueue` を設定し、`completeStep(throw, ex.val, true)` を呼び出してから `drainQueue()` を呼び出します。
- **`resultNormal`:** `state = drainingQueue` を設定し、`completeStep(normal, res, true)` を呼び出してから `drainQueue()` を呼び出します。値はコンパイルされた `return` または `resumeReturn` によってすでに await されています。
- **`resultAwait`:** `awaitValue(res, v → handleStep(gen.next(v)), r → handleStep(gen.nextThrow(r)))`。状態は `executing` のままです。
- **`resultYield` / `resultYieldRes`:** `wantsValue` を設定してから `yieldValue(res)` を呼び出します。
- **`resultYieldDelegate` / `resultYieldDelegateRes`:** `wantsValue` を設定します。
  - try の内側で `delegated = r.getAsyncIterator(res)` を設定します。これが例外を投げた場合は `handleStep(gen.nextThrow(err))` を呼び出します。
  - そうでなければ `delegateStep(normal, _undefined)` を呼び出します。

**`yieldValue(v)`**(仕様の AsyncGeneratorYield):
- 状態がまだ `executing` の間に `completeStep(normal, v, false)` を呼び出します。
- その後、キューが空でなければ `resumeNext()` を呼び出し、中断せずに続行します。そうでなければ `state = suspendedYield` を設定します。
- **状態はキューの確認の後でのみ設定します。** イテレーション結果オブジェクトで resolve すると同期的な `Get(then)` が行われ、ユーザーの `Object.prototype.then` ゲッターが `next()` を呼び出す可能性があります。その呼び出しは `executing` を見て、キューに追加するだけでなければなりません。

**`completeStep(typ, v, done)`:** `queue[0]` を取り出します。throw の場合は `pcap.reject(v)` を呼び出します。それ以外は `pcap.resolve(createIterResultObject(v, done))` を呼び出します。

**`drainQueue()`** はループし、ユーザーの `then` ゲッターがキューに追加する可能性があるため、毎回キューの長さを再確認します。
- 空: `state = completed` を設定し、`gen.ctx` を解放して戻ります
- return リクエスト: `awaitReturn()` を呼び出して戻ります
- throw リクエスト: `completeStep(throw, v)`
- normal リクエスト: `completeStep(normal, undefined, true)`

**`awaitReturn()`:** `awaitValue(queue[0].value)` を呼び出します。
- fulfil 時: `completeStep(normal, v, true)`。reject 時: `completeStep(throw, r)`。どちらもその後 `drainQueue()` を呼び出します。
- suspendedStart または completed のジェネレータに対する `return()` にも使われます。本体は実行されません。

**再帰の深さには上限があります。** 本体に戻るすべての経路は、再び yield する前に少なくとも 1 回 await します。通常の yield、委譲のステップ、return のアンラップがそれにあたります。そのため、`yieldValue → resumeNext → handleStep` の連鎖はマイクロタスクの境界で切れます。

**async スタックトレース:** v1 では `promiseReaction.asyncRunner` を nil のままにします。

### 2.4 `yield*`(`generatorObject.delegated` と同様に Go で実装)
**`delegateStep(typ, v)`** は `state = executing` の間に実行されます(仕様 14.4.14、async の場合)。まず内側のイテレータを呼び出します。
- **normal:** `inner := next(v)`。
- **throw:** 内側のイテレータが `throw` を持っていれば呼び出します。持っていなければ次のとおりです。
  1. `delegated = nil` を設定します。
  2. 内側のイテレータを閉じます: `return()` を呼び出し、その結果を await し、オブジェクトであることを要求します。この手順で発生したエラーが投げられます。
  3. そうでなければ、ジェネレータに TypeError を投げ込みます。
- **return:**
  - 内側のイテレータに `return` メソッドがない場合: `delegated = nil` を設定し、**`v` を 2 回目に await**(仕様のステップ 7.c.iii.2)してから `resumeReturn` を呼び出します。
  - そうでなければ `inner := return(v)`。
- これらの呼び出しのいずれかで**同期的に例外が投げられた**場合は、`delegated` をクリアして `handleStep(gen.nextThrow(err))` に進みます。

**その後 `awaitValue(inner)`:**
- **reject 時:** `delegated` をクリアして `gen.nextThrow(r)` を呼び出します。
- **fulfil 時:** 結果はオブジェクトでなければならず、そうでなければジェネレータに TypeError を投げ込みます。`done` を読み取ります。そのゲッターからのエラーもジェネレータに投げ込まれます。
  - **done の場合:** `delegated` をクリアします。normal または throw の場合は、`gen.next(value if wantsValue else nil)` で再開します。return の場合は `gen.resumeReturn(value)` を呼び出します。
  - **done でない場合:** `yieldValue(IteratorValue(inner))` を呼び出します。**値を再度 await してはいけません。** 仕様の `yield*` は AsyncGeneratorYield を直接呼び出します。次のリクエストは `resumeNext` を経由して `delegateStep` に戻ります。

**AsyncFromSyncIterator の強化**(`runtime.go:2923`)。同期イテラブルに対する `yield*` に必要です。
- **`next(v)`** は、値が与えられた場合にそれを転送します。
- **`return(v)`** は、同期イテレータに `return` がない場合、`{value: v, done: true}` で resolve します。
- **新規 `throw(v)`** は同期側の `throw` に転送します。それがない場合は、同期イテレータを閉じて TypeError で reject します(現行の仕様)。
- **3 つのメソッドをすべて公開します。** すべての async-from-sync オブジェクトは `next`、`return`、`throw` を持たなければなりません。
  - 最善の方法: 共有の `%AsyncFromSyncIteratorPrototype%` と、`asyncFromSyncIterObject{baseObject; sync *iteratorRecord}` 型を用意することです。
  - `for await` 用に、レコードの `next` の高速パスは維持します。

### 2.5 再利用のまとめ
- **変更なしで再利用するもの:**
  - パーサ
  - `yieldMarker`
  - `generator.step`、`next`、`nextThrow`、`enterNextFinallyFrame`
  - `for await` のオペコードと `getAsyncIterator`
  - promise のヘルパー(`promiseResolve`、`addReactions`、`newPromiseCapability`)
  - `functionCtor`、`yieldEmpty` のプロローグ、`getPrototypeFromCtor`
- **共有のために抽出するもの:** `generator.start`、`generator.resumeReturn`、`Runtime.awaitValue`。
- **新規:**
  - 関数オブジェクトの型とオペコード
  - 4 つの組み込みオブジェクト(intrinsics)
  - キューによる状態マシンを持つ `asyncGeneratorObject`
  - Go による async 委譲
  - 完成した AsyncFromSyncIterator
  - 2 つのコンパイラの変更(`yield` と `return expr` への追加の `await`)

---

## 3. リスクと難所
1. **return の注入は、仕様の return completion と一致しません。** VM は「return completion で再開する」ことを値として表現できません。`generator.returning` と `enterNextFinallyFrame` を使います。
   - そのため、return する値に対する await は、注入の**前に** Go で行う必要があります。
   - await が reject された場合は、throw の注入、または `yield*` が有効な場合は内側のイテレータへの throw にしなければなりません。
   - 正しく処理すべき分岐は、`resumeNext` の return のケースと `delegateStep` の return のケースです。
2. **return 中に await または yield する finally ブロック。** `step()` の returning ループは、あらゆる `yieldMarker` を中断として扱い、`g.returning` を設定したままにします。
   - そのループ内での `resultAwait` は新しいケースです。同期ジェネレータは決してこれを生成しません。
   - `try { yield 1 } finally { await p; yield 2 }` の後に `return(9)` を行うテストをします。期待値: `{2, false}`、続いて `{9, true}`。
   - そのような finally 内の `return` 文が値を上書きするケースもテストします。
3. **マイクロタスクのティック数。** Test262 には順序に関するテストが多数あります: `yield-star-async-*`、`return-await-*`、`yield-promise-reject-next-*`、および AsyncFromSyncIterator のティックのテストです。ルールは次のとおりです。
   - `.then` は決して使いません。派生 promise を作らない `addReactions` を使います。
   - 仕様どおりの箇所でのみ await します:
     - yield のオペランド
     - `return expr`
     - return 再開時のアンラップ
     - 内側のイテレータに `return` がない場合の 2 回目の await
     - `awaitReturn`
   - `yield*` で内側のイテレータの `value` を await してはいけません。
   - 仕様は 2022〜2024 年に変更されているため、固定した test262 のリビジョンに対して期待値を確認してください。
4. **再入。** 次の `next()` 呼び出しは、キューに追加するだけでなければなりません。
   - 本体内から(状態は `executing`)
   - `completeStep` の間の `then` ゲッターから(状態は `executing` または `drainingQueue`)
   - ジェネレータが await でブロックされている間のジョブから

   キューの確認の前に `suspendedYield` を設定してはいけません。
5. **`asyncRunner` との相互作用。** async generator の本体は async 関数を呼び出すことができ、その逆も可能です。どちらも 1 つの `vm` を共有しており、入れ子の `enterNext`/`leaveNext` のペアは同期ジェネレータですでに動作しています。
   - async generator から `vm.curAsyncRunner` に触れてはいけません。
   - VM の割り込みは `asyncRunner` と同じ方法で処理します。
6. **`test/built-ins/Async` のスキップ用プレフィックスは AsyncFunction のテストも隠しています。** 削除するのではなく段階的に絞り込み、AsyncFunction に関連しない失敗がいくつか出ることを想定してください。考えられる原因の 1 つは、`newAsyncMethod`(`runtime.go:645`)がプロトタイプとして `%AsyncFunction.prototype%` を設定していないことです。
7. **開始時に中断している間の異常終了。** `throw()` は本体を実行せずにジェネレータを完了させます。`return()` は `awaitReturn` を経由します。どちらも、`generatorObject._return` と同様に `gen.ctx` を破棄しなければなりません。

---

## 4. 段階的な PR 計画

### PR 1: コアの async generator(`yield*` なし)
- **コード:**
  - コンパイラの変更(§2.1)
  - 関数オブジェクト、オペコード、組み込みオブジェクト(§2.2)
  - 共有リファクタリングを含む `asyncgen.go`(§2.3)
  - async generator 内の `yield*` は、PR 2 までコンパイル時の SyntaxError "yield* in async generators is not supported yet" を発生させます
- **`featuresBlackListExceptions["async-iteration"]`:** 次のプレフィックスを追加します。
  - `language/{statements,expressions}/async-generator/`
  - `language/{expressions,statements}/class/async-gen-method*`
  - `language/expressions/object/method-definition/async-gen-`
  - `built-ins/AsyncGeneratorPrototype/`、`built-ins/AsyncGeneratorFunction/`、`built-ins/AsyncIteratorPrototype/`
  - `language/{statements,expressions}/class/elements/`
  - `language/eval-code/direct/`

  これらのディレクトリに、一時的な `.../yield-star-` のスキップ用プレフィックスを追加します。
- **`skip(...)` から削除するもの:**
  - `*-rs-static-async-generator-` プレフィックス 22 件
  - `eval-code/direct/async-gen-`
  - `export-default-asyncgenerator-declaration-binding.js`
  - `for-await-of/async-gen-` と `for-await-of/async-func-dstr-*-async-`

  2 つの `let-*-with-newline.js` ファイルは個別に確認してください。パーサの問題かもしれません。
- **広範なスキップを絞り込む:** `"test/built-ins/Async"` を `"test/built-ins/AsyncFromSyncIteratorPrototype/"` と、まだ失敗している AsyncFunction のファイルに置き換えます。
- **`skipList` から削除するもの:**
  - privatename の async generator ファイル
  - `scope-lex-async-generator.js`
  - `private-async-generator-method-name.js`
  - `expressions/async-generator/name.js`

  `optional-chaining/member-expression.js` は再確認します。
- **ドキュメント:** AGENTS.md に従い、`docs/async-generators.md` と `docs/async-generators-ja.md` を追加します。`asyncgen.go` と `builtin_asyncgenerator.go` を AGENTS.md のファイル構成に追加します。

### PR 2: `yield*` と AsyncFromSyncIterator
- **コード:**
  - §2.4 の委譲
  - PR 1 の SyntaxError を削除
  - AsyncFromSyncIterator(`next(v)`、`return(v)`、`throw`)を完成させる。できれば共有の `%AsyncFromSyncIteratorPrototype%` として実装する
- **tc39:** `yield-star-` のスキップと `test/built-ins/AsyncFromSyncIteratorPrototype/` のスキップを外します。

### PR 3: フィーチャフラグの解除
- **フラグを削除する:** `featuresBlackList` から `"async-iteration"` と、その例外エントリを削除します。
- **フルスイートを実行する。** これにより、async generator を使う `Array/fromAsync` のケース、`Symbol.asyncIterator` のテスト、および分割代入と `for await` のバリエーションが有効になります。
- **トリアージ:** 残った失敗を修正します。本当に無関係な失敗は、コメントを付けてスキップします。
- **任意:** `asyncRunner.step` を `awaitValue` に切り替える。async generator 用に async スタックフレームを追加する。
- **ドキュメント:** README.md / README-ja.md の機能一覧と、ドキュメントのペアを更新します。

---

## 5. テスト計画(新規 `jswani/tests/asyncgen_test.go`)
スクリプトは `RunScript` で実行します。これは `for_await_test.go` や `compiler_test.go:247` と同様に、`leave()` でジョブキューを空にします。順序は `log` 配列に記録します。

**PR 1**
- **プロトタイプチェーン:**
  - `getPrototypeOf(async function*(){})` は `AGF.prototype` です。
  - `AGF.prototype.prototype` は `%AsyncGeneratorPrototype%` であり、そのプロトタイプは `%AsyncIteratorPrototype%` です。
  - `[Symbol.asyncIterator]()` は `this` を返します。
  - プロパティディスクリプタと toStringTag が正しいこと。
  - `new AGF("a", "yield a")` が動作すること。
  - `new (async function*(){})` は TypeError を投げること。
  - 関数とメソッドが自身の `prototype` プロパティを持つこと。
- **利用側:** `for await` と `Array.fromAsync(g())`。
- **キューイング:** `[g.next(), g.next(), g.next()]` が順番に settle すること。完了後の `next()` は `{undefined, true}` を返すこと。
- **yield と return での await:**
  - `yield Promise.resolve(1)` は 1 になること。
  - `yield Promise.reject(e)` はジェネレータ内で catch できること。
  - `return Promise.resolve(5)` は `{5, true}` になること。
- **`return()`:**
  - 開始時点では、promise の値が await され、本体は実行されないこと。
  - try/finally 内の yield の位置では、finally が実行されること。
  - yield する finally は `{2, false}`、続いて `{9, true}` を返すこと。
  - await する finally が動作すること。
  - `return(Promise.reject(e))` はジェネレータに throw されること。
- **`throw()`:** 開始時点では reject され、その後ジェネレータは done を報告すること。try/catch 内の yield の位置では catch されること。
- **再入:** ジェネレータが自身の `next()` を呼び出す場合。resolve の最中に `Object.prototype.then` のゲッターが `next()` を呼び出す場合。
- **同期エラー:** 例外を投げるデフォルト引数により、呼び出しが同期的に例外を投げること。`AsyncGenerator.prototype.next.call({})` は reject された promise を返すこと。
- **構文の形式:** `static async *m`、`async *#m`、`async *[k](){}`、`export default async function*`(モジュールのテスト)。
- **順序のスナップショット:** `Promise.resolve().then` のチェーンと交互に実行し、Node を参照実装として、仕様から導いたログと比較します。

**PR 2**
- **ソース:** async generator、独自の async イテレータ、配列、promise の配列(値が await される)に対する `yield*`。
- **転送:**
  - `next(v)` と `throw(e)` が内側のイテレータに届くこと。
  - `throw` を持たない内側のイテレータでは `return()` が呼び出され、その後 TypeError になること。
  - `return(v)` が内側のイテレータに届くこと。
  - `return` を持たない内側のイテレータは `{v, true}` で完了すること。
- **エラー:** オブジェクト以外を返す内側の `next` は、ジェネレータ内で TypeError を投げること。
- **値:** `yield*` 式の値が内側のイテレータの戻り値と等しいこと。入れ子の `yield*` が動作すること。
- **順序:** `yield*` の next と return のティック順序のテスト。

**PR 3**
- `go test ./jswani -run TestTC39` のフル実行で新たな失敗がないこと、および既存の `for await` スイートが引き続きパスすること。
- `go test ./...` と `staticcheck`。

## 検証(各 PR)
次を順に実行します。
1. `go test ./jswani -run 'AsyncGen|ForAwait|Generator|Async'`
2. `go test ./jswani -run TestTC39`(justfile で設定された test262 のチェックアウトを使用)
3. `go test ./...`
