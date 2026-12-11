package mail

import (
	"bufio"
	"context"
	"net"
	"strings"
	"testing"
)

func TestSEC26_LinkValidationAndRenderer(t *testing.T) {
	if err := ValidateLinks("https://app.example.com", map[string]any{"link": "https://evil.example.com/reset?t=1"}); err == nil {
		t.Fatal("expected SEC-26 rejection for off-origin link")
	}
	if err := ValidateLinks("https://app.example.com", map[string]any{"link": "https://app.example.com/reset/abc"}); err != nil {
		t.Fatal(err)
	}
	subj, body, err := DefaultRenderer("WebkitApp")("password_reset", map[string]any{"link": "https://app.example.com/reset/abc"})
	if err != nil || !strings.Contains(subj, "WebkitApp") || !strings.Contains(body, "https://app.example.com/reset/abc") {
		t.Fatalf("render: %q %q %v", subj, body, err)
	}
}

// fakeSMTP is a minimal in-memory SMTP server that records the DATA section.
func fakeSMTP(t *testing.T) (addr string, data <-chan string) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	ch := make(chan string, 1)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go serveSMTP(c, ch)
		}
	}()
	return ln.Addr().String(), ch
}

func serveSMTP(c net.Conn, ch chan string) {
	{
		defer c.Close()
		r := bufio.NewReader(c)
		w := func(s string) { _, _ = c.Write([]byte(s + "\r\n")) }
		w("220 fake")
		var sb strings.Builder
		inData := false
		for {
			l, err := r.ReadString('\n')
			if err != nil {
				return
			}
			l = strings.TrimRight(l, "\r\n")
			if inData {
				if l == "." {
					inData = false
					ch <- sb.String()
					w("250 ok")
					continue
				}
				sb.WriteString(l + "\n")
				continue
			}
			switch strings.ToUpper(strings.SplitN(l, " ", 2)[0]) {
			case "EHLO", "HELO":
				w("250 fake")
			case "DATA":
				inData = true
				w("354 go")
			case "QUIT":
				w("221 bye")
				return
			default:
				w("250 ok")
			}
		}
	}
}

func TestSMTPSender_EncodesHeadersAndRejectsInjection(t *testing.T) {
	addr, data := fakeSMTP(t)
	host, port, _ := net.SplitHostPort(addr)
	s := &SMTPSender{Host: host, Port: port, From: "noreply@example.com", AllowNoSTARTTLS: true}
	if err := s.SendMessage(context.Background(), Message{To: "a@b.com\r\nBcc: evil@x.com", Subject: "x"}); err == nil {
		t.Fatal("expected CRLF rejection")
	}
	if err := s.SendMessage(context.Background(), Message{To: "u@example.com", Subject: "Đặt lại mật khẩu", TextBody: "hi"}); err != nil {
		t.Fatal(err)
	}
	got := <-data
	if !strings.Contains(got, "Subject: =?utf-8?q?") || !strings.Contains(got, "Message-ID: <") || !strings.Contains(got, "Date: ") {
		t.Fatalf("headers: %s", got)
	}
	if err := (&SMTPSender{Host: host, Port: port, From: "n@e.com"}).SendMessage(context.Background(), Message{To: "u@example.com"}); err == nil {
		t.Fatal("STARTTLS must be required by default (SEC-18)")
	}
}
