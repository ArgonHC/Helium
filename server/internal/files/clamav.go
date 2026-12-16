package files

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
)

// ClamAV talks to clamd over TCP using the INSTREAM command.
type ClamAV struct {
	Addr    string
	Timeout time.Duration
}

// ErrInfected is returned when clamd reports a signature match.
type ErrInfected struct{ Signature string }

func (e *ErrInfected) Error() string { return "files: infected: " + e.Signature }

// Scan streams r to clamd. It returns nil for clean content, *ErrInfected
// for a match and any other error when the scan could not be completed.
func (c *ClamAV) Scan(ctx context.Context, r io.Reader) error {
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", c.Addr)
	if err != nil {
		return fmt.Errorf("files: connect clamd: %w", err)
	}
	defer conn.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	if _, err := conn.Write([]byte("zINSTREAM\x00")); err != nil {
		return fmt.Errorf("files: clamd: %w", err)
	}
	buf := make([]byte, 32<<10)
	hdr := make([]byte, 4)
	for {
		n, rerr := r.Read(buf)
		if n > 0 {
			binary.BigEndian.PutUint32(hdr, uint32(n))
			if _, err := conn.Write(hdr); err != nil {
				return fmt.Errorf("files: clamd: %w", err)
			}
			if _, err := conn.Write(buf[:n]); err != nil {
				return fmt.Errorf("files: clamd: %w", err)
			}
		}
		if errors.Is(rerr, io.EOF) {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	if _, err := conn.Write([]byte{0, 0, 0, 0}); err != nil {
		return fmt.Errorf("files: clamd: %w", err)
	}
	reply, err := io.ReadAll(io.LimitReader(conn, 4096))
	if err != nil {
		return fmt.Errorf("files: clamd reply: %w", err)
	}
	return parseClamReply(reply)
}

func parseClamReply(reply []byte) error {
	s := strings.TrimSpace(string(bytes.TrimRight(reply, "\x00")))
	switch {
	case strings.HasSuffix(s, " OK"):
		return nil
	case strings.HasSuffix(s, " FOUND"):
		sig := strings.TrimSuffix(s, " FOUND")
		if i := strings.Index(sig, ": "); i >= 0 {
			sig = sig[i+2:]
		}
		return &ErrInfected{Signature: sig}
	default:
		return fmt.Errorf("files: clamd: unexpected reply %q", s)
	}
}

// Ping checks that clamd is reachable.
func (c *ClamAV) Ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", c.Addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	if _, err := conn.Write([]byte("zPING\x00")); err != nil {
		return err
	}
	reply, err := io.ReadAll(io.LimitReader(conn, 64))
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(bytes.TrimRight(reply, "\x00"))) != "PONG" {
		return errors.New("files: clamd did not answer PONG")
	}
	return nil
}
