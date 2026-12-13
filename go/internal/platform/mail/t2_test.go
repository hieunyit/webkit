package mail_test

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/hieunyit/webkit/go/internal/platform/mail"
)

// hangingSMTP accepts connections, greets, then never answers again. closed receives once per connection the client closes.
func hangingSMTP(t *testing.T) (host, port string, closed <-chan struct{}) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	ch := make(chan struct{}, 4)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = c.Close() }()
				_, _ = c.Write([]byte("220 hang ESMTP\r\n"))
				buf := make([]byte, 1024)
				for {
					if _, err := c.Read(buf); err != nil {
						ch <- struct{}{}
						return
					}
				}
			}()
		}
	}()
	host, port, _ = net.SplitHostPort(ln.Addr().String())
	return host, port, ch
}

// EXTERNAL-7 4.4: a server that stops answering cannot hold the sender, whether ctx has no deadline, a later one, or
// is cancelled while waiting; the connection is closed every time.
func TestT_2_SMTPHangingServer(t *testing.T) {
	bg := context.Background()
	far, stop := context.WithTimeout(bg, time.Hour)
	defer stop()
	cancelled, cancel := context.WithCancel(bg)
	defer cancel()
	for name, tc := range map[string]struct {
		ctx   context.Context
		limit time.Duration
	}{
		"no deadline":    {bg, 300 * time.Millisecond},
		"later deadline": {far, 300 * time.Millisecond},
		"cancelled":      {cancelled, time.Hour},
	} {
		t.Run(name, func(t *testing.T) {
			host, port, closed := hangingSMTP(t)
			s := &mail.SMTPSender{Host: host, Port: port, From: "a@example.test", SendTimeout: tc.limit, AllowNoSTARTTLS: true}
			if name == "cancelled" {
				time.AfterFunc(300*time.Millisecond, cancel)
			}
			done := make(chan error, 1)
			go func() { done <- s.SendMessage(tc.ctx, mail.Message{To: "b@example.test", Subject: "x", TextBody: "y"}) }()
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("send to a hanging server reported success")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("send still blocked after 5s")
			}
			select {
			case <-closed:
			case <-time.After(2 * time.Second):
				t.Fatal("the connection was left open")
			}
		})
	}
}
