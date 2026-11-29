# LSM-tree ストレージエンジン自作カリキュラム（Go 版 / 復習＋Go 学習）

> **ゴール**: Clojure で作った `my-storage` を Go で作り直し、(1) LSM-tree の仕組みを復習し、(2) Go の設計作法とデータ構造の書き方を身につける。
> **前提**: Clojure 版（Day 0–14）は完成済み。仕組みは一度作っているので、**「Clojure ではタダで手に入っていたものが、Go では何になるか」**を各日の軸にする。
> **配置**: `my-storage/clojure/`（既存実装を移動）と `my-storage/go/`（新規）。
> **スコープ**: エンジン本体のみ。実践編で作った table / RESP サーバ / 転置インデックス / logstore はストレッチ扱い。
> **ファイル形式**: Clojure 版との互換性は持たない。Go で設計し直す（Day 3・6・8 で設計の選択肢を自分で比べる）。

---

## 何を深く理解して、どこは動けばいいか

| 区分 | 領域 | 扱い |
|---|---|---|
| ◎ 深掘り | **Go らしい設計** — パッケージ分割、interface の切り方、エラー処理、`[]byte` の所有権、イテレータの作法、Options の渡し方 | 事前チェック・ステップごとの質問をここに集中させる。「0 から設計を思い描く」課題もここで出す |
| ◎ 深掘り | **データ構造** — skiplist、k-way マージ（heap）、Bloom filter のビット操作、ブロック化された SSTable、ストリーミングコンパクション | 同上。バイト列・メモリ上の配置まで追う |
| △ 動けばいい | 並行性（Mutex・goroutine・channel） | 素直な設計で済ませる。`-race` が通れば OK。質問は 1 問程度 |
| △ 動けばいい | テストと計測（参照モデル比較・fuzz・ベンチ・pprof） | 手順を示してもらって回す。数字が取れれば OK |

各日の見出しに **◎ / ○ / △** を付ける。◎ の日は事前チェックを厚く、△ の日は用語集と 1 問だけ。

---

## 各日の進め方（共通）

1. **用語集**（初出の用語がある日）
2. **その日の実装概要の説明** → **事前チェック**（概念レベル、1 問ずつ、ヒント付き）
3. **ステップ実装**（最大 5 ステップ ＝ 実装 4 ＋ テスト/まとめ 1）
   - まず「とりあえず動くもの」を作り、何がダメかを体験してから改善する
   - コードを出す前に「コードの地図」（ファイルごとの目的・見るべき箇所・読まなくていい箇所）
   - ステップごとの質問は「ここをこう変えたら？」「エッジケースでは？」の形
4. **事後チェック** → **レポート**（目的・手法・結果・考察・結論）

各日にある **「Clojure 版の振り返り」** は、事前チェックで Clojure のコードと Go の設計を比較するための材料。

---

## リポジトリ構成（目標形）

```
my-storage/
├── clojure/                 ← 既存の project.clj, src/, test/, bench/, doc/ を移動
├── go/
│   ├── go.mod               ← module github.com/atakeuchii/my-storage/go
│   ├── db.go                ← 公開 API（Open / Put / Get / Delete / Scan / Close）
│   ├── options.go
│   ├── internal/
│   │   ├── memtable/        ← skiplist
│   │   ├── encoding/        ← レコードの直列化
│   │   ├── wal/
│   │   ├── sstable/         ← writer / reader / block
│   │   ├── bloom/
│   │   ├── manifest/
│   │   ├── iterator/        ← k-way マージ
│   │   └── compaction/
│   ├── doc/                 ← このカリキュラムとレポート
│   └── bench/
├── .github/workflows/       ← clojure 用と go 用に分ける
└── README.md                ← 両実装への入口
```

依存は下向きだけにする（Clojure 版と同じ層構造）：
`encoding → memtable / wal / bloom → sstable → manifest → iterator → compaction → db`
Go は **import の循環をコンパイルエラーにする**ので、この層構造が言語側から強制される。

---

## 全体スケジュール

| フェーズ | Day | テーマ | 深さ | Go で新しく学ぶこと |
|---|---|---|---|---|
| 0 | 0 | 準備・リポジトリ再編・Go 入門 | ○ | module、`go test`、パッケージと可視性 |
| 書き込み | 1 | KV API と素朴なメモリ実装 | ◎ | interface、`[]byte` vs `string`、エラー値、Options |
| | 2 | Memtable を skiplist で自作 | ◎ | 構造体とポインタ、乱数、ジェネリクスを使うかの判断 |
| | 3 | レコード形式の設計と WAL 書き込み | ◎ | `encoding/binary`（varint）、`hash/crc32`、`io.Writer` の合成 |
| | 4 | WAL リプレイと末尾破損 | ○ | `io.Reader`、`errors.Is`、`io.ErrUnexpectedEOF` |
| | 5 | flush トリガと immutable memtable | △ | `sync.RWMutex`、`-race` |
| | 6 | SSTable ライター（ブロック化） | ◎ | `bufio.Writer`、バイト列の組み立て |
| 読み込み | 7 | SSTable リーダー | ◎ | `io.ReaderAt`、`slices.BinarySearchFunc` |
| | 8 | Bloom filter | ◎ | `[]uint64` のビット操作、ハッシュの安定性 |
| | 9 | マニフェストと複数 SSTable | ○ | `encoding/json`、atomic rename、ディレクトリ fsync |
| | 10 | tombstone・イテレータ・k-way マージ・scan | ◎ | `container/heap`、Iterator interface vs `iter.Seq2` |
| 整理 | 11 | ストリーミングコンパクション | ◎ | イテレータ → ライターの直結、`defer` と後始末 |
| | 12 | size-tiered とバックグラウンド化 | △ | goroutine、channel、`sync.WaitGroup` |
| 品質 | 13 | 参照モデル比較・fuzz・クラッシュテスト | △ | `math/rand/v2`、`go test -fuzz` |
| | 14 | ベンチ・pprof・Clojure 版との比較・README | △ | `testing.B`（`b.Loop`）、pprof |

分量の増減・分割は Aki が調整する前提。

---

## Day 0 — 準備・リポジトリ再編・Go 入門　○

**目標**: Clojure 版を `clojure/` に移しても今まで通り動く状態にし、空の Go モジュールでテストが走るところまで。

**Clojure 版の振り返り**
- README の「アーキテクチャ」「形式仕様」「設計判断とトレードオフ」を読み直す。特に **flush / compaction のクラッシュ安全性の順序** と **newest wins**。

**ステップ**
1. **Clojure 版の移動**：`git mv` で `project.clj` `src` `test` `bench` `doc` を `clojure/` へ。`clojure/` 内で `lein test` が通ることを確認。
2. **CI の修正**：`build.yml` / `release.yml` に `working-directory: clojure`、キャッシュキーを `hashFiles('clojure/project.clj')` に。
   - 注意：リリースは `v*` タグで発火する。Go のサブディレクトリモジュールのタグは `go/v0.1.0` 形式になるので、`v*` には一致せず Clojure のリリースと混ざらない。
   - `my-text-search` / `my-git` は Maven アーティファクト経由で使っているので、成果物の座標が変わらなければ影響しない（次のリリース時に確認）。
3. **Go モジュール作成**：`go/` で `go mod init github.com/atakeuchii/my-storage/go`。空の `db.go` と `db_test.go` を置いて `go test ./...` が通る。`go vet` と `gofmt` も一度動かす。
4. **Go の最低限**：A Tour of Go の Basics・Methods and interfaces・Generics（Concurrency は Day 5 で必要になってからでいい）。Effective Go の「Names」「Errors」節。
5. **まとめ**：Go 用 CI（`setup-go` → `go vet` → `go test -race ./...`、`working-directory: go`）を追加。

**チェックポイント**
- [ ] `clojure/` で `lein test` がグリーン、CI も通る
- [ ] `go/` で `go test ./...` が通る
- [ ] Go でエクスポートされる名前（大文字始まり）と `internal/` の意味を説明できる

---

## フェーズ 1：書き込みパス

### Day 1 — KV API と素朴なメモリ実装　◎

**目標**: 公開 API の形を決め、`map` で動く一番素朴な実装と、Day 13 まで使う参照モデルを作る。

**Clojure 版の振り返り**
- `IKVStore` プロトコル、opts はただの map、キー・値は `String`、tombstone は `::tombstone` キーワード（センチネル）、見つからないときは `nil`。

**Go での論点（◎ 設計）**
- **キー・値の型**：`[]byte` か `string` か。`[]byte` にした場合、呼び出し側が `Put` の後でスライスを書き換えたら何が起きるか（**スライスは裏の配列を共有する**）。どこでコピーするか。
- **見つからないことの表し方**：`Get(key) ([]byte, error)` で `ErrNotFound` を返すか、`Get(key) ([]byte, bool, error)` か。空の値 `[]byte{}` と「無い」をどう区別するか。
- **tombstone の表し方**：Clojure のセンチネル値の代わりに、`Kind`（Put / Delete）を持つ構造体にする。Go の **ゼロ値** をどう活かすか。
- **interface をどこに置くか**：公開 API は具体型 `*DB` を返すのが Go の慣習（「interface を受け取り、struct を返す」）。interface が要るのは内部（Day 10 のイテレータなど）。
- **Options**：構造体を渡すか、Functional Options（`Open(dir, WithFlushThreshold(1000))`）か。

**ステップ**
1. `DB` 型と API の形を決める（上の論点を自分で選ぶ）。
2. `map[string][]byte` で実装。`Scan` は毎回キーを集めて `slices.Sort`。
3. 参照モデル（`map` ＋ソート）を `internal/` かテスト用パッケージに切り出す。
4. 素朴な実装の何がダメかを体験：件数を増やして `Scan` の時間を測り、「毎回ソート」のコストを見る → Day 2 の動機。
5. テーブル駆動テスト（Go の定番の書き方）で put / 上書き / 存在しない key / delete / 空の値。まとめ・レポート。

**チェックポイント**
- [ ] API の設計判断（型・NotFound・Options）を理由付きで説明できる
- [ ] `Put` に渡したスライスを後で書き換えても DB の中身が変わらない
- [ ] 「毎回ソート」の遅さを数字で見た

---

### Day 2 — Memtable を skiplist で自作　◎

**目標**: Clojure の `sorted-map` に相当する「ソート済みで、挿入も検索も速い」構造を自分で作る。

**Clojure 版の振り返り**
- `(atom (sorted-map))`。永続データ構造なので、flush 時に「今の memtable をそのまま SSTable に書きつつ、新しい空の memtable に書き込みを続ける」がタダでできた。Go の標準ライブラリにはソート済み map が無い。

**Go での論点（◎ データ構造）**
- 選択肢を自分で並べて比べる：ソート済みスライス＋二分探索挿入 / 平衡木 / B-tree / skiplist。LevelDB・RocksDB が skiplist を選んだ理由。
- skiplist のメモリ上の姿：ノード＝キー・値・`next [maxHeight]*node`（またはスライス）。高さは確率 1/4 で伸ばす（LevelDB は maxHeight 12、分岐 4）。
- 検索の経路：最上段から右へ進み、行き過ぎる手前で一段下がる。挿入は各段の「直前ノード」を記録しておいてつなぎ替える。
- ジェネリクス（`Skiplist[K, V]` ＋比較関数）にするか、`[]byte` 固定にするか。
- 更新（同じキーの上書き）とサイズ（概算バイト数）の追跡。

**ステップ**
1. まずソート済みスライス＋`slices.BinarySearch`＋挿入で memtable を作り、大量挿入で O(n) の挿入コスト（要素のずらし）を体験。
2. skiplist の検索を実装（高さ固定で手書きしてもいい）。
3. ランダムな高さ・挿入・上書き・`Len` / `ApproxSize` を実装。
4. 先頭から順にたどるイテレータを付け、DB の memtable を差し替える。
5. 参照モデルとのランダム比較テスト（簡易版）。スライス版との挿入時間の比較。まとめ・レポート。

**チェックポイント**
- [ ] skiplist の検索経路を図で説明できる（どのノードを通るか）
- [ ] 高さを全部 1 にしたら何が起きるか説明できる
- [ ] スライス版と skiplist 版の挿入時間の差を数字で見た

---

### Day 3 — レコード形式の設計と WAL 書き込み　◎

**目標**: WAL のレコード形式を Go で設計し直し、追記＋fsync を実装する。

**Clojure 版の振り返り**
- `[keyLen 4B][key][valLen 4B or -1][value][crc32 4B]`、ビッグエンディアン固定長、`DataOutputStream`。`:wal-fsync` で `:always` / N 件ごと / `:never`。

**Go での論点（◎ 設計）**
- 形式の選択肢を比べる：固定長 4B の長さ ／ **uvarint**（`binary.AppendUvarint`）／ tombstone を `-1` で表すか **kind バイト**を置くか ／ CRC をどこに置くか（先頭に置くと何が嬉しいか）。
- `encoding` パッケージは「`[]byte` に追記して返す」純粋関数（`AppendRecord(dst []byte, r Record) []byte`）にする。`append` で伸びるスライスの仕組み（len / cap）。
- WAL ライターは `*os.File` を直接持つか、`io.Writer` を受け取るか。テストで `bytes.Buffer` を渡せる形にする。
- fsync ＝ `(*os.File).Sync()`。`bufio.Writer` を挟んだら、`Flush` と `Sync` は何がどう違うか。

**ステップ**
1. レコード形式を設計し、バイト単位の図を書く（`put "ab" "xyz"` が何バイトか）。
2. `encoding.AppendRecord` / `DecodeRecord` を実装。
3. WAL ライター（追記・fsync ポリシー）を実装し、`Put` / `Delete` を「WAL → memtable」の順に。
4. `hexdump -C` で実際のファイルを見て、図と一致することを確認。
5. エンコード/デコードの往復テスト。まとめ・レポート。

**チェックポイント**
- [ ] 自分の形式を Clojure 版と比べ、何を変えて何が良くなったか説明できる
- [ ] hexdump の各バイトが何を意味するか読める

---

### Day 4 — WAL リプレイと末尾破損　○

**目標**: 起動時に WAL を読み直して memtable を復元する。末尾の壊れたレコードを安全に捨てる。

**Clojure 版の振り返り**
- 破損検出の三段構え（長さ不足 → `BufferUnderflowException`、負の長さ、CRC 不一致）。`try-read-record` が `nil` を返したらそこで打ち切る。

**Go での論点**
- 例外が無いので、「ファイル終端（正常）」「途中で切れた（末尾破損）」「CRC 不一致」をエラー値で区別する：`io.EOF` と `io.ErrUnexpectedEOF`、`io.ReadFull` の振る舞い、自前のセンチネルエラー、`errors.Is` / `fmt.Errorf("...: %w", err)`。
- 末尾破損を見つけたら、ファイルをその位置で切り詰める（`Truncate`）か、無視して上書きしていくか。

**ステップ**
1. `bufio.Reader` でレコードを順に読むリーダー。
2. 三種類の終わり方をエラー値で区別。
3. `Open` でリプレイ → memtable 復元。
4. 末尾を数バイト削る・1 バイト化けさせるテスト。
5. 「書く → DB を捨てる → 開き直す → 読める」テスト。まとめ・レポート。

**チェックポイント**
- [ ] 書く → 捨てる → リプレイ → 読める
- [ ] 末尾破損でも起動が落ちない
- [ ] `io.EOF` と `io.ErrUnexpectedEOF` の違いを説明できる

---

### Day 5 — flush トリガと immutable memtable　△

**目標**: memtable が閾値を超えたら immutable に切り替え、新しい memtable で書き込みを続ける。

**Clojure 版の振り返り**
- `swap-vals!` で「古い memtable を取り出しつつ空に差し替える」を原子的に。副作用は CAS ループの外で 1 回だけ。

**Go での論点（△ 動けばいい）**
- Go には atom が無い。`sync.RWMutex` で DB の状態（memtable・immutables・SSTable 一覧）を守る。flush 本体（ファイル書き込み）はロックの外で行う。
- skiplist は可変なので、immutable に移したら**誰も書き換えない**ことを規約で守る（Clojure では言語が保証していた）。

**ステップ**
1. 閾値（概算バイト数）で memtable → immutables に切り替え（この日は flush 先はまだ無く、溜めるだけでもいい）。
2. `Get` の探索順を memtable → immutables（新 → 古）に。
3. WAL の切り替え（memtable ごとに WAL ファイルを分ける）。
4. 複数 goroutine から Put / Get して `go test -race`。
5. テスト。まとめ・レポート。

**チェックポイント**
- [ ] 閾値を小さくすると切り替わる
- [ ] 切り替え中も Put を取りこぼさない
- [ ] `-race` で警告が出ない

---

### Day 6 — SSTable ライター（ブロック化）　◎

**目標**: immutable memtable をソート済みの不変ファイルとして書き出す。

**Clojure 版の振り返り**
- データ部・スパースインデックス（`index-interval` 件ごと or `block-size` バイトごと）・Bloom 部・28B のフッター（`MYSSTBL1`）。末尾から辿れる設計。

**Go での論点（◎ データ構造・設計）**
- 形式を設計し直す。候補：
  - **データブロック**（4KB 程度で区切る）＋ **ブロックインデックス**（各ブロックの最後のキー → offset・length）。Clojure 版の「スパースインデックス＋線形スキャン」と何が違うか
  - ブロックごとの CRC を入れるか
  - フッター：インデックス・Bloom の位置と長さ、エントリ数、マジック、バージョン
- 書き出しは `bufio.Writer` ＋「何バイト書いたか」のカウンタ（`io.Writer` を包む小さな型を作る＝Go らしい合成）。
- ライターの API：`w.Add(key, value)` を順に呼んで `w.Finish()`。入力がソート済みでないときにどうするか（エラーにするか panic か）。

**ステップ**
1. 形式を設計し、バイトレイアウトの図を書く。
2. データブロックの組み立てと書き出し。
3. ブロックインデックスとフッター。
4. flush をつなぐ：immutable → SSTable 書き出し → WAL 削除（順序は Clojure 版と同じ理由で）。
5. hexdump で構造を確認。まとめ・レポート。

**チェックポイント**
- [ ] SSTable のバイトレイアウトを図で説明できる
- [ ] ブロックの大きさを変えると何が変わるか説明できる
- [ ] **フェーズ 1 完了**：WAL → memtable → SSTable が通った

---

## フェーズ 2：読み込みパス

### Day 7 — SSTable リーダー　◎

**目標**: SSTable から単一キーを引く。

**Clojure 版の振り返り**
- `FileChannel` の位置指定 read、インデックスをメモリにロードして直前のオフセットへ飛び線形スキャン。

**Go での論点**
- `io.ReaderAt`（`(*os.File).ReadAt`）：位置指定読み込みなので、複数 goroutine から同時に読んでも位置を取り合わない。
- フッター → インデックスをロード → `slices.BinarySearchFunc` で対象ブロックを特定 → ブロックを 1 回で読み、メモリ上で探す。
- 読んだブロックの `[]byte` から返す値を**コピーするか、スライスで返すか**（Day 1 の所有権の話の続き）。

**ステップ**
1. フッターとインデックスの読み込み（マジック・バージョン検証）。
2. ブロックの特定と読み込み。
3. ブロック内の探索。
4. `Get` の探索順に SSTable（新 → 古）を加える。
5. 「同じキーを更新 → flush を 2 回 → 新しい値が返る」テスト。まとめ・レポート。

**チェックポイント**
- [ ] flush 済みのキーを SSTable から引ける
- [ ] 1 回の Get で何バイト読んでいるか説明できる

---

### Day 8 — Bloom filter　◎

**目標**: 「この SSTable にキーが無い」を速く判定してファイルを読まずに済ませる。

**Clojure 版の振り返り**
- `java.util.BitSet`、`clojure.lang.Murmur3` で h1、それを再ハッシュして h2、`h1 + i*h2 mod m`。最適な m・k の式。`stats` の read-amp と skips。

**Go での論点（◎ データ構造）**
- ビット配列を `[]uint64` で自作：ビット i は `words[i/64]` の `1 << (i%64)`。`i>>6` と `i&63` で書く意味。
- ハッシュの選び方：`hash/fnv`、`hash/maphash`、自作の Murmur3 など。**`hash/maphash` はプロセスごとに種が変わる**。Bloom をファイルに保存するなら、それで何が起きるか。
- ディスク上の形式（m、k、ビット列）とバイトオーダー。

**ステップ**
1. ビット配列とダブルハッシュ。
2. m・k の計算、`Add` / `MayContain`。
3. SSTable ライター / リーダーに組み込み。
4. 統計（Get あたり何枚読んだか・何枚スキップしたか）を取る。
5. 偽陰性ゼロのテスト、実測の偽陽性率と理論値の比較。まとめ・レポート。

**チェックポイント**
- [ ] 存在しないキーの Get で SSTable の読み込みが減ることを数字で見た
- [ ] 偽陽性率の実測値が目標値に近い
- [ ] ハッシュを `maphash` にしたら何が壊れるか説明できる

---

### Day 9 — マニフェストと複数 SSTable　○

**目標**: 有効な SSTable の集合を台帳で管理し、再起動後に正しく復元する。

**Clojure 版の振り返り**
- `MANIFEST.edn`、temp に書く → fsync → atomic move。ディレクトリスキャンではなく台帳が唯一の真実。

**Go での論点**
- `encoding/json` と構造体タグ。
- temp → `Sync` → `os.Rename`。さらに**ディレクトリ自体の fsync**（ファイル名の変更をディスクに確定させる）。Clojure 版にはこれが無かった。無いと何が起こりうるか。
- ファイル番号の採番を台帳に持たせる（Clojure 版はタイムスタンプ＋カウンタ）。

**ステップ**
1. マニフェストの読み書き（原子的更新）。
2. flush の順序を「SSTable 書く → マニフェスト更新 → WAL 削除」に。
3. `Open`：マニフェスト読み込み → SSTable を開く → 残っている WAL をリプレイ。
4. 台帳に無い孤児ファイルの扱い（無視 or 削除）。
5. 再起動テスト。まとめ・レポート。

**チェックポイント**
- [ ] 再起動しても SSTable 群＋未 flush 分が復元される
- [ ] flush のどこで落ちても、データが消えない理由を説明できる

---

### Day 10 — tombstone・イテレータ・k-way マージ・scan　◎

**目標**: すべての層を 1 本のソート済みストリームにまとめ、範囲取得と削除を正しく扱う。

**Clojure 版の振り返り**
- `merge-sorted`：lazy seq で、毎回すべてのソースの先頭を比べて最小を選ぶ（ソース数 k に対して 1 要素あたり O(k)）。同じキーはソースの番号が小さい（新しい）方が勝つ。

**Go での論点（◎ 設計・データ構造）**
- **イテレータの形**を 2 通り比べる：
  - LevelDB 型の interface：`Next() bool` / `Key()` / `Value()` / `Err()` / `Close()`
  - Go 1.23 の `iter.Seq2[K, V]`（`for k, v := range db.Scan(a, b)`）
  - エラーと後始末（ファイルを閉じる）をそれぞれどう扱うか。内部と公開 API で使い分けるか。
- **k-way マージを `container/heap` で**：`heap.Interface` を満たす型を作る（Go の interface 設計の実例）。同じキーはソースの番号で勝敗を付ける。1 要素あたり O(log k)。
- memtable・immutables・各 SSTable のイテレータを同じ interface にそろえる。
- tombstone は内部のイテレータでは残し、公開の Scan の直前で落とす。

**ステップ**
1. イテレータ interface を決め、memtable と SSTable に実装（ブロックをまたいで進む）。
2. heap による k-way マージ（newest wins）。
3. `Delete` を tombstone として通し、`Get` / `Scan` で正しく「無い」扱いに。
4. 公開の `Scan`（`iter.Seq2` にするかどうかを Step 1 の比較で決める）。
5. 参照モデルとの scan 比較テスト。Clojure 版の O(k) マージとの比較。まとめ・レポート。

**チェックポイント**
- [ ] put → flush → delete → get で「無い」（古い SSTable に実体があっても）
- [ ] scan がソート順で、削除済みを含まない
- [ ] 2 つのイテレータの形の長所・短所を説明できる
- [ ] **フェーズ 2 完了**

---

## フェーズ 3：コンパクションと仕上げ

### Day 11 — ストリーミングコンパクション　◎

**目標**: 複数の SSTable を 1 つにマージする。Clojure 版の既知の制約（マージ結果を全部メモリに載せてから書く）を解消する。

**Clojure 版の振り返り**
- `compact!` は `(vec merged)` で全件をメモリに実体化してから `write-sstable!`。実践編テーマ 1 で、上位 tier のマージが重くなる原因だった。最古の SSTable を含むときだけ tombstone を物理削除。

**Go での論点（◎ データ構造）**
- マージイテレータ → SSTable ライターに直結して、1 件ずつ流す。メモリに載るのはブロック 1 つ分＋インデックス程度。
- Bloom は書き始める前に件数 n が要る。全件数が分からないとき、入力 SSTable の件数の合計（上限）で作ると何が起きるか（ビットが余る＝偽陽性率は下がる、サイズが増える）。
- 新ファイル書く → マニフェスト差し替え → 古いファイル削除、の順序。途中で失敗したら作りかけのファイルを消す（`defer` で後始末）。

**ステップ**
1. まず Clojure 版と同じ「全部メモリに集めてから書く」で動かし、件数を増やしてメモリ使用量を見る。
2. ストリーミングに書き換える。
3. tombstone の物理削除（最古を含むときだけ）。
4. マニフェスト差し替えと古いファイル削除。
5. メモリ使用量の比較、マージ後に容量が減るテスト。まとめ・レポート。

**チェックポイント**
- [ ] 2 枚 → 1 枚にマージでき、削除済みデータが消えて容量が減る
- [ ] ストリーミング版でメモリ使用量が件数に比例しないことを確認した

---

### Day 12 — size-tiered とバックグラウンド化　△

**目標**: いつ何をマージするかの方針と、書き込みを止めずに flush / コンパクションを回す仕組み。

**Clojure 版の振り返り**
- `pick-compaction`（サイズの近い隣接 SSTable が threshold 枚並んだら）、`:compaction-size-ratio`。

**Go での論点（△ 動けばいい）**
- 背景処理用の goroutine を 1 本。「仕事があるよ」の合図は容量 1 の channel、`Close` で止めて `sync.WaitGroup` で終了を待つ。
- コンパクション中に Get が古い SSTable を読んでいたら、ファイルを消してよいか（参照カウント）。最低限の対処で済ませる。

**ステップ**
1. size-tiered の選択ロジック（Clojure 版の移植）。
2. 背景 goroutine で flush とコンパクションを回す。
3. `Close` の後始末（goroutine を止める・ファイルを閉じる）。
4. 大量 Put で SSTable が増えて自動で減ることを確認。
5. `-race` 付きテスト。まとめ・レポート。

**チェックポイント**
- [ ] 大量 put で自動コンパクションが走り、枚数が減る
- [ ] `Close` 後に goroutine が残らない

---

### Day 13 — 参照モデル比較・fuzz・クラッシュテスト　△

**目標**: ランダムな操作列で、参照モデル（`map`＋ソート）と結果が一致することを機械的に確かめる。

**Clojure 版の振り返り**
- `test.check` で操作列を生成し、flush / compaction を挟んでも `sorted-map` と一致。縮小（shrinking）で最小の失敗例が出た。

**Go での論点（△ 動けばいい）**
- Go 標準には shrinking 付きのプロパティテストが無い。`math/rand/v2` で種を固定して操作列を作り、失敗したら種を表示する（再現できればいい）。
- `go test -fuzz` で WAL / SSTable のデコーダに壊れたバイト列を食わせて、panic しないことを確かめる。
- クラッシュテスト：flush・コンパクションの各段階でエラーを注入して止め、開き直して一貫性を確認。

**ステップ**
1. 操作列生成と参照モデルとの比較（Put / Delete / Get / Scan / 強制 flush / 強制コンパクション / 開き直し）。
2. 見つかったバグを直す。
3. デコーダの fuzz テスト。
4. 途中停止からの回復テスト。
5. まとめ・レポート。

**チェックポイント**
- [ ] 数千ケースで参照モデルと一致する
- [ ] fuzz で panic しない
- [ ] flush / コンパクション途中で止めても回復する

---

### Day 14 — ベンチ・pprof・Clojure 版との比較・README　△

**目標**: 数字で挙動を確かめ、Clojure 版と比べ、人に見せられる状態にする。

**ステップ**
1. `testing.B`（Go 1.24 の `b.Loop`）で書き込み tps・Get レイテンシ・read-amp を計測。Clojure 版の README のベンチと同じ条件（20,000 件 put → 3,000 回ランダム Get）でもそろえて測る。
2. パラメータを振る：memtable 閾値・ブロックサイズ・Bloom の偽陽性率・fsync ポリシー。
3. `go test -cpuprofile` と `go tool pprof` でホットスポットを 1 つ見つけて直す。
4. README（アーキテクチャ・形式仕様・設計判断・ベンチ結果・Clojure 版との違い）。
5. 振り返り：「Clojure でタダだったもの／Go で自分で作ったもの」の一覧。最終レポート。

**チェックポイント**
- [ ] 実測の数字が手元にある（測っていない数字は載せない）
- [ ] Clojure 版との違いを、設計の理由と数字で説明できる
- [ ] **完成**

---

## 完成の定義

- [ ] `Put / Get / Delete / Scan / Close` が動く
- [ ] WAL で再起動後もデータが残る（末尾破損込み）
- [ ] memtable は自作 skiplist、閾値で SSTable に flush
- [ ] SSTable はブロック化＋ブロックインデックス＋Bloom filter
- [ ] k-way マージ（heap）で newest wins の Get / Scan
- [ ] 削除は tombstone、コンパクションで物理削除（ストリーミング）
- [ ] size-tiered コンパクションが背景で自動で走る
- [ ] 参照モデルとのランダム比較・fuzz・クラッシュテストが通る
- [ ] ベンチ結果と README がある

---

## Clojure 版 → Go 版 対応表（復習用）

| 部品 | Clojure 版 | Go 版 |
|---|---|---|
| memtable | `(atom (sorted-map))`（永続データ構造） | 自作 skiplist ＋ `sync.RWMutex` |
| 原子的な切り替え | `swap-vals!` | ロック内でポインタ差し替え、immutable は書き換えない規約 |
| tombstone | `::tombstone` センチネル | `Kind` フィールド |
| 見つからない | `nil` / `::not-found` | `ErrNotFound` or `(v, ok)` |
| バイト列 | `DataOutputStream` / `ByteBuffer` | `binary.Append*` / `[]byte` |
| 破損検出 | 例外（`BufferUnderflowException`） | エラー値（`io.ErrUnexpectedEOF`、`errors.Is`） |
| 位置指定読み | `FileChannel.read(buf, pos)` | `io.ReaderAt` |
| Bloom | `BitSet` ＋ Murmur3 | `[]uint64` ＋ 安定したハッシュ |
| マニフェスト | EDN ＋ atomic move | JSON ＋ rename ＋ ディレクトリ fsync |
| マージ | lazy seq、O(k) | heap、O(log k)、イテレータ |
| コンパクション | 全件をメモリに実体化 | ストリーミング |
| 背景処理 | （同期 or `future`） | goroutine ＋ channel |
| プロパティテスト | `test.check`（shrinking あり） | 種固定の乱数 ＋ fuzz |

---

## リファレンス

- **DDIA 第 3 章**（再読。今回は「Go でどう書くか」を考えながら）
- **LevelDB の実装**：`db/skiplist.h`、`table/format.md`（SSTable 形式）、`doc/impl.md`
- **Go 製の LSM 実装**（行き詰まったときに読む。先に読まない）：Pebble（CockroachDB）、goleveldb、Badger
- A Tour of Go / Effective Go / Go 標準ライブラリのドキュメント（`encoding/binary`、`io`、`container/heap`、`iter`、`testing`）
- Kirsch & Mitzenmacher, "Less Hashing, Same Performance"（ダブルハッシュ）

---

## ストレッチ目標

- ブロックキャッシュ（LRU）／ブロック圧縮（snappy）
- シーケンス番号による MVCC とスナップショット読み取り（Clojure 版では不変性でタダだったものを自分で作る）
- leveled compaction
- 実践編の移植：RESP サーバ（`net` ＋ goroutine per connection）、table、転置インデックス
- `go/v0.1.0` タグを付けて他の Go プロジェクトからライブラリとして使う
