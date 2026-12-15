// Package workload defines the contract for locally installed, trusted adapters.
package workload

import (
	"context"
	"errors"
	"io"
)

var ErrInvalid = errors.New("invalid workload")

type Partition struct {
	Adapter    string
	Input      string
	InputBytes *int64 // Optional scheduling hint.
	Operation  []byte
}

type Result struct {
	Value      int64
	Structured []byte
}

type Source interface {
	Open(context.Context, string) (io.ReadCloser, error)
}

type Adapter interface {
	Plan([]string) ([]Partition, error)
	Execute(context.Context, Source, Partition) (Result, error)
}
