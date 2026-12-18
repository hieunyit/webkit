// Package module is a stub of go/module (analyzer fixture).
package module

import (
	"context"
	"net/http"
)

type HTTPClient interface {
	Do(req *http.Request) (*http.Response, error)
	StdClient() *http.Client
}

// ID stands for uuid.UUID (no third-party stub needed).
type ID [16]byte

type User struct{ Name string }

type DirectoryUser struct{ Name string }

type DirectoryGroup struct{ Name string }

type GroupMembership struct{ UserID ID }

type PageRequest struct{ Limit int }

type Page[T any] struct {
	Items []T
	Next  string
}

type UserReader interface {
	Get(ctx context.Context, id ID) (*User, error)
	GetMany(ctx context.Context, ids []ID) (map[ID]*User, error)
}

type DirectoryUsers interface {
	Get(ctx context.Context, id ID) (DirectoryUser, error)
	GetMany(ctx context.Context, ids []ID) (map[ID]DirectoryUser, error)
}

type DirectoryGroups interface {
	Get(ctx context.Context, id ID) (DirectoryGroup, error)
	GetMany(ctx context.Context, ids []ID) (map[ID]DirectoryGroup, error)
}

type DirectoryMemberships interface {
	MembersPage(ctx context.Context, groupID ID, p PageRequest) (Page[GroupMembership], error)
	HasMember(ctx context.Context, groupID, userID ID) (bool, error)
}

type Directory struct {
	Users       DirectoryUsers
	Groups      DirectoryGroups
	Memberships DirectoryMemberships
}

func LoadUsers(ctx context.Context, u DirectoryUsers, ids []ID) (map[ID]DirectoryUser, error) {
	return u.GetMany(ctx, ids)
}

type Deps struct {
	Audit     any
	HTTP      HTTPClient
	Users     UserReader
	Directory Directory
}
