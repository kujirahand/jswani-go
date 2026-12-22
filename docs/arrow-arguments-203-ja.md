[English version](arrow-arguments-203.md)

# アロー関数が外側の関数の `arguments` を参照できなかった問題 (Issue #203)

## 問題

アロー関数は独自の `arguments` バインディングを持たず、この名前は最も
近い外側の非アロー関数の arguments オブジェクトに解決されます。しかし
jswani では形状によって次の3通りの壊れ方をしていました（asagao-browser
が固定する pseudo-version で実測し、main でも再現）。

1. `function outer() { const f = () => typeof arguments; return f(); }`
   が実行時 panic: `index out of range [7] with length 6`。
   `loadStack1.exec` で発生し、`vm.handleThrow` を経て再 panic しました。
2. asagao-browser の WPT dom/nodes では、
   `MutationObserver-callback-arguments.html` で、testharness の step
   コールバックとして書かれたアロー関数内の `arguments` が undefined に
   なっていました。
3. 二重にネストしたアローでは自分の（空の）arguments が見えていました:
   `function outer() { const g = () => () => arguments.length; return g()(); }`
   は `outer(1, 2, 3)` に対して 3 ではなく 0 を返しました。

参照が2回以上ある形状（例: `arguments[0] + arguments[1]`）や、
レイアウトによっては `.apply()` / `.call()` 経由の形状は、たまたま
動いていました。

## 原因

`scope.lookupName`（compiler.go）は `arguments` を遅延解決します。
スコープを辿って、まだ `arguments` バインディングを持たない非アロー
関数スコープに到達した時点で `argsNeeded` を立て、その場で
バインディングを作成します。通常の変数はこれと異なり、バインディングが
関数本体のコンパイル前にあらかじめ作成されるため、ネストした関数からの
参照は `boundNames` でヒットし、関数境界を越える参照として stash へ
移されます（`binding.moveToStash()`）。

遅延作成の分岐はこの手順を飛ばしていました。`arguments` への最初
（かつ唯一）の参照がアローの内側から来た場合、バインディングは
スタック上に残ります。外側の関数の確定時には `argsNeeded` によって
引数が stash へ移されている（`moveArgsToStash`）ため、
`finaliseVarAlloc` はアロー内のアクセスポイントを `loadStack1` に
書き換えます。これは「現在の」フレームベース相対のロードなので、
アロー自身のフレームで実行されると誤ったフレームのそのオフセットに
あるもの（ゴミ、undefined、あるいは範囲外 panic）を読みます。

2回目の参照があると偶然直っていました。その時点ではバインディングが
`boundNames` に存在するため、通常の参照経路が stash へ移し、最初の
アクセスポイントを含む全てが `loadStash` になったからです。バグが
コードの形状に依存したのはこのためです。

`()
...[truncated 2113 chars]