package files

import (
	"fmt"
	"io"
	"os"

	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/wire"
)

func Receive(downloads string, r io.Reader, name string, size int64, progress func(done, total int64)) (string, error) {
	if size < 0 {
		return "", wire.ErrMalformed
	}
	if size > wire.MaxFileSize {
		return "", wire.ErrFileTooLarge
	}
	if downloads == "" {
		downloads = "downloads"
	}
	if err := os.MkdirAll(downloads, 0o755); err != nil {
		return "", fmt.Errorf("files: create downloads dir: %w", err)
	}

	destPath, err := ResolveDestPath(downloads, name)
	if err != nil {
		return "", err
	}

	tmp, err := os.CreateTemp(downloads, ".part-*")
	if err != nil {
		return "", fmt.Errorf("files: create temp file: %w", err)
	}
	tmpPath := tmp.Name()

	completed := false
	defer func() {
		if !completed {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	buf := make([]byte, 32<<10)
	limited := io.LimitReader(r, size)
	var done int64

	if size == 0 && progress != nil {
		progress(0, 0)
	}

	for done < size {
		nr, rerr := limited.Read(buf)
		if nr > 0 {
			nw, werr := tmp.Write(buf[:nr])
			if werr != nil {
				return "", fmt.Errorf("files: write temp file: %w", werr)
			}
			if nw != nr {
				return "", io.ErrShortWrite
			}
			done += int64(nw)
			if progress != nil {
				progress(done, size)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return "", fmt.Errorf("files: read stream: %w", rerr)
		}
	}

	if done != size {
		return "", io.ErrUnexpectedEOF
	}

	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("files: close temp file: %w", err)
	}

	destPath, err = ResolveDestPath(downloads, name)
	if err != nil {
		return "", err
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		return "", fmt.Errorf("files: rename file: %w", err)
	}

	completed = true
	return destPath, nil
}
