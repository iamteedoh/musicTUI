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
	"net/url"
	"os"
	"os/exec"
	"strings"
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
	var input io.ReadCloser
	var producer *exec.Cmd
	var err error
	if r.Kind == "youtube" || r.Kind == "soundcloud" {
		// Even stdout playback can stage individual HLS fragments. Isolate
		// concurrent streams and clean up if the producer is interrupted.
		dir, dirErr := os.MkdirTemp("", "musicgui-media-*")
		if dirErr != nil {
			return errors.New("cannot create a private stream directory")
		}
		defer os.RemoveAll(dir)
		producer = audioCommand(ctx, r)
		producer.Dir = dir
		input, err = producer.StdoutPipe()
	} else if saved {
		input, err = os.Open(c.file(r.ID))
	} else {
		input, err = c.stream(ctx, r.URL, 0)
	}
	if err != nil {
		return errors.New("cannot open audio. Check the connection or try another stream")
	}
	defer input.Close()
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-protocol_whitelist", "pipe", "-analyzeduration", "1200000", "-probesize", "256k"}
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
	args = append(args, "-map", "0:a:0", "-vn", "-f", "f32le", "-ar", "44100", "-ac", "2", "pipe:1")
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	cmd.Stdout = out
	if producer != nil {
		cmd.Stdin = input
		if err := producer.Start(); err != nil {
			return errors.New("cannot start yt-dlp")
		}
		if err := cmd.Start(); err != nil {
			cancel()
			_ = producer.Wait()
			return errors.New("cannot start FFmpeg")
		}
		// The decoder now owns the read end. Closing here lets failed or
		// cancelled decoders interrupt the producer even while it is writing.
		input.Close()
		decodeErr := cmd.Wait()
		if decodeErr != nil {
			cancel()
		}
		sourceErr := producer.Wait()
		if sourceErr != nil || decodeErr != nil {
			return errors.New("cannot play this public track. Check availability and update yt-dlp")
		}
		return nil
	}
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
		go func() { defer stdin.Close(); _, _ = io.Copy(stdin, input) }()
	}
	if err := cmd.Wait(); err != nil && ctx.Err() == nil {
		return errors.New("cannot decode this stream with FFmpeg")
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
	b := bufio.NewReader(resp.Body)
	prefix, _ := b.Peek(8)
	if !strings.HasPrefix(string(prefix), "#EXTM3U") && !strings.HasPrefix(strings.ToLower(string(prefix)), "[playlis") {
		return struct {
			io.Reader
			io.Closer
		}{b, resp.Body}, nil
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
	for {
		text := string(b)
		ended := strings.Contains(text, "#EXT-X-ENDLIST")
		if strings.Contains(text, "#EXT-X-KEY:") || strings.Contains(text, "#EXT-X-BYTERANGE:") {
			return errors.New("unsupported HLS stream")
		}
		var urls []string
		for _, line := range strings.Split(text, "\n") {
			line = strings.TrimSpace(line)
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
			data, err := c.fetch(ctx, raw)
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
		case <-time.After(3 * time.Second):
		}
		var err error
		b, err = c.fetch(ctx, base.String())
		if err != nil {
			return err
		}
	}
}
