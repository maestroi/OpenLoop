package main

import (
	"fmt"
	"os"
	"time"
)

type logger struct {
	f *os.File
}

func newLogger(path string) *logger {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return &logger{f: nil}
	}
	return &logger{f: f}
}

func (l *logger) log(format string, args ...interface{}) {
	msg := fmt.Sprintf(format, args...)
	line := fmt.Sprintf("[%s] %s", time.Now().Format("2006-01-02T15:04:05"), msg)
	fmt.Println(line)
	if l.f != nil {
		fmt.Fprintln(l.f, line)
		l.f.Sync()
	}
}

func (l *logger) close() {
	if l.f != nil {
		l.f.Close()
	}
}
