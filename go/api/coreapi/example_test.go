package coreapi_test

import (
	"encoding/json"
	"fmt"

	"github.com/hieunyit/webkit/go/api/coreapi"
)

func ExampleProblem() {
	var p coreapi.Problem
	body := `{"code":"batch_too_large","status":422,"title":"Batch too large","count":201,"max":200}`
	if err := json.Unmarshal([]byte(body), &p); err != nil {
		panic(err)
	}
	fmt.Println(p.Code, *p.Count, *p.Max)
	// Output: batch_too_large 201 200
}
