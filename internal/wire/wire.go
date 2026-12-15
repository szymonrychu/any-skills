// Package wire holds what the HTTP API and its client agree on beyond JSON:
// the limit of a file body and the headers that carry file metadata.
package wire

// MaxFileBody bounds one file body (C13).
const MaxFileBody = 16 << 20

// File metadata travels in these headers; the body is the raw bytes.
const (
	FilePathHeader       = "X-Any-Skills-File-Path"
	FileSHAHeader        = "X-Any-Skills-File-Sha256"
	FileSizeHeader       = "X-Any-Skills-File-Size"
	FileExecutableHeader = "X-Any-Skills-File-Executable"
)
