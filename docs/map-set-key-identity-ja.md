# 2^53 付近の Map/Set キー同一性 (Issue #85)

[English version](map-set-key-identity.md)

## 症状

2^53 付近で、数値として等しいキーが `Map`/`Set` で別のキーとして扱われていました。

```js
new Map([[9007199254740992, 'a']]).get(9007199254740993); // undefined (期待値は 'a')
new Set([9007199254740992, 9007199254740993]).size;       // 2 (期待値は 1)
```

`9007199254740993 === 9007199254740992` は `true` なので、SameValueZero では同一キーになるべきです。もう一方の表現での `delete` は失敗し、`set` は重複エントリを作っていました。

## 原因

`orderedMap` (`jswani/map.go`) は `Value.hash()` でキーをハッシュし、ハッシュ値が同じキー同士だけを `SameAs` で比較します。そのため、数値として等しいキーは同じハッシュでなければなりません。しかし実際は異なっていました。

- `valueInt.hash()` は `uint64(i)` を返していた
- `valueFloat.hash()` は `math.Float64bits(f)` を返していた

リテラル `9007199254740992` は int 型ですが、同じ数値でも、パース時に丸められるリテラル `9007199254740993`、大きな int64 に対する `intToValue`、VM のインクリメント、数値モードの算術、Go からの `ToValue` では生の float になります。int と float で別のバケットに入り、比較されませんでした。生成経路を 1 つ正規化するだけでは直せません。

ハッシュは原因の半分でした。ハッシュだけ直すと float キー→int 検索は直るのに逆方向が直りません。`valueInt.SameAs` は int 型の相手しか受理せず、`valueFloat.SameAs` は両方を受理する非対称があったためです。`orderedMap` は `entry.key.SameAs(検索キー)` で比較するので、int のエントリキーは float の検索キーに一致しませんでした。同じ非対称で、`Object.is(9007199254740992, 9007199254740993)` が `false` なのに引数を入れ替えると `true` になり、`Array.prototype.includes` も片方向だけ壊れていました。

## 修正

`jswani/value.go` で、数値のハッシュを内部表現に依存しないようにしました。

- `valueInt.hash()` は `math.Float64bits(float64(i))` を返す (0 は 0 のまま)。int 型は `|i| <= 2^53` のみを保持し、float64 で正確に表現できるため、異なる整数は異なるハッシュのままです。
- `valueFloat.hash()` は `+0/-0 -> 0` を維持し、NaN を固定の 1 つのハッシュに正規化する。NaN のペイロードに関係なく同じキーになります。
- `valueInt.SameAs` も、数値として等しい float の相手を受理するようにし、`valueFloat.SameAs` と対称にした。int の 0 は +0 なので float の -0 とは SameValue では別値のまま。Map/Set は `orderedMap` が float のゼロキーを登録・検索の両方で int 0 に正規化しており、これが SameValueZero を成立させている。

値の生成処理、文字列・オブジェクト・シンボル・bool・BigInt のハッシュは変更していません。

## 検証

`jswani/tests/value_semantics_test.go` の `TestValueSemanticsSameValueZero` で次を確認します。

- 整数リテラルと丸められたリテラルの双方向の一致、および負側の境界
- `Set` の重複排除、上書き、もう一方の表現での `delete`
- `9007199254740991 + 1` と `Math.pow(2, 53)` で作ったキー
- 境界を超えた float (`9007199254740994` と `9007199254740992 + 2`)
- `9007199254740992` と `9007199254740994` が別キーのままであること
- 異なる生成元の NaN と、既存の `+0/-0` のケース
- 境界での `Object.is` の対称性（`0`/`-0` が SameValue では別値のままであることも）と、両方向の `Array.prototype.includes`

加えて、`jswani/value_hash_test.go` がハッシュと SameAs の契約を Go レベルで直接固定します（NaN ペイロードを含む。JS コードからは、ほとんどの経路が NaN を正規化するため作りにくい）。`jswani/map_test.go` の `TestOrderedMapCollision` は作り替えました。従来は旧 int/float ハッシュの不一致を利用して衝突を作っていましたが、今は BigInt キーと、そのハッシュに等しいビットを持つ float キーで本物の衝突を作ります。ミューテーション確認: int ハッシュの巻き戻し、`valueInt.SameAs` の巻き戻し、NaN 正規化の削除は、いずれも新しいテストを失敗させます。
