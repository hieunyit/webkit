package validate_test

import (
	"fmt"

	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/hieunyit/webkit/go/platform/validate"
)

func ExampleStruct() {
	body := struct {
		Name string `json:"name" validate:"trim,runes=1..120"`
		Kind string `json:"kind" validate:"oneof=server|database"`
	}{Name: "  ", Kind: "toaster"}

	err := validate.Struct(&body)
	e, _ := apierr.As(err)
	fmt.Println(e.Status, e.Code)
	for _, f := range e.Fields {
		fmt.Println(f.Pointer, f.Code)
	}
	// Output:
	// 422 validation_failed
	// /name too_short
	// /kind not_in_enum
}

func ExampleNormalizeEmail() {
	fmt.Println(validate.NormalizeEmail("  An@Example.COM "))
	fmt.Println(validate.IsEmail("admin@localhost"))
	// Output:
	// an@example.com true
	// false
}
