package webapi

// BlobURLs delegates the URL store to the browser. Bytes are immutable; the
// implementation derives authority from a browser-issued document ID.
type BlobURLs interface {
	Create([]byte, string) (string, error)
	Alias(string) (string, error)
	Revoke(string)
	Access(string) bool
	Read(string) ([]byte, string, error)
}
