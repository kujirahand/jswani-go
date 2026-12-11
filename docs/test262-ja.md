# Test262 適合状況のベースライン

2026-12-11 に計測。test262 はコミット
`3af36bec45bd4f72d4b57366653578e1e4dafef7` にピン留めしています
（grafana/sobek と dop251/goja が最後にテストしたコミットと同じ）。

## 再現方法

```sh
just test262-fetch   # スイートを jswani/testdata/test262 へ取得（261 MB）
just test            # Test262 を含む全テスト
just test-tc39       # Test262 のみ
just test-short      # ユニットテストのみ（Test262 を除く）
```

`just test` は `-short` を付けず、`test262-fetch` を前提にするようにしたため、
スイートが無ければ自動で取得し、Test262 が常に実行されます。

## 結果

初回計測（2026-12-11）:

| 結果 | 件数 |
| ---- | ---- |
| PASS | 34,497 |
| FAIL | 0 |
| SKIP | 12,713 |
| 合計 | 47,210 |

`Array.fromAsync` 実装後（Issue #2、2026-12-11）:

| 結果 | 件数 |
| ---- | ---- |
| PASS | 34,586 |
| FAIL | 0 |
| SKIP | 12,624 |
| 合計 | 47,210 |

- 列挙された全テストに対する合格率: **73.3%**（従来 73.1%）
- `Array.fromAsync` を featuresBlackList から外し、Test262 の fromAsync
  テスト95件中89件が通るようになりました。残り6件はテスト本体が
  async generator を使っているため個別にスキップしています
  （async generator は未対応、Issue #3）。
async generator 実装後（Issue #3、2026-12-11）:

| 結果 | 件数 |
| ---- | ---- |
| PASS | 39,243 |
| FAIL | 0 |
| SKIP | 7,968 |
| 合計 | 47,211 |

- 列挙された全テストに対する合格率: **83.1%**（従来 73.3%）
- `async-iteration` を featuresBlackList から外しました。async generator、
  `for await...of`、AsyncFromSyncIterator が完全にサポートされ、
  実際に実行されたテストは全て合格しました。
- 新しく有効化されたテストの仕分けで、既存のパーサのバグが1件見つかり、
  同じ変更で修正しました。オブジェクトリテラルで `__proto__` という名前の
  メソッドやアクセサが、重複した `__proto__` 項目として誤って数えられて
  いました（Annex B.3.1 で数えるのは
  `PropertyName : AssignmentExpression` の形の項目だけです）。
  回帰テストは `jswani/tests/object_literal_test.go` にあります。
- async 関連で残っているスキップは `AsyncFunction-is-subclass.js` のみで、
  既存バグの Issue #11 が原因です。
- 実際に実行されたテストは全て合格（実行分の合格率は100%）。残りの16.9%は
  実行前にスキップされています。主な内訳は `jswani/tc39_test.go` の
  featuresBlackList によるもの（RegExp の unicode property escapes、
  Temporal、WeakRef、resizable ArrayBuffer など）と、
  明示的な skipList／skipPrefixes によるものです。
- Test262 全体の実行時間: 約63秒（この環境）。

## この数字の意味

FAIL が0件でも完全適合ではありません。既知の未対応は blacklist と skipList で
最初から除外されています。適合率を上げるには、機能ごとに除外を外していき、
FAIL 0 を維持することになります。

関連する作業:

- Issue #2: `Array.fromAsync`
- Issue #3: async generator / async iteration
