[English version](goarch-386-build-176.md)

# GOARCH=386 ビルド失敗（Issue #176）

## 問題

リポジトリが 32bit x86 向けにビルドできなかった。ベース（main f482748、PR #175 マージ後）でエラーはちょうど1件:

```
$ GOARCH=386 go build ./...
# github.com/kujirahand/jswani-go/jswani
jswani/compiler_strcall.go:647:27: 1 << 31 (untyped int constant 2147483648) overflows int
```

該当箇所は融合 concat-chain 命令のガード:

```go
total := len(xs) + len(ys) + len(zs)
if total < 0 || total >= 1<<31 {
```

`total` は `int` で、型なし定数 `1<<31` は 32bit の `int` に収まらない。（PR #175 が `builtin_array.go` に追加した `1 << 31` は同 PR 内で解消済み。これはレビューが範囲外として残置したベース既存分。）

## 修正

```go
if total < 0 || uint64(total) >= uint64(1)<<31 {
```

- 64bit では完全に等価。`total >= 0` では変換は恒等で、`total < 0` では第1項が既にフォールバックする（変換後の値も 2^31 以上になる）。
- 386 でもコンパイルでき、非負の `total` は常時 2^31 未満なので高速経路に進み、ラップした（負の）`total` は第1項で捕捉される。
- import の変更は不要。

同種パターン（`int` に対する 2^31 以上の型なし定数）の走査では他の該当なし。唯一の他の `1 << 31` は `compiler.go` の `maskConst` で、符号なしの文脈で使われており 386 でもコンパイルできる。

## 検証

- `GOARCH=386 go build ./...` 合格。
- `GOARCH=386 go vet ./...` 合格（全テストファイルの 386 コンパイル確認も兼ねる）。
- 386 バイナリの実行はこの VM では確認できなかった。`GOARCH=386` でビルドした最小の Go hello-world でも起動直後に `Bad system call`（SIGSYS）で落ちるため、32bit 実行はコードではなく環境側で塞がれている。したがって検証はビルド／vet の段階までである。
