# デフォルト: レシピ一覧を表示
default:
    @just --list

# 全パッケージをコンパイルし、bin/jswani をビルド
build:
    go build ./...
    go build -o bin/jswani ./cmd/jswani

# 全テストを実行（Test262 を含む。スイートが無ければ取得する）
test *args: test262-fetch
    go test ./... {{args}}

# ユニットテストだけを素早く実行（Test262 を除く）
test-short *args:
    go test -short ./... {{args}}

# 全テストを実行（Test262 を含む、`test` と同じ）
test-all *args: test262-fetch
    go test ./... {{args}}

# 用意されている全テストをキャッシュなしで実行（通常 + レース検出、Test262 を含む）
test-full *args: test262-fetch
    go test -count=1 -timeout 30m ./... {{args}}
    go test -count=1 -race -timeout 30m ./... {{args}}

# レース検出付きでユニットテストを実行
test-race *args:
    go test -short -race ./... {{args}}

# ECMAScript Test262 テストスイートを取得（ピン留めしたコミット、取得済みなら何もしない）
test262-fetch:
    sh jswani/.tc39_test262_checkout.sh

# ECMAScript Test262 テストを実行
test-tc39 *args: test262-fetch
    go test -v -run TestTC39 ./jswani {{args}}

# ECMAScript Test262 で PASS したテスト一覧を抽出
test-tc39-passed *args: test262-fetch
    go test -v -run TestTC39 ./jswani {{args}} | sed -En 's/^.*PASS: TestTC39\/tc39\/(test\/.*.js).*$/\1/p' | sort -u

# ECMAScript Test262 で FAIL したテストを skipList 形式で抽出
test-tc39-failed *args: test262-fetch
    go test -v -run TestTC39 ./jswani {{args}} | sed -En 's/^.*FAIL: TestTC39\/tc39\/(test\/.*.js).*$/"\1": true,/p'

# jswani・goja・quickjs の比較結果をルートの bench.csv / bench.md に出力し、グラフと表彰を表示（既定: 1s）
bench file='bench.csv' benchtime='1s':
    #!/usr/bin/env bash
    set -eo pipefail
    tmpdir="$(mktemp -d)"
    trap 'rm -rf "$tmpdir"' EXIT
    csvtool="$tmpdir/benchcsv"
    viewtool="$tmpdir/benchview"
    raw="$tmpdir/bench.txt"
    go build -o "$csvtool" ./benchmarks/tools/benchcsv
    go build -o "$viewtool" ./benchmarks/tools/benchview
    (cd benchmarks/compare && go test -bench . -benchmem -benchtime={{benchtime}} -timeout 30m -run '^$' .) \
        | tee "$raw" \
        | "$viewtool" -benchtime {{benchtime}}
    "$csvtool" -o {{file}} "$raw"
    go run ./benchmarks/tools/benchmd {{file}} bench.md
    echo ""
    echo "💾 wrote {{file}} & bench.md"

# じっくり計測版（既定: 10s）
bench-long file='bench.csv' benchtime='10s':
    just bench {{file}} {{benchtime}}

# 既存のベンチマーク CSV からグラフ・表彰・サマリーを再表示
bench-show file='bench.csv':
    go run ./benchmarks/tools/benchview -from-csv {{file}}

# jswani 単体の結果を CSV に出力
bench-csv file='bench.csv':
    #!/usr/bin/env bash
    set -eo pipefail
    go test -bench . -benchmem -run '^$' ./benchmarks | go run ./benchmarks/tools/benchcsv -o {{file}}
    echo "wrote {{file}}"

# エンジンを選択して比較結果を CSV に出力
bench-compare-csv file='bench-compare.csv':
    #!/usr/bin/env bash
    set -eo pipefail
    tmpdir="$(mktemp -d)"
    trap 'rm -rf "$tmpdir"' EXIT
    go build -o "$tmpdir/benchcsv" ./benchmarks/tools/benchcsv
    (cd benchmarks/compare && go test -bench . -benchmem -run '^$' .) | "$tmpdir/benchcsv" -o {{file}}
    echo "wrote {{file}}"

# 2つのベンチマーク CSV を比較し allocs の劣化を表示
bench-diff base current threshold='5':
    go run ./benchmarks/tools/benchcsv diff -threshold {{threshold}} {{base}} {{current}}

# 静的解析（go vet）を実行
vet:
    go vet ./...

# staticcheck を実行（インストールされている場合）
lint:
    go vet ./...
    staticcheck ./...

# コードをフォーマット
fmt:
    gofmt -w .

# 依存関係を整理
tidy:
    go mod tidy

# ビルド・vet・ユニットテストを一括実行（Test262 は含まない）
check: build vet test-short

# ビルド成果物とテストキャッシュをクリア
clean:
    rm -rf bin
    go clean -testcache

# hello サンプルを実行
hello:
    @go run ./examples/hello
