[English version](elem-copy-fusion-52.md)

# 要素アクセスのロード融合・段階2（Issue #52）

目的: Issue #52 の段階2（要素アクセス前後のロード融合、Fannkuch 型）
を仕上げる。段階1（数値演算の3番地化）は実施済み。レシーバ・添字とも
単純な局所変数の `a[i]` 読み書きは `getElemLocal`/`setElemLocal` に、
汎用のロード列はレジスタ融合（`regGetElem`/`regSetElem`）にすでに
融合されている。残っていたのは要素の**コピー文**である:

```js
dst[d] = src[s]
```

これは `<dst のロード> <d のロード> <SRC> setElemP` にコンパイルされ、
SRC は `getElemLocal` または `regGetElem` で、3〜4命令として実行されて
いた。fannkuch-redux では、残っていた `_setElemP` の実行（1回あたり
4,118,420 回）のほぼ全部がこの形だった。

## 実装内容

`jswani/compiler_stackfuse.go` にピープホール融合 `elemCopy` を追加し、
`fuseRegOps` の `fuseLoadStackPair` の直後で実行する。マッチ条件:

- 宛先オペランドが `loadStackPair`、またはレジスタオペランドの
  ロード2つ（`regSrcOf`、レシーバは定数不可）
- SRC が `*getElemLocal` 1スロット、または `*regGetElem`（`skip+1`
  スロット）
- 終端が `setElemP` または `setElemStrictP`（文形式のみ）

融合命令は先頭スロットだけを置き換え、残りの元命令は途中へのジャンプ
用に残す。実行時は宛先オペランドを読み（副作用なし、汎用列と同じ順序）、
宛先に `plainArrayElem` チェックを行い、ソース要素を同じ素の配列用
fast path（ユーザーコードを実行しない）で読み、書き込む。素でない
オペランドや要素（穴、プロトタイプ要素、getter、setter、Proxy、
凍結配列、TDZ）は、変更を加える前に未加工の元列へ deopt する。
要素アクセス自体の fast path（#36）には触っていない。
`var enableElemCopy` で融合の on/off を切り替えて A/B 計測できる。

## 計測（ベースライン main 5528131、この VM）

opcount ビルド、各ベンチマークプログラムを1回実行:

| 指標（fannkuch-redux） | 変更前 | 変更後 |
| --- | ---: | ---: |
| 総実行命令数 | 41,069,092 | 32,832,402（−20.1%） |
| `_setElemP` | 4,118,420 | 35 |
| `elemCopy` | 0 | 4,118,385 |
| `loadStackPair` | 4,464,785 | 346,400 |
| `getElemLocal` | 1,959,200 | 346,440 |
| `regGetElem` | 3,954,891 | 1,449,306 |

Sorting でも同じ形で、deopt はゼロだった: `_setElemP`
2,370,793 → 1,873,725、`getElemLocal` 5,719,572 → 5,222,504 で、
差分は `elemCopy` の実行 497,068 回とちょうど一致する。

時間は同一ツリー A/B（`enableElemCopy` の on/off、交互ラウンド、
中央値）: FannkuchRedux は負荷下で1回あたり約 833 ms 対約 1,047 ms
（約 −20%）。この共有 VM では絶対時間は大きくぶれる。B/op と
allocs/op は全ベンチで不変（例: FannkuchRedux は両モードとも、
また pristine main でも 10,370 B/op・70 allocs/op）。他ベンチの
交互 A/B でも決定的な退行はなく、命令数は減るか同等にとどまる
（`elemCopy` が発動しない StringConcat は不変）。

## 検証

- 新規の意味論テスト `jswani/tests/elem_copy_fusion_test.go`
  （29ケース＋TDZ スタック位置のテスト）: コピーループ、回転・反転、宛先の添字やレシーバを
  書き換えるソース getter／Proxy での評価順序、宛先の setter／
  Proxy／素のオブジェクト、length の拡張、穴、プロトタイプ要素、
  凍結配列（sloppy／strict）、宛先・ソース・添字の TDZ、null
  レシーバ、文字列ソース、式形式。
- 新規の opcount テスト `jswani/tests/elem_copy_fusion_opcount_test.go`:
  3つのソース形（`a[i]`、`a[i + 1]`、`a[k - i]`）で n = 1000 のとき
  `elemCopy` がちょうど 2,999 回実行され、`_setElemP` は実行されない。
- ミューテーションテスト（レビュー前に実施）: 変異5件（宛先ガード
  除去、値を宛先から取る、ソースガード除去、`totalSlots` の
  off-by-one、宛先オペランドの入れ替え）。全件 kill。入れ替え変異は
  当初 survive したため、専用テスト（`dstOperandsNotSwapped`:
  数値レシーバ＋配列値の添字）を追加して kill した。
- `go vet ./jswani/...` クリーン、`go test ./...` 全合格、
  Test262 フル実走合格（FAIL 0）。
