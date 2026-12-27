package storage

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
)

// Scanner checks the bytes of an upload before the object becomes visible (PutOptions.Scan).
type Scanner interface {
	// Scan reads r to the end. infected=true with the signature name when the file is rejected; an error means the
	// scanner could not decide (the service then fails closed).
	Scan(ctx context.Context, r io.Reader) (infected bool, signature string, err error)
}

// ClamAV talks to a clamd sidecar over TCP with the INSTREAM command (storage.scan.clamav_addr, e.g.
// "clamav.webkit.svc:3310"). docs/en/guides/plugin-sidecars.md has the container and NetworkPolicy.
type ClamAV struct {
	Addr    string
	Timeout time.Duration // per scan, default 60s
	// Dial overrides the TCP dialer (tests). clamd's StreamMaxLength (default 25M) must exceed storage.max_object_mb:
	// a larger stream is answered with an error, and the upload fails closed.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
}

// Scan implements Scanner.
func (c ClamAV) Scan(ctx context.Context, r io.Reader) (bool, string, error) {
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	dial := c.Dial
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	conn, err := dial(ctx, "tcp", c.Addr)
	if err != nil {
		return false, "", fmt.Errorf("clamav: %w", err)
	}
	defer func() { _ = conn.Close() }()
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	if _, err := conn.Write([]byte("zINSTREAM\x00")); err != nil {
		return false, "", fmt.Errorf("clamav: %w", err)
	}
	buf := make([]byte, 64<<10)
	var size [4]byte
	for {
		n, rerr := r.Read(buf)
		if n > 0 {
			binary.BigEndian.PutUint32(size[:], uint32(n))
			if _, err := conn.Write(size[:]); err != nil {
				return false, "", fmt.Errorf("clamav: %w", err)
			}
			if _, err := conn.Write(buf[:n]); err != nil {
				return false, "", fmt.Errorf("clamav: %w", err)
			}
		}
		if errors.Is(rerr, io.EOF) {
			break
		}
		if rerr != nil {
			return false, "", rerr
		}
	}
	if _, err := conn.Write([]byte{0, 0, 0, 0}); err != nil {
		return false, "", fmt.Errorf("clamav: %w", err)
	}
	line, err := bufio.NewReader(conn).ReadString(0)
	if err != nil && !errors.Is(err, io.EOF) {
		return false, "", fmt.Errorf("clamav: %w", err)
	}
	line = strings.TrimRight(strings.TrimSpace(line), "\x00")
	switch {
	case strings.HasSuffix(line, "OK"):
		return false, "", nil
	case strings.HasSuffix(line, "FOUND"):
		sig := strings.TrimSuffix(strings.TrimPrefix(line, "stream: "), " FOUND")
		return true, sig, nil
	default:
		return false, "", fmt.Errorf("clamav: unexpected reply %q", line)
	}
}
