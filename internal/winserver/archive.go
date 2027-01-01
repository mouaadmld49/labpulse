package winserver

import (
	"archive/tar"
	"compress/gzip"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/argon2"
)

// A backup is a tar.gz cut in pieces of 1 MiB, each sealed with AES-256-GCM. The
// number of the piece and "last" are in the nonce: pieces cannot be moved, and a
// shortened file is refused.
const (
	backupMagic = "LABPULSE-BACKUP-1\n"
	pieceSize   = 1 << 20
	saltSize    = 16
)

// ErrBackup is returned for a wrong code as well as for a damaged file: nothing
// can tell them apart.
var ErrBackup = errors.New("mauvais code de récupération, ou sauvegarde abîmée")

func sealer(code string, salt []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(argon2.IDKey([]byte(strings.ToLower(strings.TrimSpace(code))), salt, 3, 64<<10, 2, 32))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func nonce(piece uint64, last bool) []byte {
	n := make([]byte, 12)
	binary.BigEndian.PutUint64(n, piece)
	if last {
		n[11] = 1
	}
	return n
}

type sealWriter struct {
	to    io.Writer
	aead  cipher.AEAD
	piece uint64
	buf   []byte
}

func newSealWriter(to io.Writer, code string) (*sealWriter, error) {
	salt := make([]byte, saltSize)
	_, _ = rand.Read(salt) // never fails
	aead, err := sealer(code, salt)
	if err != nil {
		return nil, err
	}
	_, err = to.Write(append([]byte(backupMagic), salt...))
	return &sealWriter{to: to, aead: aead, buf: make([]byte, 0, pieceSize)}, err
}

func (w *sealWriter) Write(p []byte) (int, error) {
	total := len(p)
	for len(p) > 0 {
		if len(w.buf) == pieceSize { // kept until more data proves that it is not the last
			if err := w.flush(false); err != nil {
				return 0, err
			}
		}
		n := min(pieceSize-len(w.buf), len(p))
		w.buf = append(w.buf, p[:n]...)
		p = p[n:]
	}
	return total, nil
}

func (w *sealWriter) flush(last bool) error {
	_, err := w.to.Write(w.aead.Seal(nil, nonce(w.piece, last), w.buf, nil))
	w.piece++
	w.buf = w.buf[:0]
	return err
}

// Close writes the last piece.
func (w *sealWriter) Close() error { return w.flush(true) }

type openReader struct {
	from  io.Reader
	aead  cipher.AEAD
	piece uint64
	next  []byte // one piece ahead, to know the last one
	plain []byte
	done  bool
}

func newOpenReader(from io.Reader, code string) (*openReader, error) {
	head := make([]byte, len(backupMagic)+saltSize)
	if _, err := io.ReadFull(from, head); err != nil || string(head[:len(backupMagic)]) != backupMagic {
		return nil, errors.New("ce fichier n'est pas une sauvegarde de LabPulse pour Windows")
	}
	aead, err := sealer(code, head[len(backupMagic):])
	if err != nil {
		return nil, err
	}
	r := &openReader{from: from, aead: aead}
	r.next, err = r.read()
	return r, err
}

func (r *openReader) read() ([]byte, error) {
	b := make([]byte, pieceSize+r.aead.Overhead())
	n, err := io.ReadFull(r.from, b)
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		err = nil
	}
	return b[:n], err
}

func (r *openReader) Read(p []byte) (int, error) {
	for len(r.plain) == 0 {
		if r.done {
			return 0, io.EOF
		}
		sealed := r.next
		var err error
		if r.next, err = r.read(); err != nil {
			return 0, err
		}
		r.done = len(r.next) == 0
		if r.plain, err = r.aead.Open(nil, nonce(r.piece, r.done), sealed, nil); err != nil {
			return 0, ErrBackup
		}
		r.piece++
	}
	n := copy(p, r.plain)
	r.plain = r.plain[n:]
	return n, nil
}

// WriteArchive puts a folder in one encrypted file.
func WriteArchive(path, folder, code string) (err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // chosen by the administrator.
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Sync(), f.Close()) }()
	sealed, err := newSealWriter(f, code)
	if err != nil {
		return err
	}
	zipped := gzip.NewWriter(sealed)
	archive := tar.NewWriter(zipped)
	if err := archive.AddFS(os.DirFS(folder)); err != nil {
		return err
	}
	return errors.Join(archive.Close(), zipped.Close(), sealed.Close())
}

// ReadArchive checks an encrypted file and extracts it in an empty folder.
func ReadArchive(path, folder, code string) error {
	f, err := os.Open(path) //nolint:gosec // chosen by the administrator.
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	opened, err := newOpenReader(f, code)
	if err != nil {
		return err
	}
	zipped, err := gzip.NewReader(opened)
	if err != nil {
		return ErrBackup
	}
	archive := tar.NewReader(zipped)
	for {
		h, err := archive.Next()
		if errors.Is(err, io.EOF) {
			_, err = io.Copy(io.Discard, opened) // the end must be authentic too
			return err
		}
		if err != nil {
			return err
		}
		if !filepath.IsLocal(h.Name) {
			return fmt.Errorf("nom de fichier refusé : %s", h.Name)
		}
		to := filepath.Join(folder, filepath.FromSlash(h.Name))
		if h.FileInfo().IsDir() {
			if err := os.MkdirAll(to, 0o700); err != nil { //nolint:gosec // checked by IsLocal.
				return err
			}
			continue
		}
		if err := extract(to, archive); err != nil {
			return err
		}
	}
}

func extract(to string, from io.Reader) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil { //nolint:gosec // checked by IsLocal.
		return err
	}
	f, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // checked by IsLocal.
	if err != nil {
		return err
	}
	_, err = io.Copy(f, from) //nolint:gosec // our own encrypted archive.
	return errors.Join(err, f.Close())
}

// CopyDir copies a folder over another one.
func CopyDir(from, to string) error {
	return filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		target := filepath.Join(to, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755) //nolint:gosec // programs, readable by all.
		}
		return CopyFile(path, target)
	})
}

// CopyFile replaces a file.
func CopyFile(from, to string) (err error) {
	in, err := os.Open(from) //nolint:gosec // chosen by the installation.
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.Create(to) //nolint:gosec // same
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Sync(), out.Close())
}
