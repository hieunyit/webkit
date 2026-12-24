// Package db is a stub of go/platform/db (analyzer fixture).
package db

import "context"

type Pool struct{}

type Options struct{ MaxConns int32 }

type Tx struct{ Pool *Pool }

func Connect(ctx context.Context, url string, maxConns int32) (*Pool, error) { return nil, nil }

func ConnectWithOptions(ctx context.Context, url string, o Options) (*Pool, error) { return nil, nil }

func NewID() [16]byte { return [16]byte{} }

func IsNoRows(err error) bool { return false }

type Querier interface{}

type CustomPlanQuerier struct{ q Querier }

func CustomPlans(q Querier) CustomPlanQuerier { return CustomPlanQuerier{q: q} }
