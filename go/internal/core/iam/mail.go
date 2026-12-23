package iam

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	wklog "github.com/hieunyit/webkit/go/internal/platform/log"
)

// mailLink queues a one-time link after the change behind it has committed. A failure is logged and counted under op,
// not returned (docs/DECISIONS.md, "Chính sách lỗi sau side-effect"): the response stays the same and the
// administrator can send the mail again. It reports whether the mail failed. The log line carries the target user id
// and the template only; the token is masked in case the mailer quotes the link in its error.
func (s *Service) mailLink(ctx context.Context, op string, userID uuid.UUID, to, template, path, token string) bool {
	err := s.auth().SendLink(ctx, to, template, path, token)
	if err != nil && token != "" {
		err = errors.New(strings.ReplaceAll(err.Error(), token, "<token>"))
	}
	return besteffort.Do(wklog.WithLogger(ctx, s.Log), op, err, "user_id", userID.String(), "template", template)
}
