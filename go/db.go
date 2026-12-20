package storage

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/atakeuchii/my-storage/go/internal/base"
	"github.com/atakeuchii/my-storage/go/internal/manifest"
	"github.com/atakeuchii/my-storage/go/internal/memtable"
	"github.com/atakeuchii/my-storage/go/internal/sstable"
	"github.com/atakeuchii/my-storage/go/internal/wal"
)

var (
	// ErrNotFound は、キーが存在しないときに Get が返すエラー。
	ErrNotFound = errors.New("storage: not found")
	// ErrCorruptWAL は、最新でない WAL が壊れていて起動できないことを表す。
	ErrCorruptWAL = errors.New("storage: corrupt WAL")
	// ErrInvalidOption は、Open に渡した設定値が不正なことを表す。
	ErrInvalidOption = errors.New("storage: invalid option")
)

// KV は Scan が返す1件分のキーと値。
type KV struct {
	Key   []byte
	Value []byte
}

// Stats は、DB 全体の読み込みの統計（いま開いている SSTable の合計）。
type Stats struct {
	Tables     int   // SSTable の枚数
	BlockReads int64 // SSTable のブロックをディスクから読んだ回数
	BloomSkips int64 // Bloom filter で「絶対に無い」と分かり、読まずに済んだ回数
}

// Stats は、いまの統計を返す。
func (db *DB) Stats() Stats {
	db.mu.RLock()
	defer db.mu.RUnlock()
	s := Stats{Tables: len(db.tables)}
	for _, t := range db.tables {
		ts := t.r.Stats()
		s.BlockReads += ts.BlockReads
		s.BloomSkips += ts.BloomSkips
	}
	return s
}

// RecoveryInfo は、Open のときに WAL から復元した結果。
type RecoveryInfo struct {
	Records      int   // 復元したレコードの件数
	DroppedBytes int64 // 壊れていたので切り詰めた末尾のバイト数
	Reason       error // 切り詰めた理由（nil なら切り詰めていない）
}

// immutable は、書き込みを終えた memtable と、その中身を記録した WAL の番号の組。
type immutable struct {
	mem    *memtable.Memtable
	walNum uint64
}

// table は、開いている SSTable と、そのファイル番号の組。
type table struct {
	r   *sstable.Reader
	num uint64
}

// DB はストレージエンジン本体。
type DB struct {
	dir  string
	opts options

	mu       sync.RWMutex       // 以下のフィールドを守る
	mem      *memtable.Memtable // いま書き込み中の memtable
	wal      *wal.Writer        // mem の中身を記録している WAL
	walNum   uint64             // wal のファイル番号
	nextNum  uint64             // 次に使うファイル番号（WAL と SSTable で共通）  ← 追加
	imm      []immutable        // immutables。imm[0] が一番新しい
	tables   []table            // SSTable。tables[0] が一番新しい
	recovery RecoveryInfo
}

// sstFileName は番号から SSTable のファイル名を作る（例：sst-000001.sst）。
func sstFileName(num uint64) string {
	return fmt.Sprintf("sst-%06d.sst", num)
}

// walFileName は番号から WAL のファイル名を作る（例：wal-000001.log）。
func walFileName(num uint64) string {
	return fmt.Sprintf("wal-%06d.log", num)
}

// listSSTables は dir にある SSTable の番号を、古い順（番号の小さい順）に返す。
func listSSTables(dir string) ([]uint64, error) {
	return listNumbered(dir, "sst-*.sst", "sst-%06d.sst")
}

// listWALs は dir にある WAL の番号を、古い順（番号の小さい順）に返す。
func listWALs(dir string) ([]uint64, error) {
	return listNumbered(dir, "wal-*.log", "wal-%06d.log")
}

// listNumbered は、pattern に合うファイル名から format で番号を読み取り、小さい順に返す。
func listNumbered(dir, pattern, format string) ([]uint64, error) {
	paths, err := filepath.Glob(filepath.Join(dir, pattern))
	if err != nil {
		return nil, err
	}
	var nums []uint64
	for _, p := range paths {
		var num uint64
		if _, err := fmt.Sscanf(filepath.Base(p), format, &num); err == nil {
			nums = append(nums, num)
		}
	}
	slices.Sort(nums)
	return nums, nil
}

// maybeSwitchLocked は、memtable が上限を超えていれば切り替える。db.mu を持った状態で呼ぶ。
func (db *DB) maybeSwitchLocked() error {
	if db.mem.ApproxSize() < db.opts.flushThreshold {
		return nil
	}
	return db.switchMemtableLocked()
}

// switchMemtableLocked は、いまの memtable を immutables の先頭に移し、新しい memtable と WAL に切り替える。
// db.mu を持った状態で呼ぶ。
func (db *DB) switchMemtableLocked() error {
	// 新しいWALを先に作る
	next := db.allocFileNumLocked()
	w, err := wal.Create(filepath.Join(db.dir, walFileName(next)), db.opts.syncEvery)
	if err != nil {
		return err
	}
	// 古いWALを閉じる
	if err := db.wal.Close(); err != nil {
		w.Close()
		return err
	}
	// 古いmemtableをimmutableの先頭へ、新しいmemtableとWALに差し替える
	db.imm = append([]immutable{{mem: db.mem, walNum: db.walNum}}, db.imm...)
	db.mem, db.wal, db.walNum = memtable.New(), w, next
	return db.flushLocked()
}

// flushLocked は、immutables を古い順にすべて SSTable に書き出す。db.mu を持った状態で呼ぶ。
func (db *DB) flushLocked() error {
	for len(db.imm) > 0 {
		if err := db.flushOldestLocked(); err != nil {
			return err
		}
	}
	return nil
}

// flushOldestLocked は、一番古い immutable を SSTable に書き出し、読める層に加えてから、
// immutable をメモリから外して、対応する WAL を消す。db.mu を持った状態で呼ぶ。
func (db *DB) flushOldestLocked() error {
	oldest := db.imm[len(db.imm)-1]
	path := filepath.Join(db.dir, sstFileName(oldest.walNum))

	// キー順に書き出し、fsyncしてrename
	if err := sstable.WriteFile(path, sstable.DefaultBlockSize, oldest.mem.Scan(nil, nil)); err != nil {
		return err
	}
	r, err := sstable.Open(path)
	if err != nil {
		return err
	}

	// 台帳を更新する。ここで初めて、新しい SSTable が「有効」になる。
	// oldest を外した後に残る一番古い WAL が、新しい logNum になる。
	tables := append([]table{{r: r, num: oldest.walNum}}, db.tables...)
	logNum := db.walNum
	if len(db.imm) >= 2 {
		logNum = db.imm[len(db.imm)-2].walNum
	}
	if err := db.saveManifestLocked(tables, logNum); err != nil {
		r.Close()
		return err
	}

	// 読める層に加え、immutable を外す
	db.tables = tables
	db.imm = db.imm[:len(db.imm)-1]

	// flush 済みの WAL を消す
	if err := os.Remove(filepath.Join(db.dir, walFileName(oldest.walNum))); err != nil {
		return err
	}
	return sstable.SyncDir(db.dir)
}

// replayInto は WAL を読み、新しい memtable に復元して返す。
func replayInto(path string) (*memtable.Memtable, wal.ReplayResult, error) {
	mem := memtable.New()
	res, err := wal.Replay(path, func(e base.Entry) {
		if e.Kind == base.KindPut {
			mem.Put(e.Key, e.Value)
		} else {
			mem.Delete(e.Key)
		}
	})
	return mem, res, err
}

// Open は dir を保存先とする DB を開く。dir が無ければ作る。
// 既に WAL があれば、WAL 1本ごとに memtable を復元する（最新の WAL → 書き込み中の memtable、それ以外 → immutables）。
func Open(dir string, opts ...Option) (*DB, error) {
	o := defaultOptions()
	for _, opt := range opts {
		opt(&o)
	}

	if o.flushThreshold <= 0 {
		return nil, fmt.Errorf("%w: flushThreshold must be positive, got %d", ErrInvalidOption, o.flushThreshold)
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}

	// 台帳を読み、書きかけの .tmp と孤児の SSTable を消して、台帳にある SSTable を開く
	m, found, err := manifest.Load(dir)
	if err != nil {
		return nil, err
	}
	db := &DB{dir: dir, opts: o}
	if err := db.openTables(m, found); err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			db.closeTables()
		}
	}()

	// flush 済みの WAL を消し、残りの WAL の番号を得る
	nums, err := db.liveWALs(m.LogNum)
	if err != nil {
		return nil, err
	}

	// WAL が1本も無ければ、新しい WAL を作って終わり
	if len(nums) == 0 {
		num := db.allocFileNumLocked()
		w, err := wal.Create(filepath.Join(dir, walFileName(num)), o.syncEvery)
		if err != nil {
			return nil, err
		}
		db.mem, db.wal, db.walNum = memtable.New(), w, num
		if err := db.saveManifestLocked(db.tables, db.walNum); err != nil {
			db.wal.Close()
			return nil, err
		}
		ok = true
		return db, nil
	}

	// 古い WAL → immutables。壊れていたら起動しない
	for _, num := range nums[:len(nums)-1] {
		mem, res, err := replayInto(filepath.Join(dir, walFileName(num)))
		if err != nil {
			return nil, err
		}
		if res.StopErr != nil {
			return nil, fmt.Errorf("%w: %s: %v", ErrCorruptWAL, walFileName(num), res.StopErr)
		}
		db.imm = append([]immutable{{mem: mem, walNum: num}}, db.imm...)
		db.recovery.Records += res.Records
	}

	// 最新の WAL → 書き込み中の memtable。壊れた末尾は切り詰める
	last := nums[len(nums)-1]
	lastPath := filepath.Join(dir, walFileName(last))
	mem, res, err := replayInto(lastPath)
	if err != nil {
		return nil, err
	}
	if res.DroppedBytes > 0 {
		if err := wal.Truncate(lastPath, res.GoodBytes); err != nil {
			return nil, err
		}
	}
	w, err := wal.Create(lastPath, o.syncEvery)
	if err != nil {
		return nil, err
	}
	db.mem, db.wal, db.walNum = mem, w, last
	db.recovery.Records += res.Records
	db.recovery.DroppedBytes = res.DroppedBytes
	db.recovery.Reason = res.StopErr

	// 復元した immutables は、ここでまとめて flush する
	if err := db.flushLocked(); err != nil {
		db.wal.Close()
		return nil, err
	}
	// flush するものが無くても、台帳に今の状態（nextFileNum など）を書いておく
	if err := db.saveManifestLocked(db.tables, db.walNum); err != nil {
		db.wal.Close()
		return nil, err
	}
	ok = true
	return db, nil
}

// openTables は、書きかけの一時ファイルと、台帳に無い SSTable（孤児）を消し、
// 台帳にある SSTable を台帳の順（新しい順）に開く。次に使うファイル番号もここで決める。
func (db *DB) openTables(m manifest.Manifest, found bool) error {
	tmps, err := filepath.Glob(filepath.Join(db.dir, "*"+sstable.TempSuffix))
	if err != nil {
		return err
	}
	for _, p := range tmps {
		if err := os.Remove(p); err != nil {
			return err
		}
	}

	ssts, err := listSSTables(db.dir)
	if err != nil {
		return err
	}
	if !found && len(ssts) > 0 {
		// 台帳が無いのに SSTable がある。全部を孤児として消すと、データを失う。
		return fmt.Errorf("%w: %s が無いのに SSTable が %d 枚ある", manifest.ErrCorrupt, manifest.FileName, len(ssts))
	}
	wals, err := listWALs(db.dir)
	if err != nil {
		return err
	}

	// 次の番号は、台帳の値と、ディレクトリにある一番大きい番号 + 1 の大きい方。
	// （台帳を更新する前に WAL を作って落ちた場合でも、番号が重ならない）
	db.nextNum = max(m.NextFileNum, 1)
	for _, num := range slices.Concat(ssts, wals) {
		db.nextNum = max(db.nextNum, num+1)
	}

	// 台帳に無い SSTable は孤児なので消す
	for _, num := range ssts {
		if !slices.Contains(m.Tables, num) {
			if err := os.Remove(filepath.Join(db.dir, sstFileName(num))); err != nil {
				return err
			}
		}
	}

	// 台帳の順（tables[0] が一番新しい）に開く
	for _, num := range m.Tables {
		r, err := sstable.Open(filepath.Join(db.dir, sstFileName(num)))
		if err != nil {
			db.closeTables()
			return err
		}
		db.tables = append(db.tables, table{r: r, num: num})
	}
	return sstable.SyncDir(db.dir)
}

// closeTables は開いている SSTable をすべて閉じる。
func (db *DB) closeTables() {
	for _, t := range db.tables {
		t.r.Close()
	}
	db.tables = nil
}

// allocFileNumLocked は、新しいファイル番号を1つ払い出す。
func (db *DB) allocFileNumLocked() uint64 {
	num := db.nextNum
	db.nextNum++
	return num
}

// saveManifestLocked は、tables（新しい順）と logNum を台帳に書く。
func (db *DB) saveManifestLocked(tables []table, logNum uint64) error {
	nums := make([]uint64, len(tables))
	for i, t := range tables {
		nums[i] = t.num
	}
	return manifest.Save(db.dir, manifest.Manifest{
		Version:     manifest.CurrentVersion,
		NextFileNum: db.nextNum,
		LogNum:      logNum,
		Tables:      nums,
	})
}

// liveWALs は、まだ flush されていない WAL（番号が logNum 以上）の番号を古い順に返す。
// logNum より小さい WAL は flush 済みなので、ここで消す。
func (db *DB) liveWALs(logNum uint64) ([]uint64, error) {
	nums, err := listWALs(db.dir)
	if err != nil {
		return nil, err
	}
	var live []uint64
	for _, num := range nums {
		if num < logNum {
			if err := os.Remove(filepath.Join(db.dir, walFileName(num))); err != nil {
				return nil, err
			}
			continue
		}
		live = append(live, num)
	}
	return live, nil
}

// Recovery は、Open のときに WAL から復元した結果を返す。
func (db *DB) Recovery() RecoveryInfo {
	db.mu.RLock()
	defer db.mu.RUnlock()
	return db.recovery
}

// Put は key に value を保存する。
func (db *DB) Put(key, value []byte) error {
	// memtable はスライスをそのまま保持するので、ここでキーも値もコピーする
	k, v := bytes.Clone(key), bytes.Clone(value)

	db.mu.Lock()
	defer db.mu.Unlock()

	// 先に WAL に書く（書けなければ memtable には反映しない）
	if err := db.wal.Append(base.Entry{Key: k, Value: v, Kind: base.KindPut}); err != nil {
		return err
	}

	// その後memtableに反映する
	db.mem.Put(k, v)
	return db.maybeSwitchLocked()
}

// Get は key の値を返す。無ければ ErrNotFound を返す。
func (db *DB) Get(key []byte) ([]byte, error) {
	db.mu.RLock()
	defer db.mu.RUnlock()

	layers := make([]*memtable.Memtable, 0, 1+len(db.imm))
	layers = append(layers, db.mem)
	for _, im := range db.imm {
		layers = append(layers, im.mem)
	}
	for _, m := range layers {
		e, ok := m.Get(key)
		if !ok {
			continue
		}
		if e.Kind == base.KindDelete {
			return nil, ErrNotFound
		}
		return bytes.Clone(e.Value), nil
	}

	// memtable と immutables に無ければ、SSTable を新しい順に探す
	for _, t := range db.tables {
		e, ok, err := t.r.Get(key)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if e.Kind == base.KindDelete {
			return nil, ErrNotFound
		}
		return bytes.Clone(e.Value), nil
	}
	return nil, ErrNotFound
}

// Delete は key を削除する。
func (db *DB) Delete(key []byte) error {
	k := bytes.Clone(key)

	db.mu.Lock()
	defer db.mu.Unlock()

	if err := db.wal.Append(base.Entry{Key: k, Kind: base.KindDelete}); err != nil {
		return err
	}
	db.mem.Delete(k)
	return db.maybeSwitchLocked()
}

// Scan は [start, end) の範囲のキーと値をキー順に返す。
// start / end が nil なら、その側は端まで。
func (db *DB) Scan(start, end []byte) ([]KV, error) {
	db.mu.RLock()
	defer db.mu.RUnlock()

	latest := make(map[string]base.Entry)
	for i := len(db.tables) - 1; i >= 0; i-- { // 一番古い SSTable から
		entries, err := db.tables[i].r.Scan(start, end)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			latest[string(e.Key)] = e
		}
	}
	apply := func(m *memtable.Memtable) {
		for _, e := range m.Scan(start, end) {
			latest[string(e.Key)] = e
		}
	}
	for i := len(db.imm) - 1; i >= 0; i-- {
		apply(db.imm[i].mem)
	}
	apply(db.mem)

	var result []KV
	for _, k := range slices.Sorted(maps.Keys(latest)) {
		e := latest[k]
		if e.Kind == base.KindDelete {
			continue
		}
		result = append(result, KV{Key: bytes.Clone(e.Key), Value: bytes.Clone(e.Value)})
	}
	return result, nil
}

// Close は DB を閉じる。
func (db *DB) Close() error {
	db.mu.Lock()
	defer db.mu.Unlock()
	err := db.wal.Close()
	db.closeTables()
	return err
}
