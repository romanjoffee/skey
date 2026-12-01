// Package store reads and writes secrets in a secret backend.
package store

import "errors"

// ErrNotFound means the backend has no value for the key.
var ErrNotFound = errors.New("key not found")

// Store is a secret backend.
type Store interface {
	Get(key string) (string, error)
	Set(key, value string) error
	Delete(key string) error
	List() ([]string, error)
}
