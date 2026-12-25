package iam_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
)

// A page_token belongs to one collection: a token from one user's API tokens is refused for another user's (spec 4).
func TestUserAPITokenPageTokenIsBoundToTheUser(t *testing.T) {
	e := setupIAM(t)
	ctx := context.Background()
	admin := &module.Actor{SubjectType: "user", ID: e.createUser(t, "PageTokAdmin", true), Super: true}
	first := e.createUser(t, "PageTokFirst", false)
	second := e.createUser(t, "PageTokSecond", false)
	for _, owner := range []uuid.UUID{first, second} {
		for _, name := range []string{"a", "b"} {
			id := uuid.New()
			if _, err := e.pool.Exec(ctx, `INSERT INTO core.api_tokens(id,owner_type,owner_id,name,prefix,token_hash,permissions,expires_at) VALUES($1,'user',$2,$3,'wkt_abcd',$4,ARRAY['user:read'],$5)`,
				id, owner, name, []byte("h"+id.String()), time.Now().Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _, _ = e.pool.Exec(context.Background(), `DELETE FROM core.api_tokens WHERE id=$1`, id) })
		}
	}
	path := func(owner uuid.UUID) string { return "/api/v1/users/" + owner.String() + "/api-tokens?page_size=1" }

	rec := e.doReq(t, admin, http.MethodGet, path(first), nil, nil)
	var page struct {
		Next string `json:"next_page_token"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &page) != nil || page.Next == "" {
		t.Fatalf("first page: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.doReq(t, admin, http.MethodGet, path(first)+"&page_token="+page.Next, nil, nil); rec.Code != http.StatusOK {
		t.Fatalf("same user: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.doReq(t, admin, http.MethodGet, path(second)+"&page_token="+page.Next, nil, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("other user: %d %s", rec.Code, rec.Body.String())
	}
}
