package main

import (
	"fmt"
	"os"
	"time"
)

type logger struct {
	f       *os.File
	project string // set by the driver; enables push notifications for notable lines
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
	l.notifyIfNotable(msg)
}

func (l *logger) close() {
	if l.f != nil {
		l.f.Close()
	}
}

// banner writes an unstamped separator so each run is easy to spot in a long log.
func (l *logger) banner(text string) {
	s := "\n════════════════════════════════════════════════════════════\n  ◯ OPENLOOP  " + text + "\n════════════════════════════════════════════════════════════"
	fmt.Println(s)
	if l.f != nil {
		fmt.Fprintln(l.f, s)
		l.f.Sync()
	}
}
