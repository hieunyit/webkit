package db_test

import (
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/platform/db"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
)

func ExamplePoolConfig() {
	// PoolConfig only builds the settings; nothing connects.
	cfg, err := db.PoolConfig("postgres://app@localhost:5432/app", db.Options{MaxConns: 8})
	if err != nil {
		panic(err)
	}
	fmt.Println(cfg.MaxConns, cfg.ConnConfig.RuntimeParams["statement_timeout"], cfg.ConnConfig.RuntimeParams["jit"])
	// Output: 8 10000 off
}

func ExampleNotFound() {
	fmt.Println(apierr.HasCode(db.NotFound(pgx.ErrNoRows), apierr.CodeNotFound))
	other := errors.New("connection reset")
	fmt.Println(errors.Is(db.NotFound(other), other))
	// Output:
	// true
	// true
}
