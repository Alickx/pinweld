package contentnative

import (
	"context"

	"github.com/egoist/mygo/native"
)

var (
	ErrModelsMissing = native.NewError("models_missing")
	ErrLanguagePair  = native.NewError("language_pair")
)

type Cell struct {
	Row, Column, RowSpan, ColumnSpan int
	Text                             string
}

type Table struct {
	Rows, Columns int
	Cells         []Cell
}

type Document struct {
	Text, Title string
	Paragraphs  []string
	Tables      []Table
}

//mygo:native
type Interpreter interface {
	ReadDocument(ctx context.Context, png []byte, language string) (Document, error)
	Translate(ctx context.Context, text, source, target string) (string, error)
}
