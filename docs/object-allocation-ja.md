# オブジェクトのアロケーション削減（Issue #96）

[English version](object-allocation.md)

素朴な JS オブジェクト（`{a: 1, b: 2}`）は、これまで 3 回のアロケーション / 240 バイト
（`*Object`、`*baseObject`、`slots` スライス）が必要でした。以下の 3 つの対策で 1 回に
減らします。`Value` の表現（#37）とシェイプ / インラインキャッシュの設計（#33）は変えません。

## 1. 素朴なオブジェクトの一括アロケーション

`Runtime.newBaseObject` は `plainObject { obj Object; base baseObject }` を 1 回の `new` で
確保し、両者を相互に結び付けます（`obj.self = &base`、`base.val = &obj`）。
`newBaseObjectObj`（呼び出し側が `*Object` を渡す）は、遅延テンプレートなどで `*Object` が
先に作られているため、従来のままです。

それ以外の生成箇所は `baseObject` を大きな型（`arrayObject`、`funcObject` など）に埋め込んで
いるため、`Object` と同時に確保できません。

## 2. インラインスロット

`baseObject` に `inl [3]Value` を追加しました。`init()` は `slots` を `inl[:0:3]` に向け、
`addSlot` も `slots` が nil のとき同様にします。最初の 3 プロパティは追加のアロケーションが
不要です。それを超える分は通常の `append` による拡張になります。
`toDict()` と `initDict()` は `slots` を nil にします（辞書モードでは使いません）。

### baseObject をコピーしてはいけない

`slots` が自身の `inl` を指すことがあるため、`init()` 以降は `baseObject`（およびそれを埋め込む
すべての型）を値でコピーしてはいけません。移動するのは通常配列 <-> 疎配列の変換
（`arrayObject.expand`、`sparseArrayObject.expand`）だけで、コピー直後に `relocateInline` を
呼びます。

## 3. baseObject の軽量化とクラス ID

あまり使わない状態を、遅延確保する `*objectExtra` に移しました。対象は `values`、
`propNames`、`lastSortedPropLen`、`idxPropCount`、`symValues`、`privateElements` です。
辞書モードは `extra != nil && extra.values != nil`（`baseObject.dict()`）で判定します。
`extra` はシェイプモードでも存在し得る（シンボルやプライベート要素のため）ので、モード判定に
`extra != nil` を使ってはいけません。補助関数は `dict()`、`ensureExtra()`、`symVals()`、
`ensureSymVals()`、`idxProps()` です。

`class` は `objectClass`（uint8）になりました。`class*` 定数は型付きで、新たに `classArguments`
があり、`objectClass.String()` は従来と同じ文字列を返します（`className()` は引き続き
`string` を返します）。

## 備考

- `newGuardedObject` は一括アロケーションの対象外です（`guardedObject` は独自の型）。
- `sparseArrayObject.expand` は旧オブジェクトに対して `a._put("length", ...)` を呼んでいましたが、
  `ar` が `a` とスロット領域を共有しなくなったため `ar._put` に変更しました。
- インライン枠の大きさは計測で決めました。`[2]Value` では ObjectAccess が約 7% 遅くなり
  （プロパティ 3〜6 個のオブジェクトでスロットの再確保が 1 回増えるため）、`[4]Value` では
  一括確保が 160 バイトのサイズクラスに入り BinaryTrees の B/op 改善が大きく目減りしました。
  `[3]Value` は一括確保が 144 バイトのサイズクラスに収まり、どのベンチマークも悪化しませんでした。

## 計測結果

main `89dc965` と本変更の交互 A/B 計測（最初の表は 1x を 3 ラウンド、安定化した行は 3x を
2 ラウンド。ns/op は共有 VM 上の中央値・近似値、B/op と allocs/op は正確な値です）:

| ベンチマーク | ns/op 変更前 | ns/op 変更後 | B/op 変更前 | B/op 変更後 | allocs/op 変更前 | allocs/op 変更後 |
|---|---:|---:|---:|---:|---:|---:|
| BinaryTrees | 1,333M | 1,165M (-13%) | 323,766,129 | 194,264,674 (-40.0%) | 4,046,997 | 1,349,073 (-66.7%) |
| ObjectAccess | 1,369M | 1,351M (-1%) | 214,598,363 | 190,550,565 (-11.2%) | 3,996,508 | 3,688,695 (-7.7%) |
| JSON | 1,527M | 1,264M (-17%) | 534,574,874 | 436,006,690 (-18.4%) | 4,759,304 | 3,439,165 (-27.7%) |
| Closure | 1,548M | 1,439M (-7%) | 808,123,354 | 670,809,437 (-17.0%) | 9,581,338 | 7,864,915 (-17.9%) |
| ArrayOps | 約1,386M | 約1,399M（横ばい） | 396,627,984 | 390,819,984 (-1.5%) | 2,348,700 | 2,288,203 (-2.6%) |
| MapSet | 約1,377M | 約1,269M (-8%) | 232,452,520 | 210,232,760 (-9.6%) | 2,628,250 | 2,453,121 (-6.7%) |

素朴な 2 プロパティのオブジェクトは 1 回 / 144 バイトになりました（従来は 3 回 / 240 バイト）。
BinaryTrees は提案目標の allocs/op 1.5M 以下を達成しました。B/op は 40% 減で、提案の
「半分」には届きませんでした（残りは `Object` ヘッダ、軽量化した `baseObject`、
インラインスロット 3 枠分です）。
