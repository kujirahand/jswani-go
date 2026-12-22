# ObjectAccess 段階4: `obj.hasOwnProperty(key)` 呼び出しの融合 (Issue #210)

[English version](hasown-fusion-210.md)

## 目的

ObjectAccess ベンチマークのうち hasOwnProperty だけを使う部分では、360,000 回の呼び出しがあります。
変更前は、1 回ごとに 4 回のディスパッチ（`loadLocal; getPropCallee; loadVal; call(1)`）とネイティブ呼び出しの処理が走っていました。
`stackHasOwnCall`（`jswani/compiler_hasown.go`）は、この並びの先頭を、`stackMathCall` と同じ形式のガード付き命令 1 つに置き換えます。
すべてのガードを満たすときは 1 回のディスパッチで処理を終えます。
満たさないときは、元の先頭命令を実行し、手を加えていない元の並びに処理を続けます。

## 対象とする並び

```
recvLoad; getPropCallee("hasOwnProperty"); argLoad; call(1)   （または引数 1 個の callNum）
```

- `recvLoad` は次のどちらかです。
  - `fuseStackConsumers` が通常のローカル変数（`loadStack` + `getPropCallee`）から作る `stackCallee` 先頭命令
  - `absorbStrCallArg` で値ちょうど 1 個に変換できる命令
- `argLoad` は `absorbStrCallArg` で値ちょうど 1 個に変換できる命令です。

パス `fuseHasOwnCalls` は、`fuseRegOps` の中で `fuseStackMathCalls` の直後に実行します。

## ガード（融合パス）

1. 受け手の読み出しは副作用がありません。TDZ の場合は例外を開始して return します。それ以外で副作用なしに読めない場合は、元の並びに戻ります。
2. 受け手はオブジェクトです。
3. メソッドは副作用のない読み出しだけで解決できます（後述）。
4. 解決したメソッドは組み込みの `Object.prototype.hasOwnProperty` です。具体的には、`f` のコードポインタが `(*Runtime).objectproto_hasOwnProperty` と一致する `*nativeFuncObject` であることを確認します。最後にこの確認を通ったオブジェクトをメモします。
5. 引数の読み出しは副作用がありません。TDZ の扱いは受け手と同じです。
6. キーは、`ToPropertyKey` でユーザーコードを実行しないプリミティブです。対象は int、float、bool、undefined、本物の null、symbol、すべての文字列表現です。オブジェクト（`toString`/`valueOf` を実行しうる）と BigInt は通常の経路に戻ります。

成功したときは、組み込み関数と同じ `(*Object).hasOwnProperty(key)` の結果を push します。
`countHasOwnCall()` を加算するのはこの経路だけです。

## 調査結果: プロパティ IC はこの呼び出しをキャッシュしない

`propIC.record`/`load` が辿るのは、通常の shape モードの `*baseObject` であるプロトタイプだけです。
`Object.prototype` は `templatedObject` なので、`plainObject.hasOwnProperty` の読み出しはキャッシュされません。
そのため、`getPropCallee.loadFast` だけに頼る融合では、ベンチマークの通常オブジェクトに対して一度も発火しません。

`stackHasOwnCall.resolveProtoMethod` は、`loadFast` がミスしたときにこのケースを処理します。
- 受け手と、その先最大 `icMaxProtoDepth` 個のプロトタイプを辿ります。
- 辿る各オブジェクトは、`*baseObject` そのもの（shape モードでも辞書モードでも可）で、自身のプロパティとして `hasOwnProperty` を持たないことが条件です。
- 辿った先が `r.global.ObjectPrototype` に到達する必要があります。
- 到達したら、その templated オブジェクト上で、すでに具体化済みの自身のデータプロパティを読みます。
- この読み出しは、呼び出し箇所ごとに `(templatedObject, propGen)` をキーとしてメモします。`tmplEntry` と同じキーです。

どの段階も副作用のない読み出しです。
- 途中でアクセサに当たれば辞退します（`tmplDataValue`）。
- 特殊なオブジェクト（Proxy、配列、関数、arguments）が受け手または途中にあれば辞退します。
- メソッドを置き換え、削除、再定義すると `propGen` が変わります。
- テンプレートのプロパティがまだ具体化されていなければ辞退し、通常の経路が具体化します。

## テスト

- `jswani/tests/hasown_fusion_test.go`: 意味論のテストです。各ケースはループで十分に実行してから確認します。対象は次のとおりです。
  - 自身のプロパティ、継承したプロパティ、存在しないプロパティ
  - プロトタイプのメソッドの置き換えと復元
  - 自身のプロパティによる上書き（関数の場合と、呼び出せない `42` の場合）
  - `hasOwnProperty` という名前のプロトタイプ上のゲッター
  - `Object.create(null)`、null/undefined、文字列、配列、Proxy を受け手にした場合
  - すべてのプリミティブキーの種類
  - オブジェクトのキー（`toString`/`valueOf`、受け手を変更するキー）
  - 同じ呼び出し箇所での受け手の差し替え
  - 呼び出しの合間のプロパティ削除
  - 辞書モードの受け手
  - プロトタイプの変更と `setPrototypeOf`
  - 受け手と引数の TDZ
  - 数値コンテキスト（`callNum`）の並び
- `jswani/tests/hasown_fusion_opcount_test.go`（タグ `jswani_opcount`）: 十分に実行した後の 200 回の呼び出しがすべて融合されることを確認します。メソッドを置き換えると 1 回も融合されず、復元すると再び 200 回すべてが融合されることも確認します。

## 計測（開発VM、交互 A/B）

変更前のセクション別プロファイル（ベンチマークと同じプログラム）:
S5（`in` + hasOwnProperty）が 約148 ms、そのうち hasOwnProperty だけの
変種が 約89 ms。S6（追加／削除）は 約162 ms。今回の融合は 約89 ms の
部分を対象にした。

ObjectAccess、ベース `e37f0cc` と本変更、`-benchtime=3x`、交互7ラウンド:

| | 中央値 |
|---|---:|
| ベース | 約967.2M ns/op |
| 融合あり | 約906.9M ns/op |

**−6.2%** で、Issue #210 の事前基準 −5% を満たした。アロケーションは
不変（両側とも 51,7xx allocs/op、約104.5 MB/op。他の18ベンチも
実行ノイズの範囲で一致）。ベンチマークの opcount では
`stackHasOwnCall` がちょうど **360,000** 回数えられ、プログラム内の
hasOwnProperty 呼び出しすべてが融合経路を通った（ウォーム済み実行での
値。fresh Runtime の初回実行では最初の1回がテンプレート具体化のため
通常経路に落ち 359,999 回になる。レビューで確認し表現を補った）。

辞書モードの追加／削除（S6）はプロファイルしたが今回は変更していない。
本融合の後はそちらが残りの大きな部分であり、今回の変更に混ぜず、
次の候補としてここに記録する。

## 検証

- ミューテーションテスト（レビュー前）: 任意のネイティブ関数を
  組み込みとして受理する変異は、別のネイティブへの差し替えテスト
  （`Object.prototype.hasOwnProperty = Object.prototype.toString` が
  呼ばれなければならない）で検出。プロトタイプ辿りで
  `hasOwnProperty` を自身に持つリンクを飛ばす変異も検出。
  オブジェクトキーを融合経路へ許可する変異は**生存**した。分析の
  結果、`(*Object).hasOwnProperty` は組み込みの ToPropertyKey 経路と
  同じ `Value.string()` でキーを変換し、自身のプロパティ検索との
  順序も同じであるため、結果（`valueOf`/`toString` の副作用を含む）
  は一致する。ただし制限は保守的なガードとして残す。融合命令の
  内側でユーザーコードを走らせないためと、カウンタは変換の途中で
  例外になり得る呼び出しを数えないためである
- フルテスト（Test262 含む）: 合格。`-race -short`: 合格。
  `go vet ./...`（`-tags jswani_opcount` でも）: クリーン
