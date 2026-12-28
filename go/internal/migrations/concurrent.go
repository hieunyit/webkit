package migrations

import (
	"bytes"
	"io/fs"
	"regexp"
	"strings"
	"time"
)

// concurrentIndexFS lifts the session lock_timeout (db.migrate_lock_timeout) around migrations that build or drop
// indexes CONCURRENTLY (files with "-- +goose NO TRANSACTION").
//
// lock_timeout is there so that DDL waiting for ACCESS EXCLUSIVE does not queue every query of the table behind it.
// CREATE/DROP INDEX CONCURRENTLY wait too, for older transactions to end, but block nobody meanwhile: with a lock_timeout
// any transaction longer than it (a pg_dump, a report) would abort the build and leave an INVALID index behind, on
// every retry of the migrate Job.
//
// goose runs all statements of such a file on one connection, so a SET before the first statement and a RESET (back to
// the value the session was opened with) after the last one are enough. Files that mix CONCURRENTLY with other DDL keep
// lock_timeout off for that DDL as well: keep them apart (docs/en/guides/module-authoring.md).
type concurrentIndexFS struct{ fs.FS }

var (
	noTxRe       = regexp.MustCompile(`(?mi)^--\s*\+goose\s+NO\s+TRANSACTION\s*$`)
	concurrentRe = regexp.MustCompile(`(?i)\b(CREATE|DROP|REINDEX)\b[^;]*\bCONCURRENTLY\b`)
	sectionRe    = regexp.MustCompile(`(?mi)^--\s*\+goose\s+(Up|Down)\s*$`)
)

func liftLockTimeout(b []byte) []byte {
	if !noTxRe.Match(b) || !concurrentRe.Match(b) {
		return b
	}
	var out bytes.Buffer
	marks := sectionRe.FindAllIndex(b, -1)
	if len(marks) == 0 {
		return b
	}
	out.Write(b[:marks[0][0]])
	for i, m := range marks {
		end := len(b)
		if i+1 < len(marks) {
			end = marks[i+1][0]
		}
		out.Write(b[m[0]:m[1]])
		out.WriteString("\nSET lock_timeout = 0;")
		out.Write(b[m[1]:end])
		out.WriteString("\nRESET lock_timeout;\n")
	}
	return out.Bytes()
}

// Open implements fs.FS.
func (c concurrentIndexFS) Open(name string) (fs.File, error) {
	f, err := c.FS.Open(name)
	if err != nil || !strings.HasSuffix(name, ".sql") {
		return f, err
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	b := make([]byte, 0, st.Size())
	buf := bytes.NewBuffer(b)
	_, err = buf.ReadFrom(f)
	_ = f.Close()
	if err != nil {
		return nil, err
	}
	out := liftLockTimeout(buf.Bytes())
	return &memFile{Reader: bytes.NewReader(out), info: memInfo{FileInfo: st, size: int64(len(out))}}, nil
}

type memFile struct {
	*bytes.Reader
	info memInfo
}

func (f *memFile) Stat() (fs.FileInfo, error) { return f.info, nil }
func (f *memFile) Close() error               { return nil }

type memInfo struct {
	fs.FileInfo
	size int64
}

func (i memInfo) Size() int64        { return i.size }
func (i memInfo) ModTime() time.Time { return i.FileInfo.ModTime() }
