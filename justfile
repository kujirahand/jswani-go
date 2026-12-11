# デフォルト: レシピ一覧を表示
default:
    @just --list

# 全パッケージをコンパイルし、bin/jswani をビルド
build:
    go build ./...
    go build -o bin/jswani ./cmd/jswani

# ユニットテストを実行（Test262 を除く）
test *args:
    go test -short ./... {{args}}

# 全テストを実行（Test262 を含む）
test-all *args:
    go test ./... {{args}}

# レース検出付きでユニットテストを実行
test-race *args:
    go test -short -race ./... {{args}}

# ECMAScript Test262 テストを実行
test-tc39 *args:
    go test -v -run TestTC39 ./jswani {{args}}

# ECMAScript Test262 で PASS したテスト一覧を抽出
test-tc39-passed *args:
    go test -v -run TestTC39 ./jswani {{args}} | sed -En 's/^.*PASS: TestTC39\/tc39\/(test\/.*.js).*$/\1/p' | sort -u

# ECMAScript Test262 で FAIL したテストを skipList 形式で抽出
test-tc39-failed *args:
    go test -v -run TestTC39 ./jswani {{args}} | sed -En 's/^.*FAIL: TestTC39\/tc39\/(test\/.*.js).*$/"\1": true,/p'

# ベンチマークを実行
bench pattern='.':
    go test -bench={{pattern}} -benchmem -run='^$' ./...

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

# ビルド・vet・テストを一括実行
check: build vet test

# ビルド成果物とテストキャッシュをクリア
clean:
    rm -rf bin
    go clean -testcache

# hello サンプルを実行
hello:
    @go run ./examples/hello
