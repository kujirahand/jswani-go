# 移行ガイド: 構造体になった `Value`（Issue #37）

[English version](value-migration.md)

Issue #37 の段階6（表現の反転）以降、`jswani.Value` は interface では
なくなりました。16バイトの構造体（`{unsafe.Pointer, uint64}`）です。
`jswani.String` も `Value` を埋め込んだ構造体になりました。これは
公開 API の非互換変更です（Issue #37 の判断 D1）。本ガイドは利用側の
コードに必要な機械的な書き換えをまとめたものです。変更の設計と実測は
[value-representation-ja.md](value-representation-ja.md) にあります。

## コードの書き換え

| 変更前（interface の `Value`） | 変更後（構造体の `Value`） |
|---|---|
| `v == nil` | `v.IsZero()` |
| `v != nil` | `!v.IsZero()` |
| `v.(*jswani.Object)` | `obj, ok := v.AsObject()` |
| `v.(jswani.String)` | `s, ok := v.AsString()` |
| `Value` に対する `switch v := v.(type)` | パッケージ述語 `jswani.IsUndefined(v)`、`jswani.IsNull(v)`、`jswani.IsNaN(v)`、または `AsObject` / `AsString` |
| `Value` が要る場所へ `*Object` を渡す | `obj.Val()`（または `runtime.ToValue(obj)`） |
| 2つの `Value` の `v1 == v2` | コンパイルできません。`v1.StrictEquals(v2)`（JS の `===`）か `v1.SameAs(v2)`（JS の SameValue）を使ってください |
| 「不在」の意味で `Value` を `interface{}` / `any` のフィールドに入れる | ゼロ値 `Value{}` を使い、`IsZero()` で判定してください |

アサーションの書き換えについての注意:

- `AsObject` / `AsString` はパニックの代わりに `ok` フラグを返します。
  旧来の単一戻り値のアサーション自体が検査になっていた箇所（値が
  オブジェクトであることが分かっている箇所）では、検査を明示的に
  残してください: `obj, ok := v.AsObject(); if !ok { panic(...) }`。
- `AsObject` で得た `*Object` は「型付き nil interface」にはもう
  なりません。在・不在の判定はポインタではなく `ok` フラグで
  行ってください。

## ゼロ値の意味

- `Value{}`（ゼロ値）は「値が存在しない」ことを表します。欠けた
  プロパティ、配列の穴、「見つからない」です。**`undefined` でも
  `null` でもありません**。`IsUndefined(Value{})` と
  `IsNull(Value{})` はどちらも false です。
- `Value` 型の変数を初期化せず nil interface になることに依存して
  いたコードは、今は `Value{}` を得ます。旧来 nil が観測されていた
  API 上の地点（例: 欠けたプロパティに対する `Object.Get` の戻り）
  では同じ振る舞いになります。
- `Value{}.String()` は `"<nil>"` を返します。これは反転前に nil の
  `Value` interface を `fmt` で出力した結果と一致します。
- `Value` は比較可能ではありません。2つの `Value` への `==` / `!=` は
  コンパイルエラーです（構造体には意図的に `[0]func()` フィールドが
  含まれています）。`Value` をキーにする map もコンパイルできなく
  なります。代わりに `Export()` の結果や文字列形をキーにして
  ください。

## `Runtime.ToValue` の挙動

`ToValue` は従来受け付けていた Go の値を引き続き受け付けます。
反転後の固有事項は次のとおりです。

- `ToValue(Value{})` は `null` を返します。ゼロ値の `Value` は
  反転前の nil の `Value` interface に相当し、`ToValue(nil)` は
  それを `null` に変換していました。
- `ToValue` は `String` と `*Symbol` を直接受け付けます（どちらも
  従来は `Value` interface を満たし、`Value` のケースで捕捉されて
  いました）。
- 型付き nil の `*Object` は従来どおり `null` に変換されます。
- Go のコンテナ（スライス、map、構造体フィールド）の中に入った
  `Value` や `String` は、reflect のエクスポート経路で Go ホスト
  オブジェクトとして包まれず、そのまま返ります。コンテナ内の
  型付き nil の `*Object` も同様に `null` になります。

## `String`

- `jswani.String` は `Value` を埋め込んだ構造体であり、interface では
  ありません。Go の独自型で実装することはできなくなりました。
  文字列は既存の構築子（例: `StringFromUTF16`）か
  `Runtime.ToValue(goString)` で作ってください。
- メソッド集合は変わりません（`String()`、`Concat`、`Substring`、
  `CompareTo`、`Length`、...）。`String` の値は `Value` と同様に
  値コピーされます。

## 変わっていないもの

- `Undefined()`、`Null()`、`IsUndefined`、`IsNull`、`IsNaN` の
  シグネチャは変わりません（実装のみ変更）。
- `FunctionCall.Arguments` は引き続き `[]Value` です。
  `FunctionCall.Argument(i)` も引き続き、引数が無い場合は
  `Undefined()` を返します。
- `Value.Export()` の kind ごとの戻り型は変わりません
  （int64 / float64 / string / bool / nil / Object 依存）。
- `Value.String()` は引き続き、その値の JS 文字列変換です。
