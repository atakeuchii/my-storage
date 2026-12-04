package storage

// memtable の上限の既定値（4 MiB）。Day 5 で使い始める。
const defaultFlushThreshold = 4 << 20

// options は DB の設定値をまとめた構造体。
// 小文字始まりなので、パッケージの外からは見えない。
type options struct {
	flushThreshold int
	syncEvery      int
}

// Option は「options を書き換える関数」の型。
// 大文字始まりなので、使う側から見える。
type Option func(*options)

// WithFlushThreshold は、memtable の上限を n バイトに設定する Option を返す。
func WithFlushThreshold(n int) Option {
	return func(o *options) {
		o.flushThreshold = n
	}
}

// WithSyncEvery は、WAL を fsync する間隔を設定する Option を返す。
// 1: 毎回 / N: N 件ごと / 0: fsync しない（Close のときだけ）。
func WithSyncEvery(n int) Option {
	return func(o *options) {
		o.syncEvery = n
	}
}

// defaultOptions は、既定値が入った options を返す。
func defaultOptions() options {
	return options{
		flushThreshold: defaultFlushThreshold,
		syncEvery:      1,
	}
}
