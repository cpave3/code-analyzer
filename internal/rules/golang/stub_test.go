package golang

import (
	"testing"

	"github.com/cameron/code-evaluator/internal/rules/catalog"
)

func TestStubBody(t *testing.T) {
	check(t, []tc{{"stubs", catalog.StubBody, map[string]string{
		"a/a.go": `package a

import (
	"errors"
	"fmt"
)

type Store struct{}

type Reader interface{ Read() error }

func (Store) Save() error { return errors.New("not implemented") }

func Load(id string) (int, error) {
	return 0, fmt.Errorf("load %s: not yet implemented", id)
}

func Sync() {
	panic("TODO: sync with the server")
}

func Flush() {
	// TODO: flush the buffer
}

func Never() {
	panic("unreachable")
}

func Close() error {
	// TODO: also close the log
	return nil
}

func Wait() {}
`,
		"a/a_test.go": "package a\n\nfunc fake() error { panic(\"not implemented\") }\n",
	}, []string{
		"advisory:`Store.Save` is a stub: its whole body is `return errors.New(\"not implemented\")`",
		"advisory:`Load` is a stub: its whole body is `return 0, fmt.Errorf(\"load %s: not yet implemented\", id)`",
		"advisory:`Sync` is a stub: its whole body is `panic(\"TODO: sync with the server\")`",
		"advisory:`Flush` is a stub: its whole body is only a TODO comment",
	}}})
}
