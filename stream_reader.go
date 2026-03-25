package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"strings"

	"github.com/chromedp/cdproto/cdp"
	cdprotoio "github.com/chromedp/cdproto/io"
)

type streamReader struct {
	ctx    context.Context
	handle cdprotoio.StreamHandle
	r      io.Reader
	pos    int
	eof    bool
}

func (reader *streamReader) Read(p []byte) (n int, err error) {
	if reader.r != nil {
		return reader.read(p)
	}
	if reader.eof {
		return 0, io.EOF
	}
	if len(p) == 0 {
		return 0, nil
	}
	size := max(len(p)-1, 1)
	reply, err := reader.next(reader.pos, size)
	if err != nil {
		return 0, err
	}
	reader.eof = reply.EOF
	switch {
	case reply.Base64encoded:
		b := []byte(reply.Data)
		decLen := base64.StdEncoding.DecodedLen(len(b))
		if len(p) >= decLen {
			n, err = base64.StdEncoding.Decode(p, b)
			reader.pos += n
			return n, err
		}
		reader.r = base64.NewDecoder(base64.StdEncoding, bytes.NewReader(b))
	default:
		reader.r = strings.NewReader(reply.Data)
	}
	return reader.read(p)
}

func (reader *streamReader) Close() error {
	err := cdprotoio.Close(reader.handle).Do(reader.ctx)
	if err != nil {
		return nil
	}
	return fmt.Errorf("close chromium stream: %w", err)
}

func (reader *streamReader) next(pos, size int) (*cdprotoio.ReadReturns, error) {
	params := cdprotoio.Read(reader.handle).WithOffset(int64(pos)).WithSize(int64(size))
	var res *cdprotoio.ReadReturns
	err := cdp.Execute(reader.ctx, cdprotoio.CommandRead, params, &res)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (reader *streamReader) read(p []byte) (n int, err error) {
	n, err = reader.r.Read(p)
	reader.pos += n
	if !reader.eof && err == io.EOF {
		reader.r = nil
		err = nil
	}
	return n, err
}
