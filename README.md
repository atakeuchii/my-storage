# my-storage

LSM-tree（Log-Structured Merge-tree）ベースの Key-Value ストレージエンジンを、スクラッチで実装するリポジトリ。

LevelDB / RocksDB と同じ**組み込み型ストレージエンジン**（DB サーバではなく、アプリのプロセス内にライブラリとして同居し、指定ディレクトリにデータを永続化する）。

同じ設計を 2 つの言語で実装している。

| ディレクトリ | 言語 | 状態 | 説明 |
|---|---|---|---|
| [`clojure/`](clojure/) | Clojure | 完成 | 最初の実装。GitHub Packages に Maven アーティファクトとして公開 |
| [`go/`](go/) | Go | 実装中 | Clojure 版の復習と Go 学習のための再実装。ファイル形式は互換なし |

## 構成要素（両実装共通）

```
put / get / delete / scan
        │
        ▼
  WAL（追記 + fsync）
        │
        ▼
  Memtable（ソート済み）── 閾値超過 ──▶ SSTable（不変・ソート済み・Bloom filter 付き）
                                              │
                                              ▼
                                   Compaction（k-way マージ・tombstone の物理削除）

  MANIFEST … 有効な SSTable 集合の台帳
  read path: memtable → immutables → SSTable（新 → 古）。newest wins
```

## 各実装

### Clojure 版

- 詳細：[`clojure/README.md`](clojure/README.md)
- テスト：`cd clojure && lein test`
- リリース：`v*` タグの push で GitHub Packages に公開

### Go 版

- カリキュラム：[`go/doc/curriculum.md`](go/doc/curriculum.md)
- テスト：`cd go && go test ./...`
- モジュールパス：`github.com/atakeuchii/my-storage/go`（タグは `go/vX.Y.Z` 形式）

## CI

| ワークフロー | 対象 | 内容 |
|---|---|---|
| `build.yml` | `clojure/` | `lein test` |
| `release.yml` | `clojure/` | `v*` タグで GitHub Packages へ deploy |
| `go.yml` | `go/` | `gofmt` / `go vet` / `go test -race` |
