package files

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"

	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/wire"
)

// errDestTaken reports that a candidate destination name is already used, so the
// publish loop should try the next name. It never leaves the package.
var errDestTaken = errors.New("files: destination occupied")

func Receive(downloads string, r io.Reader, name string, size int64, progress func(done, total int64)) (string, error) {
	return receive(downloads, r, name, size, progress, publishTemp)
}

// receive is Receive with the publish step injected, so a publish-time failure
// can be exercised without racing the filesystem. Receive always passes
// publishTemp.
func receive(downloads string, r io.Reader, name string, size int64, progress func(done, total int64), publish func(dir, clean, tmpPath string) (string, error)) (string, error) {
	if size < 0 {
		return "", wire.ErrMalformed
	}
	if size > wire.MaxFileSize {
		return "", wire.ErrFileTooLarge
	}
	clean, err := SanitizeFileName(name)
	if err != nil {
		return "", err
	}
	if downloads == "" {
		downloads = "downloads"
	}
	if err := os.MkdirAll(downloads, 0o755); err != nil {
		return "", fmt.Errorf("files: create downloads dir: %w", err)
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

	destPath, err := publish(downloads, clean, tmpPath)
	if err != nil {
		return "", err
	}

	completed = true
	return destPath, nil
}

// publishTemp moves a complete temp file to the first free destination name
// without ever replacing anything. The destination is claimed atomically, so two
// concurrent receives of the same name cannot overwrite each other; only a name
// collision retries, with the next "name (n)" candidate. On success the temp
// link is removed; on any error the caller's cleanup removes the temp file.
func publishTemp(dir, clean, tmpPath string) (string, error) {
	for i := 0; i < maxDestAttempts; i++ {
		dest := destCandidate(dir, clean, i)
		err := claimPath(tmpPath, dest)
		if err == nil {
			// The data is published; a leftover temp name is only cosmetic.
			_ = os.Remove(tmpPath)
			return dest, nil
		}
		if !errors.Is(err, errDestTaken) {
			return "", err
		}
	}
	return "", fmt.Errorf("files: no free destination name for %q in %q", clean, dir)
}

// claimPath publishes src at dest atomically and fails with errDestTaken when
// dest already exists. os.Link gives this guarantee on filesystems with hard
// links, including Windows NTFS.
//
// Fallback: platforms or filesystems without hard links (for example some
// network or FAT mounts, which report ENOSYS/ENOTSUP/EOPNOTSUPP, or EPERM for a
// refused link) use an exclusive create plus a byte copy. O_EXCL keeps the
// no-clobber guarantee there, at the cost of a non-atomic copy of the data. If
// even the exclusive create is unavailable the transfer fails without touching
// the existing destination.
func claimPath(src, dest string) error {
	err := os.Link(src, dest)
	if err == nil {
		return nil
	}
	if errors.Is(err, fs.ErrExist) {
		return errDestTaken
	}
	if !linkUnsupported(err) {
		return fmt.Errorf("files: publish %q: %w", dest, err)
	}
	return copyNoClobber(src, dest)
}

func linkUnsupported(err error) bool {
	// A refused link is treated as "no hard links here" rather than as a fatal
	// error: the exclusive-create fallback still publishes without clobbering,
	// and a real permission problem then fails there with its own clear error.
	return errors.Is(err, errors.ErrUnsupported) || errors.Is(err, fs.ErrPermission)
}

func copyNoClobber(src, dest string) error {
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("files: open temp file: %w", err)
	}
	defer in.Close()

	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return errDestTaken
		}
		return fmt.Errorf("files: publish %q: %w", dest, err)
	}

	_, copyErr := io.Copy(out, in)
	if copyErr == nil {
		copyErr = out.Sync()
	}
	if closeErr := out.Close(); copyErr == nil {
		copyErr = closeErr
	}
	if copyErr != nil {
		// Never leave a partial published file behind.
		_ = os.Remove(dest)
		return fmt.Errorf("files: publish %q: %w", dest, copyErr)
	}
	return nil
}
