package iam

import (
	"context"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/iam/store"
)

// GroupRef is the {id, name} summary of a group in User.groups.
type GroupRef struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// UserDetail is the User returned by GET /users and GET /users/{id}: UserView plus two additive, read-only fields the
// spec lets the server add without a version bump. groups lists active memberships; auth_methods lists "password",
// "sso:<provider>" and "mfa:<type>" (always arrays, never null).
type UserDetail struct {
	UserView
	Groups      []GroupRef `json:"groups"`
	AuthMethods []string   `json:"auth_methods"`
}

// attachUserExtras fills Groups and AuthMethods for a page of users with two batched queries (no per-user lookups).
func (s *Service) attachUserExtras(ctx context.Context, users []UserDetail) error {
	if len(users) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(users))
	idx := make(map[uuid.UUID]int, len(users))
	for i := range users {
		ids[i] = users[i].ID
		idx[users[i].ID] = i
		users[i].Groups, users[i].AuthMethods = []GroupRef{}, []string{}
	}
	q := store.New(s.DB)
	now := s.now()
	groups, err := q.UserGroupsBatch(ctx, store.UserGroupsBatchParams{UserIds: ids, Now: &now})
	if err != nil {
		return err
	}
	for _, g := range groups {
		u := &users[idx[g.UserID]]
		u.Groups = append(u.Groups, GroupRef{ID: g.GroupID, Name: g.Name})
	}
	methods, err := q.UserAuthMethodsBatch(ctx, ids)
	if err != nil {
		return err
	}
	for _, m := range methods {
		u := &users[idx[m.UserID]]
		u.AuthMethods = append(u.AuthMethods, m.Method)
	}
	return nil
}

// loadUserDetail is loadUser plus the additive fields.
func (s *Service) loadUserDetail(ctx context.Context, id uuid.UUID) (*UserDetail, error) {
	u, _, err := s.loadUser(ctx, id)
	if err != nil {
		return nil, err
	}
	d := []UserDetail{{UserView: *u}}
	if err := s.attachUserExtras(ctx, d); err != nil {
		return nil, err
	}
	return &d[0], nil
}
