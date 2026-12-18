package companion

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// Client asks the companion from the server. It opens one connection per request.
type Client struct {
	dial func(ctx context.Context) (*net.UnixConn, error)
}

// NewClient returns the client of the companion listening at path.
func NewClient(path string) *Client {
	return &Client{dial: func(ctx context.Context) (*net.UnixConn, error) {
		var d net.Dialer
		c, err := d.DialContext(ctx, "unix", path)
		if err != nil {
			return nil, err
		}
		return c.(*net.UnixConn), nil // a unix dial returns a *net.UnixConn
	}}
}

// Join asks the companion to join j and returns the joined UDP socket. The caller owns the file
// (net.FilePacketConn, then Close). Errors: ErrMissing when no companion listens, *RefusedError
// when it refused the request.
func (c *Client) Join(ctx context.Context, j Join) (*os.File, error) {
	a, f, err := c.do(ctx, j.request())
	if err != nil {
		return nil, err
	}
	if a.Error != "" {
		if f != nil {
			_ = f.Close()
		}
		return nil, &RefusedError{Code: a.Error}
	}
	if f == nil {
		return nil, errors.New("multicast companion: no socket in the answer")
	}
	if typ, err := unix.GetsockoptInt(int(f.Fd()), unix.SOL_SOCKET, unix.SO_TYPE); err != nil || typ != unix.SOCK_DGRAM {
		_ = f.Close()
		return nil, errors.New("multicast companion: the socket is no UDP socket")
	}
	return f, nil
}

// Interfaces returns the interfaces the companion allows, the default first.
func (c *Client) Interfaces(ctx context.Context) ([]Interface, error) {
	a, f, err := c.do(ctx, request{Op: opInterfaces})
	if f != nil {
		_ = f.Close()
	}
	if err != nil {
		return nil, err
	}
	if a.Error != "" {
		return nil, &RefusedError{Code: a.Error}
	}
	return a.Interfaces, nil
}

// do sends one request and reads its answer line with at most one attached file.
func (c *Client) do(ctx context.Context, req request) (answer, *os.File, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, requestTimeout)
		defer cancel()
	}
	conn, err := c.dial(ctx)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ENOENT) {
			return answer{}, nil, ErrMissing
		}
		return answer{}, nil, fmt.Errorf("multicast companion: %w", err)
	}
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Unix(1, 0)) })
	defer stop()
	if d, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(d)
	}
	line, err := json.Marshal(req)
	if err != nil {
		return answer{}, nil, fmt.Errorf("multicast companion: %w", err)
	}
	// The companion refuses a foreign peer before it reads the request and closes the connection;
	// the write may then fail while its answer is already waiting, so the answer is read anyway.
	_, writeErr := conn.Write(append(line, '\n'))
	var buf []byte
	var file *os.File
	chunk, oob := make([]byte, maxLine), make([]byte, unix.CmsgSpace(4*4))
	for !bytes.Contains(buf, []byte{'\n'}) {
		n, oobn, _, _, err := conn.ReadMsgUnix(chunk, oob)
		if oobn > 0 {
			for _, f := range rights(oob[:oobn]) {
				if file == nil {
					file = f
				} else {
					_ = f.Close()
				}
			}
		}
		buf = append(buf, chunk[:n]...)
		if err != nil || len(buf) > maxLine {
			if file != nil {
				_ = file.Close()
			}
			if err == nil {
				err = errors.New("answer too long")
			}
			if writeErr != nil {
				return answer{}, nil, fmt.Errorf("multicast companion: %w", writeErr)
			}
			return answer{}, nil, fmt.Errorf("multicast companion: answer unreadable: %w", err)
		}
	}
	var a answer
	if err := json.Unmarshal(buf[:bytes.IndexByte(buf, '\n')], &a); err != nil {
		if file != nil {
			_ = file.Close()
		}
		return answer{}, nil, fmt.Errorf("multicast companion: answer unreadable: %w", err)
	}
	return a, file, nil
}

// rights returns the files of the SCM_RIGHTS messages in oob.
func rights(oob []byte) []*os.File {
	msgs, err := unix.ParseSocketControlMessage(oob)
	if err != nil {
		return nil
	}
	var out []*os.File
	for _, m := range msgs {
		fds, err := unix.ParseUnixRights(&m)
		if err != nil {
			continue
		}
		for _, fd := range fds {
			out = append(out, os.NewFile(uintptr(fd), "multicast"))
		}
	}
	return out
}
