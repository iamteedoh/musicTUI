// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI stream decoder
// ## Date Created: 2026-12-12
// ## Description: Feed public media and offline audio through a restricted FFmpeg decoder.

package studio

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Selection keeps the source address private and playable even after a
// later search evicts its directory entry. Only Item crosses into the UI.
type Selection struct {
	Item
	source record
	file   bool
}

// Streaming selections can be combined into a temporary queue.
func (s Selection) Streaming() bool { return native(s.Kind) }

func (c *Catalog) Select(keys []string) []Selection {
	if len(keys) == 0 || len(keys) > 250 {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	list := make([]Selection, 0, len(keys))
	for _, key := range keys {
		r, ok := c.find(key)
		if !ok || (!native(r.Kind) && r.Kind != "radio" && r.Kind != "episode") {
			return nil
		}
		_, saved := c.lib.Files[key]
		list = append(list, Selection{Item: c.present(r), source: r, file: saved})
	}
	return list
}

// FFmpeg receives bytes, never a network URL, publisher filename or playlist.
// Both sides of the pipe close when replacing a station or quitting.
func (c *Catalog) Decode(ctx context.Context, track Selection, start int64, out *os.File) error {
	defer out.Close()
	if !c.beginWork() {
		return context.Canceled
	}
	defer c.workers.Done()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(c.ctx, cancel)
	defer stop()
	r, saved := track.source, track.file
	if r.Kind == "iheart" {
		raw, err := c.resolveStation(ctx, r)
		if err != nil {
			return err
		}
		r.URL = raw
	}
	if r.Kind == "youtube" {
		if alt := c.cachedFallback(r.ID); alt != "" {
			r.URL = alt
		}
	}
	if r.Kind == "youtube" || r.Kind == "soundcloud" {
		return c.decodeWithProducer(ctx, r, start, out)
	}
	var input io.ReadCloser
	var err error
	if saved {
		input, err = os.Open(c.file(r.ID))
	} else {
		input, err = c.stream(ctx, r.URL, 0)
	}
	if err != nil {
		return errors.New("cannot open audio. Check the connection or try another stream")
	}
	defer input.Close()
	// Minimize startup probe latency while discarding occasional corrupt packets
	// instead of aborting live or remote streams. Avoid +nobuffer so FFmpeg never
	// drops analyzed opening packets (which would offset PCM timing).
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-protocol_whitelist", "pipe", "-fflags", "+discardcorrupt", "-analyzeduration", "500000", "-probesize", "128k"}
	if saved {
		// A regular descriptor also supports indexed MP4 and fast seeks.
		args = []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-protocol_whitelist", "fd", "-fd", "0"}
	}
	if start > 0 && saved {
		args = append(args, "-ss", fmt.Sprintf("%.3f", float64(start)/1000))
	}
	if saved {
		args = append(args, "-i", "fd:")
	} else {
		args = append(args, "-i", "pipe:0")
	}
	if start > 0 && !saved {
		args = append(args, "-ss", fmt.Sprintf("%.3f", float64(start)/1000))
	}
	args = append(args, "-map", "0:a:0", "-vn", "-f", "f32le", "-ar", "44100", "-ac", "2", "-flush_packets", "1", "pipe:1")
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	cmd.Stdout = out
	if saved {
		cmd.Stdin = input
		if err := cmd.Start(); err != nil {
			return errors.New("cannot start FFmpeg")
		}
	} else {
		stdin, err := cmd.StdinPipe()
		if err != nil {
			return errors.New("audio pipe unavailable")
		}
		if err := cmd.Start(); err != nil {
			stdin.Close()
			return errors.New("cannot start FFmpeg")
		}
		go func() {
			defer stdin.Close()
			buf := make([]byte, 64*1024)
			_, _ = io.CopyBuffer(stdin, input, buf)
		}()
	}
	if err := cmd.Wait(); err != nil && ctx.Err() == nil {
		return errors.New("cannot decode this stream with FFmpeg")
	}
	return nil
}

func (c *Catalog) runProducerOnce(ctx context.Context, r record, start int64, out *os.File) (stderr string, err error) {
	// Even stdout playback can stage individual HLS fragments. Isolate
	// concurrent streams and clean up if the producer is interrupted.
	dir, dirErr := os.MkdirTemp("", "musicgui-media-*")
	if dirErr != nil {
		return "", errors.New("cannot create a private stream directory")
	}
	defer os.RemoveAll(dir)

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	cookiesFrom := c.CookiesFrom()
	producer := audioCommandWithCookies(runCtx, cookiesFrom, r)
	producer.Dir = dir
	var prodErr limitedOutput
	producer.Stderr = &prodErr
	input, err := producer.StdoutPipe()
	if err != nil {
		return "", errors.New("cannot open audio. Check the connection or try another stream")
	}
	defer input.Close()

	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-protocol_whitelist", "pipe", "-fflags", "+discardcorrupt", "-analyzeduration", "500000", "-probesize", "128k", "-i", "pipe:0"}
	if start > 0 {
		args = append(args, "-ss", fmt.Sprintf("%.3f", float64(start)/1000))
	}
	args = append(args, "-map", "0:a:0", "-vn", "-f", "f32le", "-ar", "44100", "-ac", "2", "-flush_packets", "1", "pipe:1")
	cmd := exec.CommandContext(runCtx, "ffmpeg", args...)
	cmd.Stdin = input
	cmd.Stdout = out
	if err := producer.Start(); err != nil {
		return "", errors.New("cannot start yt-dlp")
	}
	if err := cmd.Start(); err != nil {
		cancel()
		_ = producer.Wait()
		return "", errors.New("cannot start FFmpeg")
	}
	// The decoder now owns the read end. Closing here lets failed or
	// cancelled decoders interrupt the producer even while it is writing.
	input.Close()
	decodeErr := cmd.Wait()
	if decodeErr != nil {
		cancel()
	}
	sourceErr := producer.Wait()
	diag := prodErr.buf.String()
	if sourceErr != nil || decodeErr != nil {
		if cookiesFrom != "" && isCookieAccessError(diag) {
			return diag, errors.New("could not read browser cookies from " + cookiesFrom + " (close the browser, install python-secretstorage on Linux, or turn off browser cookies in Settings)")
		}
		return diag, errors.New("cannot play this public track. Check availability and update yt-dlp")
	}
	return diag, nil
}

func (c *Catalog) decodeWithProducer(ctx context.Context, r record, start int64, out *os.File) error {
	diag, err := c.runProducerOnce(ctx, r, start, out)
	if err == nil || ctx.Err() != nil {
		return err
	}
	// Many YouTube Music playlists reference Music Premium-only Art Track IDs
	// even when a public upload of the same song exists on YouTube. Fall back
	// to a matching public copy (duration + title + artist verified) without
	// using sign-in or cookies.
	if r.Kind == "youtube" && isRestrictedYouTubeError(diag) && r.Title != "" {
		for _, altURL := range c.findPublicYouTubeFallbacks(ctx, r) {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			altRec := r
			altRec.URL = altURL
			altDiag, altErr := c.runProducerOnce(ctx, altRec, start, out)
			if altErr == nil {
				c.setFallback(r.ID, altURL)
				return nil
			}
			if ctx.Err() != nil {
				if !isRestrictedYouTubeError(altDiag) {
					c.setFallback(r.ID, altURL)
				}
				return ctx.Err()
			}
		}
		return errors.New("track is restricted on YouTube Music and no public copy was found")
	}
	return err
}

// resumableStream wraps a direct HTTP audio stream with a 128 KiB read buffer
// and transparent Range reconnects on transient network drops for finite files
// (such as podcast episodes).
type resumableStream struct {
	mu        sync.Mutex
	closed    bool
	ctx       context.Context
	catalog   *Catalog
	url       string
	validator string
	body      io.ReadCloser
	reader    *bufio.Reader
	offset    int64
	total     int64
	resumable bool
	retries   int
}

// Verify a 206 Content-Range matches the exact requested byte offset and total length.
func validContentRange(header string, wantStart, wantTotal int64) bool {
	if !strings.HasPrefix(header, "bytes ") {
		return false
	}
	spec := strings.TrimSpace(strings.TrimPrefix(header, "bytes "))
	rng, totalStr, ok := strings.Cut(spec, "/")
	if !ok {
		return false
	}
	startStr, endStr, ok := strings.Cut(rng, "-")
	if !ok {
		return false
	}
	start, err1 := strconv.ParseInt(startStr, 10, 64)
	end, err2 := strconv.ParseInt(endStr, 10, 64)
	total, err3 := strconv.ParseInt(totalStr, 10, 64)
	return err1 == nil && err2 == nil && err3 == nil &&
		start == wantStart && end >= start && total == wantTotal && end < total
}

func (s *resumableStream) Read(p []byte) (int, error) {
	for {
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return 0, io.ErrClosedPipe
		}
		reader := s.reader
		s.mu.Unlock()

		n, err := reader.Read(p)
		s.offset += int64(n)
		if n > 0 {
			s.retries = 0
			return n, nil
		}
		if err == nil {
			continue
		}
		prematureEOF := err == io.EOF && s.total > 0 && s.offset < s.total
		if (!prematureEOF && err == io.EOF) || !s.resumable || s.offset <= 0 || s.retries >= 3 || s.ctx.Err() != nil {
			return 0, err
		}
		s.retries++
		backoff := time.Duration(200*s.retries) * time.Millisecond
		select {
		case <-s.ctx.Done():
			return 0, s.ctx.Err()
		case <-time.After(backoff):
		}
		resp, reqErr := s.catalog.getRange(s.ctx, s.url, s.offset, s.validator)
		if reqErr != nil {
			if s.retries >= 3 {
				return 0, reqErr
			}
			continue
		}
		if resp.StatusCode != http.StatusPartialContent || !validContentRange(resp.Header.Get("Content-Range"), s.offset, s.total) {
			resp.Body.Close()
			return 0, err
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			resp.Body.Close()
			return 0, io.ErrClosedPipe
		}
		oldBody := s.body
		s.body = resp.Body
		s.reader = bufio.NewReaderSize(resp.Body, 128*1024)
		s.mu.Unlock()
		if oldBody != nil {
			_ = oldBody.Close()
		}
	}
}

func (s *resumableStream) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	body := s.body
	s.body = nil
	s.mu.Unlock()
	if body != nil {
		return body.Close()
	}
	return nil
}

func (c *Catalog) stream(ctx context.Context, raw string, depth int) (io.ReadCloser, error) {
	if depth > 3 {
		return nil, errors.New("too many nested playlists")
	}
	resp, err := c.get(ctx, raw)
	if err != nil {
		return nil, err
	}
	b := bufio.NewReaderSize(resp.Body, 128*1024)
	prefix, _ := b.Peek(8)
	if !strings.HasPrefix(string(prefix), "#EXTM3U") && !strings.HasPrefix(strings.ToLower(string(prefix)), "[playlis") {
		finalURL := raw
		if resp.Request != nil && resp.Request.URL != nil {
			finalURL = resp.Request.URL.String()
		}
		acceptsRange := strings.Contains(strings.ToLower(resp.Header.Get("Accept-Ranges")), "bytes")
		validator := resp.Header.Get("ETag")
		if strings.HasPrefix(validator, "W/") {
			validator = ""
		}
		if validator == "" {
			validator = resp.Header.Get("Last-Modified")
		}
		return &resumableStream{
			ctx:       ctx,
			catalog:   c,
			url:       finalURL,
			validator: validator,
			body:      resp.Body,
			reader:    b,
			total:     resp.ContentLength,
			resumable: resp.ContentLength > 0 && acceptsRange,
		}, nil
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(b, 512<<10))
	if err != nil {
		return nil, err
	}
	base := resp.Request.URL
	if !strings.Contains(string(body), "#EXT-X-TARGETDURATION") {
		for _, line := range strings.Split(string(body), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(strings.ToLower(line), "file") {
				_, line, _ = strings.Cut(line, "=")
			}
			if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "[") {
				continue
			}
			if u, err := base.Parse(line); err == nil && validURL(u.String()) {
				return c.stream(ctx, u.String(), depth+1)
			}
		}
		return nil, errors.New("no playable stream")
	}
	reader, writer := io.Pipe()
	go func() { _ = writer.CloseWithError(c.segments(ctx, base, body, writer)) }()
	return reader, nil
}

// Follow rolling, unencrypted audio HLS playlists without handing the decoder
// permission to open arbitrary protocols or untrusted local paths.
func (c *Catalog) segments(ctx context.Context, base *url.URL, b []byte, w io.Writer) error {
	seen := map[string]bool{}
	first := true
	fetchRetry := func(target string, wait time.Duration) ([]byte, error) {
		data, err := c.fetch(ctx, target)
		if err == nil || ctx.Err() != nil {
			return data, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
		return c.fetch(ctx, target)
	}
	for {
		text := string(b)
		ended := strings.Contains(text, "#EXT-X-ENDLIST")
		if strings.Contains(text, "#EXT-X-KEY:") || strings.Contains(text, "#EXT-X-BYTERANGE:") {
			return errors.New("unsupported HLS stream")
		}
		pollDelay := 3 * time.Second
		var urls []string
		for _, line := range strings.Split(text, "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "#EXT-X-TARGETDURATION:") {
				if secs, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "#EXT-X-TARGETDURATION:"))); err == nil && secs > 0 {
					half := time.Duration(secs) * time.Second / 2
					pollDelay = max(time.Second, min(4*time.Second, half))
				}
				continue
			}
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			u, err := base.Parse(line)
			if err != nil {
				return err
			}
			urls = append(urls, u.String())
		}
		current := map[string]bool{}
		for i, raw := range urls {
			current[raw] = true
			if seen[raw] || first && !ended && i < len(urls)-3 {
				continue
			}
			data, err := fetchRetry(raw, 250*time.Millisecond)
			if err != nil {
				return err
			}
			if _, err = w.Write(data); err != nil {
				return err
			}
		}
		if ended {
			return nil
		}
		first = false
		seen = current
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pollDelay):
		}
		var err error
		b, err = fetchRetry(base.String(), 500*time.Millisecond)
		if err != nil {
			return err
		}
	}
}
