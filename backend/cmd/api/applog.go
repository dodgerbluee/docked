package main

import (
	"os"
	"path/filepath"
)

// The JSON handler serializes writes. Keep one previous file and let the
// log viewer detect rotation when its byte offset exceeds the new size.
type appLog struct {
	*os.File
	size int64
}

const maxLogBytes = 16 << 20

func openAppLog(dir string) (*appLog, error) {
	if dir == "" {
		dir = "logs"
	}
	if err := os.MkdirAll(dir, 0750); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "combined.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	return &appLog{File: f, size: st.Size()}, nil
}

func (l *appLog) Write(p []byte) (int, error) {
	if l.size > 0 && l.size+int64(len(p)) > maxLogBytes {
		path := l.Name()
		if err := os.Rename(path, path+".1"); err != nil {
			return 0, err
		}
		next, err := openAppLog(filepath.Dir(path))
		if err != nil {
			_ = os.Rename(path+".1", path)
			return 0, err
		}
		l.Close()
		*l = *next
	}
	n, err := l.File.Write(p)
	l.size += int64(n)
	return n, err
}
