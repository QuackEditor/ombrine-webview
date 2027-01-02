package proto

// Web Storage values can exceed a wire message. A document sends one
// operation at a time in bounded parts. The final reply is a stream.
const (
	StorageLen = iota + 1
	StorageKey
	StorageGet
	StorageSet
	StorageRemove
	StorageClear
	StorageSnapshot
	StorageCommit
	StorageDeleteDB
	StorageChunk = 64 << 10
)
