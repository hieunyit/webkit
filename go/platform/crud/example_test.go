package crud_test

import (
	"fmt"

	"github.com/hieunyit/webkit/go/platform/crud"
)

func ExampleApply() {
	type item struct {
		Name   string            `json:"name"`
		Note   string            `json:"note"`
		Labels map[string]string `json:"labels"`
	}
	// The patch struct is the allowlist of writable fields.
	type patch struct {
		Name   *string            `json:"name"`
		Labels map[string]*string `json:"labels"`
	}
	cur := item{Name: "a", Note: "keep", Labels: map[string]string{"env": "dev", "old": "1"}}
	name, env := "b", "prod"

	next := cur
	if err := crud.Apply(&next, &patch{Name: &name, Labels: map[string]*string{"env": &env, "old": nil}}); err != nil {
		panic(err)
	}
	fmt.Println(next.Name, next.Note, next.Labels)
	fmt.Println(crud.Diff(cur, next))
	// Output:
	// b keep map[env:prod]
	// map[after:map[labels:map[env:prod] name:b] before:map[labels:map[env:dev old:1] name:a]]
}
