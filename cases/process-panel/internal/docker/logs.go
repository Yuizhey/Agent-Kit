package docker

import (
	"bytes"
	"context"
	"errors"
	"io"
	"time"
	"unicode/utf8"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/client"
)

type LogLine struct {
	Text   string `json:"text"`
	Stderr bool   `json:"stderr"`
}

func (s *Service) StreamLogs(ctx context.Context, id string, ready func() error, emit func(LogLine) error) error {
	if !fullContainerID.MatchString(id) {
		return errors.New("invalid container ID")
	}
	setup, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	api, _, err := engine(setup)
	if err != nil {
		return err
	}
	defer api.Close()
	result, err := api.ContainerInspect(setup, id, client.ContainerInspectOptions{})
	if err != nil {
		return err
	}
	logCtx, stop := context.WithCancel(ctx)
	defer stop()
	timeout := time.AfterFunc(5*time.Second, stop)
	reader, err := api.ContainerLogs(logCtx, id, client.ContainerLogsOptions{
		ShowStdout: true, ShowStderr: true, Follow: true, Tail: "500",
	})
	timeout.Stop()
	if err != nil {
		return err
	}
	defer reader.Close()
	if err := ready(); err != nil {
		return err
	}
	stdout := &logWriter{emit: emit}
	stderr := &logWriter{emit: emit, stderr: true}
	if result.Container.Config != nil && result.Container.Config.Tty {
		_, err = io.Copy(stdout, reader)
	} else {
		_, err = stdcopy.StdCopy(stdout, stderr, reader)
	}
	if err != nil {
		return err
	}
	if err := stdout.flush(); err != nil {
		return err
	}
	return stderr.flush()
}

type logWriter struct {
	pending   []byte
	truncated bool
	stderr    bool
	emit      func(LogLine) error
}

func (w *logWriter) Write(data []byte) (int, error) {
	const maxLine = 256 * 1024
	size := len(data)
	for len(data) > 0 {
		line, rest, complete := bytes.Cut(data, []byte{'\n'})
		keep := min(len(line), maxLine-len(w.pending))
		w.pending = append(w.pending, line[:keep]...)
		w.truncated = w.truncated || keep < len(line)
		if complete {
			if err := w.emitLine(); err != nil {
				return 0, err
			}
		}
		data = rest
	}
	return size, nil
}

func (w *logWriter) emitLine() error {
	data := bytes.TrimSuffix(w.pending, []byte{'\r'})
	if w.truncated {
		last := len(data) - 1
		for last > 0 && !utf8.RuneStart(data[last]) {
			last--
		}
		if !utf8.FullRune(data[last:]) {
			data = data[:last]
		}
	}
	text := string(data)
	if w.truncated {
		text += " [line truncated]"
	}
	w.pending = w.pending[:0]
	w.truncated = false
	return w.emit(LogLine{Text: text, Stderr: w.stderr})
}

func (w *logWriter) flush() error {
	if len(w.pending) == 0 {
		return nil
	}
	return w.emitLine()
}
